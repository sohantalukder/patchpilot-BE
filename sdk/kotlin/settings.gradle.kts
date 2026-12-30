pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    repositories {
        google()
        mavenCentral()
    }
}

rootProject.name = "patchpilot-data"

// Store update prompts (Play In-App Updates, App Store page) live in their own artifact, so the data SDK never pulls
// in Play libraries.
include(":patchpilot-store")
project(":patchpilot-store").projectDir = file("store")

// App monitoring (ADR-0036) is its own artifact, so an app can take it without the data SDK and the reverse.
include(":patchpilot-monitor")
project(":patchpilot-monitor").projectDir = file("monitor")
