import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

android {
    compileSdk = 36
    sourceSets["main"].java.srcDir("../shared/src/main/java")
    namespace = "com.ylk.hppet.vpn"

    defaultConfig {
        applicationId = "com.ylk.hppet.vpn"
        minSdk = 26
        targetSdk = 36
        versionCode = 1012
        versionName = "0.1.12"
    }

    val androidKeystorePath = System.getenv("HPPET_ANDROID_KEYSTORE")
        ?: "${System.getProperty("user.home")}/.android/debug.keystore"
    val androidStorePassword = System.getenv("HPPET_ANDROID_STORE_PASSWORD") ?: "android"
    val androidKeyAlias = System.getenv("HPPET_ANDROID_KEY_ALIAS") ?: "androiddebugkey"
    val androidKeyPassword = System.getenv("HPPET_ANDROID_KEY_PASSWORD") ?: "android"

    signingConfigs {
        create("release") {
            storeFile = file(androidKeystorePath)
            storePassword = androidStorePassword
            keyAlias = androidKeyAlias
            keyPassword = androidKeyPassword
        }
    }

    buildTypes {
        getByName("debug") {
            isMinifyEnabled = false
        }
        getByName("release") {
            signingConfig = signingConfigs.getByName("release")
            isMinifyEnabled = false
        }
    }

    buildFeatures {
        aidl = true
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_1_8
        targetCompatibility = JavaVersion.VERSION_1_8
    }
}

kotlin {
    compilerOptions {
        jvmTarget = JvmTarget.JVM_1_8
    }
}

dependencies {
    implementation("androidx.core:core-ktx:1.15.0")
}