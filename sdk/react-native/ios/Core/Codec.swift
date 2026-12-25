import CryptoKit
import Foundation

/// Encodings the protocol uses.
public enum Codec {
    private static let alphabet = Array("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/".utf8)

    /// Standard base64 with canonical padding; anything else fails as "parse".
    public static func base64(_ s: String) throws -> Data {
        guard s.utf8.allSatisfy({ alphabet.contains($0) || $0 == UInt8(ascii: "=") }),
              let d = Data(base64Encoded: s), d.base64EncodedString() == s else { throw Fail("parse") }
        return d
    }

    public static func base64Encode(_ d: Data) -> String { d.base64EncodedString() }

    public static func hex<D: Sequence>(_ d: D) -> String where D.Element == UInt8 {
        d.map { String(format: "%02x", $0) }.joined()
    }

    public static func sha256(_ d: Data) -> Data { Data(SHA256.hash(data: d)) }

    public static func isHex64(_ s: String) -> Bool {
        s.utf8.count == 64 && s.utf8.allSatisfy { (0x30...0x39).contains($0) || (0x61...0x66).contains($0) }
    }

    public static func isUUID(_ s: String) -> Bool {
        let b = Array(s.utf8)
        guard b.count == 36 else { return false }
        for (n, c) in b.enumerated() {
            if [8, 13, 18, 23].contains(n) {
                if c != UInt8(ascii: "-") { return false }
            } else if !((0x30...0x39).contains(c) || (0x61...0x66).contains(c)) {
                return false
            }
        }
        return true
    }

    /// RFC 3339 UTC with Z and no fraction, as Unix seconds.
    public static func time(_ s: String) throws -> Int64 {
        let b = Array(s.utf8)
        let digits: Set<Int> = [0, 1, 2, 3, 5, 6, 8, 9, 11, 12, 14, 15, 17, 18]
        guard b.count == 20, b[4] == UInt8(ascii: "-"), b[7] == UInt8(ascii: "-"), b[10] == UInt8(ascii: "T"),
              b[13] == UInt8(ascii: ":"), b[16] == UInt8(ascii: ":"), b[19] == UInt8(ascii: "Z"),
              digits.allSatisfy({ (0x30...0x39).contains(b[$0]) }) else { throw Fail("parse") }
        func num(_ r: Range<Int>) -> Int64 { Int64(String(bytes: b[r], encoding: .ascii)!)! }
        let y = num(0..<4), mo = num(5..<7), d = num(8..<10), h = num(11..<13), mi = num(14..<16), se = num(17..<19)
        let leap = (y % 4 == 0 && y % 100 != 0) || y % 400 == 0
        let dim: [Int64] = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31]
        guard (1...12).contains(mo), (1...dim[Int(mo) - 1]).contains(d), h <= 23, mi <= 59, se <= 59 else { throw Fail("parse") }
        return daysFromCivil(y, mo, d) * 86400 + h * 3600 + mi * 60 + se
    }

    /// Days since 1970-01-01 for a proleptic Gregorian date (Howard Hinnant's algorithm).
    private static func daysFromCivil(_ year: Int64, _ month: Int64, _ day: Int64) -> Int64 {
        let y = month <= 2 ? year - 1 : year
        let era = (y >= 0 ? y : y - 399) / 400
        let yoe = y - era * 400
        let mp = (month + 9) % 12
        let doy = (153 * mp + 2) / 5 + day - 1
        let doe = yoe * 365 + yoe / 4 - yoe / 100 + doy
        return era * 146097 + doe - 719468
    }
}
