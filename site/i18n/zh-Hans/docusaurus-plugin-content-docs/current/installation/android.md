---
id: android
title: 在 Android 上安装
---

# 在 Android 上安装

本 fork **不发布 APK**。本次提交后的 nightly 与后续 release 会提供
`picoclaw-android-universal.zip`，包含 Android arm64 的核心与 Launcher JNI 库
（`libpicoclaw.so`、`libpicoclaw-web.so`）。该 zip 是构建 APK 的输入，不能直接安装。

## 推荐方式：Termux

日常使用建议在 Termux 中运行 Linux arm64 版本：

```bash
wget https://github.com/wenyinos/picoclaw/releases/latest/download/picoclaw_Linux_arm64.tar.gz
tar xzf picoclaw_Linux_arm64.tar.gz
pkg install proot
termux-chroot ./picoclaw onboard
```

运行期间保持 Termux 会话前台；如果希望锁屏后继续工作，请为 Termux 关闭电池优化。

## 使用 Android 核心 zip

自行构建 APK 外壳时，从
[Releases](https://github.com/wenyinos/picoclaw/releases) 下载
`picoclaw-android-universal.zip`。目录结构：

```text
arm64-v8a/libpicoclaw.so
arm64-v8a/libpicoclaw-web.so
```

核心版本可通过 `libpicoclaw.so version` 查看。

## 自行构建 APK

官方 Android 外壳是 MIT 许可的
[`sipeed/picoclaw_fui`](https://github.com/sipeed/picoclaw_fui) Flutter 项目。
构建时它会下载核心 zip 并打包进 `jniLibs`：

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

需要 Flutter stable、Android SDK 与 JDK 17。官方 CI 会安装 API 29 build tools，
并使用自己的 keystore 签名。

生成的 APK 使用您自己的签名。若沿用上游包名 `com.sipeed.picoclaw`，安装前必须先卸载
旧官方 APK；改用其他 applicationId 可避免签名冲突并允许两个应用共存。

## 已知问题

- 系统 WebView 过旧可能导致配置页渲染异常。
- 部分海思芯片设备存在兼容性问题。
- Android 电池优化可能停止后台服务；请为应用关闭电池优化，或保持 Termux 前台会话。
