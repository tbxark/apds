# APDS Web

React management console for APDS, styled with shadcn/ui (Radix Vega) and Tailwind CSS. The Go server serves the version installation pages and applies each project’s download policy.

## Local development

From the repository root, install the Go generation tools with `make install`, then run:

```sh
npm --prefix web ci --include=dev
npm --prefix web run dev
```

In a second terminal, run `go run ./cmd/server --config ./config.json`. Vite proxies the API, upload, install, and file routes (see `vite.config.ts`) to `http://localhost:8899` by default. To use a different Go listener, set `VITE_DEV_API_TARGET` in `web/.env.local` before starting Vite, and use the same origin in `distribution.fileserver.put_base` so the browser's upload requests also go through the proxy. For example:

```dotenv
VITE_DEV_API_TARGET=http://127.0.0.1:9000
```

Sign in with the deployment’s administrator account. Create a project for a platform and app identifier, then upload from the project grid or details page. The project’s token tab issues credentials for the CLI. System Settings displays the server’s effective deployment configuration. The browser authenticates management requests with the administrator session cookie.

After changing the distribution API, run `make gen/dts`. It runs Sphere protobuf generation, Swag, and `swagger-typescript-api`. It regenerates `src/api/swagger/Api.ts` from the Go annotations. Uploads send raw bytes, and the API sends project and token IDs as decimal strings.

## Deployment

Run `make build` to build `web/dist` and embed it in the `server` binary. `make build/docker` embeds the same assets in the container image. Start the server and open `/` on its HTTP listener. Set the public URLs in `distribution` to the browser-facing origin when deploying behind a reverse proxy.

For a direct Go build, run `make web/build` followed by `go build -tags webembed ./cmd/server`. An untagged `go run ./cmd/server` serves the backend routes for Vite development.
