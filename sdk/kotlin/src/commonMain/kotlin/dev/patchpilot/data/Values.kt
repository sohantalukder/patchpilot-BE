package dev.patchpilot.data

/** A config value or a flag variant's value (data protocol v1, "Typed values"). */
public sealed interface ConfigValue {
    public val type: String
}

public data class BoolValue(val value: Boolean) : ConfigValue {
    override val type: String get() = "bool"
}

public data class IntValue(val value: Long) : ConfigValue {
    override val type: String get() = "int"
}

public data class DoubleValue(val value: Double) : ConfigValue {
    override val type: String get() = "double"
}

public data class StringValue(val value: String) : ConfigValue {
    override val type: String get() = "string"
}

/** A `json` value, as the JSON text it was signed as (parse it with your own JSON library). */
public data class JsonValue(val json: String) : ConfigValue {
    override val type: String get() = "json"
}

internal object Values {
    const val MAX_STRING = 4096
    const val MAX_JSON = 64 * 1024
    const val MAX_JSON_DEPTH = 32
    private val INT = Regex("-?(0|[1-9][0-9]*)")

    /** `{"type": T, "value": V}` with V valid for T and within its limits; anything else fails as "parse". */
    fun parse(v: Any?): ConfigValue {
        val o = Protocol.fields(v, setOf("type", "value"), setOf("type"))
        if ("value" !in o) throw Fail("parse")
        val raw = o["value"]
        return when (Protocol.str(o["type"])) {
            "bool" -> BoolValue(Protocol.bool(raw))
            "int" -> {
                val n = (raw as? JsonNumber)?.raw ?: throw Fail("parse")
                if (!INT.matches(n)) throw Fail("parse")
                IntValue(n.toLongOrNull() ?: throw Fail("parse"))
            }
            "double" -> {
                val d = (raw as? JsonNumber)?.raw?.toDouble() ?: throw Fail("parse")
                if (!d.isFinite()) throw Fail("parse")
                DoubleValue(d)
            }
            "string" -> {
                val s = Protocol.str(raw)
                if (Codec.utf8Length(s) > MAX_STRING) throw Fail("parse")
                StringValue(s)
            }
            "json" -> {
                val text = (o as JsonObject).rawText("value")
                if (Codec.utf8Length(text) > MAX_JSON || depth(raw) > MAX_JSON_DEPTH) throw Fail("parse")
                JsonValue(text)
            }
            else -> throw Fail("parse")
        }
    }

    /** Nesting of objects and arrays: a scalar is 0, `[]` is 1. */
    private fun depth(v: Any?): Int = when (v) {
        is Map<*, *> -> 1 + (v.values.maxOfOrNull { depth(it) } ?: 0)
        is List<*> -> 1 + (v.maxOfOrNull { depth(it) } ?: 0)
        else -> 0
    }
}
