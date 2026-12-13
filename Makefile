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
	@if ! cp away$(GOEXE) "$(BINARY)" 2>/dev/null; then \
	  old="$$(mktemp -d)/away$(GOEXE)"; \
	  mv "$(BINARY)" "$$old" 2>/dev/null || { old="$(BINARY).old.$$$$"; mv "$(BINARY)" "$$old"; }; \
	  echo ">> in use, moved old binary to $$old (safe to delete later)"; \
	  cp away$(GOEXE) "$(BINARY)"; \
	fi
	@echo ">> installed $(BINARY)"

test:
	@go test ./... -timeout 300s

vet:
	@go vet ./...

clean:
	@rm -f away$(GOEXE)

# ---- away resume contract (openspec: away-agent-tasks) ----
# required by away: away-resume, away-remaining
# away runs these from sh, also when the rest of the Makefile uses bash
away-resume away-remaining: SHELL := sh
away-resume away-remaining: .SHELLFLAGS := -c

# which agent does the work (away add away-resume agent=vibe)
agent ?= vibe
prompt = $$(cat away-prompt.md)

cmd_vibe = vibe -p "$(prompt)" --trust

.PHONY: away-resume away-remaining
# dry=1 (or wet unset) prints what would run — the agent command and the
# prompt — without launching anything; away-remaining still reports. Only
# wet=1 works the agent.
away-resume: ## one agent work session
	@if [ "$(wet)" != "1" ]; then \
	  echo "DRY (use wet=1 to run): $(cmd_vibe)"; \
	  echo "--- prompt ---"; cat away-prompt.md; \
	else \
	  ($(cmd_vibe) || true)  # agent exit never fails the session; \
	fi
	@$(MAKE) -s away-remaining

away-remaining: ## unfinished tasks, as away reads them
	@test -f away-tasks.md || exit 1; \
	 n=$$(grep -c '^- \[ \]' away-tasks.md); \
	 if [ "$$n" -gt 0 ]; then echo "remaining work = yes [count=$$n]"; \
	 else echo "remaining work = no [count=0]"; fi

# alias so `away add away-resume` seeds its count (D37 scans for a
# literal column-0 `remaining:` rule)
.PHONY: remaining
remaining: away-remaining
