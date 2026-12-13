import org.gradle.api.tasks.Sync

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "com.photoslicer.mobile"
    compileSdk = 36

    defaultConfig {
        applicationId = "com.photoslicer.mobile"
        minSdk = 26
        targetSdk = 36
        versionCode = 570
        versionName = "5.7"
        ndk {
            abiFilters += listOf("arm64-v8a", "armeabi-v7a")
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    kotlinOptions {
        jvmTarget = "17"
    }

    buildFeatures {
        buildConfig = true
    }

    // The Real-ESRGAN engine is a second executable, not a loadable library.
    // Android only runs binaries that were unpacked from the APK at install
    // time, so native libraries must be extracted rather than mapped.
    packaging {
        jniLibs {
            useLegacyPackaging = true
        }
    }

    sourceSets["main"].assets.srcDir(layout.buildDirectory.dir("generated/www"))
}

// One copy of the web UI. The Android build reads the same files as the
// desktop build; nothing is duplicated into the mobile tree.
val syncFrontend by tasks.registering(Sync::class) {
    from(rootProject.file("../../frontend")) {
        exclude("wailsjs/**")
    }
    into(layout.buildDirectory.dir("generated/www"))
}

tasks.named("preBuild") {
    dependsOn(syncFrontend)
}

dependencies {
    implementation(files("libs/bridge.aar"))
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.webkit:webkit:1.12.1")
}
