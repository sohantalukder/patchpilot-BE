pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        // dev.patchpilot:patchpilot-data comes from `./gradlew publishToMavenLocal` in sdk/kotlin.
        mavenLocal { content { includeGroup("dev.patchpilot") } }
        google()
        mavenCentral()
    }
}

rootProject.name = "patchpilot-data-kmp-demo"
include(":shared", ":androidApp")
