package dev.patchpilot.monitor

/**
 * monitor-v1's string rules and redaction, the same as the server's (internal/domain/monitor) and the Swift core's,
 * proven by the shared vectors.
 */
internal object Text {
    /** UTF-8 length of a string. */
    fun utf8Length(s: String): Int {
        var n = 0
        var i = 0
        while (i < s.length) {
            val cp = s.codePointAt(i)
            n += utf8Length(cp)
            i += Character.charCount(cp)
        }
        return n
    }

    private fun utf8Length(cp: Int) = when {
        cp < 0x80 -> 1
        cp < 0x800 -> 2
        cp < 0x10000 -> 3
        else -> 4
    }

    /**
     * U+0000 and lone surrogates become U+FFFD, other control characters except tab and line feed and every format
     * character (Unicode Cc and Cf) are removed, and the result is cut to at most [max] bytes of UTF-8 on a
     * character boundary.
     */
    fun clean(s: String, max: Int): String {
        val b = StringBuilder()
        var bytes = 0
        var i = 0
        while (i < s.length) {
            var cp = s.codePointAt(i)
            i += Character.charCount(cp)
            val type = Character.getType(cp)
            when {
                cp == 0 || type == Character.SURROGATE.toInt() -> cp = 0xFFFD
                cp == '\t'.code || cp == '\n'.code -> {}
                type == Character.CONTROL.toInt() || type == Character.FORMAT.toInt() -> continue
            }
            val n = utf8Length(cp)
            if (bytes + n > max) break
            bytes += n
            b.appendCodePoint(cp)
        }
        return b.toString()
    }

    private val SECRET_WORDS = setOf(
        "token", "secret", "password", "passwd", "pwd", "signature", "cookie", "otp", "pin", "cvv", "authorization",
        "auth", "credential", "credentials", "apikey", "privatekey",
    )

    /**
     * Whether an attribute or tag key names a secret: one of its words, split at every character that is not a
     * letter or digit and at each lower-to-upper change, is a secret word, or "api" or "private" is directly
     * followed by "key". Upper and lower mean Unicode Lu and Ll, as in Go.
     */
    fun secretKey(key: String): Boolean {
        val words = ArrayList<String>()
        val cur = StringBuilder()
        var prev = 0
        var i = 0
        while (i < key.length) {
            val cp = key.codePointAt(i)
            i += Character.charCount(cp)
            val type = Character.getType(cp)
            when {
                !Character.isLetter(cp) && type != Character.DECIMAL_DIGIT_NUMBER.toInt() -> flush(words, cur)
                type == Character.UPPERCASE_LETTER.toInt() && Character.getType(prev) == Character.LOWERCASE_LETTER.toInt() -> {
                    flush(words, cur)
                    cur.appendCodePoint(cp)
                }
                else -> cur.appendCodePoint(cp)
            }
            prev = cp
        }
        flush(words, cur)
        return words.indices.any { n ->
            val w = words[n]
            w in SECRET_WORDS || ((w == "api" || w == "private") && n + 1 < words.size && words[n + 1] == "key")
        }
    }

    private fun flush(words: MutableList<String>, cur: StringBuilder) {
        if (cur.isNotEmpty()) {
            words.add(cur.toString().lowercase())
            cur.setLength(0)
        }
    }

    const val REDACTED = "[redacted]"

    // RE2's \b and \s written as the ASCII classes RE2 means; repetition is bounded or possessive, so no rule can
    // backtrack more than a constant amount per position. The JWT, PEM and card rules are scanners.
    private const val WS = "[\\t\\n\\f\\r ]"
    private val AUTH = Regex("(?<![A-Za-z0-9_])([Bb][Ee][Aa][Rr][Ee][Rr]|[Bb][Aa][Ss][Ii][Cc])$WS++[A-Za-z0-9._~+/=-]{16,}+")
    private val TOKEN = Regex("(?<![A-Za-z0-9_])(?:ppat|ppwh|pdl|ppmt)_[A-Za-z0-9_.-]{8,}+")
    private val EMAIL = Regex("[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,253}\\.[A-Za-z]{2,24}")
    private val URL = Regex("https?://[^\\t\\n\\f\\r \"'<>]++")

    /** Replaces the secrets monitor-v1 lists wherever they occur, in the spec's order. */
    fun redact(input: String): String {
        var s = jwt(input)
        s = pem(s)
        s = AUTH.replace(s) { it.groupValues[1] + " " + REDACTED }
        s = TOKEN.replace(s, REDACTED)
        s = EMAIL.replace(s, "[email]")
        s = URL.replace(s) { m ->
            val u = m.value
            val cut = u.indexOfFirst { it == '?' || it == '#' }
            if (cut >= 0) u.substring(0, cut) else u
        }
        return cards(s)
    }

    private fun jwtChar(c: Char) = c in 'A'..'Z' || c in 'a'..'z' || c in '0'..'9' || c == '_' || c == '-'

    /** `eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`. A failed start skips its whole first run. */
    private fun jwt(s: String): String {
        val b = StringBuilder()
        var from = 0
        var i = s.indexOf("eyJ")
        while (i >= 0) {
            fun run(at: Int): Int {
                var j = at
                while (j < s.length && jwtChar(s[j])) j++
                return j
            }
            val end1 = run(i + 3)
            var end = -1
            if (end1 - (i + 3) >= 10 && end1 < s.length && s[end1] == '.') {
                val end2 = run(end1 + 1)
                if (end2 - (end1 + 1) >= 10 && end2 < s.length && s[end2] == '.') {
                    val end3 = run(end2 + 1)
                    if (end3 - (end2 + 1) >= 10) end = end3
                }
            }
            if (end >= 0) {
                b.append(s, from, i).append(REDACTED)
                from = end
                i = s.indexOf("eyJ", end)
            } else {
                i = s.indexOf("eyJ", maxOf(i + 1, end1))
            }
        }
        return b.append(s, from, s.length).toString()
    }

    /** Each block from "-----BEGIN " through the end of its next "-----END " line, or to the end of the string. */
    private fun pem(input: String): String {
        var s = input
        while (true) {
            val i = s.indexOf("-----BEGIN ")
            if (i < 0) return s
            val j = s.indexOf("-----END ", i + 11)
            if (j < 0) return s.substring(0, i) + REDACTED
            val k = s.indexOf('\n', j)
            s = s.substring(0, i) + REDACTED + (if (k >= 0) s.substring(k) else "")
        }
    }

    private fun digit(s: String, i: Int) = i < s.length && s[i] in '0'..'9'

    /** Maximal runs of `[0-9](?:[ -]?[0-9])*` that are card numbers become [card]. */
    private fun cards(s: String): String {
        val b = StringBuilder()
        var i = 0
        while (i < s.length) {
            if (!digit(s, i)) {
                b.append(s[i++])
                continue
            }
            var j = i + 1
            while (true) {
                j = when {
                    digit(s, j) -> j + 1
                    j < s.length && (s[j] == ' ' || s[j] == '-') && digit(s, j + 1) -> j + 2
                    else -> break
                }
            }
            val run = s.substring(i, j)
            b.append(if (isCard(run)) "[card]" else run)
            i = j
        }
        return b.toString()
    }

    /** 14 to 19 digits, or exactly 13 when written in groups, passing the Luhn check as a whole. */
    private fun isCard(run: String): Boolean {
        val digits = run.filter { it in '0'..'9' }
        val grouped = digits.length != run.length
        if (digits.length < 13 || digits.length > 19 || (digits.length == 13 && !grouped)) return false
        var sum = 0
        for (n in digits.indices) {
            var d = digits[digits.length - 1 - n] - '0'
            if (n % 2 == 1) {
                d *= 2
                if (d > 9) d -= 9
            }
            sum += d
        }
        return sum % 10 == 0
    }

    private val TRACE_KEEP = Regex(
        "^$WS*(?:at$WS|#[0-9]+$WS)|^\\*\\*\\* \\*\\*\\*|^(?:pid|os|build_id|isolate_dso_base|vm_dso_base|isolate_instructions|vm_instructions): ",
    )

    /** Redacts each line of a raw platform trace that is not a frame or header line. */
    fun redactTrace(s: String): String =
        s.split('\n').joinToString("\n") { if (TRACE_KEEP.containsMatchIn(it)) it else redact(it) }
}
