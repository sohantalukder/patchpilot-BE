import Foundation

/// A box painted over a screenshot, in image pixels. `kind` is one of monitor-v1's mask kinds.
public struct MonitorMask: Sendable, Equatable {
    public var x: Int, y: Int, w: Int, h: Int
    public var kind: String
    public init(x: Int, y: Int, w: Int, h: Int, kind: String) {
        self.x = x; self.y = y; self.w = w; self.h = h; self.kind = kind
    }
}

/// A masked screenshot: a JPEG at most 1,280 pixels on its longer side, and the boxes painted over it.
public struct MonitorScreenshot: Sendable {
    public var jpeg: Data
    public var width: Int, height: Int
    public var masks: [MonitorMask]
    public init(jpeg: Data, width: Int, height: Int, masks: [MonitorMask]) {
        self.jpeg = jpeg; self.width = width; self.height = height; self.masks = masks
    }
}

/// Platform glue that captures and masks the screen, at most `maxSide` pixels on its longer side. Nil when there is
/// nothing safe to send.
public protocol ScreenCapture: Sendable {
    func capture(maxSide: Int) -> MonitorScreenshot?
}

/// A screen capture that can also read the view tree (monitor-v1 "Error", `viewHierarchy`, since S6).
protocol ViewHierarchySource {
    func viewHierarchy() -> MJSON?
}

enum Screenshots {
    static let maxSide = 1_280
    static let maxBytes = 1 << 20
    static let kinds: Set<String> = ["text", "image", "input", "secure", "web", "video", "custom", "window"]

    /// The record's `screenshot` member, or nil when the image breaks a limit. Masks are clipped to the image.
    static func member(_ id: String, _ s: MonitorScreenshot) -> MJSON? {
        guard (1...maxSide).contains(s.width), (1...maxSide).contains(s.height), !s.jpeg.isEmpty, s.jpeg.count <= maxBytes else { return nil }
        let masks: [MJSON] = s.masks.filter { kinds.contains($0.kind) }.compactMap { m in
            let x = min(max(m.x, 0), s.width), y = min(max(m.y, 0), s.height)
            let w = min(m.x + m.w, s.width) - x, h = min(m.y + m.h, s.height) - y
            guard w >= 1, h >= 1 else { return nil }
            return .object(["x": .int(Int64(x)), "y": .int(Int64(y)), "w": .int(Int64(w)), "h": .int(Int64(h)), "kind": .string(m.kind)])
        }
        return .object(["id": .string(id), "width": .int(Int64(s.width)), "height": .int(Int64(s.height)), "masks": .array(Array(masks.prefix(256)))])
    }
}
