# A local CocoaPods spec for the Swift data SDK, for apps that can't use SwiftPM (the React Native data SDK).
# Not published: an app's Podfile adds `pod 'PatchPilotData', :path => '<path to sdk/swift>'`.
Pod::Spec.new do |s|
  s.name          = "PatchPilotData"
  s.version       = "0.1.0"
  s.summary       = "Signed remote config, feature flags and resource files for native iOS apps."
  s.license       = { :type => "MIT", :file => "LICENSE" }
  s.authors       = "PatchPilot"
  s.homepage      = "https://github.com/sohantalukder/patchpilot"
  s.source        = { :git => "https://github.com/sohantalukder/patchpilot.git", :tag => "swift-data-sdk-v#{s.version}" }
  s.platforms     = { :ios => "16.0" }
  s.swift_version = "5.9"
  s.source_files  = "Sources/PatchPilotData/**/*.swift"
end
