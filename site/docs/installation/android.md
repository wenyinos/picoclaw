---
id: android
title: Install on Android
---

# Install on Android

This fork **does not publish an APK**. Nightly builds and releases from this
commit onward include `picoclaw-android-universal.zip`, which contains the Android arm64 core and
launcher JNI libraries (`libpicoclaw.so`, `libpicoclaw-web.so`). The zip is the
input for building an APK; it is not directly installable.

## Recommended: Termux

For normal use, run the Linux arm64 release inside Termux:

```bash
wget https://github.com/wenyinos/picoclaw/releases/latest/download/picoclaw_Linux_arm64.tar.gz
tar xzf picoclaw_Linux_arm64.tar.gz
pkg install proot
termux-chroot ./picoclaw onboard
```

Keep the Termux session open while PicoClaw runs, and disable battery
optimization for Termux if it should keep working after the screen locks.

## Using the Android core zip

Download `picoclaw-android-universal.zip` from the
[Releases page](https://github.com/wenyinos/picoclaw/releases) when you build
your own APK wrapper. Its layout is:

```text
arm64-v8a/libpicoclaw.so
arm64-v8a/libpicoclaw-web.so
```

The core version is reported by `libpicoclaw.so version`.

## Building an APK yourself

The official Android app shell is the MIT-licensed
[`sipeed/picoclaw_fui`](https://github.com/sipeed/picoclaw_fui) Flutter project.
It downloads the core zip at build time and packages it into `jniLibs`:

```bash
git clone https://github.com/sipeed/picoclaw_fui.git
cd picoclaw_fui
flutter pub get
dart run tools/fetch_core_local.dart \
  --repo wenyinos/picoclaw \
  --tag v1.1.1 \
  --platform android \
  --arch arm64
flutter build apk --release --target-platform android-arm,android-arm64
```

Requirements: Flutter stable, Android SDK, JDK 17. The official CI workflow
installs API 29 build tools and signs the APK with its own keystore.

The built APK is signed with your key. If you keep the upstream application ID
`com.sipeed.picoclaw`, uninstall any previous official APK before installing;
using a different application ID avoids the signature conflict and allows both
apps to coexist.

## Known issues

- An outdated system WebView can render the configuration page incorrectly.
- Some HiSilicon devices have compatibility issues.
- Android battery optimization can stop the background service; disable it for
  the app or keep a foreground Termux session.
