# Update checks

Copy-ready clients for [`GET /updates`](../../README.md#projects-and-access), so a test build can tell its users that a newer build is published.

| Platform | File | Needs |
| --- | --- | --- |
| iOS 16+ | [`ios/APDSUpdateChecker.swift`](ios/APDSUpdateChecker.swift) | Foundation |
| Android | [`android/ApdsUpdateChecker.kt`](android/ApdsUpdateChecker.kt) | kotlinx-coroutines, the `INTERNET` permission |

Both send the app's own identifier and version (`CFBundleShortVersionString` and `CFBundleVersion` on iOS, `versionName` and `versionCode` on Android), so they work in every build without configuration, and return the newer build or nothing. Opening its `install_url` shows the APDS install page.

Check at launch or when the app returns to the foreground, at most every few hours, and let the user decide: install pages need a tap, and an update check that fails (offline, server down) should stay silent.

The server only reports updates for public projects. A password-protected project answers as if it had no builds, so the check returns nothing.
