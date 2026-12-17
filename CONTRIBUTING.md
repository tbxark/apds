# Contributing to APDS

This guide covers local development. For installation and usage, see the [README](README.md).

## Prerequisites

- The Go version in `go.mod`
- Node.js 24, which CI also uses

## Run locally

```sh
make install
make gen/all
make gen/conf
npm --prefix web ci --include=dev
```

`make install` installs the pinned generator tools, `make gen/all` generates the Go code, and `make gen/conf` writes a `config.json` if you do not have one. In `config.json`, set `distribution.admin.password_hash` to the output of `go run ./cmd/apds hash-password`. The default username is `admin`. For local development also point `distribution.public_base_url`, `fileserver.put_base` and `fileserver.get_base` at `http://localhost:8899` (with the `/uploads` and `/files` suffixes), and set `api.http.address` to `127.0.0.1:8899`; the example's `apps.example.com` URLs would send console uploads to a host that is not yours.

Start the Go server and Vite in separate terminals:

```sh
go run ./cmd/server --config ./config.json
npm --prefix web run dev
```

Open the URL that Vite prints and sign in with the administrator account. To run the CLI from source, use `go run ./cmd/apds`. See [web/README.md](web/README.md) for console-specific settings such as the Vite proxy target.

## Verify

Run these before you open a pull request:

```sh
make check
make web/lint
make web/test
make codegen-check
```

After you edit the API contract, run `make gen/dts` and `make codegen-baseline`. See [AGENTS.md](AGENTS.md) for the project layout, code generation, style, and testing conventions.

## Pull requests

Describe the behavior change and how you verified it, link relevant issues, and include screenshots for visible console changes.
