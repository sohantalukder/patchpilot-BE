import Foundation

/// An update on disk: its signed identity and the files its manifest lists.
public struct Installed: Equatable {
    public let updateId: String
    public let generation: Int64
    public let contentDigest: String
    public let entry: String
    public let artifacts: [UpdateProtocol.Artifact]
    /// Starts not yet confirmed healthy; only meaningful for the candidate.
    public var attempts: Int = 0

    var json: [(String, Any?)] {
        [("updateId", updateId), ("generation", generation), ("contentDigest", contentDigest), ("entry", entry),
         ("artifacts", artifacts.map { [("path", $0.path), ("sha256", $0.sha256), ("sizeBytes", $0.sizeBytes)] as [(String, Any?)] } as [Any?]),
         ("attempts", Int64(attempts))]
    }

    static func from(_ v: JSON) throws -> Installed {
        let o = try v.fields(["updateId", "generation", "contentDigest", "entry", "artifacts", "attempts"])
        let artifacts = try o["artifacts"].need().list().map { item -> UpdateProtocol.Artifact in
            let a = try item.fields(["path", "sha256", "sizeBytes"])
            let path = try a["path"].need().str()
            try UpdateProtocol.checkPath(path)
            return UpdateProtocol.Artifact(path: path, sha256: try a["sha256"].need().str(), sizeBytes: try a["sizeBytes"].need().int())
        }
        let entry = try o["entry"].need().str()
        let updateId = try o["updateId"].need().str()
        // The update ID names a directory, so a tampered state file must not point anywhere else.
        guard artifacts.contains(where: { $0.path == entry }), Codec.isUUID(updateId) else { throw Fail("parse") }
        return Installed(updateId: updateId, generation: try o["generation"].need().int(), contentDigest: try o["contentDigest"].need().str(),
                         entry: entry, artifacts: artifacts, attempts: Int(try o["attempts"].need().int()))
    }
}

/// Everything the SDK remembers for one installation (ADR-0016 §5). `binary` ties it to one store build.
public struct State {
    let binary: String
    let installationId: String
    var generation: Int64 = 0
    /// Roots newer than the embedded one, oldest first; re-verified from the embedded root on every load.
    var roots: [UpdateProtocol.Envelope] = []
    var current: Installed?
    var candidate: Installed?
    var quarantined: [String] = []
    var lastError: String?
    var lastCheck: Int64?

    mutating func quarantine(_ updateId: String, _ error: String) {
        quarantined = Array((quarantined.filter { $0 != updateId } + [updateId]).suffix(50))
        lastError = error
    }

    var data: Data {
        JSONWriter.write([
            ("schema", Int64(1)), ("binary", binary), ("installationId", installationId), ("generation", generation),
            ("roots", roots.map { $0.json } as [Any?]), ("current", current?.json), ("candidate", candidate?.json),
            ("quarantined", quarantined), ("lastError", lastError), ("lastCheck", lastCheck),
        ] as [(String, Any?)])
    }

    static func parse(_ data: Data) throws -> State {
        let o = try JSONReader.parse(data).fields(
            ["schema", "binary", "installationId", "generation", "roots", "current", "candidate", "quarantined", "lastError", "lastCheck"],
            required: ["schema", "binary", "installationId", "generation", "roots", "quarantined"])
        guard try o["schema"].need().int() == 1 else { throw Fail("parse") }
        let inst = try o["installationId"].need().str()
        let instOK = (8...128).contains(inst.utf8.count) && inst.utf8.allSatisfy {
            (0x30...0x39).contains($0) || (0x41...0x5A).contains($0) || (0x61...0x7A).contains($0) || $0 == UInt8(ascii: "_") || $0 == UInt8(ascii: "-")
        }
        guard instOK else { throw Fail("parse") }
        return State(
            binary: try o["binary"].need().str(), installationId: inst, generation: try o["generation"].need().int(),
            roots: try o["roots"].need().list().map(UpdateProtocol.envelope),
            current: try JSON.optional(o["current"]).map(Installed.from), candidate: try JSON.optional(o["candidate"]).map(Installed.from),
            quarantined: try o["quarantined"].need().list().map { try $0.str() },
            lastError: try JSON.optional(o["lastError"])?.str(), lastCheck: try JSON.optional(o["lastCheck"])?.int())
    }
}
