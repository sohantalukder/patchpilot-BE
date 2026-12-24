// Update protocol v1 vector check with Apple CryptoKit (ADR-0014). Runs the
// "crypto" layer vectors and compares each outcome with the expected failure
// class. Usage: swift Verify.swift vectors.json
import CryptoKit
import Foundation

struct Fail: Error { let code: String }

struct Role { let keyIds: [String]; let threshold: Int }
struct Root { let version: Int; let appId: String; let expires: Date; let keys: [String: P256.Signing.PublicKey]; let rootRole: Role; let contentRole: Role
              let deploymentRole: Role; let channels: [String] }

let iso = ISO8601DateFormatter()

func b64(_ s: Any?) -> Data { Data(base64Encoded: s as! String)! }
func hex(_ d: some Sequence<UInt8>) -> String { d.map { String(format: "%02x", $0) }.joined() }
func json(_ d: Data) -> [String: Any] { try! JSONSerialization.jsonObject(with: d) as! [String: Any] }

func pae(_ type: String, _ body: Data) -> Data {
    Data("DSSEv1 \(type.utf8.count) \(type) \(body.count) ".utf8) + body
}

func parseRoot(_ payload: Data) throws -> Root {
    let r = json(payload)
    var keys: [String: P256.Signing.PublicKey] = [:]
    for (id, k) in r["keys"] as! [String: [String: Any]] {
        keys[id] = try P256.Signing.PublicKey(derRepresentation: b64(k["publicKey"]))
    }
    let roles = r["roles"] as! [String: [String: Any]]
    func role(_ n: String) -> Role { Role(keyIds: roles[n]!["keyids"] as! [String], threshold: roles[n]!["threshold"] as! Int) }
    return Root(version: r["version"] as! Int, appId: r["appId"] as! String, expires: iso.date(from: r["expiresAt"] as! String)!,
                keys: keys, rootRole: role("root"), contentRole: role("content"), deploymentRole: role("deployment"),
                channels: roles["deployment"]!["channels"] as! [String])
}

func threshold(_ env: [String: Any], _ root: Root, _ role: Role) throws {
    let msg = pae(env["payloadType"] as! String, b64(env["payload"]))
    var ok = Set<String>()
    for s in env["signatures"] as! [[String: Any]] {
        let id = s["keyid"] as! String
        guard role.keyIds.contains(id) else { continue }
        let sig = try? P256.Signing.ECDSASignature(derRepresentation: b64(s["sig"]))
        guard let sig, root.keys[id]!.isValidSignature(sig, for: msg) else { throw Fail(code: "signature") }
        ok.insert(id)
    }
    if ok.count < role.threshold { throw Fail(code: "threshold") }
}

func verifyRoot(_ trusted: Root?, _ env: [String: Any], _ now: Date) throws {
    guard env["payloadType"] as? String == "application/vnd.patchpilot.root.v1+json" else { throw Fail(code: "payload_type") }
    if let t = trusted { try threshold(env, t, t.rootRole) } // authenticate before parsing
    let next = try parseRoot(b64(env["payload"]))
    if trusted == nil && next.version != 1 { throw Fail(code: "version") }
    if let t = trusted, next.appId != t.appId { throw Fail(code: "app") }
    if let t = trusted, next.version != t.version + 1 { throw Fail(code: "version") }
    try threshold(env, next, next.rootRole)
    if now >= next.expires { throw Fail(code: "expired") }
}

func verifyContent(_ root: Root, _ env: [String: Any], _ now: Date, _ v: [String: Any]) throws {
    guard env["payloadType"] as? String == "application/vnd.patchpilot.content.v1+json" else { throw Fail(code: "payload_type") }
    if now >= root.expires { throw Fail(code: "expired") }
    try threshold(env, root, root.contentRole)
    let m = json(b64(env["payload"]))
    if m["appId"] as! String != root.appId { throw Fail(code: "app") }
    if let t = v["target"] as? [String: String],
       m["appId"] as? String != t["appId"] || m["platform"] as? String != t["platform"] || m["runtimeId"] as? String != t["runtimeId"] {
        throw Fail(code: "target")
    }
    let files = v["artifacts"] as? [String: String] ?? [:]
    for a in m["artifacts"] as! [[String: Any]] {
        guard let f = files[a["path"] as! String] else { continue }
        let data = b64(f)
        if data.count != a["sizeBytes"] as! Int || hex(SHA256.hash(data: data)) != a["sha256"] as! String { throw Fail(code: "digest") }
    }
}

func verifyDeployment(_ root: Root, _ env: [String: Any], _ now: Date, _ v: [String: Any]) throws {
    guard env["payloadType"] as? String == "application/vnd.patchpilot.deployment.v1+json" else { throw Fail(code: "payload_type") }
    if now >= root.expires { throw Fail(code: "expired") }
    try threshold(env, root, root.deploymentRole)
    let d = json(b64(env["payload"]))
    if d["appId"] as! String != root.appId { throw Fail(code: "app") }
    if !root.channels.contains(d["channel"] as! String) { throw Fail(code: "scope") }
    if now.addingTimeInterval(300) < iso.date(from: d["notBefore"] as! String)! { throw Fail(code: "expired") }
    if now >= iso.date(from: d["expiresAt"] as! String)! { throw Fail(code: "expired") }
    let t = v["target"] as! [String: String]
    for k in ["appId", "platform", "runtimeId", "channel"] where d[k] as? String != t[k] { throw Fail(code: "target") }
    if (d["generation"] as! Int) <= (v["storedGeneration"] as? Int ?? 0) { throw Fail(code: "generation") }
    if let c = v["contentPayload"] as? String, hex(SHA256.hash(data: b64(c))) != d["contentDigest"] as! String { throw Fail(code: "digest") }
}

// bucket: uint64_be(SHA-256(lp(app) || lp(channel) || lp(seed) || lp(installation))[0:8]) mod 10000.
func bucket(_ parts: [String]) -> Int {
    var data = Data()
    for p in parts {
        let b = Data(p.utf8)
        withUnsafeBytes(of: UInt32(b.count).bigEndian) { data.append(contentsOf: $0) }
        data.append(b)
    }
    let first = SHA256.hash(data: data).prefix(8).reduce(UInt64(0)) { ($0 << 8) | UInt64($1) }
    return Int(first % 10000)
}

let file = json(try! Data(contentsOf: URL(fileURLWithPath: CommandLine.arguments[1])))
var failures = 0, ran = 0
for v in file["vectors"] as! [[String: Any]] where v["layer"] as? String == "crypto" {
    ran += 1
    let want = v["expect"] as! String
    var got = "ok"
    do {
        let trusted = try (v["trustedRoot"] as? [String: Any]).map { try parseRoot(b64($0["payload"])) }
        let now = iso.date(from: v["now"] as! String)!
        switch v["kind"] as! String {
        case "root": try verifyRoot(trusted, v["document"] as! [String: Any], now)
        case "deployment": try verifyDeployment(trusted!, v["document"] as! [String: Any], now, v)
        default: try verifyContent(trusted!, v["document"] as! [String: Any], now, v)
        }
    } catch let f as Fail { got = f.code } catch { got = "error: \(error)" }
    if got != want { failures += 1 }
    print("\(got == want ? "ok  " : "FAIL") \(v["name"]!): got \(got), want \(want)")
}
let buckets = file["buckets"] as! [[String: Any]]
for b in buckets {
    let got = bucket(["appId", "channel", "seed", "installationId"].map { b[$0] as! String })
    if got != b["bucket"] as! Int { failures += 1; print("FAIL bucket \(b["installationId"]!): got \(got), want \(b["bucket"]!)") }
}
print("swift: \(ran) crypto vectors, \(buckets.count) buckets, \(failures) failures")
exit(failures > 0 || ran == 0 || buckets.isEmpty ? 1 : 0)
