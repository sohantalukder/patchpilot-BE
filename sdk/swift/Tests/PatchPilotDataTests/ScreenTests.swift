import Foundation
import XCTest
@testable import PatchPilotData

/// The shared ui-v1 vectors (docs/spec/vectors/ui-v1.json), as runScreenVector in internal/signing/ui_test.go.
final class ScreenTests: XCTestCase {
    func vectors() throws -> (Int, [[String: JSON]]) {
        let data = try Data(contentsOf: VectorTests.specDir.appendingPathComponent("ui-v1.json"))
        let f = try JSONReader.parse(data, maxDepth: 64).fields(["description", "supportedCatalog", "vectors"])
        return (Int(try f["supportedCatalog"].need().int()), try f["vectors"].need().list().map { try $0.fields(["name", "document", "config", "resources", "expect"]) })
    }

    func run(_ v: [String: JSON], catalog: Int) throws -> SignedScreen {
        let s = try Screens.parse(Data(try v["document"].need().str().utf8), catalog: catalog)
        guard case .object(let rawConfig) = try v["config"].need(), case .object(let rawTypes) = try v["resources"].need() else { throw Fail("parse") }
        var config: [String: DataSpec.TypedValue] = [:]
        for (k, x) in rawConfig { config[k] = try DataSpec.typedValue(x, raws: [:], at: []) }
        let types = try rawTypes.mapValues { try $0.str() }
        return try Screens.resolve(s, config: config, contentTypes: types) { URL(fileURLWithPath: "/files/\($0)") }
    }

    func testVectors() throws {
        let (catalog, vs) = try vectors()
        XCTAssertEqual(vs.count, 59)
        for v in vs {
            let got: String
            do { _ = try run(v, catalog: catalog); got = "ok" } catch let f as Fail { got = f.code }
            let want = try v["expect"].need().str(), name = try v["name"].need().str()
            XCTAssertEqual(got, want, name)
        }
    }

    func testResolvedScreenHoldsWhatTheRendererDraws() throws {
        let (catalog, vs) = try vectors()
        let s = try run(vs[0], catalog: catalog)
        guard case let .column(gap, _, align, children) = s.root else { return XCTFail("root") }
        XCTAssertEqual(gap, 12)
        XCTAssertEqual(align, "start")
        XCTAssertEqual(children[1], .text(ScreenText(value: "Free delivery on orders over $20", key: "promo.subtitle"), style: "body", tone: "muted", action: nil))
        guard case let .image(_, _, _, _, _, file) = children[2], case let .row(_, _, _, buttons) = children[3],
              case let .button(_, _, terms) = buttons[1], case let .card(_, cart, _) = children[6] else { return XCTFail("tree") }
        XCTAssertEqual(file?.path, "/files/images/brunch.png")
        XCTAssertEqual(terms, .openURL(key: "promo.terms_url", url: "https://example.com/terms"))
        XCTAssertEqual(cart, .call("addToCart", args: ["sku": .string("brunch-box"), "qty": .int(1), "gift": .bool(false)]))
    }

    /// The first vector, resolved with files under /files, must match the fixture the Kotlin SDK checks too.
    func testResolvedJSONForBridges() throws {
        let (catalog, vs) = try vectors()
        let want = try String(contentsOf: VectorTests.specDir.appendingPathComponent("ui-v1-resolved.json"), encoding: .utf8)
        XCTAssertEqual(String(decoding: try run(vs[0], catalog: catalog).json(), as: UTF8.self), want.trimmingCharacters(in: .newlines))
    }

    func testHTTPSURLs() {
        for u in ["https://example.com", "HTTPS://example.com/a?b#c", "https://example.com:8443/x", "https://[::1]/"] { XCTAssertTrue(Screens.isHTTPS(u), u) }
        for u in ["http://example.com", "https://", "https://user@example.com", "https:///x", "https://exa mple.com", "https://example.com:80a", "javascript:alert(1)"] {
            XCTAssertFalse(Screens.isHTTPS(u), u)
        }
    }
}
