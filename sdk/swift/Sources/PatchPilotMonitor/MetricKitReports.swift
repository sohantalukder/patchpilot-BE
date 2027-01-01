import Foundation

/// A crash or hang of a past process, as MetricKit described it (ADR-0054 §1).
struct OSReport {
    /// `osCrash` or `osHang`.
    var mechanism: String
    /// When the payload's period ended, in Unix milliseconds: the latest the report can be from.
    var time: Int64
    var record: [String: MJSON]
}

/// Turns MetricKit diagnostic payloads (`MXDiagnosticPayload.jsonRepresentation()`) into error records: the attributed
/// thread's frames as one `native` exception, the other threads, and each binary as an image. Pure JSON work, so it runs
/// and is tested anywhere; only the subscriber needs MetricKit.
enum MetricKitReports {
    static let maxThreads = 20

    private static let signals: [Int64: String] = [4: "SIGILL", 5: "SIGTRAP", 6: "SIGABRT", 7: "SIGEMT", 8: "SIGFPE", 9: "SIGKILL",
                                                   10: "SIGBUS", 11: "SIGSEGV", 12: "SIGSYS", 13: "SIGPIPE"]
    private static let machTypes: [Int64: String] = [1: "EXC_BAD_ACCESS", 2: "EXC_BAD_INSTRUCTION", 3: "EXC_ARITHMETIC", 4: "EXC_EMULATION",
                                                     5: "EXC_SOFTWARE", 6: "EXC_BREAKPOINT", 10: "EXC_CRASH", 11: "EXC_RESOURCE", 12: "EXC_GUARD"]

    /// The reports in one payload. `appBinaries` are the names of binaries that are the app's own code. `now` bounds
    /// a payload time that is missing or in the future.
    static func reports(_ payload: Data, appBinaries: Set<String>, now: Int64) -> [OSReport] {
        guard let root = try? MJSON.parse(payload).object else { return [] }
        let time = min(root["timeStampEnd"]?.string.flatMap(parseTime) ?? now, now)
        var out: [OSReport] = []
        for d in root["crashDiagnostics"]?.array ?? [] {
            let meta = d["diagnosticMetaData"]?.object ?? [:]
            let objc = meta["objectiveCexceptionReason"]?.object
            let signal = meta["signal"]?.int.flatMap { signals[$0] }
            let mach = meta["exceptionType"]?.int.flatMap { machTypes[$0] }
            let type = objc?["exceptionName"]?.string ?? signal ?? mach ?? "AppCrash"
            let message = objc?["composedMessage"]?.string ?? meta["terminationReason"]?.string
                ?? [mach, signal.map { "(\($0))" }].compactMap { $0 }.joined(separator: " ")
            if let r = record(d["callStackTree"], type: type, message: message, mechanism: "osCrash", time: time, appBinaries: appBinaries) {
                out.append(r)
            }
        }
        for d in root["hangDiagnostics"]?.array ?? [] {
            let duration = d["diagnosticMetaData"]?["hangDuration"]?.string ?? ""
            let message = duration.isEmpty ? "The main thread was blocked" : "The main thread was blocked for \(duration)"
            if let r = record(d["callStackTree"], type: "AppHang", message: message, mechanism: "osHang", time: time, appBinaries: appBinaries) {
                out.append(r)
            }
        }
        return out
    }

    /// "2027-01-01 10:00:00 +0000", MetricKit's timestamp form, in Unix milliseconds.
    static func parseTime(_ s: String) -> Int64? {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "yyyy-MM-dd HH:mm:ss Z"
        return f.date(from: s).map { Int64($0.timeIntervalSince1970 * 1000) }
    }

    private static func record(_ tree: MJSON?, type: String, message: String, mechanism: String, time: Int64, appBinaries: Set<String>) -> OSReport? {
        var images: [MJSON] = []
        var imageIndex: [String: Int] = [:]
        var failing: [MJSON] = []
        var threads: [MJSON] = []
        for (n, stack) in (tree?["callStacks"]?.array ?? []).enumerated() {
            var frames: [MJSON] = []
            var next = stack["callStackRootFrames"]?.array?.first
            while let f = next, frames.count < 50 {
                if let frame = frame(f, appBinaries: appBinaries, images: &images, index: &imageIndex) { frames.append(frame) }
                next = f["subFrames"]?.array?.first
            }
            if stack["threadAttributed"]?.bool == true && failing.isEmpty {
                failing = frames
            } else if threads.count < maxThreads && !frames.isEmpty {
                threads.append(.object(["name": .string("Thread \(n)"), "language": .string("native"), "frames": .array(frames)]))
            }
        }
        guard !failing.isEmpty || !threads.isEmpty else { return nil }
        var r = Records.common("", "error", time)
        r["handled"] = .bool(false)
        r["mechanism"] = .string(mechanism)
        var ex: [String: MJSON] = ["type": .string(Text.clean(type, 256)), "language": .string("native"), "frames": .array(failing)]
        if !message.isEmpty { ex["message"] = .string(Text.clean(Text.redact(message), 8_192)) }
        r["exceptions"] = .array([.object(ex)])
        if !threads.isEmpty { r["threads"] = .array(threads) }
        if !images.isEmpty { r["images"] = .array(images) }
        return OSReport(mechanism: mechanism, time: time, record: r)
    }

    /// A frame with its address and image; the image is added the first time its binary is seen, at most 128.
    private static func frame(_ f: MJSON, appBinaries: Set<String>, images: inout [MJSON], index: inout [String: Int]) -> MJSON? {
        guard let address = f["address"]?.int, address >= 0 else { return nil }
        var m: [String: MJSON] = ["address": .string(String(format: "0x%llx", address))]
        let name = f["binaryName"]?.string ?? ""
        if !name.isEmpty { m["inApp"] = .bool(appBinaries.contains(name)) }
        if let uuid = f["binaryUUID"]?.string, let offset = f["offsetIntoBinaryTextSegment"]?.int, offset >= 0, offset <= address {
            let id = uuid.replacingOccurrences(of: "-", with: "").lowercased()
            if id.range(of: "^[0-9a-f]{32}$", options: .regularExpression) != nil {
                if let i = index[id] {
                    m["image"] = .int(Int64(i))
                } else if images.count < 128 {
                    index[id] = images.count
                    m["image"] = .int(Int64(images.count))
                    images.append(.object(["id": .string(id), "name": .string(Text.clean(name, 512)), "base": .string(String(format: "0x%llx", address - offset))]))
                }
            }
        }
        return .object(m)
    }
}
