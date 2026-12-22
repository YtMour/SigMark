import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

android {
    namespace = "com.sigmark.app"
    compileSdk = 36

    // ROM artifact stamping lives in one place because it must exist for both build types and
    // must never be guessed: an unset property means "not declared", and the app then reports
    // UNAVAILABLE + OPTIONAL_UNSET instead of inventing a value.
    //
    // It is an extension on the build type rather than a plain local function because
    // buildConfigField only exists on a variant builder — calling it from the android{} scope
    // fails to compile with "Unresolved reference".
    fun com.android.build.api.dsl.ApplicationBuildType.stampRomArtifact() {
        val artifact = providers.gradleProperty("SIGMARK_ROM_ARTIFACT_SHA256").orElse("").get()
        require(artifact.isEmpty() || Regex("""[0-9a-f]{64}""").matches(artifact)) {
            "SIGMARK_ROM_ARTIFACT_SHA256 must be 64 lowercase hex characters or empty"
        }
        buildConfigField("String", "ROM_ARTIFACT_SHA256", "\"$artifact\"")
    }

    defaultConfig {
        applicationId = "com.sigmark.app"
        minSdk = 26
        targetSdk = 34
        versionCode = 107
        versionName = "1.43.12"
        testInstrumentationRunner = "com.sigmark.app.CapabilitySmoke"
    }

    buildTypes {
        debug {
            // Keep instrumented phone trials separate from the user's installation and report shelf.
            if (providers.gradleProperty("SIGMARK_QA_ISOLATED").orNull == "true") applicationIdSuffix = ".qa"
            // SIGMARK_BUILD_PROFILE_V1: the build worker detects this version override contract.
            val customName = providers.gradleProperty("SIGMARK_VERSION_NAME").orNull
            val customCode = providers.gradleProperty("SIGMARK_VERSION_CODE").orNull
            require((customName == null) == (customCode == null)) { "Set both SigMark version properties" }
            if (customName != null && customCode != null) {
                require(Regex("""[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}""").matches(customName))
                require(customCode.toIntOrNull() in 1..2_100_000_000) { "Invalid SIGMARK_VERSION_CODE" }
                // Applied below using AGP's variant output API.
            }
            val origin = providers.gradleProperty("SIGMARK_LAN_URL").orElse("").get()
            require(origin.isEmpty() || Regex("""http://[0-9.]+:[0-9]{1,5}""").matches(origin)) {
                "SIGMARK_LAN_URL must be an HTTP numeric IPv4 origin with a port"
            }
            buildConfigField("String", "LAN_ORIGIN", "\"$origin\"")
            stampRomArtifact()
        }
        release {
            isMinifyEnabled = false
            // L2 上线工程化：release 包用 debug keystore 签。理由不是省事——
            // 构建中心只有一个发布通道、真机覆盖安装要求签名一致，release 若换独立密钥，
            // 1.39.0 的 release 包就装不回 1.38.0 的 debug 包上（签名不同只能卸载重装，
            // 卸载会清掉本机报告库）。等真有「对外发布密钥」那天再换，换的时候这里是要改的
            // 唯一一行。
            signingConfig = signingConfigs.getByName("debug")
            // A release build still ships no upload origin unless one is passed explicitly, so a
            // plain assembleRelease cannot phone home by accident. Passing SIGMARK_LAN_URL is the
            // opt-in, and it is the only difference from the debug branch.
            val origin = providers.gradleProperty("SIGMARK_LAN_URL").orElse("").get()
            require(origin.isEmpty() || Regex("""http://[0-9.]+:[0-9]{1,5}""").matches(origin)) {
                "SIGMARK_LAN_URL must be an HTTP numeric IPv4 origin with a port"
            }
            buildConfigField("String", "LAN_ORIGIN", "\"$origin\"")
            stampRomArtifact()
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    buildFeatures {
        compose = true
        buildConfig = true
    }
}

androidComponents {
    onVariants(selector().withBuildType("debug")) { variant ->
        val name = providers.gradleProperty("SIGMARK_VERSION_NAME")
        val code = providers.gradleProperty("SIGMARK_VERSION_CODE")
        if (name.isPresent && code.isPresent) variant.outputs.forEach { output ->
            output.versionName.set(name)
            output.versionCode.set(code.map(String::toInt))
        }
    }
}

kotlin { compilerOptions { jvmTarget.set(JvmTarget.JVM_17) } }

// L1 证据前移：端上判定引擎是判定链的 js/wasm 构建（backend/cmd/sigmark 的 verdict_wasm.go）。
// release 包必须带着它，所以挂进 preReleaseBuild；debug 不挂——面板在缺资产时退化成
// 「引擎没编」一句话，采集回归与单测就不必每次多等一次 Go 编译。
// wasm 是构建产物不进仓库（.gitignore），wasm_exec.js 是 Go 工具链的固定文件，进仓库。
val verdictGo = providers.gradleProperty("SIGMARK_GO").orElse("go").get()
tasks.register("verdictWasm") {
    doLast {
        exec {
            workingDir = rootProject.file("backend")
            commandLine(verdictGo, "build", "-ldflags", "-s -w", "-o",
                file("src/main/assets/verdict/verdict.wasm").absolutePath, "./cmd/sigmark")
            environment("GOOS", "js")
            environment("GOARCH", "wasm")
        }
    }
}
tasks.matching { it.name == "preReleaseBuild" }.configureEach { dependsOn("verdictWasm") }

dependencies {
    val composeBom = platform("androidx.compose:compose-bom:2025.10.00")
    implementation(composeBom)
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.ui:ui-tooling-preview")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.activity:activity-compose:1.11.0")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.9.4")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.9.4")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.10.2")
    // L1 本机判定：WebViewAssetLoader 给 bridge.html 一个真 origin，
    // 让 fetch("verdict.wasm") 走 https 同源而不是 file:// 的特例。
    implementation("androidx.webkit:webkit:1.12.1")
    debugImplementation("androidx.compose.ui:ui-tooling")
    testImplementation("junit:junit:4.13.2")
    // android.jar 里的 org.json 是**空壳**：JVM 单元测试一调用就抛 "not mocked"。
    // 主代码大量用 JSONObject 解析响应，测试里要覆盖解析逻辑就必须换成真实现。
    testImplementation("org.json:json:20240303")
}
