BIN_DIR ?= $(HOME)/.attachment-memory/bin
BIN     := $(BIN_DIR)/attachment-memory

.PHONY: build test proof install uninstall check-install

build:
	go build -o bin/attachment-memory ./cmd/attachment-memory

# Fast tests. No network, no AI tool needed.
test:
	go vet -tags e2e ./...
	go test ./...

# The full proof against real Claude Code. Uses a little Claude allowance.
proof:
	go test -tags e2e ./e2e/ -v -timeout 30m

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
