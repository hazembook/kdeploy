BIN_DIR := bin
APP_NAME := kdeploy
BINARY := $(BIN_DIR)/$(APP_NAME)
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

GOFILES := $(shell find . -name "*.go" -not -path "./.beads/*")

# Optional br issue for `make review`. Example: make review ISSUE=kdeploy-abc
ISSUE ?=

DEMO_TAPES := \
	demo/help.tape \
	demo/check.tape \
	demo/read-only.tape \
	demo/first-run.tape \
	demo/deploy.tape \
	demo/deploy-80.tape \
	demo/download.tape \
	demo/download-80.tape \
	demo/destroy.tape \
	demo/destroy-80.tape

.PHONY: all build format fmt-check vet lint test test-race check cov spec map size review lab-drill clean help demo

all: build

build:
	@echo "Building $(BINARY) ($(VERSION))..."
	@mkdir -p $(BIN_DIR)
	go build -ldflags "-X main.version=$(VERSION)" -o $(BINARY) .

format:
	@echo "Formatting code..."
	gofmt -s -w .
	goimports -w .

fmt-check:
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		echo "Unformatted Go files:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

vet:
	@echo "Running go vet..."
	go vet ./...

test:
	@echo "Running tests..."
	go test ./... -v

test-race:
	@echo "Running race tests..."
	go test -race ./...

check: fmt-check vet test-race

# lint never rewrites files. Use `make format` when you want writes.
lint: vet
	@echo "Running golangci-lint..."
	golangci-lint run

# The test inventory: one line per test, the product's executable specification.
spec:
	@go test -list '.*' ./... 2>/dev/null | grep -E '^(Test|Example|Benchmark|Fuzz)' | sort

# Every package and its doc comment.
map:
	@go list -f '{{.ImportPath}}  {{.Doc}}' ./...

# Per-package non-test LOC, to keep the reading budget visible.
size:
	@go list -f '{{.ImportPath}} {{.Dir}}' ./... | while read -r pkg dir; do \
		n=$$(find "$$dir" -maxdepth 1 -name '*.go' ! -name '*_test.go' -exec cat {} + 2>/dev/null | wc -l); \
		printf '%-45s %6s\n' "$$pkg" "$$n"; done | sort -k2 -rn

cov:
	@tmp=$$(mktemp); trap 'rm -f "$$tmp"' EXIT; \
	go test -coverprofile="$$tmp" ./... && go tool cover -func="$$tmp" | tail -30

# The five-minute loop: issue note, diff shape, gates.
review:
	@echo "--- br ---"
	@if [ -n "$(ISSUE)" ]; then br show "$(ISSUE)" || true; else br ready || true; fi
	@echo "--- diffstat (main...HEAD) ---"
	@git diff --stat main...HEAD
	@echo "--- gates ---"
	@$(MAKE) check

# Safe end-to-end lab drill: fake virt-install/virsh/qemu-img/cloud-localds,
# a disposable HOME/state, and 127.0.0.1 as the lab IP. No real VM or network.
lab-drill: build
	@bash scripts/lab-drill.sh

# Render only the safe tapes. The full-deploy tape, if added locally, is never
# part of this target and must not run in CI.
demo: build
	@for tool in vhs ttyd ffmpeg; do \
		command -v "$$tool" >/dev/null 2>&1 || { \
			echo "demo: missing $$tool (install vhs, ttyd, and ffmpeg)"; \
			exit 1; \
		}; \
	done
	@mkdir -p docs/media
	@for tape in $(DEMO_TAPES); do \
		echo "Rendering $$tape..."; \
		vhs "$$tape" || exit 1; \
		case "$$tape" in \
			demo/deploy*) \
				if [ -s /var/tmp/kdeploy-demo/runtime-operations.log ]; then \
					echo "demo: $$tape attempted a VM operation; refusing to continue"; \
					exit 1; \
				fi ;; \
			demo/destroy*) \
				if [ -s /var/tmp/kdeploy-demo/virsh-operations.log ]; then \
					echo "demo: $$tape attempted a virsh operation; refusing to continue"; \
					exit 1; \
				fi ;; \
		esac; \
	done
	@if [ -s /var/tmp/kdeploy-demo/runtime-operations.log ] || [ -s /var/tmp/kdeploy-demo/virsh-operations.log ]; then \
		echo "demo: unsafe VM operation detected; refusing to finish"; \
		exit 1; \
	fi

clean:
	@echo "Cleaning up..."
	rm -rf $(BIN_DIR)

help:
	@echo "Available targets:"
	@echo "  build      - Build the version-injected kdeploy binary into bin/"
	@echo "  format     - Format code using gofmt and goimports"
	@echo "  fmt-check  - Fail if any Go file is not gofmt-clean (no writes)"
	@echo "  vet        - Run go vet"
	@echo "  test       - Run all tests with verbose output"
	@echo "  test-race  - Run all tests with the race detector"
	@echo "  check      - fmt-check + vet + test-race (the pre-commit gate)"
	@echo "  lint       - Run vet and golangci-lint (no writes)"
	@echo "  cov        - Coverage report (cover.out)"
	@echo "  spec       - Every test name, sorted (the executable spec)"
	@echo "  map        - Every package and its doc comment"
	@echo "  size       - Per-package non-test LOC"
	@echo "  review     - br note + diffstat + check (ISSUE=<id> optional)"
	@echo "  lab-drill  - Fake end-to-end lab apply/destroy; no real VM or network"
	@echo "  demo       - Render the safe VHS tapes into docs/media (dev-only)"
	@echo "  clean      - Remove build artifacts"
