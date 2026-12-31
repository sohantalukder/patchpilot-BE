import Foundation

/// A frame for an error, taken `msBefore` milliseconds before it.
public struct CapturedFrame: Sendable {
    public var msBefore: Int64
    public var image: MonitorScreenshot
    public init(msBefore: Int64, image: MonitorScreenshot) { self.msBefore = msBefore; self.image = image }
}

/// The frames of the last 30 seconds (monitor-v1, "Frames"), in memory only: a frame identical to the one before it
/// is skipped, at most `max` kept.
final class FrameRing: @unchecked Sendable {
    static let max = 30, windowMs: Int64 = 30_000, maxSide = 480, maxBytes = 2 << 20

    private let clock: () -> Int64
    private let lock = NSLock()
    private var frames: [(Int64, MonitorScreenshot)] = []

    init(clock: @escaping () -> Int64) { self.clock = clock }

    func add(_ f: MonitorScreenshot) {
        lock.lock(); defer { lock.unlock() }
        if frames.last?.1.jpeg == f.jpeg { return }
        frames.append((clock(), f))
        trim(clock())
    }

    /// The frames of the last 30 seconds, oldest first; the ring is emptied.
    func take() -> [CapturedFrame] {
        lock.lock(); defer { lock.unlock() }
        let now = clock()
        trim(now)
        defer { frames = [] }
        return frames.map { CapturedFrame(msBefore: now - $0.0, image: $0.1) }
    }

    func clear() {
        lock.lock(); defer { lock.unlock() }
        frames = []
    }

    private func trim(_ now: Int64) {
        while let first = frames.first, now - first.0 > FrameRing.windowMs || frames.count > FrameRing.max { frames.removeFirst() }
    }

    /// The record's `frames` member and the bundle to upload, or nil with nothing to send. Frames over a limit are
    /// left out, and the oldest go until the bundle fits.
    static func member(_ id: String, _ given: [CapturedFrame]) -> (MJSON, Data)? {
        var seen = Set<Int64>()
        var list = given.filter { (0...windowMs).contains($0.msBefore) && (1...maxSide).contains($0.image.width) && (1...maxSide).contains($0.image.height) && !$0.image.jpeg.isEmpty }
            .sorted { $0.msBefore > $1.msBefore }.filter { seen.insert($0.msBefore).inserted }.suffix(max).map { $0 }
        while !list.isEmpty && list.reduce(0, { $0 + 4 + $1.image.jpeg.count }) > maxBytes { list.removeFirst() }
        guard !list.isEmpty else { return nil }
        var bundle = Data()
        for f in list {
            let n = UInt32(f.image.jpeg.count).bigEndian
            withUnsafeBytes(of: n) { bundle.append(contentsOf: $0) }
            bundle.append(f.image.jpeg)
        }
        let items: [MJSON] = list.map { .object(["t": .int($0.msBefore), "width": .int(Int64($0.image.width)), "height": .int(Int64($0.image.height))]) }
        return (.object(["id": .string(id), "items": .array(items)]), bundle)
    }
}
