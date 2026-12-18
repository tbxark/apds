# Build and upload scripts

Ready-to-copy shell scripts that build an Android APK or an iOS IPA and upload
it to APDS with the `apds` CLI. Copy the folder into a project and fill in a
local `.env.apds`; no project-specific values are baked in.

| File | Purpose |
| --- | --- |
| `lib.sh` | Shared helpers: project root, `.env.apds` loading, Xcode project detection |
| `apds-upload.sh` | Upload any `.ipa` or `.apk` for a named target and print its install link |
| `android-build.sh` | Build an Android APK with Gradle and copy it to the artifact folder |
| `android-upload.sh` | Build (unless skipped) and upload an Android APK |
| `ios-build.sh` | Archive and export a signed iOS IPA with `xcodebuild` |
| `ios-upload.sh` | Build (unless skipped) and upload an iOS IPA |
| `.env.apds.example` | Template for `<project>/.env.apds` |

## Requirements

- `bash` (works with the stock macOS Bash 3.2)
- Upload: the APDS CLI, `go install github.com/tbxark/apds/cmd/apds@latest`
- Android: Android SDK, a Gradle wrapper (`./gradlew`) or `gradle`, and a JDK
  17-23. On macOS the script switches to a local JDK 17/21/23 when the default
  Java is newer; set `ANDROID_JAVA_HOME` to choose one explicitly.
- iOS: macOS with Xcode and signing set up for the scheme. Ad Hoc builds need
  the test devices registered with Apple; automatic signing
  (`-allowProvisioningUpdates`) fetches the profiles.

## Quick start

1. Copy the scripts into your project, for example into `scripts/`:

   ```sh
   cp -R /path/to/apds/examples/build-upload/. <your-project>/scripts/
   ```

2. Create `<your-project>/.env.apds` from `.env.apds.example`, add `.env.apds`
   to your `.gitignore`, and fill in `APDS_SERVER` plus an upload token from
   each APDS project:

   ```sh
   APDS_SERVER="https://apps.example.com"
   APDS_TOKEN_IOS="..."
   APDS_TOKEN_ANDROID="..."
   ```

3. Build and upload:

   ```sh
   scripts/android-upload.sh          # release variant
   scripts/ios-upload.sh              # Ad Hoc IPA
   ```

   Build without uploading with `scripts/android-build.sh` or
   `scripts/ios-build.sh`. Upload an existing package with
   `APDS_SKIP_BUILD=1 scripts/android-upload.sh` (or pass
   `APK_PATH=/path/to/app.apk` / `IPA_PATH=/path/to/app.ipa`).

The scripts find the project root from `ROOT_DIR`, else the git top-level
containing the scripts, else the folder above them. Set `ROOT_DIR` if the app
lives in a subfolder of a monorepo. Outputs default to `build/artifacts/`.

Settings are read from the environment first and then from
`<project>/.env.apds` (or `APDS_ENV_FILE`). Variables exported in the shell or
CI always win over the file.

## Android

The build runs Gradle in `ANDROID_DIR` (default `<root>/android`, else
`<root>`) with task `ANDROID_GRADLE_TASK` (default `assemble<Variant>`) and
copies the newest APK under `build/outputs/apk/` to `ANDROID_ARTIFACT`
(default `build/artifacts/android-<variant>.apk`).

| Variable | Default | Meaning |
| --- | --- | --- |
| `ANDROID_DIR` | `android/` or root | Gradle project directory |
| `ANDROID_VARIANT` | `release` | Build variant; first argument of `android-upload.sh` overrides it |
| `ANDROID_GRADLE_TASK` | `assemble<Variant>` | Gradle task, e.g. `:app:assembleDev` |
| `ANDROID_ARCHS` | `arm64-v8a` | Value for `-PreactNativeArchitectures` (React Native/Expo); set empty to omit |
| `ANDROID_APK_PATH` | auto-detected | Copy this APK instead of searching outputs |
| `ANDROID_JAVA_HOME` | JDK 17-23 | JDK used to run Gradle |
| `ANDROID_ARTIFACT` | `build/artifacts/android-<variant>.apk` | Copied APK path |
| `ANDROID_APDS_TARGET` | `android` | Upload target, picks `APDS_TOKEN_ANDROID` |
| `APDS_SKIP_BUILD` | `0` | `1` reuses the existing artifact |
| `APK_PATH` | built artifact | Existing APK to upload |

Example: a separate dev build uploaded to its own project.

```sh
ANDROID_VARIANT=dev ANDROID_APDS_TARGET=android-dev \
  APDS_TOKEN_ANDROID_DEV="..." scripts/android-upload.sh
```

Extra arguments after the optional variant are forwarded to Gradle, for
example `scripts/android-upload.sh --info`. Environment variables set on the
command line are inherited by Gradle.

## iOS

`ios-build.sh` archives with `xcodebuild archive` and exports with
`xcodebuild -exportArchive`. The workspace or project is detected under
`IOS_DIR` (default `<root>/ios`, else `<root>`); a workspace is preferred.
The scheme defaults to the workspace/project name.

APDS installs builds over the air, so export an Ad Hoc (or development /
enterprise) IPA. The default `IOS_EXPORT_METHOD=release-testing` is Ad Hoc in
recent Xcode versions (use `ad-hoc` on older Xcode; `app-store-connect` is for
the App Store and cannot be installed from APDS). The script writes a temporary
`ExportOptions.plist`; set `IOS_EXPORT_OPTIONS_PLIST` to supply your own
(for example to pin `provisioningProfiles`).

| Variable | Default | Meaning |
| --- | --- | --- |
| `IOS_DIR` | `ios/` or root | Directory to auto-detect the Xcode project in |
| `IOS_WORKSPACE` / `IOS_PROJECT` | auto-detected | Explicit `.xcworkspace` or `.xcodeproj` |
| `IOS_SCHEME` | project name | Scheme to archive |
| `IOS_CONFIGURATION` | `Release` | Build configuration |
| `IOS_TEAM_ID` | none | Apple team ID written to `ExportOptions.plist` |
| `IOS_EXPORT_METHOD` | `release-testing` | Ad Hoc export method |
| `IOS_SIGNING_STYLE` | `automatic` | `automatic` or `manual` (manual needs `IOS_TEAM_ID` or `IOS_EXPORT_OPTIONS_PLIST`) |
| `IOS_EXPORT_OPTIONS_PLIST` | generated | Use this ExportOptions plist instead |
| `ARCHIVE_PATH` | `build/artifacts/<scheme>.xcarchive` | Archive output |
| `IPA_PATH` | `build/artifacts/<scheme>-<method>.ipa` | IPA output / upload input |
| `IOS_APDS_TARGET` | `ios` | Upload target, picks `APDS_TOKEN_IOS` |
| `APDS_SKIP_BUILD` | `0` | `1` reuses the existing IPA |
| `IPA_PATH` | built artifact | Existing IPA to upload |

Extra arguments are forwarded to `xcodebuild archive`, so project-specific
build settings work too:

```sh
scripts/ios-upload.sh MYAPP_INFO_PLIST_SUFFIX=.AdHoc
```

## Uploading

`apds-upload.sh <target> <file>` resolves the token for `<target>` as
`APDS_TOKEN_<TARGET>` (uppercased, `-` becomes `_`), then falls back to
`APDS_TOKEN`. It also accepts `APDS_TOKEN_FILE_<TARGET>`, `APDS_CONFIG_<TARGET>`,
and `APDS_CONFIG`.

| Variable | Meaning |
| --- | --- |
| `APDS_SERVER` | APDS server URL; if unset, the CLI config file is used |
| `APDS_TOKEN_<TARGET>` | Upload token of the matching APDS project |
| `APDS_TOKEN` | Fallback token for any target |
| `APDS_TOKEN_FILE_<TARGET>` | File containing the token |
| `APDS_CONFIG_<TARGET>` / `APDS_CONFIG` | apds CLI config passed as `--config` |
| `APDS_ENV_FILE` | Env file path (default `<root>/.env.apds`) |
| `APDS_NOTES` | Release notes sent with the build |
| `APDS_NOTES_FILE` | File with release notes (mutually exclusive with `APDS_NOTES`) |

The upload prints `Install link: <url>` on success. Any target name works, so
one project can keep separate tokens per environment with
`APDS_TOKEN_<TARGET>`.

```sh
scripts/apds-upload.sh ios build/artifacts/MyApp-release-testing.ipa
APDS_SKIP_BUILD=1 scripts/apds-upload.sh android build/artifacts/android-release.apk
APDS_NOTES="Fix login crash" scripts/apds-upload.sh ios MyApp.ipa
```
