plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

android {
    namespace = "dev.kit.console"
    compileSdk = 36
    buildToolsVersion = "36.0.0"

    defaultConfig {
        applicationId = "dev.kit.console"
        minSdk = 26
        targetSdk = 36
        versionCode = 22
        versionName = "0.7.10"
    }

    // Release signing: scripts/release.sh passes the keystore path and password
    // (from the fold7 vault) as environment variables. Nothing secret lives in the repo.
    signingConfigs {
        create("release") {
            val ks = System.getenv("KIT_KEYSTORE")
            if (ks != null) {
                storeFile = file(ks)
                storePassword = System.getenv("KIT_KEYSTORE_PASS")
                keyAlias = "kit"
                keyPassword = System.getenv("KIT_KEYSTORE_PASS")
            }
        }
    }
    buildTypes {
        release {
            isMinifyEnabled = false // R8 needs more RAM than the phone can spare during a build
            if (System.getenv("KIT_KEYSTORE") != null) signingConfig = signingConfigs.getByName("release")
        }
    }

    buildFeatures { compose = true }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions { jvmTarget = "17" }
}

dependencies {
    val bom = platform("androidx.compose:compose-bom:2025.05.01")
    implementation(bom)
    implementation("androidx.activity:activity-compose:1.10.1")
    implementation("androidx.fragment:fragment-ktx:1.8.6")
    implementation("androidx.biometric:biometric:1.1.0")
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.material:material-icons-core")
    // Rich Markdown for the Docs screen (GFM tables, task lists, highlighted code). 0.35.0 matches Kotlin 2.1.21.
    implementation("com.mikepenz:multiplatform-markdown-renderer-m3:0.35.0")
    implementation("com.mikepenz:multiplatform-markdown-renderer-code:0.35.0")
    testImplementation("junit:junit:4.13.2")
}
