package dev.patchpilot.rn.core

/**
 * Strict JSON reader for signed documents and the device state (update protocol v1, "Parsing rules").
 *
 * Rejects duplicate object keys, trailing data, numbers that aren't integers in the signed 64-bit range,
 * leading zeros, raw control characters in strings, malformed UTF-8 and nesting deeper than 32.
 * Objects keep their key order. Values are Map, List, String, Long, Boolean or null.
 */
class Json private constructor(private val s: String) {
    private var i = 0

    companion object {
        fun parse(text: String): Any? {
            val p = Json(text)
            val v = p.value(0)
            p.ws()
            if (p.i != text.length) throw Fail("parse")
            return v
        }

        fun parse(bytes: ByteArray): Any? = parse(Codec.utf8(bytes))
    }

    private fun ws() {
        while (i < s.length && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r')) i++
    }

    private fun peek(): Char = if (i < s.length) s[i] else throw Fail("parse")

    private fun value(depth: Int): Any? {
        if (depth > 32) throw Fail("parse")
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

    private fun obj(depth: Int): Map<String, Any?> {
        val m = LinkedHashMap<String, Any?>()
        i++
        ws()
        if (peek() == '}') { i++; return m }
        while (true) {
            ws()
            if (peek() != '"') throw Fail("parse")
            val k = str()
            ws()
            if (peek() != ':') throw Fail("parse")
            i++
            if (m.containsKey(k)) throw Fail("parse")
            m[k] = value(depth + 1)
            ws()
            when (peek()) {
                ',' -> i++
                '}' -> { i++; return m }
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
                            if (i + 4 > s.length) throw Fail("parse")
                            val cp = s.substring(i, i + 4).toIntOrNull(16) ?: throw Fail("parse")
                            b.append(cp.toChar())
                            i += 4
                        }
                        else -> throw Fail("parse")
                    }
                }
                c < ' ' -> throw Fail("parse")
                else -> b.append(c)
            }
        }
    }

    private fun num(): Long {
        val start = i
        if (peek() == '-') i++
        if (i >= s.length || !s[i].isAsciiDigit()) throw Fail("parse")
        if (s[i] == '0' && i + 1 < s.length && s[i + 1].isAsciiDigit()) throw Fail("parse")
        while (i < s.length && s[i].isAsciiDigit()) i++
        if (i < s.length && (s[i] == '.' || s[i] == 'e' || s[i] == 'E')) throw Fail("parse")
        return s.substring(start, i).toLongOrNull() ?: throw Fail("parse")
    }

    private fun Char.isAsciiDigit() = this in '0'..'9'
}

/** JSON writer for the device state: sorted-free, compact, escapes what JSON requires. */
object JsonOut {
    fun write(v: Any?): String = StringBuilder().also { put(it, v) }.toString()

    private fun put(b: StringBuilder, v: Any?) {
        when (v) {
            null -> b.append("null")
            is Boolean, is Int, is Long -> b.append(v.toString())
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
                c < ' ' -> b.append(String.format("\\u%04x", c.code))
                else -> b.append(c)
            }
        }
        b.append('"')
    }
}

/** A failed check, named by the protocol's failure class (update protocol v1, "Test vectors"). */
class Fail(val code: String) : Exception(code)
