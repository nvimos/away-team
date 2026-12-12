# Review of initial-prompt.md (brief v2)

Reviewer: Claude Sonnet 5.5. Verdict: ready with changes.

## Must fix

1. **D14 `make -p` runs the Makefile.** `-p` prints the database and then builds as usual, so
   `add` could execute the default target for real. Use `make -pq` or `make -pn <target>`.
   Both still evaluate `$(shell ...)`, and `-n` still runs `$(MAKE)` and `+` lines, so run
   discovery inside the same tripwire as the probe.
2. **D3 contradicts `progress.md` D11.** Here `tick-all` is one pass and exits; there it is
   long-lived from logon to logoff. Pick one.
3. **D1: killed runs can repeat forever.** A job that always hits the cap never counts
   towards a stall. Limit consecutive timeouts.
4. **D1: say that `count` is computed after the work.** `PENDING := $(shell ...)` is
   evaluated before the recipe runs. Tested: all 3 files cleared, still `count=3`.

## Should fix

- §4 R and §7.5 still give the old review names, against the project rule at the top.
- §3: `omitempty` does nothing on `time.Time`; with Go 1.23, use `*time.Time`.
- §2.4 rule 6 covers config files, but the tool has none.
- W0 holds back all code for six spikes. Only the job-object questions block the CPU slice.
