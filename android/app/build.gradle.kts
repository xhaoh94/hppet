import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

val appVersion = Regex("version = \"([^\"]+)\"")
    .find(file("../../crates/hppet-android/Cargo.toml").readText())
    ?.groupValues
    ?.get(1)
    ?: "0.0.0"
val versionParts = appVersion.split(".").map { it.toIntOrNull() ?: 0 }
// 与旧 Tauri 构建的 versionCode 保持单调递增（旧版 0.1.3 为 1003）。
val appVersionCode = versionParts.getOrElse(0) { 0 } * 1_000_000 +
    versionParts.getOrElse(1) { 0 } * 10_000 +
    versionParts.getOrElse(2) { 0 } * 100

android {
    compileSdk = 36
    sourceSets["main"].java.srcDir("../shared/src/main/java")
    namespace = "com.ylk.hppet"
    defaultConfig {
        manifestPlaceholders["usesCleartextTraffic"] = "false"
        applicationId = "com.ylk.hppet"
        minSdk = 26
        targetSdk = 36
        versionCode = appVersionCode
        versionName = appVersion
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
            isMinifyEnabled = false
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    buildFeatures {
        buildConfig = true
        aidl = true
    }

    sourceSets["debug"].jniLibs.srcDir(file("build/rust/debug"))
    sourceSets["release"].jniLibs.srcDir(file("build/rust/release"))
}

kotlin {
    compilerOptions {
        jvmTarget = JvmTarget.JVM_17
    }
}

dependencies {
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.appcompat:appcompat:1.7.1")
    implementation("com.google.android.material:material:1.12.0")
    implementation("androidx.lifecycle:lifecycle-process:2.10.0")
    testImplementation("junit:junit:4.13.2")
}

/**
 * 用 cargo-ndk 构建 Rust UI cdylib，输出到 build/rust/<profile>/<abi>/libhppet_android.so，
 * 再由 jniLibs sourceSets 打进 APK。NDK 位置优先读 ANDROID_NDK_HOME，其次 local.properties。
 */
// 默认构建真机（arm64）与模拟器（x86_64）两个 ABI，可用 -Phppet.abis=... 覆盖。
fun cargoTargets(): List<String> =
    (providers.gradleProperty("hppet.abis").orNull ?: "arm64-v8a,x86_64")
        .split(",")
        .map { it.trim() }
        .filter { it.isNotEmpty() }

fun stripTool(ndk: String?): File? {
    if (ndk == null) {
        return null
    }
    val host = when {
        System.getProperty("os.name").startsWith("Windows") -> "windows-x86_64"
        System.getProperty("os.name").startsWith("Mac") -> "darwin-x86_64"
        else -> "linux-x86_64"
    }
    val name = if (host.startsWith("windows")) "llvm-strip.exe" else "llvm-strip"
    return File(ndk, "toolchains/llvm/prebuilt/$host/bin/$name")
}

fun registerRustBuild(name: String, profileArgs: List<String>, outputDir: File) =
    tasks.register<Exec>(name) {
        val repoRoot = rootProject.projectDir.parentFile
        workingDir = repoRoot
        val cargo = System.getenv("CARGO")
            ?: "${System.getProperty("user.home")}/.cargo/bin/cargo"
        val ndk = System.getenv("ANDROID_NDK_HOME")
            ?: providers.gradleProperty("android.ndkPath").orNull
        if (ndk != null) {
            environment("ANDROID_NDK_HOME", ndk)
        }
        val abis = cargoTargets()
        val args = mutableListOf(cargo, "ndk")
        abis.forEach { args += listOf("-t", it) }
        args += listOf("-o", outputDir.absolutePath, "build")
        args += profileArgs
        args += listOf("-p", "hppet-android")
        commandLine(args)
        outputs.dir(outputDir)
        outputs.upToDateWhen { false }
        notCompatibleWithConfigurationCache("doLast 中用 llvm-strip 裁剪 .so")
        doFirst {
            logger.lifecycle("cargo-ndk: ${args.joinToString(" ")}")
        }
        doLast {
            // Rust 的 dev profile 带完整调试信息，单个 .so 接近 200MB；去掉调试信息再打包。
            val strip = stripTool(ndk)
            if (strip != null && strip.exists()) {
                abis.forEach { abi ->
                    val so = File(outputDir, "$abi/libhppet_android.so")
                    if (so.exists()) {
                        val process = ProcessBuilder(
                            strip.absolutePath,
                            "--strip-debug",
                            so.absolutePath,
                        ).inheritIO().start()
                        check(process.waitFor() == 0) {
                            "llvm-strip 失败：${so.name}"
                        }
                    }
                }
            } else {
                logger.warn("找不到 llvm-strip，保留未裁剪的 .so（$ndk）")
            }
        }
    }

val rustDebug = registerRustBuild(
    "rustDebug",
    emptyList(),
    layout.buildDirectory.dir("rust/debug").get().asFile,
)
val rustRelease = registerRustBuild(
    "rustRelease",
    listOf("--release"),
    layout.buildDirectory.dir("rust/release").get().asFile,
)

tasks.matching { it.name == "preDebugBuild" }.configureEach { dependsOn(rustDebug) }
tasks.matching { it.name == "preReleaseBuild" }.configureEach { dependsOn(rustRelease) }

// 把独立 VPN 服务包构建产物内置进主 App assets，用户仍需在设置页手动安装。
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

tasks.matching { it.name == "preDebugBuild" }.configureEach { dependsOn(copyVpnServiceDebug) }
tasks.matching { it.name == "preReleaseBuild" }.configureEach { dependsOn(copyVpnServiceRelease) }