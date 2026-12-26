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
        // io.github.sohantalukder:patchpilot-data comes from `./gradlew publishToMavenLocal` in sdk/kotlin.
        mavenLocal { content { includeGroup("io.github.sohantalukder") } }
        google()
        mavenCentral()
    }
}

rootProject.name = "patchpilot-data-kmp-demo"
include(":shared", ":androidApp")
