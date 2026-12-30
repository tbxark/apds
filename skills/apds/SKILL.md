---
name: apds
description: Upload iOS (.ipa) and Android (.apk) builds to an APDS server with the `apds` CLI and hand back the installation link. Use whenever the user wants to get a build onto testers' devices through APDS, mentions apds, APDS_SERVER, APDS_TOKEN or .env.apds, asks to wire APDS uploads into CI, GitHub Actions or a build script, or hits an apds error - including 上传 ipa/apk, 发测试包, 内测分发, 打包上传, 生成安装链接. Not for App Store, TestFlight or Google Play submission, and not for deploying or developing the APDS server itself.
---

# APDS

APDS is a self-hosted service that distributes test builds. The `apds` CLI does one main thing: upload a package and print its installation link. `apds --help` and `apds upload --help` are the authority on flags, settings and output, and they match the installed version, so read them instead of guessing. This page covers what they don't.

## Know what the CLI can't do

The commands are `upload`, `health` and `hash-password`. Creating projects, issuing or revoking tokens, and listing, editing or deleting builds happen in the web console, signed in as an administrator. When a task needs one of those, tell the user what to do there rather than looking for a command or calling the HTTP API: an upload token is refused everywhere except uploading.

## Upload a build

### 1. Find the CLI

If `apds --version` fails, install it:

```sh
go install github.com/tbxark/apds/cmd/apds@latest   # lands in $(go env GOPATH)/bin
```

Without Go, use the prebuilt binary from <https://github.com/tbxark/apds/releases>, if there is one for the platform.

### 2. Match the token to the package

A token belongs to one project, and a project is one platform plus one app identifier. An app's iOS and Android builds therefore need two tokens, and so does a dev variant with its own identifier.

- Look for settings where the project keeps them: `APDS_*` environment variables, a `.env.apds` file, or `~/.config/apds/config.json`. The CLI does not read `.env.apds` itself; that file belongs to the example scripts below, and usually holds one `APDS_TOKEN_<TARGET>` per project.
- The config file holds a single token, and an exported `APDS_TOKEN` silently overrides it. With several projects, set the token per command.
- Check that a token is present without displaying it. Tokens are secrets, so keep them out of your output, literal command lines and committed files. This passes one through without showing it:

```sh
(set -a; . ./.env.apds; set +a; APDS_TOKEN="$APDS_TOKEN_IOS" apds upload --json build/App.ipa)
```

If the server or token is missing, ask the user. An administrator issues tokens on the project page, and each is shown only once.

### 3. Check that the package can be installed

The server checks the platform and identifier, not whether a device will accept the package, so an unusable build uploads without complaint and fails on the tester's phone.

- **Right build**: make sure the file is the one the user means, not a leftover in the output folder. Compare its version with the version they named or the changelog entry you are quoting: `Info.plist` inside an IPA, `aapt2 dump badging` or Gradle's `output-metadata.json` for an APK. If they disagree, ask before uploading.
- **iOS signing**: the IPA must be signed Ad Hoc, Development or Enterprise. An App Store export cannot be installed from APDS. This prints `0` for a package that won't install:

  ```sh
  unzip -p App.ipa 'Payload/*.app/embedded.mobileprovision' | grep -a -c -E 'ProvisionedDevices|ProvisionsAllDevices'
  ```

  If it does, stop and say so; the fix is to export again (`release-testing` in current Xcode, `ad-hoc` in older versions).
- **iOS devices**: an Ad Hoc or Development build installs only on devices in its profile. A tester can read their UDID at `<server>/udid`; adding it means updating the profile and exporting again.
- **iOS needs HTTPS**: over plain `http://` the link opens but iOS refuses to install.
- **Android**: only `.apk` works. Build an APK if the project produces an `.aab`.

### 4. Upload

Uploading publishes: the build becomes the project's latest version at once and may notify people through a webhook, and the CLI cannot undo it. A request to upload or send a build is enough to go ahead. A request to only build or package is not, so ask first.

```sh
apds upload --json --notes "Fix login crash" build/App.ipa
```

Testers read the release notes, so write what changed for them, in their language, within 4000 characters. Leave them out if you don't know what changed.

### 5. Report

Give the user the links from the JSON, and the version and build number so they can tell it is the right package:

- `install_url`: this exact build.
- `project.project_url`: always the latest build; the one to pin in a chat or wiki.

## When it fails

Go by the exit status, then the message on stderr:

| Exit | Meaning | What to do |
| --- | --- | --- |
| 1 | Network failure, or the server rejected the package | For a network error, run `apds health --server URL` (it ignores the config file), then upload again. A rejected package fails the same way every time: fix the cause in the message. |
| 2 | Bad argument, or missing server or token | Fix the command or settings. |
| 3 | The server refused the token | Don't retry. The token is wrong or revoked; ask for a new one. |

A platform or identifier mismatch almost always means the token of another project, for example the iOS token with an APK. Don't change the app's identifier to get past it.

A retry starts a new upload, so there is nothing to resume or clean up.

## Automate it

Prefer what the APDS repository already provides over a new script:

- **GitHub Actions**: the repository is itself an action.

  ```yaml
  - uses: tbxark/apds@master # pin a release tag or commit SHA when possible
    id: apds
    with:
      server: https://apps.example.com
      token: ${{ secrets.APDS_TOKEN_IOS }}
      file: build/App.ipa
      notes: ${{ github.event.head_commit.message }}
  - run: echo "${{ steps.apds.outputs.install-url }}"
  ```

  Tell the user which secrets to create; don't ask them to paste a token into the chat.
- **Local build and upload**: copy the Gradle and Xcode scripts from [`examples/build-upload`](https://github.com/tbxark/apds/tree/master/examples/build-upload). They read `.env.apds`, which must be in `.gitignore`.
- **Other CI**: put `APDS_SERVER` and `APDS_TOKEN` in the CI's secret store and run `url=$(apds upload build/App.ipa)`; stdout carries only the link.
- **Update prompts inside the app**: see [`examples/update-check`](https://github.com/tbxark/apds/tree/master/examples/update-check).
