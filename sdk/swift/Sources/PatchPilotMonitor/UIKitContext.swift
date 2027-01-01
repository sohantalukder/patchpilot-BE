#if canImport(UIKit) && !os(watchOS)
import Foundation
import Network
import UIKit

/// What iOS tells about the device, read once at start (monitor-v1, "records", device).
func uikitDevice() -> [String: MonitorValue] {
    let screen = UIScreen.main
    var out: [String: MonitorValue] = [
        "screenWidth": .integer(Int64(screen.nativeBounds.width)), "screenHeight": .integer(Int64(screen.nativeBounds.height)),
        "screenDensity": .number(Double(screen.scale)), "processorCount": .integer(Int64(ProcessInfo.processInfo.activeProcessorCount)),
        "memoryTotalBytes": .integer(Int64(clamping: ProcessInfo.processInfo.physicalMemory)),
        "thermalState": .text(thermal(ProcessInfo.processInfo.thermalState)),
        "locale": .text(Locale.current.identifier), "timezone": .text(TimeZone.current.identifier),
    ]
    #if targetEnvironment(simulator)
    out["simulator"] = .flag(true)
    #else
    out["simulator"] = .flag(false)
    #endif
    if let build = sysctlString("kern.osversion") { out["osBuild"] = .text(build) }
    var uts = utsname()
    uname(&uts)
    out["kernelVersion"] = .text(withUnsafeBytes(of: &uts.release) { String(decoding: $0.prefix(while: { $0 != 0 }), as: UTF8.self) })
    return out
}

private func thermal(_ s: ProcessInfo.ThermalState) -> String {
    switch s {
    case .fair: return "fair"
    case .serious: return "serious"
    case .critical: return "critical"
    default: return "nominal"
    }
}

private func sysctlString(_ name: String) -> String? {
    var size = 0
    guard sysctlbyname(name, nil, &size, nil, 0) == 0, size > 0 else { return nil }
    var buf = [CChar](repeating: 0, count: size)
    guard sysctlbyname(name, &buf, &size, nil, 0) == 0 else { return nil }
    return String(cString: buf)
}

/// When this process started, from the kernel.
private func processStart() -> Int64? {
    var info = kinfo_proc()
    var size = MemoryLayout<kinfo_proc>.stride
    var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_PID, getpid()]
    guard sysctl(&mib, 4, &info, &size, nil, 0) == 0 else { return nil }
    let t = info.kp_proc.p_starttime
    return Int64(t.tv_sec) * 1000 + Int64(t.tv_usec) / 1000
}

/// The app's memory footprint, as iOS counts it against its limit.
private func footprint() -> Int64? {
    var info = task_vm_info_data_t()
    var count = mach_msg_type_number_t(MemoryLayout<task_vm_info_data_t>.size / MemoryLayout<natural_t>.size)
    let kr = withUnsafeMutablePointer(to: &info) {
        $0.withMemoryRebound(to: integer_t.self, capacity: Int(count)) { task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), $0, &count) }
    }
    return kr == KERN_SUCCESS ? Int64(info.phys_footprint) : nil
}

/// An error's context groups (monitor-v1, "Contexts"). UIKit's trait and accessibility values are read only on the
/// main thread; from another thread those members are left out.
func uikitContexts(_ accessibility: Bool) -> [String: [String: MonitorValue]] {
    let info = Bundle.main.infoDictionary ?? [:]
    var app: [String: MonitorValue] = [:]
    if let name = (info["CFBundleDisplayName"] ?? info["CFBundleName"]) as? String { app["name"] = .text(name) }
    if let id = Bundle.main.bundleIdentifier { app["identifier"] = .text(id) }
    if let start = processStart() { app["startTime"] = .integer(start) }
    if let used = footprint() { app["memoryUsedBytes"] = .integer(used) }
    let format = DateFormatter.dateFormat(fromTemplate: "j", options: 0, locale: .current) ?? ""
    var out: [String: [String: MonitorValue]] = [
        "app": app,
        "culture": ["locale": .text(Locale.current.identifier), "timezone": .text(TimeZone.current.identifier),
                    "calendar": .text("\(Calendar.current.identifier)"), "is24Hour": .flag(!format.contains("a"))],
    ]
    guard Thread.isMainThread else { return out }
    out["os"] = ["theme": .text(UIScreen.main.traitCollection.userInterfaceStyle == .dark ? "dark" : "light")]
    if accessibility {
        let base = UIFont.preferredFont(forTextStyle: .body, compatibleWith: UITraitCollection(preferredContentSizeCategory: .large)).pointSize
        let now = UIFont.preferredFont(forTextStyle: .body).pointSize
        out["accessibility"] = [
            "fontScale": .number((Double(now / base) * 100).rounded() / 100), "boldText": .flag(UIAccessibility.isBoldTextEnabled),
            "reduceMotion": .flag(UIAccessibility.isReduceMotionEnabled), "highContrast": .flag(UIAccessibility.isDarkerSystemColorsEnabled),
            "invertColors": .flag(UIAccessibility.isInvertColorsEnabled), "screenReader": .flag(UIAccessibility.isVoiceOverRunning),
        ]
    }
    return out
}

/// An error's state that iOS can tell (monitor-v1, "Error", state). Battery only when the app already monitors it.
func uikitState() -> [String: MonitorValue] {
    var out: [String: MonitorValue] = [:]
    if #available(iOS 13.0, *) { out["memoryFreeBytes"] = .integer(Int64(os_proc_available_memory())) }
    let device = UIDevice.current
    if device.isBatteryMonitoringEnabled, device.batteryLevel >= 0 {
        out["battery"] = .integer(Int64((device.batteryLevel * 100).rounded()))
        out["charging"] = .flag(device.batteryState == .charging || device.batteryState == .full)
    }
    switch device.orientation {
    case .landscapeLeft, .landscapeRight: out["orientation"] = .text("landscape")
    case .portrait, .portraitUpsideDown: out["orientation"] = .text("portrait")
    default: break
    }
    return out
}

/// Turns orientation changes and serious thermal states into steps.
func watchUIKitDevice(_ event: @escaping @Sendable (String, String, String, String?) -> Void) {
    watchNetwork { event("network", "state", $0, nil) }
    let center = NotificationCenter.default
    UIDevice.current.beginGeneratingDeviceOrientationNotifications()
    var last = UIDevice.current.orientation.isLandscape
    center.addObserver(forName: UIDevice.orientationDidChangeNotification, object: nil, queue: .main) { _ in
        let o = UIDevice.current.orientation
        guard o.isLandscape || o.isPortrait, o.isLandscape != last else { return }
        last = o.isLandscape
        event("orientation", "orientation", o.isLandscape ? "landscape" : "portrait", nil)
    }
    center.addObserver(forName: ProcessInfo.thermalStateDidChangeNotification, object: nil, queue: nil) { _ in
        let s = ProcessInfo.processInfo.thermalState
        if s == .serious || s == .critical { event("device", "event", "thermalWarning", "warning") }
    }
}

/// The path monitor behind `network` steps (since S6); kept for the process's life.
nonisolated(unsafe) private var pathMonitor: NWPathMonitor?

/// A `network` step each time the connection changes kind: wifi, cellular, other or none.
private func watchNetwork(_ changed: @escaping @Sendable (String) -> Void) {
    let monitor = NWPathMonitor()
    nonisolated(unsafe) var last: String?
    monitor.pathUpdateHandler = { path in
        let kind: String
        if path.status != .satisfied { kind = "none" }
        else if path.usesInterfaceType(.wifi) { kind = "wifi" }
        else if path.usesInterfaceType(.cellular) { kind = "cellular" }
        else { kind = "other" }
        guard kind != last else { return }
        last = kind
        changed(kind)
    }
    monitor.start(queue: DispatchQueue(label: "patchpilot-monitor-network"))
    pathMonitor = monitor
}
#endif
