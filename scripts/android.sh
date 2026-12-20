#!/bin/sh
# Builds the Android application: the Go part with gomobile, then the APK
# with Gradle. The APK lands in dist/.
#
#   scripts/android.sh           a test APK, signed with the debug key
#   scripts/android.sh release   the APK to publish, signed with the release
#                                key named by CARDDAV_KEYSTORE, whose
#                                password is in CARDDAV_KEYSTORE_PASSWORD
#
# Needs: Go, gomobile (go install golang.org/x/mobile/cmd/gomobile@latest),
# the Android SDK with its NDK, Gradle and a JDK 17 or later. The defaults below are where
# they are installed on the author's computer; set the variables to
# override them.
set -e
repo=$(cd "$(dirname "$0")/.." && pwd)
: "${ANDROID_HOME:=$HOME/Android/Sdk}"
: "${ANDROID_NDK_HOME:=$ANDROID_HOME/ndk/30.0.16248370}"
: "${GRADLE:=$HOME/Android/gradle/gradle-9.9.3/bin/gradle}"
# Gradle needs a full JDK, with its compiler; on the author's computer the
# default Java 25 is a runtime only.
: "${JAVA_HOME:=/usr/lib/jvm/java-21-openjdk-amd64}"
export ANDROID_HOME ANDROID_NDK_HOME JAVA_HOME
PATH="$repo/.outils/bin:$PATH"

# The translations must match the English texts before anything is built.
python3 "$repo/scripts/check-android-strings.py"

mkdir -p "$repo/android/app/libs" "$repo/dist"
(cd "$repo/mobile" && gomobile bind -target=android/arm64 -androidapi 26 \
    -javapkg=io.github.lafontaj -o "$repo/android/app/libs/carddav.aar" .)
if [ "$1" = release ]; then
    if [ -z "$CARDDAV_KEYSTORE" ] || [ -z "$CARDDAV_KEYSTORE_PASSWORD" ]; then
        echo "release: set CARDDAV_KEYSTORE and CARDDAV_KEYSTORE_PASSWORD" >&2
        exit 1
    fi
    "$GRADLE" -p "$repo/android" --console=plain assembleRelease
    out="$repo/dist/carddav-for-proton-android.apk"
    cp "$repo/android/app/build/outputs/apk/release/app-release.apk" "$out"
else
    "$GRADLE" -p "$repo/android" --console=plain assembleDebug
    out="$repo/dist/carddav-for-proton-android-debug.apk"
    cp "$repo/android/app/build/outputs/apk/debug/app-debug.apk" "$out"
fi
ls -l "$out"
