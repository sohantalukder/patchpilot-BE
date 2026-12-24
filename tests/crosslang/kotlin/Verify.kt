// Update protocol v1 vector check on the JVM's java.security, the API Android
// apps use (ADR-0014). Runs the "crypto" layer vectors and compares each
// outcome with the expected failure class. Usage: java -jar verify.jar vectors.json
import java.io.File
import java.security.KeyFactory
import java.security.MessageDigest
import java.security.PublicKey
import java.security.Signature
import java.security.spec.X509EncodedKeySpec
import java.time.Instant
import java.util.Base64
import kotlin.system.exitProcess

class Fail(val code: String) : Exception(code)

// Minimal JSON reader for the vector file: objects, arrays, strings, numbers, booleans, null.
class Json(private val s: String) {
    private var i = 0
    fun parse(): Any? { val v = value(); ws(); require(i == s.length) { "trailing data" }; return v }
    private fun ws() { while (i < s.length && s[i].isWhitespace()) i++ }
    private fun value(): Any? {
        ws()
        return when (s[i]) {
            '{' -> obj()
            '[' -> arr()
            '"' -> str()
            't' -> { i += 4; true }
            'f' -> { i += 5; false }
            'n' -> { i += 4; null }
            else -> num()
        }
    }
    private fun obj(): Map<String, Any?> {
        val m = LinkedHashMap<String, Any?>(); i++; ws()
        if (s[i] == '}') { i++; return m }
        while (true) {
            ws(); val k = str(); ws(); i++ // ':'
            m[k] = value(); ws()
            if (s[i++] == '}') return m
        }
    }
    private fun arr(): List<Any?> {
        val l = ArrayList<Any?>(); i++; ws()
        if (s[i] == ']') { i++; return l }
        while (true) { l.add(value()); ws(); if (s[i++] == ']') return l }
    }
    private fun str(): String {
        val b = StringBuilder(); i++
        while (true) {
            val c = s[i++]
            when (c) {
                '"' -> return b.toString()
                '\\' -> when (val e = s[i++]) {
                    'n' -> b.append('\n'); 't' -> b.append('\t'); 'r' -> b.append('\r'); 'b' -> b.append('\b'); 'f' -> b.append('\u000c')
                    'u' -> { b.append(s.substring(i, i + 4).toInt(16).toChar()); i += 4 }
                    else -> b.append(e)
                }
                else -> b.append(c)
            }
        }
    }
    private fun num(): Any {
        val start = i
        while (i < s.length && (s[i].isDigit() || s[i] in "+-.eE")) i++
        val t = s.substring(start, i)
        return t.toLongOrNull() ?: t.toDouble()
    }
}

@Suppress("UNCHECKED_CAST") fun Any?.obj() = this as Map<String, Any?>
@Suppress("UNCHECKED_CAST") fun Any?.list() = this as List<Any?>
fun Any?.str() = this as String
fun b64(s: String): ByteArray = Base64.getDecoder().decode(s)
fun hex(b: ByteArray) = b.joinToString("") { "%02x".format(it) }
fun sha256(b: ByteArray): ByteArray = MessageDigest.getInstance("SHA-256").digest(b)

fun pae(type: String, body: ByteArray): ByteArray {
    val t = type.toByteArray(Charsets.UTF_8)
    return "DSSEv1 ${t.size} $type ${body.size} ".toByteArray(Charsets.UTF_8) + body
}

class Role(val keyIds: List<String>, val threshold: Int)
class Root(val version: Long, val appId: String, val expires: Instant, val keys: Map<String, PublicKey>, val rootRole: Role, val contentRole: Role,
           val deploymentRole: Role, val channels: List<String>)

fun parseRoot(payload: ByteArray): Root {
    val r = Json(String(payload, Charsets.UTF_8)).parse().obj()
    val keys = r["keys"].obj().mapValues { (_, k) -> KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(b64(k.obj()["publicKey"].str()))) }
    fun role(name: String): Role {
        val o = r["roles"].obj()[name].obj()
        return Role(o["keyids"].list().map { it.str() }, (o["threshold"] as Long).toInt())
    }
    val channels = r["roles"].obj()["deployment"].obj()["channels"].list().map { it.str() }
    return Root(r["version"] as Long, r["appId"].str(), Instant.parse(r["expiresAt"].str()), keys, role("root"), role("content"), role("deployment"), channels)
}

fun threshold(env: Map<String, Any?>, root: Root, role: Role) {
    val payload = b64(env["payload"].str())
    val msg = pae(env["payloadType"].str(), payload)
    val ok = HashSet<String>()
    for (s in env["signatures"].list()) {
        val id = s.obj()["keyid"].str()
        if (id !in role.keyIds) continue
        val v = Signature.getInstance("SHA256withECDSA")
        v.initVerify(root.keys.getValue(id)); v.update(msg)
        val good = try { v.verify(b64(s.obj()["sig"].str())) } catch (e: java.security.SignatureException) { false }
        if (!good) throw Fail("signature")
        ok.add(id)
    }
    if (ok.size < role.threshold) throw Fail("threshold")
}

fun verifyRoot(trusted: Root?, env: Map<String, Any?>, now: Instant) {
    if (env["payloadType"] != "application/vnd.patchpilot.root.v1+json") throw Fail("payload_type")
    if (trusted != null) threshold(env, trusted, trusted.rootRole) // authenticate before parsing
    val next = parseRoot(b64(env["payload"].str()))
    if (trusted == null && next.version != 1L) throw Fail("version")
    if (trusted != null && next.appId != trusted.appId) throw Fail("app")
    if (trusted != null && next.version != trusted.version + 1) throw Fail("version")
    threshold(env, next, next.rootRole)
    if (!now.isBefore(next.expires)) throw Fail("expired")
}

fun verifyContent(root: Root, env: Map<String, Any?>, now: Instant, v: Map<String, Any?>) {
    if (env["payloadType"] != "application/vnd.patchpilot.content.v1+json") throw Fail("payload_type")
    if (!now.isBefore(root.expires)) throw Fail("expired")
    threshold(env, root, root.contentRole)
    val m = Json(String(b64(env["payload"].str()), Charsets.UTF_8)).parse().obj()
    if (m["appId"] != root.appId) throw Fail("app")
    v["target"]?.obj()?.let { t ->
        if (m["appId"] != t["appId"] || m["platform"] != t["platform"] || m["runtimeId"] != t["runtimeId"]) throw Fail("target")
    }
    val files = v["artifacts"]?.obj() ?: emptyMap()
    for (a in m["artifacts"].list()) {
        val data = files[a.obj()["path"].str()]?.let { b64(it.str()) } ?: continue
        if (data.size.toLong() != a.obj()["sizeBytes"] as Long || hex(sha256(data)) != a.obj()["sha256"]) throw Fail("digest")
    }
}

fun verifyDeployment(root: Root, env: Map<String, Any?>, now: Instant, v: Map<String, Any?>) {
    if (env["payloadType"] != "application/vnd.patchpilot.deployment.v1+json") throw Fail("payload_type")
    if (!now.isBefore(root.expires)) throw Fail("expired")
    threshold(env, root, root.deploymentRole)
    val d = Json(String(b64(env["payload"].str()), Charsets.UTF_8)).parse().obj()
    if (d["appId"] != root.appId) throw Fail("app")
    if (d["channel"].str() !in root.channels) throw Fail("scope")
    if (now.plusSeconds(300).isBefore(Instant.parse(d["notBefore"].str()))) throw Fail("expired")
    if (!now.isBefore(Instant.parse(d["expiresAt"].str()))) throw Fail("expired")
    val t = v["target"].obj()
    if (d["appId"] != t["appId"] || d["platform"] != t["platform"] || d["runtimeId"] != t["runtimeId"] || d["channel"] != t["channel"]) throw Fail("target")
    if (d["generation"] as Long <= ((v["storedGeneration"] as Long?) ?: 0L)) throw Fail("generation")
    val content = v["contentPayload"]?.let { b64(it.str()) }
    if (content != null && hex(sha256(content)) != d["contentDigest"]) throw Fail("digest")
}

// bucket: uint64_be(SHA-256(lp(app) || lp(channel) || lp(seed) || lp(installation))[0:8]) mod 10000.
fun bucket(vararg parts: String): Long {
    val md = MessageDigest.getInstance("SHA-256")
    for (p in parts) {
        val b = p.toByteArray(Charsets.UTF_8)
        md.update(java.nio.ByteBuffer.allocate(4).putInt(b.size).array()); md.update(b)
    }
    val first = java.nio.ByteBuffer.wrap(md.digest(), 0, 8).long
    return java.lang.Long.remainderUnsigned(first, 10000L)
}

fun main(args: Array<String>) {
    val vectors = Json(File(args[0]).readText()).parse().obj()["vectors"].list()
    var failures = 0; var ran = 0
    for (raw in vectors) {
        val v = raw.obj()
        if (v["layer"] != "crypto") continue
        ran++
        val got = try {
            val trusted = v["trustedRoot"]?.let { parseRoot(b64(it.obj()["payload"].str())) }
            val now = Instant.parse(v["now"].str())
            when (v["kind"]) {
                "root" -> verifyRoot(trusted, v["document"].obj(), now)
                "deployment" -> verifyDeployment(trusted!!, v["document"].obj(), now, v)
                else -> verifyContent(trusted!!, v["document"].obj(), now, v)
            }
            "ok"
        } catch (f: Fail) { f.code }
        val mark = if (got == v["expect"]) "ok  " else { failures++; "FAIL" }
        println("$mark ${v["name"]}: got $got, want ${v["expect"]}")
    }
    val buckets = Json(File(args[0]).readText()).parse().obj()["buckets"].list()
    for (raw in buckets) {
        val b = raw.obj()
        val got = bucket(b["appId"].str(), b["channel"].str(), b["seed"].str(), b["installationId"].str())
        if (got != b["bucket"] as Long) { failures++; println("FAIL bucket ${b["installationId"]}: got $got, want ${b["bucket"]}") }
    }
    println("kotlin: $ran crypto vectors, ${buckets.size} buckets, $failures failures")
    if (failures > 0 || ran == 0 || buckets.isEmpty()) exitProcess(1)
}
