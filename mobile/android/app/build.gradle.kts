import java.util.Properties
import org.gradle.api.tasks.Sync

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

// A debug APK is signed with the throwaway "Android Debug" key and marked
// debuggable, which is what installers and Play Protect warn about. Signing a
// release build needs your own key: create mobile/android/keystore.properties
// (untracked) with storeFile, storePassword, keyAlias and keyPassword.
val keystorePropertiesFile = rootProject.file("keystore.properties")
val keystoreProperties = Properties().apply {
    if (keystorePropertiesFile.exists()) {
        keystorePropertiesFile.inputStream().use { load(it) }
    }
}

android {
    namespace = "com.photoslicer.mobile"
    compileSdk = 36

    defaultConfig {
        applicationId = "com.photoslicer.mobile"
        minSdk = 26
        targetSdk = 36
        versionCode = 1
        versionName = "0.1.0"
        ndk {
            abiFilters += listOf("arm64-v8a", "armeabi-v7a")
        }
    }

    signingConfigs {
        if (keystorePropertiesFile.exists()) {
            create("release") {
                storeFile = rootProject.file(keystoreProperties.getProperty("storeFile"))
                storePassword = keystoreProperties.getProperty("storePassword")
                keyAlias = keystoreProperties.getProperty("keyAlias")
                keyPassword = keystoreProperties.getProperty("keyPassword")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            signingConfig = signingConfigs.findByName("release")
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
