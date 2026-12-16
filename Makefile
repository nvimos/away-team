SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c

GOEXE    := $(shell go env GOEXE)
BIN_DIR  ?= $(HOME)/.local/bin
BINARY   := $(BIN_DIR)/away$(GOEXE)

# One GUI-subsystem away.exe (away-spec.md section 8, TASK-342): on
# Windows the binary is linked -H=windowsgui (GUI subsystem, no console
# window when Task Scheduler runs `away.exe tick-all`). The CLI attach
# in internal/cli gives terminal commands a console/std handles. The
# flag is windows-only, so other targets build a plain console binary.
TARGET_GOOS := $(shell go env GOOS)
ifneq ($(TARGET_GOOS),windows)
GUI_LDFLAGS :=
else
GUI_LDFLAGS := -H=windowsgui
endif

# Version for `away -V`: base version plus the short commit hash when a
# git repo is present. A plain `go build` without these flags falls back
# to the source default (v1.0.0-dev).
HASH     := $(shell git rev-parse --short HEAD 2>/dev/null)
VERSION  ?= v1.0.0-dev$(if $(HASH),-g$(HASH),)

.PHONY: help
help: ## list the make targets with their descriptions
	@awk 'BEGIN { FS = ":.*## " } /^[A-Za-z0-9_.-]+:.*## / { printf "  %-16s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

.PHONY: build install test test-slow vet clean
build: vet
	@go build -ldflags "-X main.version=$(VERSION) $(GUI_LDFLAGS)" -o away$(GOEXE) ./cmd/away
	@echo ">> built away$(GOEXE) ($(VERSION))"

# Install (TASK-317): briefly disable the scheduled task so no
# 15-min/logon trigger can start an old-binary supervisor in the
# window (re-enabled after, also on failure), then ask running away
# processes to stop (up to 4 terminate rounds, stderr to a temp file,
# exact "signaled: 0" line, 1 s pauses; never force-kills), then copy
# away with the move-fallback for a busy binary. away.exe is the only
# binary (TASK-342): no launcher to copy.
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
	re_enable; trap - EXIT INT TERM; \
	if ./away$(GOEXE) info 2>/dev/null | grep -Eq 'task action exe does not exist|task runs another away'; then \
	  if ./away$(GOEXE) enable >/dev/null 2>&1; then echo ">> refreshed scheduled task action"; fi; \
	fi; \
	echo ">> installed $(BINARY)"

test:
	@go test ./... -timeout 15s -p 2

# Extended suite: slow-tagged real-process/edge tests (opt-in).
.PHONY: test-slow
test-slow:
	@go test -tags slow ./... -timeout 300s

vet:
	@go vet ./...

clean:
	@rm -f away$(GOEXE)
	@rm -rf "$(TMPDIR)/nvimos-fakemake-cache" "$(TEMP)/nvimos-fakemake-cache"

# Interactive input-hook probe runner (TASK-337). Project Director-gated.
.PHONY: research-probe
research-probe: ## run the input-hook probe (real=1 adds real key/click reference steps)
	@pwsh -NoProfile -ExecutionPolicy Bypass -File tool/probe/interactive/run.ps1 $(if $(filter 1,$(real)),-Real)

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

# planning repo with backlog/ and openspec/ (away-sync reads it)
meta ?= ../nvimos-meta

.PHONY: away-sync
away-sync: SHELL := sh
away-sync: .SHELLFLAGS := -c
away-sync: ## add open active-milestone tasks and openspec changes to away-tasks.md
	@timeout 300 sh tool/away-sync.sh '$(meta)' away-tasks.md

# openspec changes directory scanned by away-refresh (override on the command line)
proposals ?= $(meta)/openspec/changes
tasks ?= away-tasks.md

.PHONY: away-refresh
away-refresh: SHELL := sh
away-refresh: .SHELLFLAGS := -c
away-refresh: ## append approved unimplemented proposals to away-tasks.md
	@sh tool/away-refresh.sh '$(proposals)' '$(tasks)'

.PHONY: away-resume away-remaining
# dry=1 (or wet unset) prints what would run — the agent command and the
# prompt — without launching anything; away-remaining still reports. Only
# wet=1 works the agent.
away-resume: ## one agent work session
	@if [ "$(wet)" = "1" ]; then $(MAKE) -s away-sync || true; fi
	@if [ "$(wet)" != "1" ]; then \
	  echo 'DRY (use wet=1 to run): $(cmd_$(agent))'; \
	  echo "--- prompt ---"; cat away-prompt.md; \
	else \
	  ($(cmd_$(agent)) || true); \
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
