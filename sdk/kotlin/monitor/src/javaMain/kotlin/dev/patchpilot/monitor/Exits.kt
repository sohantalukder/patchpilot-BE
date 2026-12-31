package dev.patchpilot.monitor

/**
 * One process death Android kept (monitor-v1, "Exit records"). [summary] is the session ID the process wrote as its
 * state summary; [report] reads the OS report (an ANR trace or a tombstone) at most [Exits.MAX_REPORT] bytes, or null.
 */
public class ProcessExit(
    public val time: Long,
    public val kind: Kind,
    public val description: String?,
    public val summary: String?,
    public val report: () -> ByteArray?,
) {
    /** The exit reasons the core turns into error records. */
    public enum class Kind(internal val mechanism: String, internal val type: String, internal val language: String, internal val reportKind: String?) {
        ANR("osAnr", "ApplicationNotResponding", "jvm", "anr"),
        NATIVE_CRASH("osCrash", "NativeCrash", "native", "tombstone"),
        JAVA_CRASH("osCrash", "JavaCrash", "jvm", null),
    }
}

internal object Exits {
    /** The largest report sent; an ANR trace is cut here, a longer tombstone dropped. */
    const val MAX_REPORT = 2 * 1024 * 1024

    val CONTENT_TYPES = mapOf("anr" to "application/vnd.patchpilot.anr", "tombstone" to "application/vnd.patchpilot.tombstone")

    /** The exits to record: newer than [seen] and run by [sessionId]; a Java crash only when no fatal error was written for it. */
    fun take(exits: List<ProcessExit>, seen: Long, sessionId: String?, fatalSession: String?): List<ProcessExit> =
        if (sessionId == null) emptyList() else exits.filter {
            it.time > seen && it.summary == sessionId && !(it.kind == ProcessExit.Kind.JAVA_CRASH && fatalSession == sessionId)
        }.distinctBy { it.summary }

    /** Reads at most one byte past [MAX_REPORT], so [report] can tell a long report from one that fits. */
    fun readCapped(input: java.io.InputStream): ByteArray {
        val out = java.io.ByteArrayOutputStream()
        val buf = ByteArray(64 * 1024)
        while (out.size() <= MAX_REPORT) {
            val n = input.read(buf, 0, minOf(buf.size, MAX_REPORT + 1 - out.size()))
            if (n < 0) break
            out.write(buf, 0, n)
        }
        return out.toByteArray()
    }

    /** The report's bytes as sent: a long ANR trace is cut, a long tombstone dropped. */
    fun report(x: ProcessExit): ByteArray? {
        if (x.kind.reportKind == null) return null
        val b = runCatching { x.report() }.getOrNull()?.takeIf { it.isNotEmpty() } ?: return null
        return when {
            b.size <= MAX_REPORT -> b
            x.kind == ProcessExit.Kind.ANR -> b.copyOf(MAX_REPORT)
            else -> null
        }
    }
}
