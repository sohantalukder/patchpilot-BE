#if canImport(UIKit) && !os(watchOS)
import QuartzCore
import UIKit

/// Mobile vitals on iOS (ADR-0050): the cold start from the process start to the first frame after the app becomes
/// active, and the frames drawn while the app is active, counted from a `CADisplayLink`: slow over 1.5 frame
/// intervals, frozen over 700 ms. Prewarmed launches (iOS 15 and later) aren't timed, and there are no warm starts.
@MainActor
final class UIKitVitals: NSObject {
    static let shared = UIKitVitals()

    private var link: CADisplayLink?
    private var last: CFTimeInterval = 0
    private var counts: (total: Int64, slow: Int64, frozen: Int64) = (0, 0, 0)
    private var countFrames = false
    private var startPending = false

    func start(countFrames: Bool) {
        self.countFrames = countFrames
        startPending = ProcessInfo.processInfo.environment["ActivePrewarm"] != "1" && Self.processAge() < Double(Tracer.maxStartMs) / 1000
        let center = NotificationCenter.default
        center.addObserver(self, selector: #selector(active), name: UIApplication.didBecomeActiveNotification, object: nil)
        center.addObserver(self, selector: #selector(background), name: UIApplication.didEnterBackgroundNotification, object: nil)
        if UIApplication.shared.applicationState == .active { active() }
    }

    @objc private func active() {
        guard link == nil, countFrames || startPending else { return }
        let l = CADisplayLink(target: self, selector: #selector(tick(_:)))
        l.add(to: .main, forMode: .common)
        link = l
        last = 0
    }

    @objc private func background() {
        flush()
        link?.invalidate()
        link = nil
    }

    @objc private func tick(_ l: CADisplayLink) {
        if startPending {
            startPending = false
            let now = Int64(Date().timeIntervalSince1970 * 1000)
            let age = Int64(Self.processAge() * 1000)
            PatchPilotMonitor.recordAppStart(cold: true, startMs: now - age, durationMs: age)
            if !countFrames {
                link?.invalidate()
                link = nil
                return
            }
        }
        defer { last = l.timestamp }
        guard last > 0 else { return }
        let took = l.timestamp - last
        let interval = l.targetTimestamp - l.timestamp
        counts.total += 1
        if interval > 0, took > 1.5 * interval { counts.slow += 1 }
        if took > 0.7 { counts.frozen += 1 }
        if counts.total >= 60 { flush() }
    }

    private func flush() {
        guard counts.total > 0 else { return }
        PatchPilotMonitor.recordFrames(total: counts.total, slow: counts.slow, frozen: counts.frozen)
        counts = (0, 0, 0)
    }

    /// Seconds since the process started, from the kernel's start time, or a large number when it can't be read.
    private static func processAge() -> Double {
        var info = kinfo_proc()
        var size = MemoryLayout<kinfo_proc>.stride
        var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_PID, getpid()]
        guard sysctl(&mib, u_int(mib.count), &info, &size, nil, 0) == 0 else { return .greatestFiniteMagnitude }
        let started = info.kp_proc.p_starttime
        let start = Double(started.tv_sec) + Double(started.tv_usec) / 1_000_000
        return Date().timeIntervalSince1970 - start
    }
}
#endif
