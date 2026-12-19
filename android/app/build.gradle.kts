plugins {
    id("com.android.application")
}

// When this APK was built. The version code counts the minutes since the
// start of 2026, so that every build is newer than the one before it and
// Android installs it as an update.
val buildTime = System.currentTimeMillis()
val buildMinutes = ((buildTime - 1767225600000L) / 60000L).toInt()

android {
    namespace = "io.github.lafontaj.carddavforproton"
    compileSdk = 37

    defaultConfig {
        applicationId = "io.github.lafontaj.carddavforproton"
        minSdk = 26
        targetSdk = 37
        versionCode = buildMinutes
        versionName = "0.2.0-dev"
        buildConfigField("long", "BUILD_TIME", "${buildTime}L")
    }

    buildFeatures {
        buildConfig = true
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

dependencies {
    // The Go part, built by scripts/android.sh with gomobile.
    implementation(files("libs/carddav.aar"))
}
