//go:build windows

package cli

import (
	"log"
	"os"
	"sync"
	"syscall"

	cliargs "away/internal/args"
)

// The installed away.exe is linked -H=windowsgui (GUI subsystem, TASK-342):
// Windows gives it no console of its own, so GetStdHandle is either 0 or an
// unusable console handle unless the parent passed a real pipe, file or NUL
// handle. EnsureStdio attaches to the parent console only when at least one
// standard handle is missing, restores redirected handles untouched, and
// never allocates a console. tick-all skips the attach entirely so the Task
// Scheduler launch stays windowless.
const (
	attachParentProcess = 0xFFFFFFFF // (DWORD)-1

	fileTypeUnknown = syscall.FILE_TYPE_UNKNOWN
)

var (
	kernel32      = syscall.NewLazyDLL("kernel32.dll")
	procAttach    = kernel32.NewProc("AttachConsole")
	procSetStdHdl = kernel32.NewProc("SetStdHandle")
	procSetCtrl   = kernel32.NewProc("SetConsoleCtrlHandler")
)

// consoleInterrupts carries Ctrl-C/Ctrl-Break delivered after a late
// AttachConsole. The Go runtime installs its own console handler before main,
// while a GUI-subsystem process still has no console, so that handler does
// not receive events once the process attaches later; this replacement is
// installed only on the attach path and feeds cmd/away's signal loop.
var (
	consoleInterrupts = make(chan struct{}, 1)
	consoleCtrlOnce   sync.Once
	consoleCtrlCb     = syscall.NewCallback(handleConsoleCtrl)
)

// handleConsoleCtrl is the console control handler installed after a late
// AttachConsole: Ctrl-C/Ctrl-Break notify ConsoleInterrupt and return 1 so
// the process can exit through the normal signal path; other events keep the
// default handling.
func handleConsoleCtrl(ctrlType uint32) uintptr {
	switch ctrlType {
	case syscall.CTRL_C_EVENT, syscall.CTRL_BREAK_EVENT:
		select {
		case consoleInterrupts <- struct{}{}:
		default:
		}
		return 1
	}
	return 0
}

// ConsoleInterrupt reports Ctrl-C/Ctrl-Break events when EnsureStdio attached
// to a parent console after startup. Nil channel off Windows; on Windows
// without an attach nothing sends to it (the Go runtime handler still works).
func ConsoleInterrupt() <-chan struct{} { return consoleInterrupts }

func installConsoleCtrlHandler() {
	consoleCtrlOnce.Do(func() {
		procSetCtrl.Call(consoleCtrlCb, 1)
	})
}

// stdProbe is the observed state of one standard handle before any attach.
type stdProbe struct {
	handle   syscall.Handle
	fileType uint32
	fileErr  error
}

// handleNeedsConsole reports whether a standard handle is unusable and must
// be reopened from the console after AttachConsole: zero (or invalid), or
// FILE_TYPE_UNKNOWN (an unattached console handle reports UNKNOWN). Pipes,
// disk files and NUL (FILE_TYPE_CHAR) are usable and are preserved.
func handleNeedsConsole(p stdProbe) bool {
	if p.handle == 0 || p.handle == syscall.InvalidHandle {
		return true
	}
	return p.fileType == fileTypeUnknown
}

// probeStdHandle reads one standard handle and its file type.
func probeStdHandle(id int) stdProbe {
	h, _ := syscall.GetStdHandle(id)
	ft, err := syscall.GetFileType(h)
	return stdProbe{handle: h, fileType: ft, fileErr: err}
}

// skipConsoleAttach reports whether argv routes to tick-all, the scheduled
// task command that must never attach to or allocate a console. It mirrors
// the CLI routing: optional make/gmake prefix, then command resolution
// (exact or unique case-insensitive prefix).
func skipConsoleAttach(argv []string) bool {
	if len(argv) > 0 && (argv[0] == "make" || argv[0] == "gmake") {
		argv = argv[1:]
	}
	if len(argv) == 0 {
		return false
	}
	resolved, _, ok := cliargs.ResolveCommand(argv[0], subcommandOrder)
	return ok && resolved == "tick-all"
}

// EnsureStdio makes the process standard handles usable when away.exe runs
// as a GUI-subsystem binary from a terminal. It is safe to call in every
// launch context:
//   - All handles usable (console-subsystem dev build, pipes, file redirects,
//     NUL): no-op.
//   - tick-all: no-op, never attaches or allocates a console.
//   - Missing handles and a parent console: AttachConsole(ATTACH_PARENT_PROCESS),
//     restore the already-usable handles, and reopen only the missing ones
//     from CONIN$/CONOUT$.
//   - Missing handles and no parent console (Task Scheduler, Explorer): no-op;
//     no console is allocated and the command exits quietly.
func EnsureStdio(argv []string) {
	ids := [3]int{syscall.STD_INPUT_HANDLE, syscall.STD_OUTPUT_HANDLE, syscall.STD_ERROR_HANDLE}
	var probes [3]stdProbe
	var needs [3]bool
	for i, id := range ids {
		probes[i] = probeStdHandle(id)
		needs[i] = handleNeedsConsole(probes[i])
	}
	if !needs[0] && !needs[1] && !needs[2] {
		return
	}
	if skipConsoleAttach(argv) {
		return
	}
	// Never AllocConsole: a GUI exe with no parent console (Task Scheduler,
	// Explorer) must not open a window. A failed attach is "nothing to do".
	if r, _, _ := procAttach.Call(attachParentProcess); r == 0 {
		return
	}
	installConsoleCtrlHandler()
	// Keep the old os.Stdin/Stdout/Stderr objects referenced so the GC never
	// finalizes and closes the handles they wrap (fd 0/1/2).
	keptStdFiles = append(keptStdFiles, []*os.File{os.Stdin, os.Stdout, os.Stderr}...)
	for i, id := range ids {
		if !needs[i] {
			// AttachConsole can reset GetStdHandle values; put the
			// inherited pipe/file/NUL handle back so children see it.
			procSetStdHdl.Call(uintptr(id), uintptr(probes[i].handle))
			continue
		}
		var (
			f   *os.File
			err error
		)
		switch id {
		case syscall.STD_INPUT_HANDLE:
			f, err = os.OpenFile("CONIN$", os.O_RDWR, 0)
		default:
			f, err = os.OpenFile("CONOUT$", os.O_RDWR, 0)
		}
		if err != nil {
			continue
		}
		handle := f.Fd()
		procSetStdHdl.Call(uintptr(id), handle)
		keptStdFiles = append(keptStdFiles, f)
		switch id {
		case syscall.STD_INPUT_HANDLE:
			os.Stdin = f
		case syscall.STD_OUTPUT_HANDLE:
			os.Stdout = f
		case syscall.STD_ERROR_HANDLE:
			os.Stderr = f
		}
	}
	// The stdlib log package captured the original os.Stderr at init.
	log.SetOutput(os.Stderr)
}

// keptStdFiles keeps every standard stream file (old and reopened) alive for
// the lifetime of the process.
var keptStdFiles []*os.File
