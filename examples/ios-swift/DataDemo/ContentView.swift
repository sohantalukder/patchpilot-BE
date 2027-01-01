import PatchPilotData
import PatchPilotStore
import PatchPilotUI
import SwiftUI
import UIKit

struct ContentView: View {
    private let data = PatchPilotData.shared
    /// The last refresh outcome; changing it redraws the screen with the SDK's current values.
    @State private var status = "Not refreshed yet"
    @State private var refreshing = false
    /// The last action a tap on the signed screen handed to the app.
    @State private var screenAction = "none"

    var body: some View {
        let colorHex = data.string("banner.color") ?? "#9E9E9E"
        let banner = Color(hex: colorHex) ?? .gray
        ScrollViewReader { proxy in
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                UpdateBanner()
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
                // The signed UI screen ui/promo.json (ADR-0035). Taps only show their action here; a real app would
                // route navigate, open openURL and run its call handlers.
                PatchPilotScreen(data.screen("promo"), onAction: { screenAction = "\($0)" }) {
                    Text("Signed screen: built-in fallback (\(data.screenFailure("promo") ?? ""))").font(.caption)
                }
                Text("Last screen action: \(screenAction)").font(.caption).id("screen")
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
        // PATCHPILOT_DEMO_SCROLL=1 scrolls to the signed screen after each refresh, for the same scripted runs.
        .onChange(of: status) { _ in
            if ProcessInfo.processInfo.environment["PATCHPILOT_DEMO_SCROLL"] != nil { proxy.scrollTo("screen", anchor: .bottom) }
        }
        }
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

/// The store banner: shown when PatchPilot knows a newer App Store build than this one.
struct UpdateBanner: View {
    private let store = PatchPilotStore()
    @State private var latest: String?
    @State private var note: String?
    @State private var failure: String?

    var body: some View {
        // A VStack, not a Group: an empty Group is no view, and its .task would never run.
        VStack {
            if let latest {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Update available: version \(latest)").font(.headline)
                    Text(note ?? "Opens the App Store page. The simulator can't load store pages, so it may close at once.")
                        .font(.footnote)
                    Button(action: open) { Text("Open App Store").frame(maxWidth: .infinity, minHeight: 44) }
                        .buttonStyle(.borderedProminent)
                }
                .padding()
                .background(Color.accentColor.opacity(0.12), in: RoundedRectangle(cornerRadius: 12))
            } else if let failure {
                Text("Store check failed: \(failure)").font(.footnote)
            }
        }
        .task {
            do { latest = try await store.check()?.latestVersion } catch { failure = "\(error)" }
            // PATCHPILOT_DEMO_OPEN_STORE=1 taps the button once at launch, for scripted simulator runs.
            if latest != nil, ProcessInfo.processInfo.environment["PATCHPILOT_DEMO_OPEN_STORE"] != nil { open() }
        }
    }

    private func open() {
        let scene = UIApplication.shared.connectedScenes.first as? UIWindowScene
        guard let root = scene?.keyWindow?.rootViewController, store.openStore(from: root) else {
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
