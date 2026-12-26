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
