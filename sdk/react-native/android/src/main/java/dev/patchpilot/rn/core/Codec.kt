package dev.patchpilot.rn.core

import java.nio.ByteBuffer
import java.nio.charset.CharacterCodingException
import java.nio.charset.CodingErrorAction
import java.security.MessageDigest

/** Encodings the protocol uses. Standard library only; java.util.Base64 needs Android 8, and the SDK supports Android 7. */
object Codec {
    private const val ALPHABET = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
    private val TIME = Regex("^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$")
    private val HEX64 = Regex("^[0-9a-f]{64}$")
    private val UUID = Regex("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

    /** Standard base64 with padding; anything else (URL alphabet, whitespace, bad padding) fails as "parse". */
    fun base64(s: String): ByteArray {
        if (s.length % 4 != 0) throw Fail("parse")
        val pad = when {
            s.endsWith("==") -> 2
            s.endsWith("=") -> 1
            else -> 0
        }
        val out = ByteArray(s.length / 4 * 3 - pad)
        var o = 0
        var n = 0
        while (n < s.length) {
            var acc = 0
            for (k in 0 until 4) {
                val c = s[n + k]
                val v = if (c == '=' && n + k >= s.length - pad) 0 else ALPHABET.indexOf(c)
                if (v < 0) throw Fail("parse")
                acc = (acc shl 6) or v
            }
            for (k in 0 until 3) if (o < out.size) out[o++] = (acc shr (16 - 8 * k)).toByte()
            n += 4
        }
        // Non-canonical padding bits would let two strings decode to the same bytes.
        if (pad > 0 && base64Encode(out) != s) throw Fail("parse")
        return out
    }

    fun base64Encode(b: ByteArray): String {
        val sb = StringBuilder((b.size + 2) / 3 * 4)
        var n = 0
        while (n < b.size) {
            val b0 = b[n].toInt() and 0xff
            val b1 = if (n + 1 < b.size) b[n + 1].toInt() and 0xff else 0
            val b2 = if (n + 2 < b.size) b[n + 2].toInt() and 0xff else 0
            val acc = (b0 shl 16) or (b1 shl 8) or b2
            sb.append(ALPHABET[acc shr 18 and 63]).append(ALPHABET[acc shr 12 and 63])
            sb.append(if (n + 1 < b.size) ALPHABET[acc shr 6 and 63] else '=')
            sb.append(if (n + 2 < b.size) ALPHABET[acc and 63] else '=')
            n += 3
        }
        return sb.toString()
    }

    fun hex(b: ByteArray): String {
        val sb = StringBuilder(b.size * 2)
        for (x in b) {
            val v = x.toInt() and 0xff
            sb.append("0123456789abcdef"[v shr 4]).append("0123456789abcdef"[v and 15])
        }
        return sb.toString()
    }

    fun sha256(b: ByteArray): ByteArray = MessageDigest.getInstance("SHA-256").digest(b)

    /** Strict UTF-8: malformed input fails as "parse" instead of becoming replacement characters. */
    fun utf8(b: ByteArray): String = try {
        Charsets.UTF_8.newDecoder()
            .onMalformedInput(CodingErrorAction.REPORT)
            .onUnmappableCharacter(CodingErrorAction.REPORT)
            .decode(ByteBuffer.wrap(b)).toString()
    } catch (e: CharacterCodingException) {
        throw Fail("parse")
    }

    /** RFC 3339 UTC with Z and no fraction, as the protocol writes times, as Unix seconds. java.time needs Android 8. */
    fun time(s: String): Long {
        if (!TIME.matches(s)) throw Fail("parse")
        val y = s.substring(0, 4).toLong()
        val mo = s.substring(5, 7).toInt()
        val d = s.substring(8, 10).toInt()
        val h = s.substring(11, 13).toInt()
        val mi = s.substring(14, 16).toInt()
        val se = s.substring(17, 19).toInt()
        val leap = (y % 4 == 0L && y % 100 != 0L) || y % 400 == 0L
        val dim = intArrayOf(31, if (leap) 29 else 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31)
        if (mo !in 1..12 || d !in 1..dim[mo - 1] || h > 23 || mi > 59 || se > 59) throw Fail("parse")
        return daysFromCivil(y, mo, d) * 86400 + h * 3600 + mi * 60 + se
    }

    /** Days since 1970-01-01 for a proleptic Gregorian date (Howard Hinnant's algorithm). */
    private fun daysFromCivil(year: Long, month: Int, day: Int): Long {
        val y = if (month <= 2) year - 1 else year
        val era = Math.floorDiv(y, 400L)
        val yoe = y - era * 400
        val mp = (month + 9) % 12
        val doy = (153 * mp + 2) / 5 + day - 1
        val doe = yoe * 365 + yoe / 4 - yoe / 100 + doy
        return era * 146097 + doe - 719468
    }

    fun isHex64(s: String) = HEX64.matches(s)

    fun isUuid(s: String) = UUID.matches(s)
}
