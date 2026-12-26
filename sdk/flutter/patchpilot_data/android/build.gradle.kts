group = "dev.patchpilot.patchpilot_data"
version = "0.1.0"

buildscript {
    val kotlinVersion = "2.4.0"
    repositories {
        google()
        mavenCentral()
    }

    dependencies {
        classpath("com.android.tools.build:gradle:9.1.0")
        classpath("org.jetbrains.kotlin:kotlin-gradle-plugin:$kotlinVersion")
    }
}

// io.github.sohantalukder:patchpilot-data and patchpilot-store aren't on a public repository yet; they come from the
// local Maven repository (`./gradlew publishToMavenLocal` in sdk/kotlin). The app's project resolves this plugin's
// dependencies, so the repository is added to every project, limited to the io.github.sohantalukder group.
rootProject.allprojects {
    repositories {
        google()
        mavenCentral()
        mavenLocal {
            content { includeGroup("io.github.sohantalukder") }
        }
    }
}

plugins {
    id("com.android.library")
}

android {
    namespace = "dev.patchpilot.patchpilot_data"

    compileSdk = 36

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    sourceSets {
        getByName("main") {
            java.srcDirs("src/main/kotlin")
        }
    }

    defaultConfig {
        minSdk = 24
    }
}

kotlin {
    compilerOptions {
        jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17
    }
}

dependencies {
    implementation("io.github.sohantalukder:patchpilot-data:0.1.0")
    implementation("io.github.sohantalukder:patchpilot-store:0.1.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.11.0")
}
