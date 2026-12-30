package dev.patchpilot.monitor

/**
 * Strict JSON reader, trimmed from the data SDK's (a copy, as ADR-0029 point 4 records for the other SDKs). Rejects
 * duplicate keys, trailing data, malformed numbers, raw control characters, lone surrogate escapes and nesting deeper
 * than 64. Objects are LinkedHashMap, arrays List, numbers Long when integral and Double otherwise.
 */
internal class Json private constructor(private val s: String) {
    private var i = 0

    class Bad : Exception("malformed JSON")

    companion object {
        fun parse(text: String): Any? {
            val p = Json(text)
            val v = p.value(0)
            p.ws()
            if (p.i != text.length) throw Bad()
            return v
        }

        /** Compact JSON. Null object members are left out; only finite numbers are allowed. */
        fun write(v: Any?): String = StringBuilder().also { put(it, v) }.toString()

        private fun put(b: StringBuilder, v: Any?) {
            when (v) {
                null -> b.append("null")
                is Boolean, is Int, is Long -> b.append(v.toString())
                is Double -> {
                    require(v.isFinite()) { "non-finite number" }
                    if (v == Math.rint(v) && Math.abs(v) < 1e15) b.append(v.toLong()) else b.append(v.toString())
                }
                is String -> str(b, v)
                is Map<*, *> -> {
                    b.append('{')
                    var first = true
                    for ((k, x) in v) {
                        if (x == null) continue
                        if (!first) b.append(',')
                        first = false
                        str(b, k as String)
                        b.append(':')
                        put(b, x)
                    }
                    b.append('}')
                }
                is List<*> -> {
                    b.append('[')
                    v.forEachIndexed { n, x ->
                        if (n > 0) b.append(',')
                        put(b, x)
                    }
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

    private fun ws() {
        while (i < s.length && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r')) i++
    }

    private fun peek(): Char = if (i < s.length) s[i] else throw Bad()

    private fun value(depth: Int): Any? {
        if (depth > 64) throw Bad()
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
        if (!s.startsWith(word, i)) throw Bad()
        i += word.length
        return v
    }

    private fun obj(depth: Int): Map<String, Any?> {
        val m = LinkedHashMap<String, Any?>()
        i++
        ws()
        if (peek() == '}') {
            i++
            return m
        }
        while (true) {
            ws()
            if (peek() != '"') throw Bad()
            val k = str()
            ws()
            if (peek() != ':') throw Bad()
            i++
            if (m.containsKey(k)) throw Bad()
            m[k] = value(depth + 1)
            ws()
            when (peek()) {
                ',' -> i++
                '}' -> {
                    i++
                    return m
                }
                else -> throw Bad()
            }
        }
    }

    private fun arr(depth: Int): List<Any?> {
        val l = ArrayList<Any?>()
        i++
        ws()
        if (peek() == ']') {
            i++
            return l
        }
        while (true) {
            l.add(value(depth + 1))
            ws()
            when (peek()) {
                ',' -> i++
                ']' -> {
                    i++
                    return l
                }
                else -> throw Bad()
            }
        }
    }

    private fun hex4(): Int {
        if (i + 4 > s.length) throw Bad()
        var cp = 0
        for (k in 0 until 4) cp = cp * 16 + (s[i + k].digitToIntOrNull(16) ?: throw Bad())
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
                c == '\\' -> when (val e = peek().also { i++ }) {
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
                                if (!s.startsWith("\\u", i)) throw Bad()
                                i += 2
                                val low = hex4()
                                if (low !in 0xDC00..0xDFFF) throw Bad()
                                b.append(cp.toChar()).append(low.toChar())
                            }
                            in 0xDC00..0xDFFF -> throw Bad()
                            else -> b.append(cp.toChar())
                        }
                    }
                    else -> throw Bad()
                }
                c < ' ' -> throw Bad()
                else -> b.append(c)
            }
        }
    }

    private fun num(): Any {
        val start = i
        if (peek() == '-') i++
        if (!digit()) throw Bad()
        if (s[i] == '0') i++ else while (digit()) i++
        var integral = true
        if (i < s.length && s[i] == '.') {
            integral = false
            i++
            if (!digit()) throw Bad()
            while (digit()) i++
        }
        if (i < s.length && (s[i] == 'e' || s[i] == 'E')) {
            integral = false
            i++
            if (i < s.length && (s[i] == '+' || s[i] == '-')) i++
            if (!digit()) throw Bad()
            while (digit()) i++
        }
        val text = s.substring(start, i)
        return if (integral) text.toLongOrNull() ?: text.toDouble() else text.toDouble()
    }

    private fun digit() = i < s.length && s[i] in '0'..'9'
}
