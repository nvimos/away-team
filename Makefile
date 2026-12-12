SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c

GOEXE    := $(shell go env GOEXE)
BIN_DIR  ?= $(HOME)/.local/bin
BINARY   := $(BIN_DIR)/away$(GOEXE)

.PHONY: build install test vet clean
build: vet
	@go build -o away$(GOEXE) ./cmd/away
	@echo ">> built away$(GOEXE)"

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
