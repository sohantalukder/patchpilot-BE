#if canImport(UIKit) && !os(watchOS)
import AVFoundation
import UIKit
import WebKit

/// Views passed to `mask` or `unmask`, by identity, without keeping them alive.
nonisolated(unsafe) private let overrides = NSMapTable<UIView, NSNumber>.weakToStrongObjects()
private let overridesLock = NSLock()

extension PatchPilotMonitor {
    /// Masks `view` whole in screenshots, whatever it draws.
    @MainActor public static func mask(_ view: UIView) { setOverride(view, true) }

    /// Lifts the default masking of text, inputs and images for `view` and what it contains. Secure fields, web
    /// views and video stay masked.
    @MainActor public static func unmask(_ view: UIView) { setOverride(view, false) }

    private static func setOverride(_ view: UIView, _ masked: Bool) {
        overridesLock.lock()
        overrides.setObject(NSNumber(value: masked), forKey: view)
        overridesLock.unlock()
    }

    /// Turns an image a wrapper captured and masked itself (Flutter's PNG) into the core's form: a JPEG at most
    /// 1,280 pixels on its longer side, with its masks scaled to match. Nil when the bytes aren't an image.
    public static func screenshot(of image: Data, masks: [MonitorMask], maxSide: Int = 1_280) -> MonitorScreenshot? {
        guard let img = UIImage(data: image) else { return nil }
        return UIKitScreens.encode(img, masks, maxSide: maxSide)
    }
}

/// Native screen capture (monitor-v1, "Screenshots"): the key window's hierarchy drawn on the main thread, masks
/// found from the view tree before and after drawing. Different masks or a main thread busy past 500 ms give no
/// screenshot.
struct UIKitScreens: ScreenCapture, ViewHierarchySource {
    private static let maskColor = UIColor(red: 0x2B / 255.0, green: 0x30 / 255.0, blue: 0x36 / 255.0, alpha: 1)

    /// React Native draws text in its own views, not UILabel.
    private static let rnText: Set<String> = ["RCTTextView", "RCTParagraphComponentView", "RCTParagraphTextView"]

    func capture(maxSide: Int) -> MonitorScreenshot? {
        if Thread.isMainThread { return MainActor.assumeIsolated { Self.captureOnMain(maxSide) } }
        let done = DispatchSemaphore(value: 0)
        nonisolated(unsafe) var out: MonitorScreenshot?
        DispatchQueue.main.async {
            out = MainActor.assumeIsolated { Self.captureOnMain(maxSide) }
            done.signal()
        }
        return done.wait(timeout: .now() + 0.5) == .success ? out : nil
    }

    /// The key window's view tree (since S6): each view's class, accessibility identifier, frame in points and
    /// visibility, at most 1,000 views and 30 levels, never text.
    func viewHierarchy() -> MJSON? {
        if Thread.isMainThread { return MainActor.assumeIsolated { Self.treeOnMain() } }
        let done = DispatchSemaphore(value: 0)
        nonisolated(unsafe) var out: MJSON?
        DispatchQueue.main.async {
            out = MainActor.assumeIsolated { Self.treeOnMain() }
            done.signal()
        }
        return done.wait(timeout: .now() + 0.5) == .success ? out : nil
    }

    @MainActor
    private static func treeOnMain() -> MJSON? {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        guard let window = scenes.flatMap(\.windows).first(where: \.isKeyWindow) else { return nil }
        var count = 0
        return node(window, in: window, depth: 1, count: &count)
    }

    @MainActor
    private static func node(_ v: UIView, in window: UIWindow, depth: Int, count: inout Int) -> MJSON? {
        guard count < 1_000 else { return nil }
        count += 1
        let f = v.convert(v.bounds, to: window)
        var m: [String: MJSON] = ["class": .string(String(describing: type(of: v))), "x": .double(f.minX), "y": .double(f.minY),
                                  "width": .double(f.width), "height": .double(f.height), "visible": .bool(!v.isHidden && v.alpha > 0)]
        if let id = v.accessibilityIdentifier, !id.isEmpty { m["identifier"] = .string(Text.clean(id, 256)) }
        if depth < 30 {
            let children = v.subviews.compactMap { node($0, in: window, depth: depth + 1, count: &count) }
            if !children.isEmpty { m["children"] = .array(children) }
        }
        return .object(m)
    }

    @MainActor
    private static func captureOnMain(_ maxSide: Int) -> MonitorScreenshot? {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        guard let window = scenes.flatMap(\.windows).first(where: \.isKeyWindow), window.bounds.width > 0 else { return nil }
        let before = masks(window)
        let scale = min(window.screen.scale, CGFloat(maxSide) / max(window.bounds.width, window.bounds.height))
        let format = UIGraphicsImageRendererFormat()
        format.scale = scale
        format.opaque = true
        var drawn = false
        let image = UIGraphicsImageRenderer(bounds: window.bounds, format: format).image { ctx in
            drawn = window.drawHierarchy(in: window.bounds, afterScreenUpdates: false)
            maskColor.setFill()
            for m in before { ctx.fill(CGRect(x: m.x, y: m.y, width: m.w, height: m.h)) }
        }
        guard drawn, masks(window) == before else { return nil }
        let px = before.map { MonitorMask(x: Int(CGFloat($0.x) * scale), y: Int(CGFloat($0.y) * scale),
                                          w: max(1, Int(CGFloat($0.w) * scale)), h: max(1, Int(CGFloat($0.h) * scale)), kind: $0.kind) }
        guard let jpeg = image.jpegData(compressionQuality: quality(maxSide)), let cg = image.cgImage else { return nil }
        return MonitorScreenshot(jpeg: jpeg, width: cg.width, height: cg.height, masks: px)
    }

    /// JPEG quality: 0.7 for a screenshot, 0.5 for a frame.
    private static func quality(_ maxSide: Int) -> CGFloat { maxSide <= FrameRing.maxSide ? 0.5 : 0.7 }

    /// Paints `masks` (image pixels) over `image`, scales it to at most `maxSide` pixels and encodes it as JPEG.
    static func encode(_ image: UIImage, _ masks: [MonitorMask], maxSide: Int) -> MonitorScreenshot? {
        guard let cg = image.cgImage, cg.width > 0, cg.height > 0 else { return nil }
        let scale = min(1, CGFloat(maxSide) / CGFloat(max(cg.width, cg.height)))
        let size = CGSize(width: max(1, Int(CGFloat(cg.width) * scale)), height: max(1, Int(CGFloat(cg.height) * scale)))
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        format.opaque = true
        let scaled = masks.map { MonitorMask(x: Int(CGFloat($0.x) * scale), y: Int(CGFloat($0.y) * scale),
                                             w: max(1, Int(CGFloat($0.w) * scale)), h: max(1, Int(CGFloat($0.h) * scale)), kind: $0.kind) }
        let out = UIGraphicsImageRenderer(size: size, format: format).image { ctx in
            UIImage(cgImage: cg).draw(in: CGRect(origin: .zero, size: size))
            maskColor.setFill()
            for m in scaled { ctx.fill(CGRect(x: m.x, y: m.y, width: m.w, height: m.h)) }
        }
        guard let jpeg = out.jpegData(compressionQuality: quality(maxSide)) else { return nil }
        return MonitorScreenshot(jpeg: jpeg, width: Int(size.width), height: Int(size.height), masks: scaled)
    }

    /// The boxes to paint over, in window points, from the view tree under `window`.
    @MainActor
    static func masks(_ window: UIWindow) -> [MonitorMask] {
        var out: [MonitorMask] = []
        walk(window, window, unmasked: false, &out)
        return out
    }

    @MainActor
    private static func walk(_ v: UIView, _ window: UIWindow, unmasked: Bool, _ out: inout [MonitorMask]) {
        guard !v.isHidden, v.alpha > 0, v.bounds.width > 0, v.bounds.height > 0 else { return }
        overridesLock.lock()
        let override = overrides.object(forKey: v)?.boolValue
        overridesLock.unlock()
        let kind = override == true ? "custom" : kindOf(v)
        let always = kind == "custom" || kind == "secure" || kind == "web" || kind == "video"
        if let kind, always || !(unmasked || override == false) {
            let r = v.convert(v.bounds, to: window).intersection(window.bounds)
            if !r.isNull, r.width >= 1, r.height >= 1 {
                out.append(MonitorMask(x: Int(r.minX), y: Int(r.minY), w: Int(r.width.rounded(.up)), h: Int(r.height.rounded(.up)), kind: kind))
            }
            return
        }
        for child in v.subviews { walk(child, window, unmasked: unmasked || override == false, &out) }
    }

    @MainActor
    private static func kindOf(_ v: UIView) -> String? {
        switch v {
        case is WKWebView: return "web"
        case let f as UITextField: return f.isSecureTextEntry ? "secure" : "input"
        case is UITextView: return "input"
        case is UILabel: return "text"
        case is UIImageView: return "image"
        default:
            if v.layer is AVPlayerLayer || v.layer is AVCaptureVideoPreviewLayer
                || v.layer.sublayers?.contains(where: { $0 is AVPlayerLayer || $0 is AVCaptureVideoPreviewLayer }) == true {
                return "video"
            }
            return rnText.contains(String(describing: type(of: v))) ? "text" : nil
        }
    }
}
#endif
