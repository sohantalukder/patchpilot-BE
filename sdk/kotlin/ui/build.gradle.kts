// io.github.sohantalukder:patchpilot-ui: signed UI screens (ADR-0035, docs/spec/ui-v1.md) drawn with Compose on
// Android and Compose Multiplatform on iOS. Parsing and checks live in patchpilot-data; this module only draws a
// screen that passed them. Plugin versions come from the root build.
plugins {
    kotlin("multiplatform")
    id("com.android.kotlin.multiplatform.library")
    kotlin("plugin.compose")
    id("org.jetbrains.compose")
    `maven-publish`
    signing
}

group = "io.github.sohantalukder"
version = "0.1.0"

kotlin {
    jvmToolchain(17)

    android {
        namespace = "dev.patchpilot.ui"
        compileSdk = 36
        minSdk = 24
    }
    // The JVM target runs the renderer tests headless on the desktop Compose runtime.
    jvm()
    iosArm64()
    iosSimulatorArm64()

    sourceSets {
        commonMain.dependencies {
            api(project(":"))
            implementation(compose.runtime)
            implementation(compose.foundation)
            implementation(compose.material3)
            implementation(compose.ui)
        }
        jvmTest.dependencies {
            implementation(kotlin("test"))
            implementation(compose.desktop.currentOs)
            @OptIn(org.jetbrains.compose.ExperimentalComposeLibrary::class)
            implementation(compose.uiTest)
        }
    }
}

// Same Central Portal setup as the other artifacts, into the root's build/staging-deploy.
val javadocJar by tasks.registering(Jar::class) { archiveClassifier.set("javadoc") }

publishing {
    publications.withType<MavenPublication>().configureEach {
        artifact(javadocJar)
        pom {
            name.set("PatchPilot UI")
            description.set("Signed UI screens from PatchPilot data, drawn with Compose and Compose Multiplatform.")
            url.set("https://github.com/sohantalukder/patchpilot-BE/tree/main/sdk/kotlin")
            licenses { license { name.set("MIT License"); url.set("https://opensource.org/license/mit") } }
            developers { developer { id.set("sohantalukder"); name.set("Sohan Talukder") } }
            scm {
                url.set("https://github.com/sohantalukder/patchpilot-BE")
                connection.set("scm:git:https://github.com/sohantalukder/patchpilot-BE.git")
            }
        }
    }
    repositories { maven { name = "staging"; url = uri(rootProject.layout.buildDirectory.dir("staging-deploy")) } }
}

signing {
    val key = providers.gradleProperty("signingInMemoryKey").orNull
    if (key != null) {
        useInMemoryPgpKeys(key, providers.gradleProperty("signingInMemoryKeyPassword").orNull)
        sign(publishing.publications)
    }
}
tasks.withType<AbstractPublishToMaven>().configureEach { dependsOn(tasks.withType<Sign>()) }
