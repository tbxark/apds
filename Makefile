# ---------- Makefile for Sphere Project ----------
MODULE          := $(shell GOWORK=off go list -m)
MODULE_NAME     ?= $(lastword $(subst /, ,$(MODULE)))
DIRECT_DEPS_TEMPLATE := {{if and (not .Main) (not .Indirect) (not .Replace)}}{{.Path}}{{end}}

# Resolve go-sphere modules straight from GitHub, bypassing the module proxy
# and its cached "@latest", which lags behind freshly pushed tags.
DIRECT_ORIGIN := GOPRIVATE=github.com/go-sphere/*

# ---------- Build Config ----------
GIT_TAG         ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
BUILD_TAG       ?= $(if $(BUILD_VERSION),$(BUILD_VERSION),$(GIT_TAG))
BUILD_TIME      := $(shell date +"%Y%m%d-%H%M%S")
BUILD_VER       ?= $(BUILD_TAG)@$(BUILD_TIME)

# ---------- Arch Config ----------
CURRENT_OS      := $(shell uname | tr '[:upper:]' '[:lower:]')
CURRENT_ARCH    := $(shell uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
BUILD_PLATFORMS ?= linux/amd64 linux/arm64

# ---------- Docker Config ----------
DOCKER_VER      ?= $(BUILD_TAG)_$(BUILD_TIME)
DOCKER_IMAGE    ?= ghcr.io/tbxark/$(MODULE_NAME):${DOCKER_VER}
DOCKER_FILE     ?= cmd/app/Dockerfile

# ---------- Go Build Config ----------
LD_FLAGS        ?= -X $(MODULE)/internal/config.BuildVersion=$(BUILD_VER)
GO              ?= go
GO_RUN          ?= CGO_ENABLED=0 $(GO) run -ldflags "$(LD_FLAGS)"
GO_RUN_RACE     ?= CGO_ENABLED=1 $(GO) run -race -ldflags "$(LD_FLAGS)"
GO_BUILD        ?= CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LD_FLAGS)"
GO_INSTALL      ?= $(GO) install

# ---------- Tool Versions ----------
# Pinned generator and tool versions, shared with scripts/verify-codegen.sh.
include codegen.versions

# ---------- Go Tools ----------
BUF_CLI         ?= buf
SWAG_CLI        ?= swag
WIRE_CLI        ?= wire
SPHERE_CLI      ?= sphere-cli
GOLANGCI_LINT   ?= golangci-lint
INTERNAL_TOOLS  ?= $(GO) run -tags spheretools

.PHONY: \
	build build/all web/build web/lint clean \
	codegen-check codegen-baseline codegen-verify \
	gen/wire gen/conf gen/deps gen/db gen/proto gen/all \
	build/docker build/multi-docker deploy \
	run run/race deps-update tidy test lint fmt check \
	install install/codegen install/apds init help

# ---------- Build Tools ----------
build: web/build ## Build binaries for the current architecture with the web console embedded
	$(GO_BUILD) -tags webembed -o ./build/$(CURRENT_OS)_$(CURRENT_ARCH)/ ./cmd/app ./cmd/apds

build/%: web/build
	$(eval PLATFORM = $(subst /, ,$*))
	$(eval GOOS = $(word 1, $(PLATFORM)))
	$(eval GOARCH = $(word 2, $(PLATFORM)))
	GOOS=$(GOOS) GOARCH=$(GOARCH) $(GO_BUILD) -tags webembed -o ./build/$(subst /,_,$*)/ ./cmd/app ./cmd/apds

build/all: $(addprefix build/,$(BUILD_PLATFORMS)) ## Build for all supported platforms

web/build: ## Build production web assets
ifeq ($(WEB_DIST_PREBUILT),1)
	test -f web/dist/index.html
else
	npm --prefix web ci --include=dev
	npm --prefix web run build
endif

web/lint: ## Lint the console with its installed dependencies
	npm --prefix web run lint

# ---------- Generate Tools ----------
clean: ## Clean gen code and build files
	rm -rf ./api/*
	rm -rf ./build/*

gen/wire: ## Generate wire code
	cd cmd/app/ && $(WIRE_CLI) gen

gen/conf: ## Generate example config; write config.json only if missing
	$(INTERNAL_TOOLS) ./cmd/tools/config gen --output config_gen.json
	@if [ ! -f config.json ]; then umask 077; cp config_gen.json config.json; chmod 600 config.json; fi

# Refresh the buf dependencies in buf.lock. Run it deliberately and commit the
# result: generation, `init` included, uses the committed lock as is.
gen/deps: ## Refresh buf dependencies
	$(BUF_CLI) dep update
	$(BUF_CLI) dep prune

gen/db: ## Generate ent code
	$(GO) generate ./internal/pkg/database/...

gen/proto: ## Generate proto files and run protoc plugins
	$(BUF_CLI) generate --clean
	$(BUF_CLI) generate --template buf.binding.yaml

.PHONY: gen/docs gen/dts

gen/docs: gen/proto ## Generate distribution Swagger JSON
	GODEBUG=gotypesalias=1 $(SWAG_CLI) init -d ./docs,./api/distribution/v1,./internal/server/mount -g distribution.swagger.go --tags distribution.v1 --instanceName Distribution --output ./swagger/distribution --outputTypes json --parseDependency

gen/dts: gen/docs ## Generate the web TypeScript API client
	cd web && npm run gen:api

gen/all: gen/db gen/proto ## Generate all Go code
	$(MAKE) gen/wire
	$(MAKE) fmt
	$(MAKE) tidy

# Generated api/** is gitignored; codegen.sha256 is its tracked digest baseline.
codegen-check: ## Compare generated api/** with the codegen.sha256 baseline
	./scripts/codegen-digest.sh check

codegen-baseline: ## Record generated api/** digests in codegen.sha256
	./scripts/codegen-digest.sh update

codegen-verify: ## Regenerate api/** with pinned plugins; check idempotency and baseline
	./scripts/verify-codegen.sh

# ---------- Build Docker ----------
build/docker: ## Build docker image
	docker build \
		-t $(DOCKER_IMAGE) \
		. \
		-f $(DOCKER_FILE) \
		--provenance=false \
		--build-arg \
		BUILD_VERSION=$(BUILD_VER)

build/multi-docker: ## Build multi-arch docker image
	docker buildx build \
		--platform=linux/amd64,linux/arm64 \
		-t $(DOCKER_IMAGE) \
		. \
		-f $(DOCKER_FILE) \
		--push \
		--provenance=false \
		--build-arg BUILD_VERSION=$(BUILD_VER)

# ---------- Deploy ----------
# Settings and secrets come from .env (see .env.example); override the file
# with DEPLOY_ENV_FILE=<path> or individual variables on the command line.
deploy: ## Build and deploy to a remote host as a systemd user service (reads .env)
	./scripts/deploy.sh

# ---------- Tools ----------
run: ## Run the application
	$(GO_RUN) $(MODULE)/cmd/app

run/race: ## Run the application with the race detector
	$(GO_RUN_RACE) $(MODULE)/cmd/app

deps-update: ## Update direct Go dependencies
	@deps="$$(GOWORK=off $(DIRECT_ORIGIN) $(GO) list -m -f '$(DIRECT_DEPS_TEMPLATE)' all)"; \
	if [ -n "$$deps" ]; then GOWORK=off $(DIRECT_ORIGIN) $(GO) get -u $$deps; fi
	GOWORK=off $(DIRECT_ORIGIN) $(GO) mod tidy

tidy: ## Tidy Go module dependencies
	GOWORK=off $(GO) mod tidy

fmt: ## Format source files
	$(GO) fmt ./...
	$(BUF_CLI) format -w
	$(GOLANGCI_LINT) fmt --no-config --enable gofmt --enable goimports

test: ## Run tests
	$(GO) test ./...

lint: ## Run non-mutating linters
	$(GOLANGCI_LINT) fmt --no-config --enable gofmt --enable goimports --diff
	$(GO) vet ./...
	$(GOLANGCI_LINT) run --no-config
	$(BUF_CLI) lint

check: ## Run dependency, lint, and test checks
	GOWORK=off $(GO) mod tidy -diff
	$(MAKE) lint
	$(MAKE) test

# ---------- Install Tools ----------
install: install/codegen ## Install pinned development tools (versions in codegen.versions)
	$(GO_INSTALL) github.com/swaggo/swag/cmd/swag@$(SWAG_VERSION)
	$(GO_INSTALL) github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	$(GO_INSTALL) github.com/go-sphere/sphere-cli@$(SPHERE_CLI_VERSION)
	$(GO_INSTALL) github.com/go-sphere/protoc-gen-route@$(PROTOC_GEN_ROUTE_VERSION)

install/codegen: ## Install the tools required to generate server code
	$(GO_INSTALL) github.com/wireinject/wire/cmd/wire@$(WIRE_VERSION)
	$(GO_INSTALL) github.com/bufbuild/buf/cmd/buf@$(BUF_VERSION)
	$(GO_INSTALL) google.golang.org/protobuf/cmd/protoc-gen-go@$(PROTOC_GEN_GO_VERSION)
	$(GO_INSTALL) github.com/go-sphere/protoc-gen-sphere@$(PROTOC_GEN_SPHERE_VERSION)
	$(GO_INSTALL) github.com/go-sphere/protoc-gen-sphere-errors@$(PROTOC_GEN_SPHERE_ERRORS_VERSION)
	$(GO_INSTALL) github.com/go-sphere/protoc-gen-sphere-binding@$(PROTOC_GEN_SPHERE_BINDING_VERSION)

install/apds: ## Install the apds CLI into GOBIN (or GOPATH/bin)
	CGO_ENABLED=0 $(GO_INSTALL) -trimpath -ldflags "$(LD_FLAGS)" ./cmd/apds

# The baseline is recorded last: generated code embeds the module path, which
# differs in a project scaffolded from this layout.
init: ## Init all dependencies
	$(GO) mod download
	$(MAKE) install
	$(MAKE) gen/all
	$(MAKE) gen/conf
	$(MAKE) codegen-baseline

help: ## Show this help message
	@echo "\n\033[1mSphere build tool.\033[0m Usage: make [target]\n"
	@grep -h "##" $(MAKEFILE_LIST) | grep -v grep | sed -e 's/\(.*\):.*##\(.*\)/\1:\2/' | column -t -s ':' |  sed -e 's/^/  /'

.DEFAULT_GOAL := help
