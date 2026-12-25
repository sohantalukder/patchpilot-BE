package dev.patchpilot.data

internal class Flag(val key: String, val variants: Map<String, ConfigValue>, val default: String, val seed: String, val rules: List<Rule>)

internal class Rule(val conditions: List<Condition>, val variant: String?, val split: List<Split>?)

internal class Split(val variant: String, val basisPoints: Long)

internal class Condition(val field: String, val name: String?, val op: String, val value: String?, val values: List<String>?)

/** What the device knows about itself when it evaluates a flag. Attributes never leave the device. */
internal class FlagContext(
    val appId: String,
    val platform: String,
    val channel: String,
    val appVersion: String,
    val installationId: String,
    val attributes: Map<String, String>,
)

/** Flag evaluation (data protocol v1, "Flag evaluation"), as internal/flags does it. Never fails. */
internal object Flags {
    fun evaluate(f: Flag, ctx: FlagContext): String {
        for (r in f.rules) {
            if (!r.conditions.all { matches(it, ctx) }) continue
            r.variant?.let { return it }
            val b = bucket(ctx.appId, f.key, f.seed, ctx.installationId)
            var acc = 0L
            for (s in r.split!!) {
                acc += s.basisPoints
                if (b < acc) return s.variant
            }
        }
        return f.default
    }

    /** The rollout bucket with "flag:" + key in the channel's place. */
    fun bucket(appId: String, key: String, seed: String, installationId: String): Int =
        Protocol.bucket(appId, "flag:$key", seed, installationId)

    private fun matches(c: Condition, ctx: FlagContext): Boolean {
        val got = when (c.field) {
            "platform" -> ctx.platform
            "channel" -> ctx.channel
            "attribute" -> ctx.attributes[c.name] ?: return false
            "appVersion" -> {
                val have = version(ctx.appVersion) ?: return false
                val want = version(c.value!!) ?: return false
                val cmp = compare(have, want)
                return if (c.op == "gte") cmp >= 0 else cmp < 0
            }
            else -> return false
        }
        return if (c.op == "in") got in c.values!! else got == c.value
    }

    /** MAJOR[.MINOR[.PATCH]], missing parts 0; null outside that subset. */
    fun version(s: String): IntArray? {
        if (!Data.APP_VERSION.matches(s)) return null
        val v = IntArray(3)
        s.split('.').forEachIndexed { n, p -> v[n] = p.toInt() }
        return v
    }

    private fun compare(a: IntArray, b: IntArray): Int {
        for (n in 0 until 3) if (a[n] != b[n]) return a[n].compareTo(b[n])
        return 0
    }
}
