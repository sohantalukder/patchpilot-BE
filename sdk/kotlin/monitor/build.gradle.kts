// io.github.sohantalukder:patchpilot-monitor: logs, errors and sessions for Android and JVM apps (ADR-0036,
// docs/spec/monitor-v1.md). No dependencies. iOS apps use the Swift package's PatchPilotMonitor, so there are no
// iOS targets here. Plugin versions come from the root build.
plugins {
    kotlin("multiplatform")
    id("com.android.kotlin.multiplatform.library")
    `maven-publish`
    signing
}

group = "io.github.sohantalukder"
version = "0.1.0"

// Tests read the shared vectors from docs/spec/vectors and write scratch files under build/.
val writeTestPaths by tasks.registering {
    val out = layout.buildDirectory.dir("generated/testPaths")
    val vectors = rootDir.resolve("../../docs/spec/vectors").canonicalPath
    val scratch = layout.buildDirectory.dir("test-scratch").get().asFile.absolutePath
    inputs.property("vectors", vectors)
    outputs.dir(out)
    doLast {
        val f = out.get().file("dev/patchpilot/monitor/TestPaths.kt").asFile
        f.parentFile.mkdirs()
        f.writeText("package dev.patchpilot.monitor\n\ninternal const val VECTORS_DIR = \"$vectors\"\ninternal const val SCRATCH_DIR = \"$scratch\"\n")
    }
}

kotlin {
    jvmToolchain(17)

    android {
        namespace = "dev.patchpilot.monitor"
        compileSdk = 36
        minSdk = 24
    }
    jvm()

    sourceSets {
        // The whole core is plain Java-platform Kotlin, shared by Android and the JVM; Android adds only its glue.
        jvmMain.get().kotlin.srcDir("src/javaMain/kotlin")
        androidMain.get().kotlin.srcDir("src/javaMain/kotlin")
        jvmTest {
            kotlin.srcDir(writeTestPaths)
        }
        jvmTest.dependencies {
            implementation(kotlin("test"))
        }
    }
}

// The same Central Portal setup as the root project, writing into the root's build/staging-deploy.
val javadocJar by tasks.registering(Jar::class) { archiveClassifier.set("javadoc") }

publishing {
    publications.withType<MavenPublication>().configureEach {
        artifact(javadocJar)
        pom {
            name.set("PatchPilot Monitor")
            description.set("Logs, errors and sessions from Android and JVM apps to PatchPilot, redacted on the device.")
            url.set("https://github.com/sohantalukder/patchpilot-BE/tree/main/sdk/kotlin/monitor")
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
