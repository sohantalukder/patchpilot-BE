// Pinned: Gradle 9.4.1 (wrapper), Kotlin 2.3.21, Android Gradle Plugin 9.2.1, kotlinx-coroutines 1.11.0.
plugins {
    kotlin("multiplatform") version "2.3.21"
    id("com.android.kotlin.multiplatform.library") version "9.2.1"
    `maven-publish`
}

group = "dev.patchpilot"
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
