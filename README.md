# <img src="web/public/assets/apds.svg" width="36" height="36" alt="" align="top"> APDS

APDS is a self-hosted service for distributing iOS and Android builds. Register an app in the management console, upload from the browser or CLI, and share the installation link for that version.

## Run locally

Use the Go version in `go.mod` and Node.js 24.

```sh
make install
make gen/all
make gen/conf
npm --prefix web ci --include=dev
make gen/dts
```

Configure the administrator in `config.json`. The default username is `admin`. Set `distribution.admin.password` or pass `APDS_ADMIN_PASSWORD` in the server environment. Use a strong password of 8 to 128 characters. Administrator sessions and the signing key are persisted in SQLite across restarts; you may optionally override the signing secret with `distribution.signing_secret` or `APDS_SIGNING_SECRET`.

```sh
go run ./cmd/app --config ./config.json
npm --prefix web run dev
```

Run the Go server and Vite in separate terminals. Open the URL printed by Vite and sign in with the administrator account.

## Projects and access

Create a project with a platform and app identifier. Use the Android package name or iOS bundle identifier from the built app. Each platform and identifier pair is unique. Choose public downloads or set a project password before issuing upload tokens or uploading a build.

From the project page, administrators can upload packages (with live progress and optional release notes), view, search, edit notes, and delete builds (single or batch), configure project metadata, short links (`/p/<slug>`), build retention limits, download access, publish webhooks, and issue or revoke upload tokens. Each token belongs to one project and its secret is shown once.

Each published version has its own installation link (`/get/<upload_id>`), and each project also provides a stable latest-version link (`/p/<slug>`) with collapsible version history. Extracted app icons are served at `/icons/<upload_id>` under the same project access rules. Every link uses the project's current download policy. A correct password unlocks that project in the browser for 30 minutes. Changing the password or switching between public and password-protected downloads invalidates existing unlocks and any temporary download links. The server also checks authorization on the iOS manifest, icon, and package file routes.

## Find an iPhone UDID

Open `/udid` in Safari on the iPhone, or scan the QR code on that page from a computer. The same tool is linked from iOS installation pages when `distribution.public_base_url` uses HTTPS. No account is required. Download the unsigned profile only if you trust the site, then open Settings → Profile Downloaded and install it within 8 minutes. Copy the UDID in Safari before leaving the result page.

APDS requests only the UDID. It checks the CMS signature and a single-use challenge, without authenticating the signer against an Apple trust chain. Use the result for display only. APDS keeps it in memory until the first view or for 5 minutes, whichever comes first. Restarting the server invalidates pending lookups. Keep callback bodies and `/udid/result/` tokens out of reverse proxy logs.

## CLI

Obtain a project upload token from the administrator. Set `APDS_SERVER` and `APDS_TOKEN`, or pass `--server` and `--token-file` before the command.

```sh
go run ./cmd/apds upload path/to/App.ipa
go run ./cmd/apds upload --notes "Fix login crash" path/to/App.ipa
go run ./cmd/apds --json upload --notes-file CHANGELOG.txt path/to/App.apk
```

Use the token for the package's project. APDS checks the platform and the identifier parsed from the uploaded package before publishing it. The CLI prints the installation link once the upload is confirmed.

## Deploy

Run `make build` for a server with the console embedded and a separate CLI binary. For a container, create `config.json` and run `docker compose up --build -d`. Keep the database and package files on a persistent volume and use one server instance per database and storage directory.

To deploy to a Linux host over SSH as a systemd user service, copy `.env.example` to `.env`, fill in the host and public URL, and run `make deploy`. The first deploy also needs `APDS_ADMIN_PASSWORD` to write the remote `config.json`; later deploys keep that file and roll back automatically if the health check fails.

Serve the administrator console and its API on the same HTTPS origin. Forward `/auth`, `/v1`, `/get`, `/p`, `/udid`, `/icons`, `/files`, and `/uploads` to APDS. Configure `distribution.public_base_url` and `distribution.fileserver.get_base` with HTTPS URLs reachable from the installing devices. Set `distribution.fileserver.put_base` to the upload URL reachable from the console and CLI. The proxy must allow bodies up to the configured upload limit. Configure it to omit query strings on `/get`, `/p`, `/icons`, and `/files` and to preserve APDS's `Cache-Control` headers. Use packages signed for the intended devices.

The project-based model starts with a fresh database. If you have a pre-project development database, configure a new `distribution.database.path` and `distribution.storage.root_dir` for this version.

## Verify

Run `make check`, `make web/lint`, and `make codegen-check`. After editing the API contract, run `make gen/dts` and `make codegen-baseline`.
