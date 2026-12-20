BIN_DIR ?= $(HOME)/.attachment-memory/bin
BIN     := $(BIN_DIR)/attachment-memory
VERSION := $(shell sed -n 's/^const Version = "\(.*\)"/\1/p' internal/config/config.go)
TARGETS := darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64

.PHONY: build test proof benchmark pin check-pins proof-documents proof-plugin proof-codex proof-codex-start dist install uninstall check-install validate

build:
	go build -o bin/attachment-memory ./cmd/attachment-memory

# Fast tests. No network, no AI tool needed.
test:
	go vet -tags e2e ./...
	GOOS=windows go vet ./...
	GOOS=linux go vet ./...
	go test ./...

# The full proof against real Claude Code. Uses a little Claude allowance.
proof:
	go test -tags e2e ./e2e/ -v -timeout 30m

# PDFs and files shared from outside the project.
proof-documents:
	go test -tags e2e ./e2e/ -run TestDocuments -v -timeout 30m

# Real Codex sessions through the plugin. Uses a little Codex allowance.
proof-codex:
	AM_PROOF_CODEX=1 go test -tags e2e ./e2e/ -run TestCodex -v -timeout 30m

# Codex starts the note tools and knows the project. Spends no allowance.
proof-codex-start:
	go test -tags e2e ./e2e/ -run 'TestCodexStart$$' -v -timeout 5m

# Recall of details seen only in screenshots, with and without the plugin.
# Uses some Claude allowance (about 32 short sessions). See BENCHMARK.md.
benchmark:
	AM_BENCH_OUT=benchmark.json go test -tags e2e ./e2e/ -run 'TestBenchmark$$' -v -timeout 40m

# The proof through the plugin route, exactly as a new user installs it.
proof-plugin:
	go test -tags e2e ./e2e/ -run TestPlugin -v -timeout 30m

# One program file per system, plus checksums, as published in a release.
dist:
	rm -rf dist && mkdir -p dist
	@for t in $(TARGETS); do \
		os=$${t%/*}; arch=$${t#*/}; ext=""; [ $$os = windows ] && ext=".exe"; \
		out=dist/attachment-memory_$(VERSION)_$${os}_$${arch}$$ext; \
		echo "building $$out"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -buildvcs=false -ldflags "-s -w" -o $$out ./cmd/attachment-memory || exit 1; \
	done
	cd dist && shasum -a 256 attachment-memory_* > checksums.txt

# Write the release files' checksums into the plugin's launcher. Run once per
# release, after the version is bumped and the code is final. The build is
# reproducible, so the release workflow's own build must give the same files.
pin: dist
	sh scripts/pin-launcher.sh dist/checksums.txt plugin/scripts/attachment-memory

# Fail if the launcher's pins differ from a fresh build.
check-pins: dist
	sh scripts/pin-launcher.sh --check dist/checksums.txt plugin/scripts/attachment-memory

# Check the plugin and listing files the way Claude Code reads them.
validate:
	claude plugin validate .
	claude plugin validate ./plugin

# Put the program somewhere permanent and connect it to Claude Code.
install:
	mkdir -p $(BIN_DIR)
	go build -o $(BIN).new ./cmd/attachment-memory
	mv $(BIN).new $(BIN)
	$(BIN) setup claude-code

uninstall:
	$(BIN) remove claude-code

# Check the real install on this machine with one short Claude Code session.
check-install:
	AM_CHECK_INSTALL=1 go test -tags e2e ./e2e/ -run TestInstalled -v -timeout 10m
