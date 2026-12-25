package dev.patchpilot.data

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** Every data protocol vector and flag case, plus the update protocol's root and bucket vectors, on each target. */
class VectorTest {
    private fun file(name: String) = Protocol.obj(Json.parse(Fs.read("$VECTORS_DIR/$name") ?: error("missing $name")))

    private fun now(v: Map<String, Any?>) = Codec.time(Protocol.str(v["now"]))

    private fun root(v: Any?) = Protocol.parseRoot(Protocol.envelope(v).payload)

    @Test
    fun dataVectors() {
        val failures = mutableListOf<String>()
        val vectors = Protocol.list(file("data-protocol-v1.json")["vectors"])
        for (raw in vectors) {
            val v = Protocol.obj(raw)
            val got = try {
                runDataVector(v)
                "ok"
            } catch (f: Fail) {
                f.code
            }
            if (got != v["expect"]) failures += "${v["name"]}: got $got, want ${v["expect"]}"
        }
        assertEquals(95, vectors.size)
        assertTrue(failures.isEmpty(), failures.joinToString("\n"))
    }

    /** What a device does with a vector, as runDataVector in internal/signing/datavectors_test.go. */
    private fun runDataVector(v: Map<String, Any?>) {
        val datadeploy = v["kind"] == "datadeploy"
        val doc = Protocol.parseEnvelope(
            JsonOut.write(v["document"]).encodeToByteArray(),
            if (datadeploy) Data.MAX_DATADEPLOY_BYTES else Data.MAX_DATA_BYTES,
        )
        val root = root(v["trustedRoot"])
        val target = v["target"]?.let { Protocol.obj(it) }
        if (datadeploy) {
            val d = Data.verifyDeployment(root, doc, now(v))
            val t = target!!
            Data.checkDevice(
                d, Protocol.str(t["appId"]), Protocol.str(t["platform"]), SchemaRef.parse(t["schema"]), Protocol.str(t["channel"]),
                v["storedGeneration"]?.let { Protocol.long(it) } ?: 0L,
                Codec.base64((v["contentPayload"] as String?) ?: ""),
            )
            return
        }
        val m = Data.verifyData(root, doc, now(v))
        target?.let { Data.checkTarget(m, Protocol.str(it["appId"]), Protocol.str(it["platform"]), SchemaRef.parse(it["schema"])) }
        val files = v["resources"]?.let { Protocol.obj(it) } ?: emptyMap()
        for (r in m.resources) files[r.path]?.let { Data.checkBytes(r, Codec.base64(Protocol.str(it))) }
    }

    @Test
    fun flagCases() {
        val flags = Protocol.obj(file("data-protocol-v1.json")["flags"])
        val m = Data.verifyData(root(flags["trustedRoot"]), Protocol.envelope(flags["document"]), now(flags))
        val cases = Protocol.list(flags["cases"])
        val failures = mutableListOf<String>()
        for (raw in cases) {
            val c = Protocol.obj(raw)
            val f = m.flags.first { it.key == c["flag"] }
            val x = Protocol.obj(c["context"])
            val ctx = FlagContext(
                Protocol.str(x["appId"]), Protocol.str(x["platform"]), Protocol.str(x["channel"]), Protocol.str(x["appVersion"]),
                Protocol.str(x["installationId"]), Protocol.obj(x["attributes"]).mapValues { Protocol.str(it.value) },
            )
            c["bucket"]?.let {
                val b = Flags.bucket(ctx.appId, f.key, f.seed, ctx.installationId)
                if (b.toLong() != Protocol.long(it)) failures += "${c["name"]}: bucket $b, want $it"
            }
            val got = Flags.evaluate(f, ctx)
            if (got != c["expect"]) failures += "${c["name"]}: got $got, want ${c["expect"]}"
        }
        assertEquals(34, cases.size)
        assertTrue(failures.isEmpty(), failures.joinToString("\n"))
    }

    @Test
    fun updateRootAndBucketVectors() {
        val f = file("update-protocol-v1.json")
        val failures = mutableListOf<String>()
        val roots = Protocol.list(f["vectors"]).map { Protocol.obj(it) }.filter { it["kind"] == "root" }
        for (v in roots) {
            val got = try {
                Protocol.verifyRoot(v["trustedRoot"]?.let { root(it) }, Protocol.envelope(v["document"]), now(v))
                "ok"
            } catch (e: Fail) {
                e.code
            }
            if (got != v["expect"]) failures += "${v["name"]}: got $got, want ${v["expect"]}"
        }
        val buckets = Protocol.list(f["buckets"]).map { Protocol.obj(it) }
        for (b in buckets) {
            val got = Protocol.bucket(Protocol.str(b["appId"]), Protocol.str(b["channel"]), Protocol.str(b["seed"]), Protocol.str(b["installationId"]))
            if (got.toLong() != Protocol.long(b["bucket"])) failures += "bucket ${b["installationId"]}: got $got, want ${b["bucket"]}"
        }
        assertEquals(10, roots.size)
        assertEquals(7, buckets.size)
        assertTrue(failures.isEmpty(), failures.joinToString("\n"))
    }
}
