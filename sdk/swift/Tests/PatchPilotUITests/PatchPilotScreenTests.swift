import PatchPilotData
import SwiftUI
import XCTest
@testable import PatchPilotUI

/// SwiftUI has no public view inspection, so these check the fallback rule and that every component draws.
@MainActor
final class PatchPilotScreenTests: XCTestCase {
    let screen = SignedScreen(id: "home", catalog: 1, root: .column(gap: 12, padding: 16, align: "stretch", children: [
        .text(ScreenText(value: "Weekend menu", key: nil), style: "title", tone: "default", action: nil),
        .text(ScreenText(value: "Free delivery", key: "promo.subtitle"), style: "body", tone: "muted", action: .navigate("/menu")),
        .image(src: "images/brunch.svg", alt: ScreenText(value: "A brunch table", key: nil), width: 16, height: 9, action: nil, file: nil),
        .row(gap: 8, padding: 0, align: "center", children: [
            .button(ScreenText(value: "Order now", key: nil), style: "primary", action: .navigate("/menu/brunch")),
            .button(ScreenText(value: "Terms", key: nil), style: "plain", action: .openURL(key: "promo.terms_url", url: "https://example.com/terms")),
        ]),
        .divider, .spacer(8),
        .card(padding: 12, action: .call("addToCart", args: ["sku": .string("brunch-box")]), children: [
            .text(ScreenText(value: "Brunch box", key: nil), style: "body", tone: "default", action: nil),
        ]),
        .list(gap: 4, children: [.custom(name: "loyaltyBadge", args: ["tier": .string("gold")], action: nil)]),
        .stack(padding: 0, children: []),
    ]))

    func testUnregisteredCustomComponentsFallBack() {
        XCTAssertFalse(Render.customsRegistered(screen.root, []))
        XCTAssertTrue(Render.customsRegistered(screen.root, ["loyaltyBadge"]))
        XCTAssertTrue(Render.customsRegistered(.divider, []))
    }

    func testEveryComponentDraws() throws {
        let badge: CustomComponent = { args, _, _ in AnyView(Text("Tier \(args["tier"].map { "\($0)" } ?? "")")) }
        let view = PatchPilotScreen(screen, custom: ["loyaltyBadge": badge], onAction: { _ in }) { Text("built-in") }
            .frame(width: 390, height: 844)
        let image = ImageRenderer(content: view).cgImage
        XCTAssertNotNil(image)
    }

    func testThemeMapping() {
        XCTAssertEqual(Render.font("title"), .title2)
        XCTAssertEqual(Render.font("unknown"), .body)
        XCTAssertEqual(Render.horizontal("end"), .trailing)
        XCTAssertEqual(Render.vertical("center"), .center)
    }
}
