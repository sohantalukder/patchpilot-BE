import Shared
import SwiftUI
import UIKit

struct ContentView: View {
    let demo: DemoData
    @State private var state: DemoState
    @State private var status = "Not refreshed yet"
    @State private var refreshing = false

    init(demo: DemoData) {
        self.demo = demo
        _state = State(initialValue: demo.state())
    }

    var body: some View {
        let banner = Color(hex: state.bannerColor) ?? .gray
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                UpdateBanner(demo: demo)
                Text(state.title).font(.largeTitle.bold())
                Text("Revision: \(state.revision)").font(.caption)
                if state.bannerEnabled {
                    Text("Banner \(state.bannerColor)")
                        .font(.headline)
                        .foregroundStyle(UIColor(banner).isLight ? .black : .white)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding()
                        .background(banner, in: RoundedRectangle(cornerRadius: 8))
                } else {
                    Text("Banner off").font(.headline)
                }
                Text("Items: \(state.maxItems)   Ratio: \(state.ratio, specifier: "%.2f")")
                Text("Theme: \(state.theme)").font(.body.monospaced())
                Text("Checkout v2: \(state.checkout)").font(.headline)
                if let path = state.promoPath, let image = UIImage(contentsOfFile: path) {
                    Image(uiImage: image).resizable().scaledToFit().accessibilityLabel("Promo image")
                } else {
                    Text("No promo image")
                }
                Text("Catalog: \(state.catalogPath.flatMap { try? String(contentsOfFile: $0, encoding: .utf8) } ?? "none")")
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
            status = (try? await demo.refresh()) ?? "error"
            state = demo.state()
            refreshing = false
        }
    }
}

/// The store banner, from the shared module's `storeVersion()`.
struct UpdateBanner: View {
    let demo: DemoData
    @State private var latest: String?
    @State private var note = "Opens the App Store page. The simulator can't load store pages, so it may close at once."

    var body: some View {
        // A VStack, not a Group: an empty Group is no view, and its .task would never run.
        VStack {
            if let latest {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Update available: version \(latest)").font(.headline)
                    Text(note).font(.footnote)
                    Button(action: open) { Text("Open App Store").frame(maxWidth: .infinity, minHeight: 44) }
                        .buttonStyle(.borderedProminent)
                }
                .padding()
                .background(Color.accentColor.opacity(0.12), in: RoundedRectangle(cornerRadius: 12))
            }
        }
        .task { latest = try? await demo.storeVersion() }
    }

    private func open() {
        let scene = UIApplication.shared.connectedScenes.first as? UIWindowScene
        guard let root = scene?.keyWindow?.rootViewController, DemoDataIosKt.openStore(demo: demo, from: root) else {
            note = "This build has no App Store ID to open."
            return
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
