# Code Review: Console & Install Changes

Reviewing commits `249bb90` (Windows console flash fix) and `8cc8892` (Busy binary install fix).

## Commit 249bb90: away run: hidden console window on Windows

- **nice** `internal/cli/detach_windows.go:6-10`: Local redefinition of `CREATE_NO_WINDOW`. While `syscall.CREATE_NEW_PROCESS_GROUP` usually exists, `CREATE_NO_WINDOW` might be missing in older Go versions. However, if using a modern Go, `syscall.CREATE_NO_WINDOW` is preferred for clarity.
- **nice** `internal/cli/detach_windows.go:18`: `HideWindow: true` is largely redundant when `CREATE_NO_WINDOW` is used for console applications, as `CREATE_NO_WINDOW` already ensures no window is created. It remains useful if the detached process is a GUI application, so keeping it is harmless but technically redundant for the stated goal.
- **nice** `away.exe`: Committing a binary executable to the repository increases repo size and can lead to merge conflicts or platform mismatch issues. Usually, it's better to rely on `go build` or a release process.

**Verdict (249bb90): ok.** The logic for switching from `DETACHED_PROCESS` to `CREATE_NO_WINDOW` is correct and effectively solves the "console flash" issue where children of a detached process would allocate their own visible consoles.

---

## Commit 8cc8892: make install: replace a busy binary by renaming the old one aside

- **should** `Makefile:22`: `mktemp -d -t away-old.XXXXXX` is not portable. On macOS (BSD `mktemp`), the `-t` flag expects a prefix and the `XXXXXX` template is often ignored or handled differently. On Linux (GNU `mktemp`), `-t` is deprecated. A simpler `mktemp -d` is generally more portable if you just need a temporary directory.
- **should** `Makefile:23`: `mv "$(BINARY)" "$$old/"` risk of cross-volume move. On Windows, moving a running executable to a different volume (where `TMP` might reside) is a `copy` + `delete` operation. The `delete` will fail with "Access Denied" if the binary is in use, causing the `make install` to fail. Renaming the file within the same directory (e.g., `mv "$(BINARY)" "$(BINARY).old"`) is a pure rename operation and is much more robust for busy files on Windows.
- **nice** `Makefile:21`: The logic assumes any failure of `cp` is due to a busy binary ("in use"). While common for `make install`, it could also be a permission issue or a missing parent directory, making the diagnostic message potentially misleading.

**Verdict (8cc8892): fix first.** The portability of the `mktemp` call and the risk of cross-volume moves on Windows make this fix fragile for a tool intended to work across diverse environments.

---

**OVERALL VERDICT: fix first** (due to Makefile issues in 8cc8892)
