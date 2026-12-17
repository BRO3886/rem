BINARY_NAME=rem
VERSION?=$(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT=$(shell git rev-parse --short HEAD 2>/dev/null || echo "none")
BUILD_TIME=$(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
LDFLAGS=-ldflags "-X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildTime=$(BUILD_TIME)"

# Without an explicit deployment target, clang targets the build host's macOS,
# so binaries built on a new Mac refuse to start on older ones (#74), and newer
# SDKs link frameworks such as _LocationEssentials that only exist on macOS 26.
# The unguarded-availability error stops the build if the cgo bridge calls an
# API newer than MACOS_MIN without an @available check.
MACOS_MIN=13.0
CGO_ENV=MACOSX_DEPLOYMENT_TARGET=$(MACOS_MIN) \
	CGO_CFLAGS="-O2 -g -mmacosx-version-min=$(MACOS_MIN) -Werror=unguarded-availability-new" \
	CGO_LDFLAGS="-mmacosx-version-min=$(MACOS_MIN)"

.PHONY: all build install test clean lint fmt help completions release indexnow setup-hooks

all: build

build: ## Build the binary (includes EventKit via cgo)
	@mkdir -p bin
	$(CGO_ENV) go build $(LDFLAGS) -o bin/$(BINARY_NAME) ./cmd/rem/

install: build ## Install the binary to $GOPATH/bin
	$(CGO_ENV) go install $(LDFLAGS) ./cmd/rem/

test: ## Run tests
	go test ./... -v

test-short: ## Run tests without integration tests
	go test ./... -short -v

lint: ## Run linter
	go vet ./...

fmt: ## Format code
	go fmt ./...

release: ## Build release tarballs for GitHub upload (arm64 + amd64)
	@mkdir -p bin
	@for arch in arm64 amd64; do \
		echo "Building rem-darwin-$$arch..."; \
		$(CGO_ENV) CGO_ENABLED=1 GOARCH=$$arch go build $(LDFLAGS) -o bin/rem ./cmd/rem/ || exit 1; \
		chmod +x bin/rem; \
		tar -czf bin/rem-darwin-$$arch.tar.gz -C bin rem; \
		rm bin/rem; \
	done
	@echo "Upload bin/rem-darwin-{arm64,amd64}.tar.gz to GitHub Releases"

indexnow: ## Submit live sitemap URLs to IndexNow (run after a content-changing deploy)
	@sh scripts/indexnow.sh

setup-hooks: ## Configure git to use tracked hooks in .githooks/
	@git config core.hooksPath .githooks
	@echo "Configured git hooks path to .githooks"

clean: ## Remove built binaries
	rm -rf bin/

completions: build ## Generate shell completion scripts
	mkdir -p completions
	./bin/$(BINARY_NAME) completion bash > completions/rem.bash
	./bin/$(BINARY_NAME) completion zsh > completions/_rem
	./bin/$(BINARY_NAME) completion fish > completions/rem.fish

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-15s\033[0m %s\n", $$1, $$2}'

.DEFAULT_GOAL := help
