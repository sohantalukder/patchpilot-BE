package dev.patchpilot.monitor

import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** The shared monitor-v1 vectors, the same file the Go server and the Swift core pass. */
class VectorTest {
    @Suppress("UNCHECKED_CAST")
    private val v = Json.parse(File(VECTORS_DIR, "monitor-v1.json").readText()) as Map<String, Any?>

    @Suppress("UNCHECKED_CAST")
    private fun cases(name: String) = v[name] as List<Map<String, Any?>>

    @Test
    fun strings() = cases("strings").forEach {
        assertEquals(it["out"], Text.clean(it["in"] as String, (it["max"] as Long).toInt()), "clean(${it["in"]})")
    }

    @Test
    fun secretKeys() = cases("secretKeys").forEach {
        assertEquals(it["secret"], Text.secretKey(it["key"] as String), "secretKey(${it["key"]})")
    }

    @Test
    fun redact() = cases("redact").forEach { assertEquals(it["out"], Text.redact(it["in"] as String), "redact(${it["in"]})") }

    @Test
    fun trace() = cases("trace").forEach { assertEquals(it["out"], Text.redactTrace(it["in"] as String)) }

    /** Inputs that make a backtracking engine rescan: every rule must stay near linear on 32 KiB. */
    @Test
    fun hostileInputIsFast() {
        val n = 32_768
        val inputs = listOf(
            "eyJ".repeat(n / 3), "eyJ" + "a".repeat(n), "a".repeat(64) + "@" + "a.".repeat(n / 2), "@".repeat(n),
            "1 ".repeat(n / 2), "1-".repeat(n / 2), "bearer ".repeat(n / 7), "ppat_".repeat(n / 5), "http://".repeat(n / 7),
            "-----BEGIN ".repeat(n / 11), "a.".repeat(n / 2) + "@",
        )
        for (s in inputs) {
            val t = System.nanoTime()
            Text.redact(s)
            val ms = (System.nanoTime() - t) / 1_000_000
            assertTrue(ms < 500, "redact took $ms ms on ${s.take(12)}…")
        }
    }
}
