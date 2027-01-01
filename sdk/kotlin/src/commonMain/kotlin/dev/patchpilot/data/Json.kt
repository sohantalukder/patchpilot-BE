package dev.patchpilot.data

/** A JSON number kept as written; the field it belongs to decides whether it must be an int64 or a finite double. */
public class JsonNumber internal constructor(public val raw: String) {
    override fun equals(other: Any?): Boolean = other is JsonNumber && other.raw == raw
    override fun hashCode(): Int = raw.hashCode()
    override fun toString(): String = raw
}

/** A parsed JSON object in key order. It remembers where each member's value sits in the source, for `json` typed values. */
internal class JsonObject(
    private val map: Map<String, Any?>,
    private val src: String,
    private val spans: Map<String, Long>,
) : Map<String, Any?> by map {
    /** The member's value exactly as it appears in the source text. */
    fun rawText(key: String): String {
        val span = spans.getValue(key)
        return src.substring((span ushr 32).toInt(), span.toInt())
    }
}

/**
 * Strict JSON reader for signed documents and the device state (update protocol v1, "Parsing rules").
 *
 * Started as a copy of the React Native SDK's reader. Rejects duplicate object keys, trailing data, malformed
 * numbers, raw control characters, lone surrogate escapes, malformed UTF-8 and nesting deeper than 64 (deeper
 * documents fail the protocol's own limits anyway). Values are JsonObject, List, String, JsonNumber, Boolean or null.
 */
internal class Json private constructor(private val s: String, private val deepFail: String) {
    private var i = 0

    companion object {
        const val MAX_DEPTH = 64

        /** deepFail is the failure class for nesting past [MAX_DEPTH]; ui-v1 screens report it as "limit". */
        fun parse(text: String, deepFail: String = "parse"): Any? {
            val p = Json(text, deepFail)
            val v = p.value(0)
            p.ws()
            if (p.i != text.length) throw Fail("parse")
            return v
        }

        fun parse(bytes: ByteArray, deepFail: String = "parse"): Any? = parse(Codec.utf8(bytes), deepFail)
    }

    private fun ws() {
        while (i < s.length && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r')) i++
    }

    private fun peek(): Char = if (i < s.length) s[i] else throw Fail("parse")

    private fun value(depth: Int): Any? {
        if (depth > MAX_DEPTH) throw Fail(deepFail)
        ws()
        return when (peek()) {
            '{' -> obj(depth)
            '[' -> arr(depth)
            '"' -> str()
            't' -> literal("true", true)
            'f' -> literal("false", false)
            'n' -> literal("null", null)
            else -> num()
        }
    }

    private fun literal(word: String, v: Any?): Any? {
        if (!s.startsWith(word, i)) throw Fail("parse")
        i += word.length
        return v
    }

    private fun obj(depth: Int): JsonObject {
        val m = LinkedHashMap<String, Any?>()
        val spans = HashMap<String, Long>()
        i++
        ws()
        if (peek() == '}') { i++; return JsonObject(m, s, spans) }
        while (true) {
            ws()
            if (peek() != '"') throw Fail("parse")
            val k = str()
            ws()
            if (peek() != ':') throw Fail("parse")
            i++
            if (m.containsKey(k)) throw Fail("parse")
            ws()
            val start = i
            m[k] = value(depth + 1)
            spans[k] = (start.toLong() shl 32) or i.toLong()
            ws()
            when (peek()) {
                ',' -> i++
                '}' -> { i++; return JsonObject(m, s, spans) }
                else -> throw Fail("parse")
            }
        }
    }

    private fun arr(depth: Int): List<Any?> {
        val l = ArrayList<Any?>()
        i++
        ws()
        if (peek() == ']') { i++; return l }
        while (true) {
            l.add(value(depth + 1))
            ws()
            when (peek()) {
                ',' -> i++
                ']' -> { i++; return l }
                else -> throw Fail("parse")
            }
        }
    }

    private fun hex4(): Int {
        if (i + 4 > s.length) throw Fail("parse")
        var cp = 0
        for (k in 0 until 4) {
            val d = s[i + k].digitToIntOrNull(16) ?: throw Fail("parse")
            cp = cp * 16 + d
        }
        i += 4
        return cp
    }

    private fun str(): String {
        val b = StringBuilder()
        i++
        while (true) {
            val c = peek()
            i++
            when {
                c == '"' -> return b.toString()
                c == '\\' -> {
                    when (val e = peek().also { i++ }) {
                        '"', '\\', '/' -> b.append(e)
                        'n' -> b.append('\n')
                        't' -> b.append('\t')
                        'r' -> b.append('\r')
                        'b' -> b.append('\b')
                        'f' -> b.append('\u000c')
                        'u' -> {
                            val cp = hex4()
                            when (cp) {
                                in 0xD800..0xDBFF -> {
                                    if (!s.startsWith("\\u", i)) throw Fail("parse")
                                    i += 2
                                    val low = hex4()
                                    if (low !in 0xDC00..0xDFFF) throw Fail("parse")
                                    b.append(cp.toChar()).append(low.toChar())
                                }
                                in 0xDC00..0xDFFF -> throw Fail("parse")
                                else -> b.append(cp.toChar())
                            }
                        }
                        else -> throw Fail("parse")
                    }
                }
                c < ' ' -> throw Fail("parse")
                else -> b.append(c)
            }
        }
    }

    /** `-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?`, kept as text. */
    private fun num(): JsonNumber {
        val start = i
        if (peek() == '-') i++
        if (!digit()) throw Fail("parse")
        if (s[i] == '0') i++ else while (digit()) i++
        if (i < s.length && s[i] == '.') {
            i++
            if (!digit()) throw Fail("parse")
            while (digit()) i++
        }
        if (i < s.length && (s[i] == 'e' || s[i] == 'E')) {
            i++
            if (i < s.length && (s[i] == '+' || s[i] == '-')) i++
            if (!digit()) throw Fail("parse")
            while (digit()) i++
        }
        return JsonNumber(s.substring(start, i))
    }

    private fun digit() = i < s.length && s[i] in '0'..'9'
}

/** Compact JSON writer for the device state and requests. Null object members are left out. */
internal object JsonOut {
    fun write(v: Any?): String = StringBuilder().also { put(it, v) }.toString()

    private fun put(b: StringBuilder, v: Any?) {
        when (v) {
            null -> b.append("null")
            is Boolean, is Int, is Long, is JsonNumber -> b.append(v.toString())
            is String -> str(b, v)
            is Map<*, *> -> {
                b.append('{')
                var first = true
                for ((k, x) in v) {
                    if (x == null) continue
                    if (!first) b.append(',')
                    first = false
                    str(b, k as String); b.append(':'); put(b, x)
                }
                b.append('}')
            }
            is List<*> -> {
                b.append('[')
                v.forEachIndexed { n, x -> if (n > 0) b.append(','); put(b, x) }
                b.append(']')
            }
            else -> throw IllegalArgumentException("unsupported JSON value ${v::class}")
        }
    }

    private fun str(b: StringBuilder, s: String) {
        b.append('"')
        for (c in s) {
            when {
                c == '"' -> b.append("\\\"")
                c == '\\' -> b.append("\\\\")
                c < ' ' -> b.append("\\u00").append("0123456789abcdef"[c.code shr 4]).append("0123456789abcdef"[c.code and 15])
                else -> b.append(c)
            }
        }
        b.append('"')
    }
}

/** A failed check, named by the protocol's failure class (update protocol v1, "Test vectors"). */
public class Fail(public val code: String) : Exception(code)
