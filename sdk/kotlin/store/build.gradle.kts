// io.github.sohantalukder:patchpilot-store: store update prompts on top of patchpilot-data. Plugin versions come from
// the root build; Play app-update 2.1.0 is the only new dependency and stays out of patchpilot-data.
plugins {
    kotlin("multiplatform")
    id("com.android.kotlin.multiplatform.library")
    `maven-publish`
    signing
}

group = "io.github.sohantalukder"
version = "0.1.0"

kotlin {
    jvmToolchain(17)

    android {
        namespace = "dev.patchpilot.store"
        compileSdk = 36
        minSdk = 24
        withHostTestBuilder {}.configure { isReturnDefaultValues = true }
    }
    iosArm64()
    iosSimulatorArm64()

    compilerOptions {
        freeCompilerArgs.add("-Xexpect-actual-classes")
    }

    sourceSets {
        commonMain.dependencies {
            api(project(":"))
        }
        androidMain.dependencies {
            api("com.google.android.play:app-update:2.1.0")
            // Only for the launcher overloads; apps that call them already have androidx.activity.
            compileOnly("androidx.activity:activity:1.10.1")
        }
        commonTest.dependencies {
            implementation(kotlin("test"))
            implementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.11.0")
        }
        getByName("androidHostTest").dependencies {
            implementation(kotlin("test-junit"))
            implementation("androidx.activity:activity:1.10.1")
        }
    }
}

tasks.withType<org.jetbrains.kotlin.gradle.targets.native.tasks.KotlinNativeSimulatorTest>().configureEach {
    device.set(providers.gradleProperty("iosSimulator").orElse("iPhone 18 Pro"))
    standalone.set(false)
}

// The same Central Portal setup as the root project (POM fields, javadoc jar, optional in-memory signing), writing
// into the root's build/staging-deploy so one bundle holds both artifacts.
val javadocJar by tasks.registering(Jar::class) { archiveClassifier.set("javadoc") }

publishing {
    publications.withType<MavenPublication>().configureEach {
        artifact(javadocJar)
        pom {
            name.set("PatchPilot Store")
            description.set("Store update prompts for Android (Play In-App Updates) and iOS (App Store page), driven by PatchPilot.")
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
