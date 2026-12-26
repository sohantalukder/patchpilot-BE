plugins {
    kotlin("multiplatform")
    id("com.android.kotlin.multiplatform.library")
}

kotlin {
    jvmToolchain(17)

    android {
        namespace = "dev.patchpilot.demo.shared"
        compileSdk = 36
        minSdk = 24
    }
    listOf(iosArm64(), iosSimulatorArm64()).forEach {
        it.binaries.framework { baseName = "Shared" }
    }

    sourceSets {
        commonMain.dependencies {
            api("io.github.sohantalukder:patchpilot-data:0.1.0")
            api("io.github.sohantalukder:patchpilot-store:0.1.0")
        }
    }
}
