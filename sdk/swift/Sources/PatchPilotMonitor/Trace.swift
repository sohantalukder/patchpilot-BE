import Foundation

/// Traces (monitor-v1 "Span", ADR-0045), as the Kotlin core's `Tracer`: one trace per screen, from the screen showing
/// until the next screen or the app going to the background. The screen is the `ui.load` root; a tap opens a
/// `ui.action` child; HTTP calls are children of the open action, else of the root. The root and an action last until
/// the last HTTP call that started within `window` of them ends. Not thread-safe: the core calls it under its lock.
final class Tracer {
    static let window: Int64 = 1_000
    static let maxMs: Int64 = 3_600_000
    /// The longest app start; a longer one is a process that sat in the background.
    static let maxStartMs: Int64 = 60_000
    private static let methods: Set<String> = ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"]

    private final class Open {
        let spanId: String, start: Int64, description: String
        var end: Int64
        init(_ spanId: String, _ start: Int64, _ description: String) {
            self.spanId = spanId
            self.start = start
            self.description = description
            end = start
        }
    }

    private let sampleRate: () -> Double
    private let random: () -> Double
    private let newId: (Int) -> String
    private var traceId: String?
    private var sampled = false
    private var root: Open?
    private var action: Open?
    private var frames: [Int64] = [0, 0, 0]
    private var pendingStart: (op: String, start: Int64, durationMs: Int64)?

    init(sampleRate: @escaping () -> Double, random: @escaping () -> Double, newId: @escaping (Int) -> String) {
        self.sampleRate = sampleRate
        self.random = random
        self.newId = newId
    }

    /// The span logs and errors written now belong to, or nil outside a trace.
    func current(_ now: Int64) -> MJSON? {
        guard let id = traceId else { return nil }
        let span = action.flatMap { now - $0.start <= Self.window ? $0 : nil } ?? root
        guard let span else { return nil }
        return .object(["traceId": .string(id), "spanId": .string(span.spanId)])
    }

    /// Starts a trace for a screen and returns the spans of the one it ends.
    func screen(_ name: String, _ now: Int64) -> [MJSON] {
        let done = end()
        traceId = newId(16)
        sampled = random() < min(max(sampleRate(), 0), 1)
        let text = Text.clean(name, 200)
        root = Open(newId(8), now, text.isEmpty ? "screen" : text)
        let start = pendingStart.flatMap { startSpan($0.op, $0.start, $0.durationMs) }
        pendingStart = nil
        return start.map { done + [$0] } ?? done
    }

    /// Adds frames the platform drew while the current screen showed (ADR-0050 §2); sent on its `ui.load`.
    func frames(_ total: Int64, _ slow: Int64, _ frozen: Int64) {
        guard root != nil, total >= 0, (0...total).contains(slow), (0...total).contains(frozen) else { return }
        frames[0] += total
        frames[1] += slow
        frames[2] += frozen
    }

    /// An app start (`op` `app.start.cold` or `app.start.warm`) from `start` lasting `durationMs`, as a child of the
    /// current screen's `ui.load`, or of the next screen's when none shows yet. Over a minute isn't a start.
    func appStart(_ op: String, _ start: Int64, _ durationMs: Int64) -> [MJSON] {
        guard op == "app.start.cold" || op == "app.start.warm", (0...Self.maxStartMs).contains(durationMs) else { return [] }
        guard root != nil else {
            pendingStart = (op, start, durationMs)
            return []
        }
        return startSpan(op, start, durationMs).map { [$0] } ?? []
    }

    private func startSpan(_ op: String, _ start: Int64, _ durationMs: Int64) -> MJSON? {
        guard let id = traceId, let parent = root, sampled else { return nil }
        return span(id, newId(8), parent.spanId, op, op == "app.start.cold" ? "Cold start" : "Warm start", start, durationMs, "ok", [:])
    }

    /// Opens a `ui.action` span for a tap; returns the previous action if it ended.
    func tap(_ label: String?, _ now: Int64) -> [MJSON] {
        guard root != nil else { return [] }
        let done = action.flatMap { closed($0, "ui.action", root?.spanId) }.map { [$0] } ?? []
        action = Open(newId(8), now, label.map { Text.clean("tap \($0)", 200) } ?? "tap")
        return done
    }

    /// An `http.client` span for a finished call, or nil when no sampled trace is open.
    func http(_ method: String, host: String?, path: String, status: Int?, failure: String?, start: Int64, durationMs: Int64) -> MJSON? {
        guard let id = traceId else { return nil }
        let inAction = action.flatMap { (0...Self.window).contains(start - $0.start) ? $0 : nil }
        guard let parent = inAction ?? root else { return nil }
        let end = start + min(max(durationMs, 0), Self.maxMs)
        if let r = root, (0...Self.window).contains(start - r.start) { r.end = max(r.end, end) }
        if let a = inAction { a.end = max(a.end, end) }
        guard sampled else { return nil }
        let verb = Self.methods.contains(method.uppercased()) ? method.uppercased() : nil
        var data: [String: MJSON] = [:]
        if let verb { data["http.method"] = .string(verb) }
        if let status, (100...599).contains(status) { data["http.status_code"] = .int(Int64(status)) }
        if let h = host?.lowercased(), !h.isEmpty, h.utf8.count <= 255 { data["http.host"] = .string(h) }
        let spanStatus: String
        switch failure {
        case "cancelled": spanStatus = "cancelled"
        case "timeout": spanStatus = "deadline_exceeded"
        case .some: spanStatus = "error"
        case nil: spanStatus = (status ?? 0) >= 400 ? "error" : "ok"
        }
        var clean = String(path.prefix { $0 != "?" && $0 != "#" })
        if clean.isEmpty { clean = "/" }
        return span(id, newId(8), parent.spanId, "http.client", "\(verb ?? String(method.prefix(8))) \(clean)", start, durationMs, spanStatus, data)
    }

    /// Ends the trace (the app went to the background) and returns its open spans.
    func end() -> [MJSON] {
        var out: [MJSON] = []
        if let a = action, let s = closed(a, "ui.action", root?.spanId) { out.append(s) }
        if let r = root, let s = closed(r, "ui.load", nil) { out.append(s) }
        traceId = nil
        root = nil
        action = nil
        frames = [0, 0, 0]
        return out
    }

    private func closed(_ o: Open, _ op: String, _ parent: String?) -> MJSON? {
        guard let id = traceId, sampled else { return nil }
        let data: [String: MJSON] = op == "ui.load" && frames[0] > 0
            ? ["frames.total": .int(frames[0]), "frames.slow": .int(frames[1]), "frames.frozen": .int(frames[2])] : [:]
        return span(id, o.spanId, parent, op, o.description, o.start, o.end - o.start, "ok", data)
    }

    private func span(_ trace: String, _ id: String, _ parent: String?, _ op: String, _ description: String, _ start: Int64,
                      _ durationMs: Int64, _ status: String, _ data: [String: MJSON]) -> MJSON {
        var r = Records.common(Store.uuid7(start), "span", start)
        r["traceId"] = .string(trace)
        r["spanId"] = .string(id)
        if let parent { r["parentSpanId"] = .string(parent) }
        r["op"] = .string(op)
        r["description"] = .string(Text.clean(Text.redact(description), 200))
        r["durationMs"] = .int(min(max(durationMs, 0), Self.maxMs))
        r["status"] = .string(status)
        if !data.isEmpty { r["data"] = .object(data) }
        return .object(r)
    }

    /// `n` random bytes as lowercase hexadecimal, never all zero.
    static func hexId(_ n: Int) -> String {
        while true {
            let h = Store.randomBytes(n).map { String(format: "%02x", $0) }.joined()
            if h.contains(where: { $0 != "0" }) { return h }
        }
    }
}
