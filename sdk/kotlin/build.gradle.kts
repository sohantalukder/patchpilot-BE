// Pinned: Gradle 9.4.1 (wrapper), Kotlin 2.3.21, Android Gradle Plugin 9.2.1, kotlinx-coroutines 1.11.0, Compose
// Multiplatform 1.11.1 (patchpilot-ui only: 1.12 needs compileSdk 37 in every app, 1.13 Kotlin 2.4 on iOS).
plugins {
    kotlin("multiplatform") version "2.3.21"
    kotlin("plugin.compose") version "2.3.21" apply false
    id("org.jetbrains.compose") version "1.11.1" apply false
    id("com.android.kotlin.multiplatform.library") version "9.2.1"
    `maven-publish`
    signing
}

group = "io.github.sohantalukder"
version = "0.1.0"

// Tests read the shared vectors from docs/spec/vectors and write scratch files under build/; the iOS simulator
// runs test binaries as the host user, so absolute host paths work there too.
val writeTestPaths by tasks.registering {
    val out = layout.buildDirectory.dir("generated/testPaths")
    val vectors = rootDir.resolve("../../docs/spec/vectors").canonicalPath
    val scratch = layout.buildDirectory.dir("test-scratch").get().asFile.absolutePath
    inputs.property("vectors", vectors)
    outputs.dir(out)
    doLast {
        val f = out.get().file("dev/patchpilot/data/TestPaths.kt").asFile
        f.parentFile.mkdirs()
        f.writeText("package dev.patchpilot.data\n\ninternal const val VECTORS_DIR = \"$vectors\"\ninternal const val SCRATCH_DIR = \"$scratch\"\n")
    }
}

kotlin {
    jvmToolchain(17)

    android {
        namespace = "dev.patchpilot.data"
        compileSdk = 36
        minSdk = 24
    }
    jvm()
    iosArm64()
    iosSimulatorArm64()

    compilerOptions {
        freeCompilerArgs.add("-Xexpect-actual-classes")
    }

    sourceSets {
        commonMain.dependencies {
            api("org.jetbrains.kotlinx:kotlinx-coroutines-core:1.11.0")
        }
        // Android and the JVM share one platform layer (java.security, java.io, HttpURLConnection).
        jvmMain.get().kotlin.srcDir("src/javaMain/kotlin")
        androidMain.get().kotlin.srcDir("src/javaMain/kotlin")
        commonTest {
            kotlin.srcDir(writeTestPaths)
        }
        commonTest.dependencies {
            implementation(kotlin("test"))
            implementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.11.0")
        }
    }
}

// iOS tests run on an already booted simulator (iPhone 18 Pro, iOS 27 here); pass -PiosSimulator=<name or UDID>
// for another. standalone=false means Gradle neither boots nor shuts it down.
tasks.withType<org.jetbrains.kotlin.gradle.targets.native.tasks.KotlinNativeSimulatorTest>().configureEach {
    device.set(providers.gradleProperty("iosSimulator").orElse("iPhone 18 Pro"))
    standalone.set(false)
}

// Maven Central (Central Portal) needs a POM with these fields, a javadoc jar and a signature on every file.
// `./gradlew publishAllPublicationsToStagingRepository` writes the bundle to build/staging-deploy; signing runs only
// when the signingInMemoryKey and signingInMemoryKeyPassword Gradle properties are set (never in the repo).
val javadocJar by tasks.registering(Jar::class) { archiveClassifier.set("javadoc") }

publishing {
    publications.withType<MavenPublication>().configureEach {
        artifact(javadocJar)
        pom {
            name.set("PatchPilot Data")
            description.set("Signed remote config, feature flags and resource files for Android, JVM and Kotlin Multiplatform apps.")
            url.set("https://github.com/sohantalukder/patchpilot-BE/tree/main/sdk/kotlin")
            licenses { license { name.set("MIT License"); url.set("https://opensource.org/license/mit") } }
            developers { developer { id.set("sohantalukder"); name.set("Sohan Talukder") } }
            scm {
                url.set("https://github.com/sohantalukder/patchpilot-BE")
                connection.set("scm:git:https://github.com/sohantalukder/patchpilot-BE.git")
            }
        }
    }
    repositories { maven { name = "staging"; url = uri(layout.buildDirectory.dir("staging-deploy")) } }
}

signing {
    val key = providers.gradleProperty("signingInMemoryKey").orNull
    if (key != null) {
        useInMemoryPgpKeys(key, providers.gradleProperty("signingInMemoryKeyPassword").orNull)
        sign(publishing.publications)
    }
}
// Every publication shares the one javadoc jar, so publishing must wait for all signatures.
tasks.withType<AbstractPublishToMaven>().configureEach { dependsOn(tasks.withType<Sign>()) }
