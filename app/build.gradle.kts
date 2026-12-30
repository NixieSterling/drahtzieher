plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
}

// Fixed debug key, so new APKs can be installed over old ones.
// Without the variable, Gradle uses the machine's default debug key.
val debugKeystore = providers.environmentVariable("DRAHTZIEHER_DEBUG_KEYSTORE").orNull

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
        versionCode = 15
        versionName = "0.14.0"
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
