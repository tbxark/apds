# <img src="web/public/assets/apds.svg" width="36" height="36" alt="" align="top"> APDS

APDS is a self-hosted service for distributing iOS and Android builds. Register an app in the management console, upload builds from the browser or the CLI, and share the installation link for each version.

- One link per version (`/get/<upload_id>`) and a stable latest-version link per project (`/p/<slug>`).
- Public or password-protected downloads, set per project.
- Upload tokens scoped to a single project, for CI.
- Release notes, build retention limits, and publish webhooks.
- A built-in iPhone UDID lookup page.

## Quick start

1. [Deploy the server](#deploy) and sign in to the console as the administrator.
2. Create a project, then issue an upload token for it.
3. [Install the CLI](#cli) and upload a build:

   ```sh
   go install github.com/tbxark/apds/cmd/apds@latest
   APDS_SERVER=https://apps.example.com APDS_TOKEN=<token> apds upload App.ipa
   ```

4. Open the printed installation link on the device.

## Deploy

### Try it without a config file

The server starts with no config file at all: it uses the defaults (data in `./var`, listening on `0.0.0.0:8899`) and, because no sign-in method is configured, generates an administrator password on first start and prints it once to stderr (not to the log file):

```sh
docker run -d --name apds -p 8899:8899 -v apds-data:/app/var \
  -e APDS_PUBLIC_BASE_URL=http://<this machine's address>:8899 ghcr.io/tbxark/apds:latest
docker logs apds   # sign in as "admin" with the printed password
```

`APDS_PUBLIC_BASE_URL` overrides `distribution.public_base_url` (default `http://localhost:8899`), which every link and QR code uses. The generated password is kept in the database and stays valid across restarts until you configure `admin.password_hash` or GitHub sign-in. iOS installs need HTTPS, so for real use put the server behind a [reverse proxy](#reverse-proxy) and write a config file as below.

### Configuration

The server reads a JSON config file. [`config.example.json`](config.example.json) is a template to copy. Any field you leave out falls back to its default, so a minimal `config.json` is enough:

```json
{
  "distribution": {
    "admin": { "password_hash": "$2a$12$...output of apds hash-password..." },
    "public_base_url": "https://apps.example.com"
  }
}
```

| Setting | Meaning |
| --- | --- |
| `distribution.admin.username` / `password_hash` | Console administrator. The username defaults to `admin`. `password_hash` is a bcrypt hash; [create it with `apds hash-password`](#admin-password). Optional when [GitHub sign-in](#github-sign-in) is configured. |
| `distribution.admin.github` | Optional GitHub sign-in: `client_id`, `client_secret`, and `allowed_users`. |
| `distribution.public_base_url` | HTTPS origin that users open in a browser. Installing devices download packages from `<public_base_url>/files`, and the console and the CLI upload to `<public_base_url>/uploads`. |
| `distribution.download_base_urls` | Optional extra origins for the install pages (`/get`, `/p`), package downloads, icons and `/updates`. A request whose `Host` matches one of them, or `public_base_url`, gets links on that origin; any other `Host` falls back to `public_base_url`. Use it when the same server is reached under two domains, for example an internal one as `public_base_url` and a public one behind a reverse proxy. The console, uploads, GitHub sign-in and webhooks always use `public_base_url`. The proxy must pass the public `Host` through (`proxy_set_header Host $host;` in nginx); `X-Forwarded-Host` is not read. |
| `distribution.database.path`, `distribution.storage.root_dir` | SQLite database and package storage. They default to `./var/apds.db` and `./var/uploads`. |
| `distribution.database.auto_migrate` | Update the database schema on start; the default is `true`. See [Upgrade](#upgrade). |
| `distribution.upload.max_bytes` | Upload size limit. The default is 512 MiB. |
| `distribution.upload.max_pending_per_token`, `max_pending_total` | How many uploads may wait to be finalized, for one upload token and for the server overall (defaults 16 and 64). Each can hold up to `max_bytes` on disk until the hourly sweep removes it after `sweep.pending_ttl_seconds`, so these cap the space a leaked token can fill. Further requests get HTTP 429. |
| `distribution.upload.grant_ttl_seconds` | How long an upload URL stays valid after the console or the CLI asks for one. The default is 300. Configs from earlier versions may set it as `fileserver.key_ttl_seconds`, which is still read; set only one of the two. |
| `distribution.backup.dir`, `interval_hours`, `keep` | [Scheduled backups](#scheduled-backups). Off while `dir` is empty; otherwise a backup every `interval_hours` (default 24, 1..720), keeping the newest `keep` (default 7). |
| `distribution.sweep.enabled`, `interval_seconds`, `pending_ttl_seconds` | The periodic sweep, on by default and run every 3600 seconds, removes uploads that were never finalized once they are `pending_ttl_seconds` old (default 86400, at least `grant_ttl_seconds` + 60) and expired console sessions. |
| `distribution.install_page.title`, `logo_url` | Name and optional logo shown on install pages. The title also names the UDID lookup profile. The default title is `App Distribution`. |
| `distribution.webhook.allow_private` | Whether project webhooks may be sent to loopback, private, and link-local addresses. The default is `false`; set it to `true` when the receiver is on your internal network. Upgrading from a version that allowed these addresses needs this if you use such a webhook. |
| `api.http.read_timeout_seconds` | Read timeout for ordinary requests; 0 uses 30 seconds. Uploads are not bound by it and only fail after 60 seconds without receiving data. |
| `api.http.trusted_proxies` | IPs or CIDRs of the reverse proxies whose `X-Forwarded-For` APDS trusts. Set it when running behind a proxy; otherwise every client shares the proxy's address and its login rate limit. |
| `api.http.address` | Listen address. The default is `0.0.0.0:8899`; `config.example.json` uses `127.0.0.1:8899` for a server behind a local reverse proxy. |
| `log.level`, `log.file`, `log.console` | Log level (default `info`), the log file with its rotation (`file_name`, `max_size` in MB, `max_backups`, `max_age` in days), and console output (`console.disable`). |

Unknown keys in `config.json` are rejected at startup.

Administrator sessions and the signing key are stored in SQLite, so they survive restarts. To override the signing secret, set `distribution.signing_secret` or `APDS_SIGNING_SECRET` to at least 32 random characters, for example the output of `openssl rand -hex 32`; a shorter value is rejected at startup.

### Admin password

The config stores a bcrypt hash, never the password. Create the hash with the CLI:

```sh
apds hash-password              # prompts for a password twice, prints the hash
apds hash-password --generate   # makes a random password, prints it to stderr and the hash to stdout
echo -n 'secret-pass' | apds hash-password
```

Without a local Go toolchain, run the CLI from the image: `docker run --rm -it --entrypoint /apds ghcr.io/tbxark/apds:latest hash-password`.

Copy the printed `$2a$12$...` value into `distribution.admin.password_hash`. A password is 8 to 72 bytes. Changing the hash signs out every password session. Hashes from other bcrypt tools, such as `htpasswd -nbBC 12 "" 'password'` (drop the leading `:`), also work. Leave `password_hash` empty to turn password sign-in off.

### GitHub sign-in

You can sign in to the console with GitHub, with the administrator password, or both. The login page shows each method you configure.

1. Create an OAuth app at <https://github.com/settings/developers>. Set its callback URL to `<public_base_url>/auth/callback/github`. Earlier versions used `/auth/github/callback`; add the new URL to an existing app before you upgrade.
2. Add the app and the GitHub usernames that may sign in:

   ```json
   {
     "distribution": {
       "admin": {
         "github": {
           "client_id": "<client id>",
           "client_secret": "<client secret>",
           "allowed_users": ["your-github-name"]
         }
       }
     }
   }
   ```

`allowed_users` is required; without it every GitHub account would be an administrator. Removing a user from the list ends that user's sessions at the next request. Leave `admin.password_hash` empty to turn password sign-in off.

The first sign-in under each username records that GitHub account's numeric ID, and later sign-ins under the name must come from the same account. GitHub releases a username when its owner renames, so this keeps whoever registers the old name from taking over the console. If you move to a new GitHub account under the same name, remove the record with `sqlite3 var/apds.db "DELETE FROM system_kvs WHERE key = 'github_account:<name in lower case>'"` while the server is stopped.

### Docker

Prebuilt images are published to GitHub Container Registry for `linux/amd64` and `linux/arm64` as `ghcr.io/tbxark/apds`:

- `ghcr.io/tbxark/apds:latest` — the newest release (built when a `v*` tag is pushed, or by a manual run of the workflow), not every commit on `master`
- `ghcr.io/tbxark/apds:<version>` — a release tag, e.g. `v1.0.0`

Until the first release tag is published, build the image yourself (see [Build the image locally](#build-the-image-locally)).

#### Run with Docker Compose

```sh
git clone https://github.com/tbxark/apds.git
cd apds
cp config.example.json config.json
# edit config.json as above, then:
mkdir -p var && sudo chown 65532:65532 var
docker compose up -d
```

The compose file pulls `ghcr.io/tbxark/apds:latest`. To pin a version, set `APDS_TAG` (in the environment or in a `.env` file next to the compose file), for example `APDS_TAG=v1.0.0 docker compose up -d`. To upgrade, run `docker compose pull && docker compose up -d`.

Set `api.http.address` to `0.0.0.0:8899` in the `config.json` you mount: the `127.0.0.1` default in `config.example.json` is not reachable through the published port. Through the published port the proxy's address is the Docker bridge gateway, not `127.0.0.1`, so set `api.http.trusted_proxies` to that network's CIDR (see `docker network inspect apds_default`). The container listens on port 8899, published on the host's loopback only so a [reverse proxy](#reverse-proxy) can terminate HTTPS in front of it, and keeps its database, uploads and logs in `./var`. The container runs as the non-root user 65532, so create the directory with that owner first: `mkdir -p var && sudo chown 65532:65532 var`. Keep it on a persistent volume, and run one server instance per database and storage directory. Compose health-checks the server with `apds health`, which fails when the server cannot read its database or storage directory (`/healthz` then answers 503 and the cause is logged).

#### Run with docker run

```sh
mkdir -p var && sudo chown 65532:65532 var
docker run -d --name apds \
  --restart unless-stopped \
  --stop-timeout 40 \
  -p 127.0.0.1:8899:8899 \
  -v "$PWD/config.json:/config/config.json:ro" \
  -v "$PWD/var:/app/var" \
  ghcr.io/tbxark/apds:latest
```

The image's default command reads `/config/config.json`, its data directory is `/app/var` (relative paths in the config resolve against `/app`), and it exposes port 8899. On shutdown the server gives in-flight uploads and downloads 30 seconds to finish, so `--stop-timeout 40` (and `stop_grace_period` in the compose file) keeps Docker from killing it first. The same config requirements as above apply (`api.http.address`, `trusted_proxies`, and ownership of `var`). Check the server with `docker exec apds /apds health --server http://127.0.0.1:8899`.

#### Build the image locally

Uncomment the `build:` block in `docker-compose.yaml`, then run `docker compose up --build -d`. Without Compose, `make build/docker` builds a local `ghcr.io/tbxark/apds:<version>_<timestamp>` image for the current architecture, and `make build/multi-docker` builds for linux/amd64 and linux/arm64 and pushes it to GHCR.

#### Publish an image

`.github/workflows/docker.yml` builds and pushes the multi-arch image with `TBXark/docker-action@v1.1.0`. It runs only on:

- pushing a `v*` tag — the image is tagged with the tag name and `latest`;
- manual dispatch — **Actions → Build and Publish Docker Image → Run workflow**, with an optional `version` input (default `latest`).

The workflow pushes to `ghcr.io` using `GITHUB_TOKEN`. Pushing to a backup registry is optional and enabled by setting the repository secrets `BACKUP_REGISTRY`, `BACKUP_USERNAME` and `BACKUP_PASSWORD`.

### systemd over SSH

To deploy to a Linux host as a systemd user service:

1. Copy `config.example.json` to `config.deploy.json` in the repository root and fill it in: your URLs, a [password hash](#admin-password) and/or [GitHub sign-in](#github-sign-in). It is gitignored, so it can hold secrets.
2. Copy `.env.example` to `.env` and set `DEPLOY_HOST` (an SSH host alias or `user@host`).
3. Run:

   ```sh
   make deploy
   ```

`make deploy` copies `config.deploy.json` to the host as `config.json` whenever the two differ, and never generates or edits it. The server creates the database and storage directories named in the config. If the health check fails, the deploy rolls back both the binaries and `config.json`. This path builds from source, so it needs Go and Node.js 24 on the machine you deploy from.

### Build from source

`make build` produces a server with the console embedded and a separate CLI binary in `build/<os>_<arch>/`.

### Reverse proxy

Serve the console and its API on the same HTTPS origin. Forward every path to APDS: the console (`/`, `/assets`) and the API and install routes (`/auth`, `/v1`, `/get`, `/p`, `/udid`, `/icons`, `/files`, `/uploads`, `/updates`, `/healthz`).

- Allow request bodies up to the configured upload limit.
- Omit query strings on `/get`, `/p`, `/icons`, `/files`, and `/auth/callback/github` in your access logs. APDS's own access log never records query strings.
- Preserve APDS's `Cache-Control` headers.
- Sign iOS builds for the devices that will install them.

## Backup and upgrade

APDS keeps everything in two places: the SQLite database (`distribution.database.path`: projects, builds, upload tokens, sessions and, unless you set `distribution.signing_secret`, the key that signs download links) and the package store (`distribution.storage.root_dir`: packages and icons). Back up both together, and keep `config.json` yourself; it is not part of the backup.

### Back up

`server backup` copies both into a new directory. The server can keep running: the database is read through a consistent snapshot, so no downtime is needed.

```sh
server backup --config config.json --to var/backups/2026-01-31
# Docker:  docker compose exec apds /main backup --config /config/config.json --to /app/var/backups/2026-01-31
# systemd: cd ~/apds && ./server backup --config config.json --to var/backups/2026-01-31
```

The backup directory holds `apds.db`, `uploads/` and `apds-backup.json`. It is private to the user that ran the command, because the database contains password hashes and webhook secrets. Treat it like `config.json`, and copy it off the host: a backup on the same disk does not survive the disk.

- The snapshot is taken first and the packages are copied after it, then every file that a published build needs is checked. If one is missing (for example a build was deleted while the copy ran) the command exits with status 1 and names it: run it again.
- Run it again into the same directory to refresh that backup. Packages never change once stored, so only new ones are copied. Packages of builds you have deleted since stay in the directory; use a new directory when you want a clean copy.
- The new snapshot replaces the directory's `apds.db` only after every package it needs has been copied, and `apds-backup.json` is then marked `"complete": true`. A refresh that fails or is interrupted leaves the earlier backup as it was.
- Choose a directory outside `storage.root_dir`. `server backup` refuses a non-empty directory that is not an earlier backup.

### Scheduled backups

Set `distribution.backup.dir` and the server takes the same backup on its own, by default once a day, keeping the newest 7:

```json
{ "distribution": { "backup": { "dir": "/backups/apds", "interval_hours": 24, "keep": 7 } } }
```

Each run writes a new directory, `apds-<UTC time>` (for example `apds-20260131T030000Z`), that you restore exactly like one written by `server backup`. A package already in the previous backup is hard-linked rather than copied, so a week of daily backups takes little more space than one; on a file system without hard links it is copied. Once a run completes, backups beyond `keep` and failed runs before it are deleted, and only directories named `apds-<time>` are ever touched. The first run comes a minute after start when the newest backup is older than the interval, and each result is logged.

Put `dir` on another disk (in Docker, mount a second volume), or sync it elsewhere with a tool such as `rsync` or `restic`; a backup on the data disk does not survive the disk. It may not contain, or lie inside, `storage.root_dir` or the database.

### Restore

1. Stop the server, and check that the backup's `apds-backup.json` says `"complete": true`.
2. Move the current `apds.db`, `apds.db-wal` and `apds.db-shm` (if present) and the `uploads` directory aside. A stale `-wal` file next to a restored database corrupts it, so none of them may remain at the old path.
3. Copy `apds.db` from the backup to `distribution.database.path` and `uploads/` to `distribution.storage.root_dir`. In Docker these are under `./var`, owned by user 65532.
4. Start the server and open an install link to check it.

Sessions, upload tokens and project passwords come back with the database. Download links and unlock cookies issued before the backup keep working only if the signing key is the same: it is in the database unless `signing_secret` is set, in which case keep that value.

### Upgrade

1. Take a backup.
2. Deploy the new version: `docker compose pull && docker compose up -d` (or `docker compose up --build -d` when building locally), `make deploy`, or replace the binaries.
3. On start the server updates the database schema in place when `distribution.database.auto_migrate` is on (the default). It adds tables, columns and indexes and does not drop anything.

`make deploy` rolls the binaries and `config.json` back when the health check fails, but not the database. To go back to an older version after a new one has started, restore the backup from step 1 together with the older binaries. The database records the schema version of the newest server that migrated it, and an older server refuses to start on it (`database schema version N is newer than this server's M`) rather than run against a layout it does not know.

### Storage health

The overview and **Settings** show how much space the packages take and how much is free on the disk that holds `distribution.storage.root_dir`. When free space drops under 5% of the disk or under two maximum-size uploads, the console shows a warning and each periodic sweep logs one. Delete old builds or lower retention limits before the disk fills: the database usually shares the disk and cannot save changes on a full one.

Open **Settings → Storage health** and press **Check storage** to compare the files on disk with the database. The check changes nothing. It reports:

- **Orphan files**: files under `builds/<id>/` that no build or pending upload uses and that are more than an hour old, typically left by a crash or a failed delete. **Remove orphan files** deletes them after a confirmation. This is the only way they are deleted; the periodic sweep just writes a warning to the log.
- **Other files**: anything outside the `builds/<id>/` layout. They are counted and never removed.
- **Builds with a missing package**: published builds whose package file is gone. Delete those builds from their project, or restore the files from a backup.

## Projects and access

Create a project with a platform and an app identifier: the Android package name or the iOS bundle identifier of the built app. Each platform and identifier pair is unique. Choose public downloads, or set a project password, before you issue upload tokens or upload a build.

From the project page, administrators can:

- upload packages with live progress and optional release notes;
- view, search, edit notes on, and delete builds, one at a time or in batches;
- configure project metadata, the short link (`/p/<slug>`), build retention limits, download access, and publish webhooks;
- issue and revoke upload tokens. Each token belongs to one project, and its secret is shown once.

A project's publish webhook is sent by the server, and the "test" button shows the start of the response. By default it may not reach loopback, private, link-local, or carrier-grade NAT addresses, checked at connection time so a host name cannot be redirected to one; set `distribution.webhook.allow_private` to `true` to deliver to an internal service. A delivery that gets no answer, or an HTTP 408, 429, or 5xx, is retried twice (after 1 and 5 seconds); other responses are final. Failures are written to the log.

A project's webhook has a **message format**. **APDS JSON** (the default) sends the payload below, for a receiver you write. **Feishu / Lark**, **DingTalk** and **WeCom** bots get a Chinese chat message, and a **Slack** incoming webhook an English one: app name, version and build, platform, the first 500 characters of the release notes, and the install link. Paste the bot's webhook URL. For Feishu and DingTalk, the signing secret is the bot's own (加签) secret, applied the way that service expects; WeCom and Slack keep their credentials in the URL. These services answer HTTP 200 even when they reject a message, so APDS also reads the error code in their reply, and the test button shows the bot's reason, such as a signature mismatch.

With the APDS JSON format, each delivery is a `POST` with a JSON body and these headers:

- `X-APDS-Event`: `build.published` when a build becomes ready, or `webhook.test` from the test button (which has no `build` field);
- `X-APDS-Signature`: present when the project has a signing secret; `sha256=` followed by the hex HMAC-SHA256 of the raw request body, keyed with the secret. Compute it over the bytes you received, before parsing, and compare in constant time.

```json
{
  "event": "build.published",
  "timestamp": "2026-01-02T03:04:05Z",
  "project": { "id": "1", "name": "Demo", "slug": "demo", "platform": "ios", "bundle_id": "com.example.demo", "project_url": "https://apps.example.com/p/demo" },
  "build": {
    "upload_id": "…", "app_title": "Demo", "bundle_id": "com.example.demo", "bundle_version": "1.2.0", "build_number": "42",
    "release_notes": "…", "file_size": 12345678, "install_url": "https://apps.example.com/get/…", "icon_url": "https://apps.example.com/icons/…",
    "upload_source": "github-actions", "created_at": "2026-01-02T03:03:50Z", "ready_at": "2026-01-02T03:04:05Z"
  }
}
```

`upload_source` is `admin` for console uploads, otherwise the upload token's name. `build_number`, `release_notes` and `icon_url` are left out when empty.

Deleting a project removes its pending uploads and upload tokens. It is refused while the project has published builds, unless you force it, which deletes those builds too. Deleting also revokes the project's upload tokens first, so a CI job cannot add a new upload midway.

Every version has its own installation link (`/get/<upload_id>`). Each project also has a stable latest-version link (`/p/<slug>`) with a collapsible version history. Extracted app icons are served at `/icons/<upload_id>` under the same access rules.

Installed apps can check for updates with `GET /updates?platform=ios|android&bundle_id=<id>&bundle_version=<version>&build_number=<number>`. Send the app's own version: `CFBundleShortVersionString` and `CFBundleVersion` on iOS, `versionName` and `versionCode` on Android. At least one of the two is required. The server resolves the project by platform and identifier and returns `latest`, the most recently published ready build (`upload_id`, `bundle_version`, `build_number`, `release_notes`, `file_size`, `install_url`, `icon_url`, `ready_at`), and `update_available`, which is true only when `latest` is newer than the client:

- iOS compares `bundle_version` first, then `build_number`; Android compares `build_number` (the version code) first, then `bundle_version`.
- Values compare as dotted numbers (`1.10` is newer than `1.9`). A value that is missing or not dotted numeric, such as `1.2.0-beta`, is skipped; when nothing decides, `update_available` is false.
- Because `latest` is the most recently published build, deleting a bad release makes the previous one `latest`, and clients that already installed the deleted build are not told to go back.

Copy-ready Swift and Kotlin clients are in [`examples/update-check`](examples/update-check/).

Lookup is by project, so a client whose build was cleaned up still receives the latest build; unknown projects and projects without a ready build return `update_available: false` with `latest: null`. Password-protected projects are not exposed by this endpoint and return the same empty response.

Every link follows the project's current download policy. A correct password unlocks that project in the browser for 30 minutes, and the download links on a page opened while unlocked work for an hour, so a slow download can finish or resume. Changing the password, or switching between public and password-protected downloads, invalidates existing unlocks and temporary download links. The server also checks authorization on the iOS manifest, icon, and package file routes.

## CLI

The `apds` CLI uploads builds from a terminal or a CI job. `apds --help`, `apds upload --help`, and `apds hash-password --help` document every flag, environment variable, output format, and exit status (0 success, 1 failure, 2 usage error, 3 credentials refused), so the CLI is self-describing for scripts and coding agents.

### Install

Each release has prebuilt binaries for Linux, macOS and Windows on amd64 and arm64, with a `checksums.txt`. The archive names carry no version, so the newest one is always at the same URL:

```sh
curl -fsSL https://github.com/tbxark/apds/releases/latest/download/apds_linux_amd64.tar.gz | tar -xz apds
sudo install apds /usr/local/bin/
```

[`scripts/install-cli.sh DIR`](scripts/install-cli.sh) does the same for the current platform, checks the checksum, and falls back to `go install` when there is no release binary. With Go installed you can also build it yourself:

```sh
go install github.com/tbxark/apds/cmd/apds@latest
```

This needs the Go version in [`go.mod`](go.mod) or newer. The binary goes to `$(go env GOPATH)/bin`, usually `~/go/bin`. Add that directory to your `PATH` if `apds` is not found. Re-run the command to update.

If you build from a checkout, `make install/apds` installs the same binary, and `make build` also writes it to `build/`.

### Configure

You need the server URL and a project upload token, which an administrator issues from the project page. Provide them in any of these ways. Each list is in priority order.

| | Server | Token |
| --- | --- | --- |
| 1 | `--server URL` | `--token-file PATH` |
| 2 | `APDS_SERVER` | `APDS_TOKEN` |
| 3 | `server` in the config file | `token` in the config file |

The config file is `~/.config/apds/config.json`, or `$XDG_CONFIG_HOME/apds/config.json`. Use `--config PATH` or `APDS_CONFIG` to point elsewhere; a path you name must exist.

```json
{
  "server": "https://apps.example.com",
  "token": "<upload token>"
}
```

The token is a secret. Keep the config file private (`chmod 600`), and in CI pass the token through a secret environment variable.

### Upload

```sh
apds upload path/to/App.ipa
apds upload --notes "Fix login crash" path/to/App.ipa
apds --json upload --notes-file CHANGELOG.txt path/to/App.apk
```

The connection flags `--server`, `--token-file`, `--config`, and `--json` can go before or after the command. Use the token that belongs to the package's project. APDS checks the platform and the identifier parsed from the package before it publishes the build. Once the upload is confirmed, the CLI prints the installation link. With `--json` it prints the build as JSON, and on failure it exits with a non-zero status.

Ready-to-copy Android and iOS build-and-upload scripts live in [`examples/build-upload`](examples/build-upload/).

### GitHub Actions

The repository is also a GitHub Action that installs the CLI and uploads a build. It sets the `install-url` output:

```yaml
- uses: tbxark/apds@master # pin a release tag, such as @v1.0.0, once one exists
  id: apds
  with:
    server: https://apps.example.com
    token: ${{ secrets.APDS_TOKEN }}
    file: build/App.ipa
    notes: ${{ github.event.head_commit.message }}
- run: echo "Install from ${{ steps.apds.outputs.install-url }}"
```

It downloads the release binary for the tag it runs at, or the latest release for a branch, and builds the CLI with `go install` when no release binary exists.

### Coding agents

[`skills/apds`](skills/apds/SKILL.md) is a skill that teaches coding agents such as Claude Code and Codex to upload builds with the CLI: picking the right project token, spotting packages that devices will refuse, handling failures, and setting up CI. Install it into your app's repository:

```sh
npx skills add tbxark/apds --skill apds
```

### Errors

A failed API request, including an upload or `/updates`, returns its HTTP status with `{"success": false, "code": <code>, "message": "..."}`. Each code means one thing across the API, so scripts can branch on it:

| Code | Status | Meaning |
| --- | --- | --- |
| 1001 | 400 | Invalid parameter |
| 1002 | 401 | Missing or invalid credentials |
| 1003 | 403 | The credentials may not do this, for example a token used for another project |
| 1004 | 500 | Storage operation failed |
| 2001 | 404 | Build not found |
| 2002 | 400 | The file is not an `.ipa` or `.apk` |
| 2003 | 400 | The file is not a valid app package |
| 2004 | 409 | The package has not been uploaded yet |
| 2005 | 410 | The upload URL expired; start the upload again |
| 2006 | 413 | The package exceeds `upload.max_bytes` |
| 2007 | 400 | The file type does not match the project's platform |
| 2008 | 422 | The package's app identifier does not match the project |
| 2009 | 429 | Too many uploads are waiting to be finalized |
| 3001 | 404 | Project not found |
| 3002 | 409 | A project already uses this platform and app identifier |
| 3003 | 409 | The project still has builds |
| 3004 | 409 | A project already uses this short link |
| 3005 | 502 | Webhook delivery failed |
| 4001 | 404 | Upload token not found |

## Find an iPhone UDID

Open `/udid` in Safari on the iPhone, or scan the QR code on that page from a computer. iOS installation pages link to the same tool when `distribution.public_base_url` uses HTTPS. No account is required.

1. Download the profile. Do this only if you trust the site; the profile is unsigned.
2. Open Settings → Profile Downloaded and install it within 8 minutes.
3. Copy the UDID in Safari before you leave the result page. If it doesn't appear automatically, tap **View UDID**.

APDS requests only the UDID. It checks the CMS signature and a single-use challenge, but it does not authenticate the signer against an Apple trust chain, so use the result for display only. APDS keeps the UDID in memory until the first result form submission or for 5 minutes, whichever comes first. The iOS Profile Service can fetch the page before Safari opens it without using up the result. Restarting the server invalidates pending lookups. Keep callback bodies and `/udid/result/` tokens out of reverse proxy logs.

## Contributing

To run APDS locally or work on the code, see [CONTRIBUTING.md](CONTRIBUTING.md).

## License

APDS is released under the [MIT License](LICENSE).
