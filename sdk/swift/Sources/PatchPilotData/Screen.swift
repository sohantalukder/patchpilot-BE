import Foundation

/// Text on a screen: a literal, or a binding to a string config value of the same revision (`key` set). Once the
/// screen is resolved, `value` holds the text to show in both cases.
public struct ScreenText: Equatable, Sendable {
    public let value: String
    public let key: String?

    public init(value: String, key: String? = nil) {
        self.value = value
        self.key = key
    }
}

/// A call or custom component argument.
public enum ScreenArg: Equatable, Sendable {
    case string(String)
    case int(Int64)
    case bool(Bool)
}

/// What a tap asks the app to do (ui-v1 "Actions"). The SDK never acts on its own.
public enum ScreenAction: Equatable, Sendable {
    /// A route for the app's own router.
    case navigate(String)
    /// An https URL from the config value `key`; `url` is set once the screen is resolved.
    case openURL(key: String, url: String)
    /// A handler the app registered, with up to 16 args.
    case call(String, args: [String: ScreenArg])
}

/// One component of catalog 1 (ui-v1 "Catalog 1"). Missing optional props hold the first value the spec lists.
public indirect enum ScreenNode: Equatable, Sendable {
    case text(ScreenText, style: String, tone: String, action: ScreenAction?)
    /// `src` is the resource path and `file` its local file once resolved. Width and height give an aspect ratio.
    case image(src: String, alt: ScreenText, width: Int?, height: Int?, action: ScreenAction?, file: URL?)
    case button(ScreenText, style: String, action: ScreenAction)
    case column(gap: Int, padding: Int, align: String, children: [ScreenNode])
    case row(gap: Int, padding: Int, align: String, children: [ScreenNode])
    case stack(padding: Int, children: [ScreenNode])
    case card(padding: Int, action: ScreenAction?, children: [ScreenNode])
    case list(gap: Int, children: [ScreenNode])
    case spacer(Int)
    case divider
    case custom(name: String, args: [String: ScreenArg], action: ScreenAction?)
}

/// A checked ui-v1 screen. It holds data only; nothing in it runs.
public struct SignedScreen: Equatable, Sendable {
    public let id: String
    public let catalog: Int
    public let root: ScreenNode

    /// For previews and tests; screens from the network come from `PatchPilotData.screen(_:)`.
    public init(id: String, catalog: Int, root: ScreenNode) {
        self.id = id
        self.catalog = catalog
        self.root = root
    }
}

/// ui-v1 (docs/spec/ui-v1.md): parse and resolve a screen. Mirrors internal/signing/ui.go check for check and in the
/// same order, so each document fails with the same class as the Go reference and the shared vectors. As in Go's
/// decoder, a member set to null counts as absent.
public enum Screens {
    /// The newest catalog this SDK renders.
    public static let catalog = 1
    static let maxBytes = 256 << 10
    private static let maxNodes = 2000, maxDepth = 24, maxChildren = 200, maxString = 4096, maxArgs = 16, maxCatalog = 1000
    private static let containers: Set<String> = ["column", "row", "stack", "card", "list"]
    private static let actionRule: [String: String] = ["text": "allowed", "image": "allowed", "button": "required", "card": "allowed", "custom": "allowed"]
    private static let props: [String: Set<String>] = [
        "text": ["value", "style", "tone"], "image": ["src", "alt", "width", "height"], "button": ["label", "style"],
        "column": ["gap", "padding", "align"], "row": ["gap", "padding", "align"], "stack": ["padding"], "card": ["padding"],
        "list": ["gap"], "spacer": ["size"], "divider": [], "custom": ["name", "args"],
    ]

    /// Parses `doc` for a device rendering catalogs up to `catalog`. Throws `Fail` with the failure class.
    static func parse(_ doc: Data, catalog supported: Int = catalog) throws -> SignedScreen {
        guard doc.count <= maxBytes else { throw Fail("limit") }
        let raw = try JSONReader.parseKeepingValues(doc, maxDepth: 64, deepFail: "limit").0
        // The whole document is decoded before any rule is checked, as Go decodes into its structs first.
        let top = try members(raw, ["ui", "screen", "catalog", "root"])
        try shape(top["root"])
        let ui = try top["ui"]?.int() ?? 0
        let id = try top["screen"]?.str() ?? ""
        let cat = try top["catalog"]?.int() ?? 0
        guard ui == 1, UpdateProtocol.isChannel(id), (1...Int64(maxCatalog)).contains(cat) else { throw Fail("parse") }
        guard cat <= supported else { throw Fail("component") }
        var count = 0
        return SignedScreen(id: id, catalog: Int(cat), root: try node(top["root"], depth: 1, count: &count))
    }

    /// Node and action structure everywhere in the tree; props stay raw until their node is checked.
    private static func shape(_ v: JSON?) throws {
        let n = try members(v ?? .object([:]), ["type", "props", "children", "action"])
        _ = try n["type"]?.str()
        if let p = n["props"], case .object = p {} else if n["props"] != nil { throw Fail("parse") }
        if let a = n["action"] {
            let m = try members(a, ["navigate", "openUrl", "call", "args"])
            for k in ["navigate", "openUrl", "call"] { _ = try m[k]?.str() }
            if let args = m["args"], case .object = args {} else if m["args"] != nil { throw Fail("parse") }
        }
        for c in try n["children"]?.list() ?? [] {
            if case .null = c { throw Fail("parse") }
            try shape(c)
        }
    }

    private static func node(_ v: JSON?, depth: Int, count: inout Int) throws -> ScreenNode {
        count += 1
        guard count <= maxNodes, depth <= maxDepth else { throw Fail("limit") }
        let n = try members(v ?? .object([:]), ["type", "props", "children", "action"])
        let type = try n["type"]?.str() ?? ""
        guard let allowed = props[type] else { throw Fail("component") }
        let rawChildren = try n["children"]?.list()
        if rawChildren != nil, !containers.contains(type) { throw Fail("parse") }
        guard (rawChildren?.count ?? 0) <= maxChildren else { throw Fail("limit") }
        let make = try check(type, try members(n["props"] ?? .object([:]), allowed))
        let rule = actionRule[type]
        if n["action"] != nil, rule == nil { throw Fail("action") }
        if n["action"] == nil, rule == "required" { throw Fail("action") }
        let action = try n["action"].map(action)
        var children: [ScreenNode] = []
        for c in rawChildren ?? [] { children.append(try node(c, depth: depth + 1, count: &count)) }
        return make(action, children)
    }

    /// One node's props: decoded strictly first (parse), then checked in the order of Go's checkProps. Returns how to
    /// build the node once its action and children are checked.
    private static func check(_ type: String, _ m: [String: JSON]) throws -> (ScreenAction?, [ScreenNode]) -> ScreenNode {
        var texts: [String: ScreenText] = [:], ints: [String: Int64] = [:], strs: [String: String] = [:]
        var rawArgs: [String: JSON]?
        for (k, v) in m {
            switch k {
            case "value", "label", "alt": texts[k] = try text(v)
            case "gap", "padding", "size", "width", "height": ints[k] = try v.int()
            case "args": guard case .object(let o) = v else { throw Fail("parse") }; rawArgs = o
            default: strs[k] = try v.str()
            }
        }
        func range(_ k: String, _ hi: Int64) throws -> Int {
            guard let n = ints[k] else { return 0 }
            guard (0...hi).contains(n) else { throw Fail("parse") }
            return Int(n)
        }
        func choice(_ k: String, _ options: [String]) throws -> String {
            let s = strs[k] ?? ""
            guard s.isEmpty || options.contains(s) else { throw Fail("parse") }
            return s.isEmpty ? options[0] : s
        }
        switch type {
        case "text":
            guard let value = texts["value"] else { throw Fail("parse") }
            let style = try choice("style", ["body", "title", "headline", "caption"])
            let tone = try choice("tone", ["default", "muted", "accent", "danger"])
            let t = try checkText(value)
            return { a, _ in .text(t, style: style, tone: tone, action: a) }
        case "image":
            guard let alt = texts["alt"] else { throw Fail("parse") }
            let src = strs["src"] ?? ""
            do { try UpdateProtocol.checkPath(src) } catch { throw Fail("path") }
            if src.hasPrefix("ui/") { throw Fail("path") }
            let w = ints["width"], h = ints["height"]
            if let w, !(1...10000).contains(w) { throw Fail("parse") }
            if let h, !(1...10000).contains(h) { throw Fail("parse") }
            guard (w == nil) == (h == nil) else { throw Fail("parse") }
            let t = try checkText(alt)
            return { a, _ in .image(src: src, alt: t, width: w.map(Int.init), height: h.map(Int.init), action: a, file: nil) }
        case "button":
            guard let label = texts["label"] else { throw Fail("parse") }
            let style = try choice("style", ["primary", "secondary", "plain"])
            let t = try checkText(label)
            return { a, _ in .button(t, style: style, action: a!) }
        case "column", "row":
            let gap = try range("gap", 64), padding = try range("padding", 64)
            let align = try choice("align", ["start", "center", "end", "stretch"])
            return type == "column" ? { _, c in .column(gap: gap, padding: padding, align: align, children: c) }
                : { _, c in .row(gap: gap, padding: padding, align: align, children: c) }
        case "stack": let p = try range("padding", 64); return { _, c in .stack(padding: p, children: c) }
        case "card": let p = try range("padding", 64); return { a, c in .card(padding: p, action: a, children: c) }
        case "list": let g = try range("gap", 64); return { _, c in .list(gap: g, children: c) }
        case "spacer": let s = try range("size", 256); return { _, _ in .spacer(s) }
        case "divider": return { _, _ in .divider }
        default:
            let name = strs["name"] ?? ""
            guard DataSpec.isKey(name) else { throw Fail("parse") }
            let args = try self.args(rawArgs)
            return { a, _ in .custom(name: name, args: args, action: a) }
        }
    }

    private static func text(_ v: JSON) throws -> ScreenText {
        if case .string(let s) = v { return ScreenText(value: s, key: nil) }
        let b = try members(v, ["$config"])
        return ScreenText(value: "", key: try b["$config"]?.str() ?? "")
    }

    private static func checkText(_ t: ScreenText) throws -> ScreenText {
        if let key = t.key {
            guard DataSpec.isKey(key) else { throw Fail("binding") }
        } else {
            try checkString(t.value)
        }
        return t
    }

    private static func checkString(_ s: String) throws {
        guard s.utf8.count <= maxString else { throw Fail("limit") }
    }

    private static func action(_ v: JSON) throws -> ScreenAction {
        let m = try members(v, ["navigate", "openUrl", "call", "args"])
        let nav = try m["navigate"]?.str() ?? "", url = try m["openUrl"]?.str() ?? "", call = try m["call"]?.str() ?? ""
        guard [nav, url, call].filter({ !$0.isEmpty }).count == 1 else { throw Fail("action") }
        if m["args"] != nil, call.isEmpty { throw Fail("action") }
        if !nav.isEmpty, !isRoute(nav) { throw Fail("action") }
        if !url.isEmpty, !DataSpec.isKey(url) { throw Fail("binding") }
        if !call.isEmpty, !DataSpec.isKey(call) { throw Fail("action") }
        if !nav.isEmpty { return .navigate(nav) }
        if !url.isEmpty { return .openURL(key: url, url: "") }
        var rawArgs: [String: JSON]?
        if case .object(let o) = m["args"] { rawArgs = o }
        do { return .call(call, args: try args(rawArgs)) } catch { throw Fail("action") }
    }

    /// Up to 16 scalar args: strings, integers and booleans.
    private static func args(_ raw: [String: JSON]?) throws -> [String: ScreenArg] {
        guard let raw else { return [:] }
        guard raw.count <= maxArgs else { throw Fail("limit") }
        var out: [String: ScreenArg] = [:]
        for k in raw.keys.sorted() {
            guard DataSpec.isKey(k) else { throw Fail("parse") }
            switch raw[k]! {
            case .string(let s): try checkString(s); out[k] = .string(s)
            case .bool(let b): out[k] = .bool(b)
            case .int(let n): out[k] = .int(n)
            default: throw Fail("parse")
            }
        }
        return out
    }

    /// `^/[a-z0-9/_-]{0,127}$`
    private static func isRoute(_ s: String) -> Bool {
        let b = Array(s.utf8)
        return (1...128).contains(b.count) && b[0] == 0x2F
            && b.allSatisfy { (0x61...0x7A).contains($0) || (0x30...0x39).contains($0) || $0 == 0x2F || $0 == 0x5F || $0 == 0x2D }
    }

    /// An object with only `allowed` members; null members are dropped, as Go treats them as absent.
    private static func members(_ v: JSON, _ allowed: Set<String>) throws -> [String: JSON] {
        guard case .object(let o) = v, o.keys.allSatisfy(allowed.contains) else { throw Fail("parse") }
        return o.filter { if case .null = $0.value { return false }; return true }
    }

    /// Checks `s` against its revision: every text binding names a string config value, every openUrl a string
    /// value holding an https URL, every image a resource with an image content type. Returns the screen with texts,
    /// URLs and image files filled in; `file` maps a resource path to its local file.
    static func resolve(_ s: SignedScreen, config: [String: DataSpec.TypedValue], contentTypes: [String: String], file: (String) -> URL?) throws -> SignedScreen {
        func str(_ key: String) throws -> String {
            guard let v = config[key], v.type == "string", case .string(let s) = v.value else { throw Fail("binding") }
            return s
        }
        func text(_ t: ScreenText) throws -> ScreenText { try t.key.map { ScreenText(value: try str($0), key: $0) } ?? t }
        func act(_ a: ScreenAction?) throws -> ScreenAction? {
            guard case .openURL(let key, _) = a else { return a }
            let u = try str(key)
            guard isHTTPS(u) else { throw Fail("binding") }
            return .openURL(key: key, url: u)
        }
        func node(_ n: ScreenNode) throws -> ScreenNode {
            switch n {
            case let .text(t, style, tone, a): return .text(try text(t), style: style, tone: tone, action: try act(a))
            case let .image(src, alt, w, h, a, _):
                let t = try text(alt)
                guard contentTypes[src]?.hasPrefix("image/") == true else { throw Fail("path") }
                return .image(src: src, alt: t, width: w, height: h, action: try act(a), file: file(src))
            case let .button(t, style, a): return .button(try text(t), style: style, action: try act(a)!)
            case let .column(g, p, al, c): return .column(gap: g, padding: p, align: al, children: try c.map(node))
            case let .row(g, p, al, c): return .row(gap: g, padding: p, align: al, children: try c.map(node))
            case let .stack(p, c): return .stack(padding: p, children: try c.map(node))
            case let .card(p, a, c): return .card(padding: p, action: try act(a), children: try c.map(node))
            case let .list(g, c): return .list(gap: g, children: try c.map(node))
            case let .custom(name, args, a): return .custom(name: name, args: args, action: try act(a))
            case .spacer, .divider: return n
            }
        }
        return SignedScreen(id: s.id, catalog: s.catalog, root: try node(s.root))
    }

    /// An absolute https URL with a host and no user info. Stricter than Go's url.Parse on odd input (spaces, control
    /// characters, odd host characters), which only means a device refuses a few URLs the CLI let through.
    static func isHTTPS(_ u: String) -> Bool {
        guard u.lowercased().hasPrefix("https://"), !u.unicodeScalars.contains(where: { $0.value <= 0x20 || $0.value == 0x7F }) else { return false }
        let authority = String(u.dropFirst(8).prefix { $0 != "/" && $0 != "?" && $0 != "#" })
        var host = authority, port = ""
        if let c = authority.lastIndex(of: ":"), !authority.hasSuffix("]") {
            host = String(authority[..<c])
            port = String(authority[authority.index(after: c)...])
        }
        let hostChars = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: "-._[]:"))
        return !authority.isEmpty && !authority.contains("@") && !host.isEmpty
            && host.unicodeScalars.allSatisfy(hostChars.contains) && port.allSatisfy { $0.isASCII && $0.isNumber }
    }
}

extension SignedScreen {
    /// The resolved screen as JSON, for hosts that draw it outside Swift (the Flutter plugin). The shape is ui-v1's
    /// with every prop filled in: texts are plain strings, an image has `file`, and `openUrl` holds the URL (ui-v1,
    /// "Resolved form").
    public func json() -> Data {
        JSONWriter.write([("ui", 1), ("screen", id), ("catalog", catalog), ("root", Self.node(root))] as [(String, Any?)])
    }

    private static func args(_ a: [String: ScreenArg]) -> Any? {
        let pairs: [(String, Any?)] = a.keys.sorted().map { k in
            switch a[k]! {
            case .string(let s): return (k, s)
            case .int(let n): return (k, n)
            case .bool(let b): return (k, b)
            }
        }
        // JSONWriter writes an empty pair list as [], so an empty object is spelled out.
        return pairs.isEmpty ? JSON.object([:]) : pairs
    }

    private static func action(_ a: ScreenAction?) -> Any? {
        switch a {
        case nil: return nil
        case .navigate(let r): return [("navigate", r)] as [(String, Any?)]
        case .openURL(_, let url): return [("openUrl", url)] as [(String, Any?)]
        case let .call(name, a): return [("call", name), ("args", args(a))] as [(String, Any?)]
        }
    }

    private static func node(_ n: ScreenNode) -> Any? {
        func make(_ type: String, _ props: [(String, Any?)], _ action: ScreenAction? = nil, _ children: [ScreenNode]? = nil) -> Any? {
            let p: Any? = props.allSatisfy({ $0.1 == nil }) ? JSON.object([:]) : props
            return [("type", type), ("props", p), ("action", Self.action(action)), ("children", children.map { $0.map(node) })] as [(String, Any?)]
        }
        switch n {
        case let .text(t, style, tone, a): return make("text", [("value", t.value), ("style", style), ("tone", tone)], a)
        case let .image(_, alt, w, h, a, file):
            return make("image", [("file", file?.path), ("alt", alt.value), ("width", w), ("height", h)], a)
        case let .button(t, style, a): return make("button", [("label", t.value), ("style", style)], a)
        case let .column(g, p, al, c): return make("column", [("gap", g), ("padding", p), ("align", al)], nil, c)
        case let .row(g, p, al, c): return make("row", [("gap", g), ("padding", p), ("align", al)], nil, c)
        case let .stack(p, c): return make("stack", [("padding", p)], nil, c)
        case let .card(p, a, c): return make("card", [("padding", p)], a, c)
        case let .list(g, c): return make("list", [("gap", g)], nil, c)
        case .spacer(let s): return make("spacer", [("size", s)])
        case .divider: return make("divider", [])
        case let .custom(name, a, act): return make("custom", [("name", name), ("args", args(a))], act)
        }
    }
}
