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
make gen/dts
```

`make install` installs the pinned generator tools, `make gen/all` generates the Go code, and `make gen/conf` writes a `config.json` if you do not have one. In `config.json`, set `distribution.admin.password` (8 to 128 characters) or pass `APDS_ADMIN_PASSWORD` to the server. The default username is `admin`.

Start the Go server and Vite in separate terminals:

```sh
go run ./cmd/app --config ./config.json
npm --prefix web run dev
```

Open the URL that Vite prints and sign in with the administrator account. To run the CLI from source, use `go run ./cmd/apds`. See [web/README.md](web/README.md) for console-specific settings such as the Vite proxy target.

## Verify

Run these before you open a pull request:

```sh
make check
make web/lint
make codegen-check
```

After you edit the API contract, run `make gen/dts` and `make codegen-baseline`. See [AGENTS.md](AGENTS.md) for the project layout, code generation, style, and testing conventions.

## Pull requests

Describe the behavior change and how you verified it, link relevant issues, and include screenshots for visible console changes.
