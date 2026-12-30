import Foundation

/// A JSON value. Integers that fit an Int64 are `int`; other numbers are `double`.
indirect enum MJSON: Equatable {
    case object([String: MJSON])
    case array([MJSON])
    case string(String)
    case int(Int64)
    case double(Double)
    case bool(Bool)
    case null

    subscript(key: String) -> MJSON? {
        if case .object(let o) = self { return o[key] }
        return nil
    }

    var string: String? { if case .string(let s) = self { return s }; return nil }
    var int: Int64? { if case .int(let n) = self { return n }; return nil }
    var bool: Bool? { if case .bool(let b) = self { return b }; return nil }
    var array: [MJSON]? { if case .array(let l) = self { return l }; return nil }
    var object: [String: MJSON]? { if case .object(let o) = self { return o }; return nil }

    struct Bad: Error {}

    /// Strict reader, like the Kotlin core's: duplicate keys, trailing data, malformed numbers, raw control
    /// characters, lone surrogate escapes and nesting deeper than 64 are refused.
    static func parse(_ data: Data) throws -> MJSON {
        var p = Parser(b: [UInt8](data))
        let v = try p.value(0)
        p.ws()
        guard p.i == p.b.count else { throw Bad() }
        return v
    }

    static func parse(_ text: String) throws -> MJSON { try parse(Data(text.utf8)) }

    /// Compact JSON with sorted keys; `.null` object members are left out.
    var text: String {
        switch self {
        case .null: return "null"
        case .bool(let b): return b ? "true" : "false"
        case .int(let n): return String(n)
        case .double(let d):
            if d == d.rounded(), abs(d) < 1e15 { return String(Int64(d)) }
            return String(d)
        case .string(let s): return MJSON.quote(s)
        case .array(let l): return "[" + l.map(\.text).joined(separator: ",") + "]"
        case .object(let o):
            return "{" + o.keys.sorted().compactMap { k in
                o[k] == .null ? nil : MJSON.quote(k) + ":" + o[k]!.text
            }.joined(separator: ",") + "}"
        }
    }

    var data: Data { Data(text.utf8) }

    private static func quote(_ s: String) -> String {
        var out = "\""
        for u in s.unicodeScalars {
            switch u {
            case "\"": out += "\\\""
            case "\\": out += "\\\\"
            case _ where u.value < 0x20: out += String(format: "\\u%04x", u.value)
            default: out.unicodeScalars.append(u)
            }
        }
        return out + "\""
    }

    private struct Parser {
        let b: [UInt8]
        var i = 0

        mutating func ws() { while i < b.count, [0x20, 0x09, 0x0A, 0x0D].contains(b[i]) { i += 1 } }

        func peek() throws -> UInt8 {
            guard i < b.count else { throw Bad() }
            return b[i]
        }

        mutating func value(_ depth: Int) throws -> MJSON {
            guard depth <= 64 else { throw Bad() }
            ws()
            switch try peek() {
            case UInt8(ascii: "{"): return try object(depth)
            case UInt8(ascii: "["): return try array(depth)
            case UInt8(ascii: "\""): return .string(try string())
            case UInt8(ascii: "t"): try literal("true"); return .bool(true)
            case UInt8(ascii: "f"): try literal("false"); return .bool(false)
            case UInt8(ascii: "n"): try literal("null"); return .null
            default: return try number()
            }
        }

        mutating func literal(_ w: String) throws {
            let u = Array(w.utf8)
            guard i + u.count <= b.count, Array(b[i..<i + u.count]) == u else { throw Bad() }
            i += u.count
        }

        mutating func object(_ depth: Int) throws -> MJSON {
            var m: [String: MJSON] = [:]
            i += 1
            ws()
            if try peek() == UInt8(ascii: "}") { i += 1; return .object(m) }
            while true {
                ws()
                guard try peek() == UInt8(ascii: "\"") else { throw Bad() }
                let k = try string()
                ws()
                guard try peek() == UInt8(ascii: ":") else { throw Bad() }
                i += 1
                guard m[k] == nil else { throw Bad() }
                m[k] = try value(depth + 1)
                ws()
                switch try peek() {
                case UInt8(ascii: ","): i += 1
                case UInt8(ascii: "}"): i += 1; return .object(m)
                default: throw Bad()
                }
            }
        }

        mutating func array(_ depth: Int) throws -> MJSON {
            var l: [MJSON] = []
            i += 1
            ws()
            if try peek() == UInt8(ascii: "]") { i += 1; return .array(l) }
            while true {
                l.append(try value(depth + 1))
                ws()
                switch try peek() {
                case UInt8(ascii: ","): i += 1
                case UInt8(ascii: "]"): i += 1; return .array(l)
                default: throw Bad()
                }
            }
        }

        mutating func hex4() throws -> UInt32 {
            guard i + 4 <= b.count, let n = UInt32(String(decoding: b[i..<i + 4], as: UTF8.self), radix: 16) else { throw Bad() }
            i += 4
            return n
        }

        mutating func string() throws -> String {
            var out: [UInt8] = []
            i += 1
            while true {
                let c = try peek()
                i += 1
                switch c {
                case UInt8(ascii: "\""):
                    guard let s = String(bytes: out, encoding: .utf8) else { throw Bad() }
                    return s
                case UInt8(ascii: "\\"):
                    let e = try peek()
                    i += 1
                    switch e {
                    case UInt8(ascii: "\""), UInt8(ascii: "\\"), UInt8(ascii: "/"): out.append(e)
                    case UInt8(ascii: "n"): out.append(0x0A)
                    case UInt8(ascii: "t"): out.append(0x09)
                    case UInt8(ascii: "r"): out.append(0x0D)
                    case UInt8(ascii: "b"): out.append(0x08)
                    case UInt8(ascii: "f"): out.append(0x0C)
                    case UInt8(ascii: "u"):
                        var cp = try hex4()
                        if (0xD800...0xDBFF).contains(cp) {
                            guard i + 2 <= b.count, b[i] == UInt8(ascii: "\\"), b[i + 1] == UInt8(ascii: "u") else { throw Bad() }
                            i += 2
                            let low = try hex4()
                            guard (0xDC00...0xDFFF).contains(low) else { throw Bad() }
                            cp = 0x10000 + ((cp - 0xD800) << 10) + (low - 0xDC00)
                        } else if (0xDC00...0xDFFF).contains(cp) {
                            throw Bad()
                        }
                        out.append(contentsOf: Array(String(Unicode.Scalar(cp)!).utf8))
                    default: throw Bad()
                    }
                case 0..<0x20: throw Bad()
                default: out.append(c)
                }
            }
        }

        mutating func number() throws -> MJSON {
            let start = i
            func digit() -> Bool { i < b.count && (0x30...0x39).contains(b[i]) }
            if try peek() == UInt8(ascii: "-") { i += 1 }
            guard digit() else { throw Bad() }
            if b[i] == 0x30 { i += 1 } else { while digit() { i += 1 } }
            var integral = true
            if i < b.count, b[i] == UInt8(ascii: ".") {
                integral = false
                i += 1
                guard digit() else { throw Bad() }
                while digit() { i += 1 }
            }
            if i < b.count, b[i] == UInt8(ascii: "e") || b[i] == UInt8(ascii: "E") {
                integral = false
                i += 1
                if i < b.count, b[i] == UInt8(ascii: "+") || b[i] == UInt8(ascii: "-") { i += 1 }
                guard digit() else { throw Bad() }
                while digit() { i += 1 }
            }
            let t = String(decoding: b[start..<i], as: UTF8.self)
            if integral, let n = Int64(t) { return .int(n) }
            guard let d = Double(t) else { throw Bad() }
            return .double(d)
        }
    }
}
