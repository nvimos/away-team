SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c

GOEXE    := $(shell go env GOEXE)
BIN_DIR  ?= $(HOME)/.local/bin
BINARY   := $(BIN_DIR)/away$(GOEXE)

# Version for `away -V`: base version plus the short commit hash when a
# git repo is present. A plain `go build` without these flags falls back
# to the source default (v1.0.0-dev).
HASH     := $(shell git rev-parse --short HEAD 2>/dev/null)
VERSION  ?= v1.0.0-dev$(if $(HASH),-g$(HASH),)

.PHONY: build install test vet clean
build: vet
	@go build -ldflags "-X main.version=$(VERSION)" -o away$(GOEXE) ./cmd/away
	@echo ">> built away$(GOEXE) ($(VERSION))"

install: build
	@mkdir -p "$(BIN_DIR)"
	@cp away$(GOEXE) "$(BINARY)"
	@echo ">> installed $(BINARY)"

test:
	@go test ./... -timeout 300s

vet:
	@go vet ./...

clean:
	@rm -f away$(GOEXE)
