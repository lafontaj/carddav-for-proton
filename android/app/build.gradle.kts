plugins {
    id("com.android.application")
}

// When this APK was built. The version code counts the minutes since the
// start of 2026, so that every build is newer than the one before it and
// Android installs it as an update.
val buildTime = System.currentTimeMillis()
val buildMinutes = ((buildTime - 1767225600000L) / 60000L).toInt()

// The version is the one of the whole repository, written in
// version/version.go, so that a release carries the same number for the
// Linux program and for the application.
val versionNumber: String = Regex("""const Number = "([^"]+)"""")
    .find(rootProject.file("../version/version.go").readText())
    ?.groupValues?.get(1)
    ?: error("no version found in version/version.go")

// The release signing key never enters the repository: its file and its
// password come from the environment (CARDDAV_KEYSTORE and
// CARDDAV_KEYSTORE_PASSWORD), set by the release workflow from the
// repository's secrets.
val keystore: String? = System.getenv("CARDDAV_KEYSTORE")
val keystorePassword: String? = System.getenv("CARDDAV_KEYSTORE_PASSWORD")

android {
    namespace = "io.github.lafontaj.carddavforproton"
    compileSdk = 37

    defaultConfig {
        applicationId = "io.github.lafontaj.carddavforproton"
        minSdk = 26
        targetSdk = 37
        versionCode = buildMinutes
        versionName = versionNumber
        buildConfigField("long", "BUILD_TIME", "${buildTime}L")
    }

    signingConfigs {
        if (keystore != null && keystorePassword != null) {
            create("release") {
                storeFile = file(keystore)
                storePassword = keystorePassword
                keyAlias = "carddav-for-proton"
                keyPassword = keystorePassword
            }
        }
    }

    buildTypes {
        getByName("debug") {
            // A test build says so on its screen.
            versionNameSuffix = "-dev"
        }
        getByName("release") {
            // The Go part is called through reflection by gomobile's glue:
            // no shrinking.
            isMinifyEnabled = false
            signingConfig = signingConfigs.findByName("release")
        }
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
