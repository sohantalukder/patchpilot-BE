import Foundation

/// Whether records may leave the device (monitor-v1, "Consent"). Saved across starts.
public enum Consent: String, Sendable { case pending, granted, refused }

public enum Severity: String, Sendable { case debug, info, warning, error }

/// One stack frame in protocol form. It needs a function, a file or an address.
public struct MonitorFrame: Sendable {
    public var function: String?, file: String?, module: String?
    public var line: Int64?, column: Int64?
    public var inApp: Bool?
    public var address: String?

    public init(function: String? = nil, file: String? = nil, module: String? = nil, line: Int64? = nil, column: Int64? = nil,
                inApp: Bool? = nil, address: String? = nil) {
        self.function = function; self.file = file; self.module = module; self.line = line; self.column = column
        self.inApp = inApp; self.address = address
    }
}

/// One exception in protocol form; `language` is javascript, dart, jvm or native. Frames start at the failing one.
public struct MonitorException: Sendable {
    public var type: String, message: String?, language: String, frames: [MonitorFrame]

    public init(type: String, message: String? = nil, language: String, frames: [MonitorFrame] = []) {
        self.type = type; self.message = message; self.language = language; self.frames = frames
    }
}

/// Builds records within monitor-v1's limits, redacted, before anything is written (monitor-v1, "Records").
enum Records {
    static let maxRecordBytes = 131_072
    static let maxSteps = 100

    /// Text members of a context group and their byte limits (monitor-v1, "Contexts"); the rest are cut at 64.
    private static let contextText = ["name": 128, "identifier": 128, "locale": 35, "timezone": 64, "calendar": 32,
                                      "version": 64, "engine": 32, "engineVersion": 64]
    static let languages: Set<String> = ["javascript", "dart", "jvm", "native"]
    static let mechanisms: Set<String> = [
        "captured", "jsGlobal", "jsPromise", "dartFlutter", "dartPlatform", "dartIsolate", "jvmUncaught", "kotlinNative",
        "nsException", "signal", "mach", "osCrash", "osAnr", "osHang", "watchdog", "oom", "message",
    ]
    /// Error levels since S6 (ADR-0051 §1).
    static let levels: Set<String> = ["debug", "info", "warning", "error", "fatal"]
    /// The most extra keys an error carries (since S6).
    static let maxExtra = 20

    struct ErrorInput {
        var exceptions: [MonitorException]
        var handled: Bool
        var mechanism: String
        var rawTrace: String? = nil
        var fingerprint: [String]? = nil
        var level: String? = nil
    }

    static func common(_ id: String, _ kind: String, _ time: Int64) -> [String: MJSON] {
        ["id": .string(id), "kind": .string(kind), "time": .int(time), "session": .int(0)]
    }

    /// A `feedback` record (monitor-v1 "Feedback", since S11), or nil with no message. An email that isn't one is left out.
    static func feedback(_ id: String, _ time: Int64, message: String, name: String?, email: String?, errorId: String?) -> MJSON? {
        let text = Text.clean(Text.redact(message.trimmingCharacters(in: .whitespacesAndNewlines)), 4_000)
        guard !text.isEmpty else { return nil }
        var r = common(id, "feedback", time)
        r["message"] = .string(text)
        if let n = name.map({ Text.clean($0.trimmingCharacters(in: .whitespaces), 128) }), !n.isEmpty { r["name"] = .string(n) }
        if let e = email?.trimmingCharacters(in: .whitespaces), e.count <= 254,
           e.range(of: #"^[^@\s]{1,64}@[^@\s]{1,189}\.[^@\s]{1,63}$"#, options: .regularExpression) != nil { r["email"] = .string(e) }
        if let id = errorId?.lowercased(), id.range(of: "^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$", options: .regularExpression) != nil {
            r["error"] = .string(id)
        }
        return .object(r)
    }

    static let metricUnits: Set<String> = ["none", "ms", "s", "byte", "kb", "mb", "percent", "count"]

    /// A `metric` record (monitor-v1 "Metric", since S8), or nil when the name, value or unit can't be sent.
    static func metric(_ id: String, _ time: Int64, type: String, name: String, value: Double, unit: String?, tags: [String: String]) -> MJSON? {
        guard name.range(of: "^[A-Za-z][A-Za-z0-9._-]{0,127}$", options: .regularExpression) != nil, value.isFinite, abs(value) <= 1e15,
              unit.map(metricUnits.contains) ?? true, type != "counter" || (0...1e9).contains(value) else { return nil }
        var r = common(id, "metric", time)
        r["name"] = .string(name)
        r["type"] = .string(type)
        r["value"] = .double(value)
        if let unit { r["unit"] = .string(unit) }
        var t: [String: MJSON] = [:]
        for (k, v) in tags.sorted(by: { $0.key < $1.key }) {
            if t.count == 10 { break }
            let key = Text.clean(k, 64)
            guard !key.isEmpty else { continue }
            t[key] = .string(Text.secretKey(key) ? Text.redacted : Text.clean(Text.redact(v), 256))
        }
        if !t.isEmpty { r["tags"] = .object(t) }
        return .object(r)
    }

    /// A log record, or nil when the body is empty after cleaning. Attributes keep their order of `attributes`.
    static func log(_ id: String, _ time: Int64, _ severity: Severity, _ body: String, _ attributes: [(String, Any)]) -> MJSON? {
        let text = Text.clean(Text.redact(body), 8_192)
        guard !text.isEmpty else { return nil }
        var r = common(id, "log", time)
        r["severity"] = .string(severity.rawValue)
        r["body"] = .string(text)
        var attrs: [String: MJSON] = [:]
        for (k, v) in attributes {
            if attrs.count == 32 { break }
            let key = Text.clean(k, 64)
            guard !key.isEmpty, attrs[key] == nil else { continue }
            switch v {
            case let s as String: attrs[key] = .string(Text.secretKey(key) ? Text.redacted : Text.clean(Text.redact(s), 1_024))
            case let b as Bool: attrs[key] = .bool(b)
            case let n as Int: attrs[key] = .int(Int64(n))
            case let n as Int64: attrs[key] = .int(n)
            case let d as Double where d.isFinite: attrs[key] = .double(d)
            default: continue
            }
        }
        if !attrs.isEmpty { r["attributes"] = .object(attrs) }
        return .object(r)
    }

    static func session(_ id: String, _ time: Int64, _ status: String, _ durationMs: Int64?) -> MJSON {
        var r = common(id, "session", time)
        r["status"] = .string(status)
        if let d = durationMs { r["durationMs"] = .int(min(max(d, 0), 7 * 86_400_000)) }
        return .object(r)
    }

    /// A step; an empty field is left out.
    static func step(_ time: Int64, _ type: String, _ fields: [String: String]) -> MJSON {
        var s: [String: MJSON] = ["time": .int(time), "type": .string(type)]
        for (k, v) in fields where !v.isEmpty {
            switch (type, k) {
            case ("screen", _): s[k] = .string(Text.clean(v, 128))
            case ("log", "body"): s[k] = .string(Text.clean(Text.redact(v), 512))
            case ("step", _): s[k] = .string(Text.clean(Text.redact(v), 256))
            default: s[k] = .string(v)
            }
        }
        return .object(s)
    }

    private static func frame(_ f: MonitorFrame) -> MJSON? {
        var m: [String: MJSON] = [:]
        if let v = f.function.map({ Text.clean($0, 512) }), !v.isEmpty { m["function"] = .string(v) }
        if let v = f.file.map({ Text.clean($0, 512) }), !v.isEmpty { m["file"] = .string(v) }
        if let v = f.module.map({ Text.clean($0, 256) }), !v.isEmpty { m["module"] = .string(v) }
        if let v = f.line { m["line"] = .int(min(max(v, 0), Int64(Int32.max))) }
        if let v = f.column { m["column"] = .int(min(max(v, 0), Int64(Int32.max))) }
        if let v = f.inApp { m["inApp"] = .bool(v) }
        if let a = f.address, a.range(of: "^0x[0-9A-Fa-f]{1,16}$", options: .regularExpression) != nil { m["address"] = .string(a.lowercased()) }
        return m["function"] != nil || m["file"] != nil || m["address"] != nil ? .object(m) : nil
    }

    /// At most 50 frames: the first 30 and the last 20, as the shrink order keeps them.
    private static func frames(_ list: [MonitorFrame]) -> [MJSON] {
        let kept = list.compactMap(frame)
        return kept.count <= 50 ? kept : Array(kept.prefix(30) + kept.suffix(20))
    }

    static func exception(_ e: MonitorException) -> MJSON {
        var m: [String: MJSON] = [:]
        let type = Text.clean(e.type, 256)
        m["type"] = .string(type.isEmpty ? "Error" : type)
        if let msg = e.message.map({ Text.clean(Text.redact($0), 8_192) }), !msg.isEmpty { m["message"] = .string(msg) }
        m["language"] = .string(languages.contains(e.language) ? e.language : "native")
        m["frames"] = .array(frames(e.frames))
        return .object(m)
    }

    static func error(_ id: String, _ time: Int64, _ input: ErrorInput, steps: [MJSON], state: [String: MJSON], user: String?,
                      screen: String?, launchCrash: Bool, contexts: [String: [String: MJSON]] = [:],
                      extra: [(String, MJSON)] = [], viewHierarchy: MJSON? = nil) -> MJSON {
        var r = common(id, "error", time)
        if let s = screen { r["screen"] = .string(Text.clean(s, 128)) }
        let ex = input.exceptions.prefix(8).map(exception)
        r["exceptions"] = .array(ex.isEmpty ? [exception(MonitorException(type: "Error", language: "native"))] : ex)
        r["handled"] = .bool(input.handled)
        r["mechanism"] = .string(mechanisms.contains(input.mechanism) ? input.mechanism : "captured")
        if let t = input.rawTrace.map({ Text.clean(Text.redactTrace($0), 32_768) }), !t.isEmpty { r["rawTrace"] = .string(t) }
        if let f = input.fingerprint?.map({ Text.clean($0, 128) }).filter({ !$0.isEmpty }).prefix(8), !f.isEmpty {
            r["fingerprint"] = .array(f.map { .string($0) })
        }
        if !steps.isEmpty { r["steps"] = .array(Array(steps.suffix(maxSteps))) }
        if !state.isEmpty { r["state"] = .object(state) }
        if let u = user.map({ Text.clean($0, 128) }), !u.isEmpty { r["user"] = .object(["id": .string(u)]) }
        var groups: [String: [String: MJSON]] = [:]
        for (name, g) in contexts {
            var kept: [String: MJSON] = [:]
            for (k, v) in g {
                if case .string(let s) = v {
                    let t = Text.clean(s, contextText[k] ?? 64)
                    if !t.isEmpty { kept[k] = .string(t) }
                } else {
                    kept[k] = v
                }
            }
            if !kept.isEmpty { groups[name] = kept }
        }
        if !groups.isEmpty { r["contexts"] = .object(groups.mapValues { .object($0) }) }
        if launchCrash { r["launchCrash"] = .bool(true) }
        if let l = input.level, levels.contains(l) { r["level"] = .string(l) }
        var kept: [String: MJSON] = [:]
        for (k, v) in extra.prefix(maxExtra) {
            if case .string(let s) = v { kept[k] = .string(Text.clean(Text.redact(s), 1_024)) } else { kept[k] = v }
        }
        if !kept.isEmpty { r["extra"] = .object(kept) }
        if let v = viewHierarchy { r["viewHierarchy"] = v }
        return fit(.object(r))
    }

    /// Shrinks an error to maxRecordBytes in the spec's order: steps, oldest first; rawTrace, from the end; then the
    /// messages. Past that, frames and then causes go.
    static func fit(_ record: MJSON) -> MJSON {
        guard case .object(var r) = record, record.data.count > maxRecordBytes else { return record }
        r["truncated"] = .bool(true)
        func small() -> Bool { MJSON.object(r).data.count <= maxRecordBytes }
        r["viewHierarchy"] = nil
        var steps = r["steps"]?.array ?? []
        while !steps.isEmpty && !small() {
            steps.removeFirst(max(1, steps.count / 4))
            r["steps"] = steps.isEmpty ? nil : .array(steps)
        }
        var trace = r["rawTrace"]?.string
        while let t = trace, !small() {
            let half = String(t.prefix(t.count / 2))
            trace = half.isEmpty ? nil : half
            r["rawTrace"] = trace.map { .string($0) }
        }
        var ex = (r["exceptions"]?.array ?? []).compactMap(\.object)
        func put() { r["exceptions"] = .array(ex.map { .object($0) }) }
        for limit in [1_024, 0] where !small() {
            for n in ex.indices { if let m = ex[n]["message"]?.string { ex[n]["message"] = limit == 0 ? nil : .string(Text.clean(m, limit)) } }
            put()
        }
        for limit in [20, 5] where !small() {
            for n in ex.indices { ex[n]["frames"] = .array(Array((ex[n]["frames"]?.array ?? []).prefix(limit))) }
            put()
        }
        while ex.count > 1 && !small() {
            ex.removeLast()
            put()
        }
        return .object(r)
    }
}
