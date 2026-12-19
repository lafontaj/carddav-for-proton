plugins {
    id("com.android.application")
}

android {
    namespace = "io.github.lafontaj.carddavforproton"
    compileSdk = 37

    defaultConfig {
        applicationId = "io.github.lafontaj.carddavforproton"
        minSdk = 26
        targetSdk = 37
        versionCode = 1
        versionName = "0.2.0-dev"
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
