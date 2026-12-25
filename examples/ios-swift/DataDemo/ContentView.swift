import PatchPilotData
import SwiftUI
import UIKit

struct ContentView: View {
    private let data = PatchPilotData.shared
    /// The last refresh outcome; changing it redraws the screen with the SDK's current values.
    @State private var status = "Not refreshed yet"
    @State private var refreshing = false

    var body: some View {
        let colorHex = data.string("banner.color") ?? "#9E9E9E"
        let banner = Color(hex: colorHex) ?? .gray
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                Text(data.string("home.title") ?? "Welcome").font(.largeTitle.bold())
                Text("Revision: \(data.revisionId ?? "embedded defaults")").font(.caption)
                if data.bool("banner.enabled") == true {
                    Text("Banner \(colorHex)")
                        .font(.headline)
                        .foregroundStyle(UIColor(banner).isLight ? .black : .white)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding()
                        .background(banner, in: RoundedRectangle(cornerRadius: 8))
                } else {
                    Text("Banner off").font(.headline)
                }
                Text("Items: \(data.int("maxItems") ?? 0)   Ratio: \(data.double("ratio") ?? 0, specifier: "%.2f")")
                Text("Theme: \(data.json("theme").map { String(decoding: $0, as: UTF8.self) } ?? "none")").font(.body.monospaced())
                Text("Checkout v2: " + (data.flag("checkout.v2").map { "variant \($0.variant)" } ?? "no flag (defaults)"))
                    .font(.headline)
                if let url = data.resource("img/promo.png"), let image = UIImage(contentsOfFile: url.path) {
                    Image(uiImage: image).resizable().scaledToFit().accessibilityLabel("Promo image")
                } else {
                    Text("No promo image")
                }
                Text("Catalog: \(data.resource("catalog.json").flatMap { try? String(contentsOf: $0, encoding: .utf8) } ?? "none")")
                    .font(.body.monospaced())
                Text("Last refresh: \(status)").font(.caption)
                Button(action: refresh) {
                    Text(refreshing ? "Refreshing…" : "Refresh").frame(maxWidth: .infinity, minHeight: 44)
                }
                .buttonStyle(.borderedProminent)
                .disabled(refreshing)
            }
            .padding()
        }
        // PATCHPILOT_DEMO_REFRESH=1 in the launch environment runs Refresh once at launch, for scripted runs:
        // the iOS simulator has no tap command.
        .task { if ProcessInfo.processInfo.environment["PATCHPILOT_DEMO_REFRESH"] != nil { refresh() } }
    }

    private func refresh() {
        refreshing = true
        Task {
            let r = await data.refresh()
            status = [r.status, r.error].compactMap { $0 }.joined(separator: " ")
            refreshing = false
        }
    }
}

extension Color {
    /// #RRGGBB, or nil.
    init?(hex: String) {
        guard hex.count == 7, hex.hasPrefix("#"), let v = UInt32(hex.dropFirst(), radix: 16) else { return nil }
        self.init(red: Double(v >> 16 & 0xFF) / 255, green: Double(v >> 8 & 0xFF) / 255, blue: Double(v & 0xFF) / 255)
    }
}

extension UIColor {
    var isLight: Bool {
        var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0
        getRed(&r, green: &g, blue: &b, alpha: nil)
        return 0.2126 * r + 0.7152 * g + 0.0722 * b > 0.6
    }
}
