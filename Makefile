SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c

GOEXE    := $(shell go env GOEXE)
bin_dir  ?= $(HOME)/.local/bin
binary   := $(bin_dir)/away$(GOEXE)

# One GUI-subsystem away.exe (away-spec.md section 8, TASK-342): on
# Windows the binary is linked -H=windowsgui (GUI subsystem, no console
# window when Task Scheduler runs `away.exe tick-all`). The CLI attach
# in internal/cli gives terminal commands a console/std handles. The
# flag is windows-only, so other targets build a plain console binary.
target_goos := $(shell go env GOOS)
ifneq ($(target_goos),windows)
gui_ldflags :=
else
gui_ldflags := -H=windowsgui
endif

# Version for `away -V`: base version plus the short commit hash when a
# git repo is present. A plain `go build` without these flags falls back
# to the source default (v1.0.0-dev).
hash     := $(shell git rev-parse --short HEAD 2>/dev/null)
version  ?= v1.0.0-dev$(if $(hash),-g$(hash),)

.PHONY: help
help: ## list the make targets with their descriptions
	@awk 'BEGIN { FS = ":.*## " } /^[A-Za-z0-9_.-]+:.*## / { printf "  %-16s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

.PHONY: build install test test-slow vet clean
build: vet ## vet, then build away in the repo (version=)
	@go build -ldflags "-X main.version=$(version) $(gui_ldflags)" -o away$(GOEXE) ./cmd/away
	@echo ">> built away$(GOEXE) ($(version))"

# Install (TASK-317): briefly disable the scheduled task so no
# 15-min/logon trigger can start an old-binary supervisor in the
# window (re-enabled after, also on failure), then ask running away
# processes to stop (up to 4 terminate rounds, stderr to a temp file,
# exact "signaled: 0" line, 1 s pauses; never force-kills), then copy
# away with the move-fallback for a busy binary. away.exe is the only
# binary (TASK-342): no launcher to copy.
install: build ## build and copy away to bin_dir= (version=)
	@mkdir -p "$(bin_dir)"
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
	if ! cp away$(GOEXE) "$(binary)" 2>/dev/null; then \
	  old="$$(mktemp -d)/away$(GOEXE)"; \
	  mv "$(binary)" "$$old" 2>/dev/null || { old="$(binary).old.$$$$"; mv "$(binary)" "$$old"; }; \
	  echo ">> in use, moved old binary to $$old (safe to delete later)"; \
	  cp away$(GOEXE) "$(binary)"; \
	fi; \
	re_enable; trap - EXIT INT TERM; \
	if ./away$(GOEXE) info 2>/dev/null | grep -Eq 'task action exe does not exist|task runs another away'; then \
	  if ./away$(GOEXE) enable >/dev/null 2>&1; then echo ">> refreshed scheduled task action"; fi; \
	fi; \
	echo ">> installed $(binary)"

test: ## run the fast test suite
	@go test ./... -timeout 15s -p 2

# Extended suite: slow-tagged real-process/edge tests (opt-in).
.PHONY: test-slow
test-slow: ## run all tests, including slow-tagged ones
	@go test -tags slow ./... -timeout 300s

vet: ## run go vet
	@go vet ./...

clean: ## remove the built binary and the fakemake cache
	@rm -f away$(GOEXE)
	@rm -rf "$(TMPDIR)/nvimos-fakemake-cache" "$(TEMP)/nvimos-fakemake-cache"

# Interactive input-hook probe runner (TASK-337). Project Director-gated.
.PHONY: research-probe
research-probe: ## run the input-hook probe (real=1 adds real key/click reference steps)
	@pwsh -NoProfile -ExecutionPolicy Bypass -File tool/probe/interactive/run.ps1 $(if $(filter 1,$(real)),-Real)

# Real calls: one request of each agent's quota. only=<text> asks the agents
# whose name contains text, dry=1 prints the names, time_limit=<seconds> per agent.
.PHONY: agents-up
agents-up: ## ping roster agents (only=, dry=1, time_limit=)
	@bash tool/agents-up.sh --roster

# Run logs/trimmed.sh first. Costs tokens; stops at DeepSeek peak hours.
logs ?= $(LOCALAPPDATA)/away/logs
analysis_model ?= opencode-go/deepseek-v4.1-flash
batch ?= 8
peak ?= 0
job ?= 3g
.PHONY: analyze-trimmed-logs
analyze-trimmed-logs: ## summarize trimmed logs of one job (job=3g logs= analysis_model= batch= peak=1)
	@bash tool/analyze-trimmed.sh '$(logs)' '$(analysis_model)' $(batch) $(peak) '$(job)'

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
# run id: names this run's simulation and plan files in doc-wip/away-runs/
run_id := $(shell date -u +%Y%m%dT%H%M%SZ)
sim = doc-wip/away-runs/$(run_id).sim.md
prompt = You are $(model); effort $(effort). Run id: $(run_id). $$(cat away-prompt.md) ===== SIMULATION by another model ($(sim)) ===== $$(cat $(sim) 2>/dev/null || echo none)

# agentlog makes the JSON events readable and prints the usage line away records
cmd_opencode = opencode run --format json -m "$(model)" "$(prompt)" | go run ./tool/agentlog
# cmd_vibe = vibe -p "$(prompt)" --trust

# loud guard: a typo'd agent= (empty cmd_ expansion) must error at
# parse time, not silently run nothing
ifeq ($(strip $(cmd_$(agent))),)
$(error agent '$(agent)' has no cmd_$(agent) rule: define cmd_$(agent) or use agent=opencode)
endif

# planning repo with backlog/ and openspec/ (away-sync reads it)
meta ?= ../nvimos-meta
# active backlog milestone (away-remaining skips boxes in later milestones)
active_milestone ?= m-0

.PHONY: away-sync
away-sync: SHELL := sh
away-sync: .SHELLFLAGS := -c
away-sync: ## add open milestone tasks to away-tasks.md (meta=)
	@timeout 300 sh tool/away-sync.sh '$(meta)' away-tasks.md

# openspec changes directory scanned by away-refresh (override on the command line)
proposals ?= $(meta)/openspec/changes
tasks ?= away-tasks.md

.PHONY: away-refresh
away-refresh: SHELL := sh
away-refresh: .SHELLFLAGS := -c
away-refresh: ## add approved proposals to tasks= (proposals=, meta=)
	@sh tool/away-refresh.sh '$(proposals)' '$(tasks)'

.PHONY: away-resume away-remaining
# dry=1 (or wet unset) prints what would run — the agent command and the
# prompt — without launching anything; away-remaining still reports. Only
# wet=1 works the agent.
away-resume: ## agent session: skip if unchanged, haiku simulation, plan, work (wet=1 agent= model= effort=)
	@if [ "$(wet)" = "1" ]; then $(MAKE) -s away-sync || true; fi
	@if [ "$(wet)" != "1" ]; then \
	  echo 'DRY (use wet=1 to run): $(cmd_$(agent))'; \
	  echo "--- prompt ---"; cat away-prompt.md; \
	else \
	  st=0; sh tool/away-simulate.sh '$(run_id)' || st=$$?; \
	  if [ "$$st" != 10 ]; then ($(cmd_$(agent)) || true); fi; \
	fi
	@$(MAKE) -s away-remaining

away-remaining: ## unfinished actionable tasks, as away reads them (tasks=, meta=, active_milestone=)
	@sh tool/away-remaining.sh '$(tasks)' '$(meta)' '$(active_milestone)'

# alias so `away add away-resume` seeds its count (D37 scans for a
# literal column-0 `remaining:` rule)
.PHONY: remaining
remaining: away-remaining ## alias of away-remaining
