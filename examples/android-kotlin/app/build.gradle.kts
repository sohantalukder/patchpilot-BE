plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
}

android {
    namespace = "dev.patchpilot.demo"
    compileSdk = 36
    defaultConfig {
        applicationId = "dev.patchpilot.demo.android"
        minSdk = 24
        targetSdk = 36
        versionCode = 1
        versionName = "1.0.0"
    }
    buildFeatures { compose = true }
}

kotlin { jvmToolchain(17) }

dependencies {
    implementation("io.github.sohantalukder:patchpilot-data:0.1.0")
    implementation("io.github.sohantalukder:patchpilot-store:0.1.0")
    implementation("io.github.sohantalukder:patchpilot-ui:0.1.0")
    implementation(platform("androidx.compose:compose-bom:2026.03.01"))
    implementation("androidx.compose.material3:material3")
    implementation("androidx.activity:activity-compose:1.12.4")
}
