import Foundation

/// A failed check, named by the protocol's failure class (data protocol v1, "Test vectors").
struct Fail: Error, Equatable {
    let code: String
    init(_ code: String) { self.code = code }
}

/// A parsed JSON value. Integer literals that fit an Int64 are `int`; every other number keeps its text in `number`.
indirect enum JSON: Equatable {
    case object([String: JSON])
    case array([JSON])
    case string(String)
    case int(Int64)
    case number(String)
    case bool(Bool)
    case null
}

/// Strict JSON reader for signed documents and the device state (update protocol v1, "Parsing rules").
///
/// Rejects duplicate object keys, trailing data, malformed numbers, raw control characters, malformed UTF-8, lone
/// surrogates and nesting deeper than `maxDepth`. It also keeps the exact bytes of every member named "value", keyed
/// by its path, because typed values are measured as they appear in the payload (data protocol v1, "Typed values").
enum JSONReader {
    static func parse(_ data: Data, maxDepth: Int = 32) throws -> JSON { try parseKeepingValues(data, maxDepth: maxDepth).0 }

    /// The tree and the raw bytes of each "value" member, keyed by `path(...)` of its location.
    /// `deepFail` is the failure class for nesting past `maxDepth`; ui-v1 screens report it as "limit".
    static func parseKeepingValues(_ data: Data, maxDepth: Int, deepFail: String = "parse") throws -> (JSON, [String: Data]) {
        var p = Parser(bytes: [UInt8](data), maxDepth: maxDepth, deepFail: deepFail)
        let v = try p.value(depth: 0)
        p.ws()
        guard p.i == p.bytes.count else { throw Fail("parse") }
        return (v, p.raws)
    }

    static func path(_ parts: [String]) -> String { parts.joined(separator: "\u{1F}") }

    private struct Parser {
        let bytes: [UInt8]
        let maxDepth: Int
        let deepFail: String
        var i = 0
        var at: [String] = []
        var raws: [String: Data] = [:]

        init(bytes: [UInt8], maxDepth: Int, deepFail: String) {
            self.bytes = bytes
            self.maxDepth = maxDepth
            self.deepFail = deepFail
        }

        mutating func ws() {
            while i < bytes.count, [0x20, 0x09, 0x0A, 0x0D].contains(bytes[i]) { i += 1 }
        }

        func peek() throws -> UInt8 {
            guard i < bytes.count else { throw Fail("parse") }
            return bytes[i]
        }

        mutating func value(depth: Int) throws -> JSON {
            guard depth <= maxDepth else { throw Fail(deepFail) }
            ws()
            switch try peek() {
            case UInt8(ascii: "{"): return try object(depth: depth)
            case UInt8(ascii: "["): return try array(depth: depth)
            case UInt8(ascii: "\""): return .string(try string())
            case UInt8(ascii: "t"): try literal("true"); return .bool(true)
            case UInt8(ascii: "f"): try literal("false"); return .bool(false)
            case UInt8(ascii: "n"): try literal("null"); return .null
            default: return try number()
            }
        }

        mutating func literal(_ word: String) throws {
            let w = Array(word.utf8)
            guard i + w.count <= bytes.count, Array(bytes[i..<i + w.count]) == w else { throw Fail("parse") }
            i += w.count
        }

        mutating func object(depth: Int) throws -> JSON {
            var m: [String: JSON] = [:]
            var seen = Set<[UInt8]>()
            i += 1
            ws()
            if try peek() == UInt8(ascii: "}") { i += 1; return .object(m) }
            while true {
                ws()
                guard try peek() == UInt8(ascii: "\"") else { throw Fail("parse") }
                let k = try string()
                // Compare keys by their bytes: Swift's String equality would merge canonically equivalent keys.
                guard seen.insert(Array(k.utf8)).inserted else { throw Fail("parse") }
                ws()
                guard try peek() == UInt8(ascii: ":") else { throw Fail("parse") }
                i += 1
                ws()
                let start = i
                at.append(k)
                m[k] = try value(depth: depth + 1)
                if k == "value" { raws[JSONReader.path(at)] = Data(bytes[start..<i]) }
                at.removeLast()
                ws()
                switch try peek() {
                case UInt8(ascii: ","): i += 1
                case UInt8(ascii: "}"): i += 1; return .object(m)
                default: throw Fail("parse")
                }
            }
        }

        mutating func array(depth: Int) throws -> JSON {
            var l: [JSON] = []
            i += 1
            ws()
            if try peek() == UInt8(ascii: "]") { i += 1; return .array(l) }
            while true {
                at.append(String(l.count))
                l.append(try value(depth: depth + 1))
                at.removeLast()
                ws()
                switch try peek() {
                case UInt8(ascii: ","): i += 1
                case UInt8(ascii: "]"): i += 1; return .array(l)
                default: throw Fail("parse")
                }
            }
        }

        mutating func hex4() throws -> UInt16 {
            guard i + 4 <= bytes.count, let s = String(bytes: bytes[i..<i + 4], encoding: .ascii), let v = UInt16(s, radix: 16) else {
                throw Fail("parse")
            }
            i += 4
            return v
        }

        mutating func string() throws -> String {
            var out: [UInt8] = []
            i += 1
            while true {
                let c = try peek()
                i += 1
                switch c {
                case UInt8(ascii: "\""):
                    guard let s = String(bytes: out, encoding: .utf8) else { throw Fail("parse") }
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
                        var units = [try hex4()]
                        if UTF16.isLeadSurrogate(units[0]) {
                            guard i + 2 <= bytes.count, bytes[i] == UInt8(ascii: "\\"), bytes[i + 1] == UInt8(ascii: "u") else { throw Fail("parse") }
                            i += 2
                            units.append(try hex4())
                        }
                        guard let scalar = String(utf16CodeUnits: units, count: units.count).unicodeScalars.first,
                              String(utf16CodeUnits: units, count: units.count).unicodeScalars.count == 1,
                              !(0xD800...0xDFFF).contains(scalar.value) else { throw Fail("parse") }
                        out.append(contentsOf: Array(String(scalar).utf8))
                    default: throw Fail("parse")
                    }
                default:
                    guard c >= 0x20 else { throw Fail("parse") }
                    out.append(c)
                }
            }
        }

        /// RFC 8259 number: -?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?
        mutating func number() throws -> JSON {
            let start = i
            func digits() throws {
                guard i < bytes.count, (0x30...0x39).contains(bytes[i]) else { throw Fail("parse") }
                while i < bytes.count, (0x30...0x39).contains(bytes[i]) { i += 1 }
            }
            if try peek() == UInt8(ascii: "-") { i += 1 }
            guard i < bytes.count, (0x30...0x39).contains(bytes[i]) else { throw Fail("parse") }
            if bytes[i] == 0x30 { i += 1 } else { try digits() }
            var integer = true
            if i < bytes.count, bytes[i] == UInt8(ascii: ".") { i += 1; try digits(); integer = false }
            if i < bytes.count, bytes[i] == UInt8(ascii: "e") || bytes[i] == UInt8(ascii: "E") {
                i += 1
                if i < bytes.count, bytes[i] == UInt8(ascii: "+") || bytes[i] == UInt8(ascii: "-") { i += 1 }
                try digits()
                integer = false
            }
            let s = String(decoding: bytes[start..<i], as: UTF8.self)
            if integer, let v = Int64(s) { return .int(v) }
            return .number(s)
        }
    }
}

/// Compact JSON writer for the device state and the check request. Objects are ordered key/value pairs; nil values
/// are left out.
enum JSONWriter {
    static func write(_ v: Any?) -> Data { Data(text(v).utf8) }

    static func text(_ v: Any?) -> String {
        switch v {
        case nil: return "null"
        case let b as Bool: return b ? "true" : "false"
        case let n as Int64: return String(n)
        case let n as Int: return String(n)
        case let s as String: return quote(s)
        case let j as JSON: return json(j)
        // An empty array casts to any element type, so only non-empty pair lists are objects (the SDK never writes {}).
        case let pairs as [(String, Any?)] where !pairs.isEmpty:
            return "{" + pairs.compactMap { k, x in x.map { quote(k) + ":" + text($0) } }.joined(separator: ",") + "}"
        case let list as [Any?]: return "[" + list.map { text($0) }.joined(separator: ",") + "]"
        case let list as [String]: return "[" + list.map { quote($0) }.joined(separator: ",") + "]"
        default: preconditionFailure("unsupported JSON value \(type(of: v))")
        }
    }

    private static func json(_ v: JSON) -> String {
        switch v {
        case .object(let o): return "{" + o.keys.sorted().map { quote($0) + ":" + json(o[$0]!) }.joined(separator: ",") + "}"
        case .array(let l): return "[" + l.map(json).joined(separator: ",") + "]"
        case .string(let s): return quote(s)
        case .int(let n): return String(n)
        case .number(let s): return s
        case .bool(let b): return b ? "true" : "false"
        case .null: return "null"
        }
    }

    private static func quote(_ s: String) -> String {
        var out = "\""
        for u in s.unicodeScalars {
            switch u {
            case "\"": out += "\\\""
            case "\\": out += "\\\\"
            default:
                if u.value < 0x20 { out += String(format: "\\u%04x", u.value) } else { out.unicodeScalars.append(u) }
            }
        }
        return out + "\""
    }
}

// Typed access to parsed JSON; a wrong type is a parse failure.
extension JSON {
    /// An object with exactly the allowed keys and every required one (default: all allowed keys).
    func fields(_ allowed: Set<String>, required: Set<String>? = nil) throws -> [String: JSON] {
        guard case .object(let o) = self else { throw Fail("parse") }
        guard o.keys.allSatisfy(allowed.contains), (required ?? allowed).allSatisfy({ o[$0] != nil }) else { throw Fail("parse") }
        return o
    }

    func list() throws -> [JSON] {
        guard case .array(let l) = self else { throw Fail("parse") }
        return l
    }

    func str() throws -> String {
        guard case .string(let s) = self else { throw Fail("parse") }
        return s
    }

    func int() throws -> Int64 {
        guard case .int(let n) = self else { throw Fail("parse") }
        return n
    }

    /// nil for a missing key or JSON null.
    static func optional(_ v: JSON?) -> JSON? {
        if case .null = v { return nil }
        return v
    }

    /// Objects and arrays nested in this value (a scalar is 0, `[]` is 1).
    var depth: Int {
        switch self {
        case .object(let o): return 1 + (o.values.map(\.depth).max() ?? 0)
        case .array(let l): return 1 + (l.map(\.depth).max() ?? 0)
        default: return 0
        }
    }
}

extension Optional where Wrapped == JSON {
    /// A required value; a missing key is a parse failure.
    func need() throws -> JSON {
        guard let v = self else { throw Fail("parse") }
        return v
    }
}
