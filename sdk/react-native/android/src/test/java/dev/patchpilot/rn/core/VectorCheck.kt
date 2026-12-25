package dev.patchpilot.rn.core

import java.io.File
import kotlin.system.exitProcess

/**
 * Runs every update protocol v1 vector (crypto and parse layers) and every bucket vector against the SDK's
 * own Protocol code, the code that ships in the Android library. Usage: VectorCheck <vectors.json>.
 */
fun main(args: Array<String>) {
    val file = Json.parse(File(args[0]).readBytes()).let { Protocol.obj(it) }
    var failures = 0
    var ran = 0
    for (raw in Protocol.list(file["vectors"])) {
        val v = Protocol.obj(raw)
        ran++
        val got = try {
            val now = Codec.time(Protocol.str(v["now"]))
            val trusted = v["trustedRoot"]?.let { Protocol.parseRoot(Protocol.envelope(it).payload) }
            val env = Protocol.envelope(v["document"])
            when (v["kind"]) {
                "root" -> Protocol.verifyRoot(trusted, env, now)
                "deployment" -> {
                    val d = Protocol.verifyDeployment(trusted!!, env, now)
                    val t = Protocol.obj(v["target"])
                    Protocol.checkDevice(
                        d, Protocol.str(t["appId"]), Protocol.str(t["platform"]), Protocol.str(t["runtimeId"]), Protocol.str(t["channel"]),
                        (v["storedGeneration"] as Long?) ?: 0L, v["contentPayload"]?.let { Codec.base64(Protocol.str(it)) },
                    )
                }
                else -> {
                    val m = Protocol.verifyContent(trusted!!, env, now)
                    v["target"]?.let {
                        val t = Protocol.obj(it)
                        Protocol.checkTarget(m, Protocol.str(t["appId"]), Protocol.str(t["platform"]), Protocol.str(t["runtimeId"]))
                    }
                    val files = v["artifacts"]?.let { Protocol.obj(it) } ?: emptyMap()
                    for (a in m.artifacts) files[a.path]?.let { Protocol.checkBytes(a, Codec.base64(Protocol.str(it))) }
                }
            }
            "ok"
        } catch (f: Fail) {
            f.code
        }
        val mark = if (got == v["expect"]) "ok  " else { failures++; "FAIL" }
        println("$mark [${v["layer"]}] ${v["name"]}: got $got, want ${v["expect"]}")
    }
    val buckets = Protocol.list(file["buckets"])
    for (raw in buckets) {
        val b = Protocol.obj(raw)
        val got = Protocol.bucket(Protocol.str(b["appId"]), Protocol.str(b["channel"]), Protocol.str(b["seed"]), Protocol.str(b["installationId"]))
        if (got.toLong() != b["bucket"] as Long) { failures++; println("FAIL bucket ${b["installationId"]}: got $got, want ${b["bucket"]}") }
    }
    println("android sdk: $ran vectors, ${buckets.size} buckets, $failures failures")
    if (failures > 0 || ran == 0 || buckets.isEmpty()) exitProcess(1)
}
