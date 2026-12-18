FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --include=dev
COPY web/ ./
RUN npm run build

# Build on the build platform and cross-compile for TARGETOS/TARGETARCH instead
# of running the Go toolchain and code generators under QEMU emulation.
FROM --platform=$BUILDPLATFORM golang:1.26 AS builder
WORKDIR /app

ARG BUILD_VERSION
ARG TARGETOS
ARG TARGETARCH
ENV BUILD_VERSION=${BUILD_VERSION}

COPY go.mod go.sum ./
RUN go mod download
COPY Makefile codegen.versions ./
RUN make install/codegen

COPY . .
COPY --from=web /web/dist ./web/dist
# Not `make init`: that also writes config.json and re-records codegen.sha256,
# neither of which belongs in an image build.
RUN make gen/db gen/proto && make gen/wire && make build/${TARGETOS}/${TARGETARCH} WEB_DIST_PREBUILT=1 \
    && mkdir /data

# Runs as the image's non-root user (uid 65532). Its data directory is created
# writable for that user; a bind-mounted ./var must be owned by it too.
FROM gcr.io/distroless/static:nonroot
ARG TARGETOS
ARG TARGETARCH
WORKDIR /app
COPY --from=builder --chown=65532:65532 /data /app/var
COPY --from=builder /app/build/${TARGETOS}_${TARGETARCH}/server /main
# The CLI doubles as the container health check: `apds health`.
COPY --from=builder /app/build/${TARGETOS}_${TARGETARCH}/apds /apds
ENTRYPOINT ["/main"]
CMD ["--config", "/config/config.json"]
