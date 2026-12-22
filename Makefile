# Makefile for Kooper File (kf), a terminal file manager.
# Works with GNU make on Linux, macOS and Windows (MSYS2 / Git Bash).
# Run `make help` to list targets.

APP        := kf
PKG        := kooperfile
DEPLOY_DIR := $(HOME)/git/bin
PREFIX     ?= /usr/local
BIN_DIR    := bin
DIST_DIR   := dist
SNAP_DIR   := $(BIN_DIR)/snapshots
EXE        := $(shell go env GOEXE)
BIN        := $(APP)$(EXE)
OUT        := $(BIN_DIR)/$(BIN)
PKGS       := ./...

# The version lives in internal/ui/version.go (const Version); the git
# commit is recorded by Go itself and the build date is stamped here.
VERSION    ?= $(shell sed -n 's/^const Version = "\(.*\)"/\1/p' internal/ui/version.go)
BUILD_DATE := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
VERSION_PKG := github.com/colboycolinmeeks/kooperfile/internal/ui
STAMP      := -X $(VERSION_PKG).BuildDate=$(BUILD_DATE)
LDFLAGS    := -s -w $(STAMP)

# Platforms built by `make dist`.
PLATFORMS  := darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64 freebsd/amd64

STATICCHECK_VERSION := v0.8.2
GOVULNCHECK_VERSION := v1.11.0

.DEFAULT_GOAL := help
.PHONY: help version build release run run-mono run-full install uninstall deploy dist \
        test test-race test-ui snapshots cover vet fmt fmt-check lint vuln tidy check \
        dos-compat clean

help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z_-]+:.*## / {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

version: ## Print the version (from internal/ui/version.go)
	@echo $(VERSION)

build: ## Build a debug binary (bin/kf)
	@mkdir -p $(BIN_DIR)
	go build -ldflags "$(STAMP)" -o $(OUT) .

release: ## Build an optimised, stripped binary (bin/kf)
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(OUT) .

run: build ## Build and run
	./$(OUT)

run-mono: build ## Build and run in black and white
	./$(OUT) --mono

run-full: build ## Build and run filling the whole terminal
	./$(OUT) --full

install: release ## Install bin/kf to $(PREFIX)/bin (override with PREFIX=...)
	install -d $(DESTDIR)$(PREFIX)/bin
	install -m 0755 $(OUT) $(DESTDIR)$(PREFIX)/bin/$(BIN)

uninstall: ## Remove kf from $(PREFIX)/bin
	rm -f $(DESTDIR)$(PREFIX)/bin/$(BIN)

deploy: ## Copy bin/kf to ~/git/bin (does not build)
	@test -f $(OUT) || { echo "$(OUT) not found - run 'make build' or 'make release' first"; exit 1; }
	@mkdir -p $(DEPLOY_DIR)
	cp $(OUT) $(DEPLOY_DIR)/.$(BIN).tmp && mv -f $(DEPLOY_DIR)/.$(BIN).tmp $(DEPLOY_DIR)/$(BIN)
	@echo "Deployed $(OUT) to $(DEPLOY_DIR)/"

dist: ## Cross-compile release binaries into dist/
	@mkdir -p $(DIST_DIR)
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		out=$(DIST_DIR)/$(APP)-$(VERSION)-$$os-$$arch$$ext; \
		echo "  $$out"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o $$out . || exit 1; \
	done

test: ## Run all tests
	go test $(PKGS)

test-race: ## Run all tests with the race detector
	go test -race -count=1 $(PKGS)

test-ui: ## Run only the headless UI tests
	go test -count=1 -v ./internal/ui/

snapshots: ## Write HTML pictures of the screens to bin/snapshots/
	@mkdir -p $(SNAP_DIR)
	KF_SNAPSHOTS=$(abspath $(SNAP_DIR)) go test -count=1 -run TestSnapshots ./internal/ui/
	@echo "Snapshots written to $(SNAP_DIR)/ - open them in a browser"

cover: ## Run tests with coverage and write bin/coverage.html
	@mkdir -p $(BIN_DIR)
	go test -coverpkg=$(PKGS) -coverprofile=$(BIN_DIR)/coverage.out $(PKGS)
	go tool cover -func=$(BIN_DIR)/coverage.out | tail -n 1
	go tool cover -html=$(BIN_DIR)/coverage.out -o $(BIN_DIR)/coverage.html

vet: ## Run go vet
	go vet $(PKGS)

fmt: ## Format all Go code
	gofmt -s -w .

fmt-check: ## Fail if any Go file is not formatted
	@out="$$(gofmt -s -l .)"; if [ -n "$$out" ]; then echo "Not formatted:"; echo "$$out"; exit 1; fi

lint: ## Run staticcheck (fetched on demand, pinned version)
	go run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) $(PKGS)

vuln: ## Check for known vulnerabilities (fetched on demand, pinned version)
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) $(PKGS)

tidy: ## Tidy go.mod / go.sum
	go mod tidy

check: fmt-check vet lint test ## Everything CI should run

dos-compat: ## List every DOS-, WIN- and TERM-COMPAT note in the code
	@grep -rnE --include='*.go' '(DOS|WIN|TERM)-COMPAT' . | sed 's/^\.\///'

clean: ## Remove build output and test cache
	rm -rf $(BIN_DIR) $(DIST_DIR) $(BIN)
	go clean -testcache
