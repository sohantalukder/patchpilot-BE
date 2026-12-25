require "json"

package = JSON.parse(File.read(File.join(__dir__, "package.json")))

Pod::Spec.new do |s|
  s.name         = "PatchPilotReactNative"
  s.version      = package["version"]
  s.summary      = package["description"]
  s.license      = package["license"]
  s.authors      = "PatchPilot"
  s.homepage     = "https://github.com/sohantalukder/patchpilot"
  s.platforms    = { :ios => min_ios_version_supported }
  s.source       = { :git => "https://github.com/sohantalukder/patchpilot.git", :tag => "rn-sdk-v#{s.version}" }
  s.source_files = "ios/**/*.{h,m,mm,swift}"
  s.exclude_files = "ios/Tests/**/*", "ios/Package.swift", "ios/.build/**/*"
  s.pod_target_xcconfig = { "DEFINES_MODULE" => "YES" }
  s.swift_version = "5.9"

  install_modules_dependencies(s)
end
