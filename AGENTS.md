# Repository Guidelines

## Project Structure

APDS distributes iOS and Android builds. The Go server starts in `cmd/server/` and the CLI lives in `cmd/apds/`. HTTP routes are mounted in `internal/server/`. Distribution handlers live in `internal/service/distribution/`, with business logic in `internal/biz/distribution/`. Protobuf contracts are in `proto/<domain>/v1/`. The database tables are the messages of `proto/database/v1/`, from which [protent](https://github.com/go-sphere/protent) generates the client in `internal/pkg/database/db/`. The React console lives in `web/src/`, with static files in `web/public/`. Go tests sit alongside the code they cover.

## Build and Local Development

- Use the Go version in `go.mod` and Node 24, which CI uses. On a fresh checkout, run `make install`, `make gen/all`, and `make gen/conf` to install pinned tools, generate Go code, and create local configuration.
- Run `go run ./cmd/server --config ./config.json` to start the backend. For the console, run `npm --prefix web ci --include=dev` and `npm --prefix web run dev` in a second terminal. Vite proxies API and upload requests to port 8899 by default.
- Run `make build` to compile the Go binaries and embed the production console. Run `make check` for dependency, lint, and test checks.

## Coding Style and Generation

Run `make fmt` for Go and protobuf formatting. Use Go's standard tab indentation and match the console's two-space TypeScript indentation. Run `npm --prefix web run lint` for Oxlint and `npm --prefix web test` for the Vitest console tests (`*.test.ts(x)` beside the code, with shared helpers in `web/src/test/`). Edit source contracts and schemas, then regenerate their outputs. After distribution API changes, run `make gen/dts` to refresh the TypeScript client. Run `make codegen-check` and refresh `codegen.sha256` with `make codegen-baseline` when protobuf output changes intentionally.

## Testing

Use Go's standard `testing` package and name tests `TestBehavior` in `*_test.go` files. Use `t.TempDir()` for test files and `httptest` for HTTP handlers. Run `make test` for the full Go suite or `go test ./cmd/apds` for the CLI flow. `server backup` is covered by `internal/backup`, `cmd/server` and a restore round trip in `cmd/apds`.

## Commits and Pull Requests

Follow the history's `feat: Initial commit` example with short, imperative subjects and a type prefix. Describe the behavior change and validation in the PR, link relevant issues, and include screenshots for visible console changes.
