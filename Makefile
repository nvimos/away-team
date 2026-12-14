SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c

GOEXE    := $(shell go env GOEXE)
BIN_DIR  ?= $(HOME)/.local/bin
BINARY   := $(BIN_DIR)/away$(GOEXE)

# Hidden launcher for the scheduled task (away-spec.md section 8,
# TASK-341): cmd/away-tick-hidden starts `away tick-all` with no window.
# It is built beside away$(GOEXE), installed beside it and removed by
# clean. -H=windowsgui (GUI subsystem, no console of its own) is a
# windows-only linker flag, so it is passed only for a windows target.
LAUNCHER        := away-tick-hidden$(GOEXE)
TARGET_GOOS     := $(shell go env GOOS)
ifeq ($(TARGET_GOOS),windows)
LAUNCHER_LDFLAGS := -H=windowsgui
endif

# Version for `away -V`: base version plus the short commit hash when a
# git repo is present. A plain `go build` without these flags falls back
# to the source default (v1.0.0-dev).
HASH     := $(shell git rev-parse --short HEAD 2>/dev/null)
VERSION  ?= v1.0.0-dev$(if $(HASH),-g$(HASH),)

.PHONY: build install test test-slow vet clean
build: vet
	@go build -ldflags "-X main.version=$(VERSION)" -o away$(GOEXE) ./cmd/away
	@go build -ldflags "$(LAUNCHER_LDFLAGS)" -o $(LAUNCHER) ./cmd/away-tick-hidden
	@echo ">> built away$(GOEXE) + $(LAUNCHER) ($(VERSION))"

# Install (TASK-317): briefly disable the scheduled task so no
# 15-min/logon trigger can start an old-binary supervisor in the
# window (re-enabled after, also on failure), then ask running away
# processes to stop (up to 4 terminate rounds, stderr to a temp file,
# exact "signaled: 0" line, 1 s pauses; never force-kills), then copy
# away and its hidden launcher with the move-fallback for a busy
# binary. Both must land together: `away enable` refuses to register a
# task whose launcher is missing beside the away binary (TASK-341).
install: build
	@mkdir -p "$(BIN_DIR)"
	@disable_ok=0; \
	if ./away$(GOEXE) disable >/dev/null 2>&1; then disable_ok=1; fi; \
	re_enable() { if [ "$$disable_ok" = 1 ]; then ./away$(GOEXE) enable >/dev/null 2>&1 || true; disable_ok=0; fi; }; \
	trap re_enable EXIT; \
	trap 're_enable; exit 130' INT; trap 're_enable; exit 143' TERM; \
	tmp=$$(mktemp); \
	round=0; \
	while [ $$round -lt 4 ]; do \
	  round=$$((round+1)); \
	  ./away$(GOEXE) terminate 2>"$$tmp" || true; \
	  if grep -qx 'signaled: 0' "$$tmp"; then break; fi; \
	  if [ $$round -lt 4 ]; then sleep 1; fi; \
	done; \
	rm -f "$$tmp"; \
	if ! cp away$(GOEXE) "$(BINARY)" 2>/dev/null; then \
	  old="$$(mktemp -d)/away$(GOEXE)"; \
	  mv "$(BINARY)" "$$old" 2>/dev/null || { old="$(BINARY).old.$$$$"; mv "$(BINARY)" "$$old"; }; \
	  echo ">> in use, moved old binary to $$old (safe to delete later)"; \
	  cp away$(GOEXE) "$(BINARY)"; \
	fi; \
	if ! cp "$(LAUNCHER)" "$(BIN_DIR)/$(LAUNCHER)" 2>/dev/null; then \
	  old="$$(mktemp -d)/$(LAUNCHER)"; \
	  mv "$(BIN_DIR)/$(LAUNCHER)" "$$old" 2>/dev/null || { old="$(BIN_DIR)/$(LAUNCHER).old.$$$$"; mv "$(BIN_DIR)/$(LAUNCHER)" "$$old"; }; \
	  echo ">> launcher in use, moved old copy to $$old (safe to delete later)"; \
	  cp "$(LAUNCHER)" "$(BIN_DIR)/$(LAUNCHER)"; \
	fi; \
	re_enable; trap - EXIT INT TERM; \
	echo ">> installed $(BINARY) + $(BIN_DIR)/$(LAUNCHER)"

test:
	@go test ./... -timeout 15s

# Extended suite: slow-tagged real-process/edge tests (opt-in).
.PHONY: test-slow
test-slow:
	@go test -tags slow ./... -timeout 300s

vet:
	@go vet ./...

clean:
	@rm -f away$(GOEXE) $(LAUNCHER)
	@rm -rf "$(TMPDIR)/nvimos-fakemake-cache" "$(TEMP)/nvimos-fakemake-cache"

# Interactive input-hook probe runner (TASK-337). Project Director-gated.
.PHONY: test-interactive
test-interactive:
	@pwsh -NoProfile -ExecutionPolicy Bypass -File tool/probe/interactive/run.ps1

# Real calls: one request of each agent's quota. only=<text> asks the agents
# whose name contains text, dry=1 prints the names, time_limit=<seconds> per agent.
.PHONY: agents-up
agents-up: ## say hello to every agent on the roster, see who answers
	@bash tool/agents-up.sh --roster

# ---- away resume contract (openspec: away-agent-tasks) ----
# required by away: away-resume, away-remaining
# away runs these from sh, also when the rest of the Makefile uses bash
away-resume away-remaining: SHELL := sh
away-resume away-remaining: .SHELLFLAGS := -c

# which agent does the work (away add away-resume agent=opencode)
agent ?= opencode
# model for opencode (away add away-resume model=<provider>/<model>)
# model ?= opencode-go/deepseek-v4.1-flash
model ?= opencode-go/deepseek-v4.1-flash
# effort level for the agent (away add away-resume effort=...)
effort ?= default
# max wall-clock for one session (away add away-resume --timeout ...)
max-runtime ?= 45m
prompt = You are $(model). Budget at most $(max-runtime); effort $(effort). Wrap up before the limit. $$(cat away-prompt.md)

cmd_opencode = opencode run -m "$(model)" "$(prompt)"
# cmd_vibe = vibe -p "$(prompt)" --trust

# loud guard: a typo'd agent= (empty cmd_ expansion) must error at
# parse time, not silently run nothing
ifeq ($(strip $(cmd_$(agent))),)
$(error agent '$(agent)' has no cmd_$(agent) rule: define cmd_$(agent) or use agent=opencode)
endif

.PHONY: away-resume away-remaining
# dry=1 (or wet unset) prints what would run — the agent command and the
# prompt — without launching anything; away-remaining still reports. Only
# wet=1 works the agent.
away-resume: ## one agent work session
	@if [ "$(wet)" != "1" ]; then \
	  echo "DRY (use wet=1 to run): $(cmd_$(agent))"; \
	  echo "--- prompt ---"; cat away-prompt.md; \
	else \
	  ($(cmd_$(agent)) || true)  # agent exit never fails the session; \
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
