require "json"

package = JSON.parse(File.read(File.join(__dir__, "package.json")))

Pod::Spec.new do |s|
  s.name         = "PatchPilotReactNativeData"
  s.version      = package["version"]
  s.summary      = package["description"]
  s.license      = package["license"]
  s.authors      = "PatchPilot"
  s.homepage     = "https://github.com/sohantalukder/patchpilot"
  s.platforms    = { :ios => "16.0" }
  s.source       = { :git => "https://github.com/sohantalukder/patchpilot.git", :tag => "rn-data-sdk-v#{s.version}" }
  s.source_files = "ios/*.{h,m,mm,swift}"
  s.pod_target_xcconfig = { "DEFINES_MODULE" => "YES" }
  s.swift_version = "5.9"

  # The Swift data SDK (sdk/swift) as its own pod; the app's Podfile points at it by path until it's published.
  s.dependency "PatchPilotData"

  install_modules_dependencies(s)
end
