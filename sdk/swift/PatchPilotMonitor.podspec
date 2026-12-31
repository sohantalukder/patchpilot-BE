# A local CocoaPods spec for the Swift monitor core, for apps that can't use SwiftPM (the React Native monitor SDK).
# Not published: an app's Podfile adds `pod 'PatchPilotMonitor', :path => '<path to sdk/swift>'`.
Pod::Spec.new do |s|
  s.name          = "PatchPilotMonitor"
  s.version       = "0.1.0"
  s.summary       = "Logs, errors and sessions from iOS apps to PatchPilot, redacted on the device."
  s.license       = { :type => "MIT", :file => "LICENSE" }
  s.authors       = "PatchPilot"
  s.homepage      = "https://github.com/sohantalukder/patchpilot"
  s.source        = { :git => "https://github.com/sohantalukder/patchpilot.git", :tag => "swift-monitor-sdk-v#{s.version}" }
  s.platforms     = { :ios => "16.0" }
  s.swift_version = "5.9"
  s.source_files  = "Sources/PatchPilotMonitor/**/*.swift"
  s.libraries     = "z"
end
