import Foundation

/// One queued device event (ADR-0017 §1).
struct Event: Equatable {
    let id: String, type: String, time: Int64
    var updateId: String? = nil
    var error: String? = nil

    var pairs: [(String, Any?)] { [("id", id), ("type", type), ("time", time), ("updateId", updateId), ("error", error)] }

    static func parse(_ v: JSON) throws -> Event {
        let o = try v.fields(["id", "type", "time", "updateId", "error"], required: ["id", "type", "time"])
        return Event(id: try o["id"].need().str(), type: try o["type"].need().str(), time: try o["time"].need().int(),
                     updateId: try JSON.optional(o["updateId"])?.str(), error: try JSON.optional(o["error"])?.str())
    }
}

/// Queued device events (ADR-0017 §1, §4) in events.json beside the engine state. Events are recorded only when the
/// embedded config turns telemetry on and the app hasn't turned it off (telemetry.off). Every method runs under the
/// engine's lock; none of them throws, because telemetry must never break an update.
final class Events {
    static let maxQueued = 200
    static let maxBatch = 100
    /// Download failure codes the delivery API accepts; anything else is reported as network.
    private static let downloadErrors: Set<String> = ["digest", "storage", "url", "parse"]

    private let base: URL
    private let allowed: Bool
    private let fm = FileManager.default
    private var file: URL { base.appendingPathComponent("events.json") }
    private var off: URL { base.appendingPathComponent("telemetry.off") }

    init(base: URL, allowed: Bool) {
        self.base = base
        self.allowed = allowed
    }

    var enabled: Bool { allowed && !fm.fileExists(atPath: off.path) }

    /// Turns events on or off for this installation. Off also deletes everything queued.
    func setEnabled(_ on: Bool) {
        try? fm.createDirectory(at: base, withIntermediateDirectories: true)
        if on {
            try? fm.removeItem(at: off)
        } else {
            fm.createFile(atPath: off.path, contents: nil)
            try? fm.removeItem(at: file)
        }
    }

    /// Queues one event, keeping the newest `maxQueued`.
    func add(_ type: String, time: Int64, updateId: String? = nil, error: String? = nil) {
        guard enabled else { return }
        let e = Event(id: UUID().uuidString.lowercased(), type: type, time: time, updateId: updateId, error: error)
        save(Array((load() + [e]).suffix(Events.maxQueued)))
    }

    /// A failed download's code as the API knows it.
    func downloadError(_ code: String) -> String { Events.downloadErrors.contains(code) ? code : "network" }

    /// The oldest events to send, at most `maxBatch`.
    func peek() -> [Event] { enabled ? Array(load().prefix(Events.maxBatch)) : [] }

    /// Removes sent events by ID; events queued meanwhile stay.
    func remove(_ ids: Set<String>) { save(load().filter { !ids.contains($0.id) }) }

    private func load() -> [Event] {
        guard let data = try? Data(contentsOf: file), let list = try? JSONReader.parse(data).list() else { return [] }
        return (try? list.map(Event.parse)) ?? []
    }

    private func save(_ events: [Event]) {
        try? fm.createDirectory(at: base, withIntermediateDirectories: true)
        let t = base.appendingPathComponent("events.json.tmp")
        guard fm.createFile(atPath: t.path, contents: JSONWriter.write(events.map { $0.pairs as Any? })),
              let h = try? FileHandle(forWritingTo: t) else { return }
        h.synchronizeFile()
        h.closeFile()
        _ = rename(t.path, file.path)
    }
}
