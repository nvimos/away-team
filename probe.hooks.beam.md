# Probe: hooks v1.1 (W0 open items, spec section 12 items 1-3 and 6) - beam-contributor

Builder: opencode-go/beam-contributor
Worktree: C:\Users\jazzo\ws\nvimos-away-team-hooks-probe, branch PR-hooks-probe
Base: 5367cd3 (main, after logs-dot merge)
Owned files: tool/probe/hooks/ (new) and tool/probe/CHECKLISTS.md only.
No internal/*, away-spec.md, progress.md, roster.md, away-tasks.md or proposals touched.

## Deviations

- None from the build/test contract: `go build ./tool/probe/hooks/...` and
  `go vet ./tool/probe/...` pass; decoder tests pass.
- No live check was run (build-only lane, per CHECKLISTS.md rules and the
  audible-wizard round). The hook binary was not executed; it takes over the
  desktop.
- No new dependency added: used syscall/user32.dll via syscall.NewLazyDLL.
  Callbacks take lParam as unsafe.Pointer to satisfy `go vet`'s unsafeptr
  check without importing golang.org/x/sys/windows.
- Minor additions beyond the listed event set: WM_XBUTTONDOWN/UP are also
  logged (button x1/x2), since the button field allows x1/x2.
- Header uses one unified tab-separated column set
  (ts, kind, event, injected, vk, scan, button, x, y, flags) with empty
  fields where not applicable; summary line format is
  `summary\tkey\ttotal=N\tinjected=N\tmouse\ttotal=N\tinjected=N`.
- Decoder treats either injection bit as injected (0x10|0x02 for keys,
  0x01|0x02 for mouse), per the spec's "or" decision.

## What was built (files / lines)

- tool/probe/hooks/decode.go (36 lines): constants LLKHF*/LLMHF*, pure
  KeyInjected(flags) bool and MouseInjected(flags) bool.
- tool/probe/hooks/hooks_windows.go (274 lines): WH_KEYBOARD_LL/WH_MOUSE_LL
  install, callbacks that log every event and call CallNextHookEx, message
  loop on the installing thread, -duration (default via cmd) and -out append,
  header line, per-event line, summary counts, Ctrl-C handling.
- tool/probe/hooks/cmd/hooks/main.go (27 lines): flags -duration (default 30s)
  and -out.
- tool/probe/hooks/decode_test.go (48 lines): table tests for injected,
  lower-IL-injected, clean and combined cases for both decoders.
- tool/probe/CHECKLISTS.md: top note updated; Q3, Q4, Q5, Q6 sections
  appended mirroring Q2 (each marked "built, NOT run", PC-run only).

## Build / test commands and output

```
go build ./tool/probe/hooks/...   -> exit 0 (no output)
go vet ./tool/probe/...           -> exit 0 (no output)
go test ./tool/probe/hooks/        -> ok  away/tool/probe/hooks  0.572s
```

Decoder tests pass on this machine's OS (Windows) and contain no build tag,
so they run on any OS.

## Commits

- 1ce2637 probe: add low-level input hook logger (WH_KEYBOARD_LL/WH_MOUSE_LL) + injected decoders
- 4515abf docs: CHECKLISTS Q3-Q6 for hooks probe (built, NOT run)

Never pushed. VERDICT: build OK