FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --include=dev
COPY web/ ./
RUN npm run build

FROM golang:1.26 AS builder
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
RUN make gen/db gen/proto && make gen/wire && make build/${TARGETOS}/${TARGETARCH} WEB_DIST_PREBUILT=1

FROM gcr.io/distroless/static
ARG TARGETOS
ARG TARGETARCH
WORKDIR /app
COPY --from=builder /app/build/${TARGETOS}_${TARGETARCH}/server /main
ENTRYPOINT ["/main"]
CMD ["--config", "/config/config.json"]
