plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
}

// Fixed debug key, so new APKs can be installed over old ones.
// Without the variable, Gradle uses the machine's default debug key.
val debugKeystore = providers.environmentVariable("DRAHTZIEHER_DEBUG_KEYSTORE").orNull

// Releases have one APK for each architecture, because the core is large. Without
// the property, the APK contains all architectures that core.aar has. Stores offer the
// highest version code that fits. x86_64 comes last, because such devices often accept ARM
// apps, too, but the core crashes there. ARM devices never accept x86_64.
val abis = listOf("arm64-v8a", "x86_64")
val abi = providers.gradleProperty("abi").orNull
require(abi == null || abi in abis) { "unknown architecture: $abi" }

android {
    namespace = "io.github.nixiesterling.drahtzieher"
    compileSdk {
        version = release(37) { minorApiLevel = 1 }
    }
    ndkVersion = "28.2.13676358"

    defaultConfig {
        applicationId = "io.github.nixiesterling.drahtzieher"
        minSdk = 29
        // From 37 on, Android blocks connections to the local network unless the user
        // grants another permission. That would break them for every app behind the VPN.
        //noinspection OldTargetApi
        targetSdk = 36
        // The last digit is the architecture, see above.
        versionCode = 19 * 10 + abis.indexOf(abi) + 1
        versionName = "0.17.0"
        if (abi != null) ndk { abiFilters += abi }
    }

    signingConfigs {
        getByName("debug") {
            if (!debugKeystore.isNullOrEmpty()) storeFile = file(debugKeystore)
        }
    }

    // An encrypted list for Google Play, which free app stores do not accept.
    dependenciesInfo {
        includeInApk = false
        includeInBundle = false
    }

    buildTypes {
        release {
            // scripts/release.sh signs it.
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"))
        }
    }

    buildFeatures {
        compose = true
    }
}

dependencies {
    // Produced by scripts/build-core.sh
    implementation(files("libs/core.aar"))

    implementation(platform(libs.compose.bom))
    implementation(libs.compose.material3)
    implementation(libs.androidx.activity.compose)
    implementation(libs.zxing.embedded)

    testImplementation(libs.junit)
}
