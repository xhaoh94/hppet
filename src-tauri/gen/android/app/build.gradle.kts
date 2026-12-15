import java.util.Properties
import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("rust")
}

val tauriProperties = Properties().apply {
    val propFile = file("tauri.properties")
    if (propFile.exists()) {
        propFile.inputStream().use { load(it) }
    }
}

android {
    compileSdk = 36
    sourceSets["main"].java.srcDir("../shared/src/main/java")
    namespace = "com.ylk.hppet"
    defaultConfig {
        manifestPlaceholders["usesCleartextTraffic"] = "false"
        applicationId = "com.ylk.hppet"
        minSdk = 26
        targetSdk = 36
        versionCode = tauriProperties.getProperty("tauri.android.versionCode", "1").toInt()
        versionName = tauriProperties.getProperty("tauri.android.versionName", "1.0")
    }
    // 本地默认使用 Android debug keystore；CI/正式发布可通过环境变量注入 release keystore，
    // 避免把签名文件或密码提交到仓库。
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
            manifestPlaceholders["usesCleartextTraffic"] = "true"
            isDebuggable = true
            isJniDebuggable = true
            isMinifyEnabled = false
            packaging {
                jniLibs.keepDebugSymbols.add("*/arm64-v8a/*.so")
                jniLibs.keepDebugSymbols.add("*/armeabi-v7a/*.so")
                jniLibs.keepDebugSymbols.add("*/x86/*.so")
                jniLibs.keepDebugSymbols.add("*/x86_64/*.so")
            }
        }
        getByName("release") {
            signingConfig = signingConfigs.getByName("release")
            manifestPlaceholders["usesCleartextTraffic"] = "true"
            optimization {
               enable = true
            }
            proguardFiles(
                *fileTree(".") {
                  include("**/*.pro")
                  exclude("build/**")
                }.files.toTypedArray()
            )
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_1_8
        targetCompatibility = JavaVersion.VERSION_1_8
    }
    buildFeatures {
        buildConfig = true
        aidl = true
    }
}

kotlin {
    compilerOptions {
        jvmTarget = JvmTarget.JVM_1_8
    }
}

rust {
    rootDirRel = "../../../"
}

dependencies {
    implementation("androidx.webkit:webkit:1.14.0")
    implementation("androidx.appcompat:appcompat:1.7.1")
    implementation("androidx.activity:activity-ktx:1.10.1")
    implementation("com.google.android.material:material:1.12.0")
    implementation("androidx.lifecycle:lifecycle-process:2.10.0")
    testImplementation("junit:junit:4.13.2")
    androidTestImplementation("androidx.test.ext:junit:1.1.4")
    androidTestImplementation("androidx.test.espresso:espresso-core:3.5.0")
}

apply(from = file("tauri.build.gradle.kts"))

// 把独立 VPN 服务包构建产物内置进主 App assets。
// 用户仍然需要通过设置页手动触发系统安装器。
val copyVpnServiceDebug by tasks.registering(Copy::class) {
    dependsOn(":vpn-service:assembleDebug")
    from(rootProject.layout.projectDirectory.file(
        "vpn-service/build/outputs/apk/debug/vpn-service-debug.apk"
    ))
    into(layout.projectDirectory.dir("src/main/assets"))
    rename { "vpn-service.apk" }
}

val copyVpnServiceRelease by tasks.registering(Copy::class) {
    dependsOn(":vpn-service:assembleRelease")
    from(rootProject.layout.projectDirectory.file(
        "vpn-service/build/outputs/apk/release/vpn-service-release.apk"
    ))
    into(layout.projectDirectory.dir("src/main/assets"))
    rename { "vpn-service.apk" }
}

tasks.matching { it.name == "preDebugBuild" || it.name == "preUniversalDebugBuild" }
    .configureEach { dependsOn(copyVpnServiceDebug) }
tasks.matching { it.name == "preReleaseBuild" || it.name == "preUniversalReleaseBuild" }
    .configureEach { dependsOn(copyVpnServiceRelease) }
