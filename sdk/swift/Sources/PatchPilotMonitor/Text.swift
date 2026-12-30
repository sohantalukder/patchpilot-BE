import Foundation

/// monitor-v1's string rules and redaction, the same as the server's and the Kotlin core's, proven by the shared
/// vectors. The JWT, PEM and card rules are byte scanners; the rest are patterns with RE2's `\b` and `\s` written as
/// the ASCII classes RE2 means and bounded or possessive repetition.
enum Text {
    static func utf8Length(_ s: String) -> Int { s.utf8.count }

    /// U+0000 becomes U+FFFD, other control characters except tab and line feed and every format character (Cc
    /// and Cf) are removed, and the result is cut to at most `max` bytes of UTF-8 on a character boundary. Swift
    /// strings hold no lone surrogates; decoding already replaced them.
    static func clean(_ s: String, _ max: Int) -> String {
        var out = String.UnicodeScalarView()
        var bytes = 0
        for var u in s.unicodeScalars {
            switch u.properties.generalCategory {
            case _ where u.value == 0: u = "\u{FFFD}"
            case _ where u == "\t" || u == "\n": break
            case .control, .format: continue
            default: break
            }
            let n = String(u).utf8.count
            if bytes + n > max { break }
            bytes += n
            out.append(u)
        }
        return String(out)
    }

    private static let secretWords: Set<String> = [
        "token", "secret", "password", "passwd", "pwd", "signature", "cookie", "otp", "pin", "cvv", "authorization",
        "auth", "credential", "credentials", "apikey", "privatekey",
    ]

    private static func isLetter(_ u: Unicode.Scalar) -> Bool {
        switch u.properties.generalCategory {
        case .uppercaseLetter, .lowercaseLetter, .titlecaseLetter, .modifierLetter, .otherLetter: return true
        default: return false
        }
    }

    /// Whether an attribute or tag key names a secret: one of its words, split at every character that is not a
    /// letter or digit and at each lower-to-upper (Ll to Lu) change, is a secret word, or "api" or "private" is
    /// directly followed by "key".
    static func secretKey(_ key: String) -> Bool {
        var words: [String] = []
        var cur = String.UnicodeScalarView()
        var prev: Unicode.Scalar = "\0"
        func flush() {
            if !cur.isEmpty { words.append(String(cur).lowercased()); cur = String.UnicodeScalarView() }
        }
        for u in key.unicodeScalars {
            let cat = u.properties.generalCategory
            if !isLetter(u) && cat != .decimalNumber {
                flush()
            } else if cat == .uppercaseLetter && prev.properties.generalCategory == .lowercaseLetter {
                flush()
                cur.append(u)
            } else {
                cur.append(u)
            }
            prev = u
        }
        flush()
        for (n, w) in words.enumerated() where secretWords.contains(w) || ((w == "api" || w == "private") && n + 1 < words.count && words[n + 1] == "key") {
            return true
        }
        return false
    }

    static let redacted = "[redacted]"

    private static let ws = "[\\t\\n\\f\\r ]"
    private static let auth = try! NSRegularExpression(pattern: "(?<![A-Za-z0-9_])([Bb][Ee][Aa][Rr][Ee][Rr]|[Bb][Aa][Ss][Ii][Cc])\(ws)++[A-Za-z0-9._~+/=-]{16,}+")
    private static let token = try! NSRegularExpression(pattern: "(?<![A-Za-z0-9_])(?:ppat|ppwh|pdl|ppmt)_[A-Za-z0-9_.-]{8,}+")
    private static let email = try! NSRegularExpression(pattern: "[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,253}\\.[A-Za-z]{2,24}")
    private static let url = try! NSRegularExpression(pattern: "https?://[^\\t\\n\\f\\r \"'<>]++")
    private static let traceKeep = try! NSRegularExpression(
        pattern: "^\(ws)*(?:at\(ws)|#[0-9]+\(ws))|^\\*\\*\\* \\*\\*\\*|^(?:pid|os|build_id|isolate_dso_base|vm_dso_base|isolate_instructions|vm_instructions): ")

    /// Replaces each match of `re` with `f(match, groups)`.
    private static func replace(_ re: NSRegularExpression, _ s: String, _ f: (String, [String]) -> String) -> String {
        let ns = s as NSString
        var out = ""
        var last = 0
        for m in re.matches(in: s, range: NSRange(location: 0, length: ns.length)) {
            out += ns.substring(with: NSRange(location: last, length: m.range.location - last))
            let groups = (0..<m.numberOfRanges).map { m.range(at: $0).location == NSNotFound ? "" : ns.substring(with: m.range(at: $0)) }
            out += f(groups[0], groups)
            last = m.range.location + m.range.length
        }
        return out + ns.substring(from: last)
    }

    /// Replaces the secrets monitor-v1 lists wherever they occur, in the spec's order.
    static func redact(_ input: String) -> String {
        var s = jwt(input)
        s = pem(s)
        s = replace(auth, s) { _, g in g[1] + " " + redacted }
        s = replace(token, s) { _, _ in redacted }
        s = replace(email, s) { _, _ in "[email]" }
        s = replace(url, s) { u, _ in
            if let i = u.firstIndex(where: { $0 == "?" || $0 == "#" }) { return String(u[..<i]) }
            return u
        }
        return cards(s)
    }

    private static func jwtByte(_ c: UInt8) -> Bool {
        (0x41...0x5A).contains(c) || (0x61...0x7A).contains(c) || (0x30...0x39).contains(c) || c == 0x5F || c == 0x2D
    }

    private static func find(_ b: [UInt8], _ needle: [UInt8], from: Int) -> Int? {
        guard needle.count <= b.count else { return nil }
        var i = from
        while i + needle.count <= b.count {
            if b[i] == needle[0] && Array(b[i..<i + needle.count]) == needle { return i }
            i += 1
        }
        return nil
    }

    /// `eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`; a failed start skips its whole first run.
    private static func jwt(_ s: String) -> String {
        let b = Array(s.utf8)
        let head = Array("eyJ".utf8)
        var out: [UInt8] = []
        var from = 0
        var at = find(b, head, from: 0)
        func run(_ j0: Int) -> Int {
            var j = j0
            while j < b.count && jwtByte(b[j]) { j += 1 }
            return j
        }
        while let i = at {
            let end1 = run(i + 3)
            var end = -1
            if end1 - (i + 3) >= 10, end1 < b.count, b[end1] == 0x2E {
                let end2 = run(end1 + 1)
                if end2 - (end1 + 1) >= 10, end2 < b.count, b[end2] == 0x2E {
                    let end3 = run(end2 + 1)
                    if end3 - (end2 + 1) >= 10 { end = end3 }
                }
            }
            if end >= 0 {
                out += b[from..<i] + Array(redacted.utf8)
                from = end
                at = find(b, head, from: end)
            } else {
                at = find(b, head, from: max(i + 1, end1))
            }
        }
        out += b[from...]
        return String(decoding: out, as: UTF8.self)
    }

    /// Each block from "-----BEGIN " through the end of its next "-----END " line, or to the end of the string.
    private static func pem(_ input: String) -> String {
        var b = Array(input.utf8)
        let begin = Array("-----BEGIN ".utf8), end = Array("-----END ".utf8)
        while let i = find(b, begin, from: 0) {
            guard let j = find(b, end, from: i + begin.count) else {
                b = Array(b[..<i]) + Array(redacted.utf8)
                break
            }
            let k = b[j...].firstIndex(of: 0x0A)
            b = Array(b[..<i]) + Array(redacted.utf8) + (k.map { Array(b[$0...]) } ?? [])
        }
        return String(decoding: b, as: UTF8.self)
    }

    /// Maximal runs of `[0-9](?:[ -]?[0-9])*` that are card numbers become [card].
    private static func cards(_ s: String) -> String {
        let b = Array(s.utf8)
        func digit(_ i: Int) -> Bool { i < b.count && (0x30...0x39).contains(b[i]) }
        var out: [UInt8] = []
        var i = 0
        while i < b.count {
            guard digit(i) else { out.append(b[i]); i += 1; continue }
            var j = i + 1
            while true {
                if digit(j) { j += 1 } else if j < b.count, b[j] == 0x20 || b[j] == 0x2D, digit(j + 1) { j += 2 } else { break }
            }
            let run = Array(b[i..<j])
            out += isCard(run) ? Array("[card]".utf8) : run
            i = j
        }
        return String(decoding: out, as: UTF8.self)
    }

    /// 14 to 19 digits, or exactly 13 when written in groups, passing the Luhn check as a whole.
    private static func isCard(_ run: [UInt8]) -> Bool {
        let digits = run.filter { (0x30...0x39).contains($0) }.map { Int($0) - 0x30 }
        let grouped = digits.count != run.count
        guard digits.count >= 13, digits.count <= 19, digits.count != 13 || grouped else { return false }
        var sum = 0
        for (n, d0) in digits.reversed().enumerated() {
            var d = d0
            if n % 2 == 1 { d *= 2; if d > 9 { d -= 9 } }
            sum += d
        }
        return sum % 10 == 0
    }

    /// Redacts each line of a raw platform trace that is not a frame or header line.
    static func redactTrace(_ s: String) -> String {
        s.split(separator: "\n", omittingEmptySubsequences: false).map { l in
            let line = String(l)
            let keep = traceKeep.firstMatch(in: line, range: NSRange(location: 0, length: (line as NSString).length)) != nil
            return keep ? line : redact(line)
        }.joined(separator: "\n")
    }
}
