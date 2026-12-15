//go:build windows

package idle

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"away/internal/job"
)

// Windows low-level hook constants and structures (mirroring
// tool/probe/hooks/hooks_windows.go).
const (
	whKeyboardLLHook = 13
	whMouseLLHook    = 14

	wmHookWatchdog = 0x0400 + 0x71 // private message posted by the watchdog

	wmQuitHook = 0x0012
)

// hookStopTimeout bounds the stop wait so tick never hangs on a stuck thread.
const hookStopTimeout = 2 * time.Second

var (
	hookUser32   = syscall.NewLazyDLL("user32.dll")
	hookKernel32 = syscall.NewLazyDLL("kernel32.dll")

	procHookSetWindowsHookExW   = hookUser32.NewProc("SetWindowsHookExW")
	procHookCallNextHookEx      = hookUser32.NewProc("CallNextHookEx")
	procHookUnhookWindowsHookEx = hookUser32.NewProc("UnhookWindowsHookEx")
	procHookGetMessageW         = hookUser32.NewProc("GetMessageW")
	procHookPeekMessageW        = hookUser32.NewProc("PeekMessageW")
	procHookTranslateMessage    = hookUser32.NewProc("TranslateMessage")
	procHookDispatchMessageW    = hookUser32.NewProc("DispatchMessageW")
	procHookPostThreadMessageW  = hookUser32.NewProc("PostThreadMessageW")

	procHookGetCurrentThreadId = hookKernel32.NewProc("GetCurrentThreadId")
)

type hookPoint struct {
	X int32
	Y int32
}

type hookKbStruct struct {
	VkCode      uint32
	ScanCode    uint32
	Flags       uint32
	Time        uint32
	DwExtraInfo uintptr
}

type hookMsStruct struct {
	Pt          hookPoint
	MouseData   uint32
	Flags       uint32
	Time        uint32
	DwExtraInfo uintptr
}

type hookMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      hookPoint
}

// Hook state (guarded by hooksMu where noted; lastRealInputNanos is
// atomic for lock-free reads from LastRealInput).
var (
	hooksMu         sync.Mutex
	kbHookHandle    uintptr
	mouseHookHandle uintptr
	hooksInstalled  bool

	lastRealInputNanos int64 // atomic; 0 = none recorded yet
	lastCallbackNanos  int64 // atomic; last hook callback time
)

// StartHook installs the low-level hooks for one UI run and returns the
// hook-backed source (ignores injected input) plus a stop func that
// unhooks and ends the hook thread. stop is idempotent and blocks until
// the thread has released the hooks. Only one session at a time; a
// second call while one is live gets the live session's source and a
// no-op stop.
func StartHook() (job.IdleSource, func()) {
	hooksMu.Lock()
	if hookSession != nil {
		hooksMu.Unlock()
		return hookSource{}, func() {}
	}
	s := &hookRun{tidCh: make(chan uintptr, 1), exited: make(chan struct{})}
	hookSession = s
	hooksMu.Unlock()
	atomic.StoreInt64(&lastRealInputNanos, 0)
	go runHookThread(s)
	tid := <-s.tidCh // 0 when install failed (thread already exiting)
	var once sync.Once
	return hookSource{}, func() {
		once.Do(func() {
			if tid != 0 {
				if r, _, _ := procHookPostThreadMessageW.Call(tid, wmQuitHook, 0, 0); r == 0 {
					hookLog("hook_stop_timeout",
						job.KV{Key: "reason", Value: "PostThreadMessageW failed"})
				}
			}
			select {
			case <-s.exited:
			case <-time.After(hookStopTimeout):
				hookLog("hook_stop_timeout",
					job.KV{Key: "reason", Value: "hook thread did not exit"})
			}
			hooksMu.Lock()
			if hookSession == s {
				hookSession = nil
			}
			hooksMu.Unlock()
		})
	}
}

// installHooksFn installs both hooks; a test seam (replaced to simulate
// an install failure).
var installHooksFn = func() (kb, mouse uintptr) {
	kb, _, _ = procHookSetWindowsHookExW.Call(whKeyboardLLHook, syscall.NewCallback(keyboardHookProc), 0, 0)
	mouse, _, _ = procHookSetWindowsHookExW.Call(whMouseLLHook, syscall.NewCallback(mouseHookProc), 0, 0)
	return kb, mouse
}

type hookRun struct {
	tidCh  chan uintptr
	exited chan struct{}
}

var hookSession *hookRun

func runHookThread(s *hookRun) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(s.exited)
	sentTid := false
	defer func() {
		if !sentTid {
			s.tidCh <- 0
		}
	}()

	kb, mouse := installHooksFn()

	hooksMu.Lock()
	kbHookHandle = kb
	mouseHookHandle = mouse
	hooksInstalled = (kb != 0 || mouse != 0)
	hooksMu.Unlock()

	if kb == 0 && mouse == 0 {
		hookLog("hook_install_failed",
			job.KV{Key: "reason", Value: "SetWindowsHookExW returned 0 for both hooks"})
		return
	}
	// Seed with the GetLastInputInfo value so a freshly started source
	// does not report "no input ever" before the first hook event.
	if seed := (windowsSource{}).LastRealInput(); !seed.IsZero() {
		atomic.StoreInt64(&lastRealInputNanos, seed.UnixNano())
	}
	hookLog("hook_installed",
		job.KV{Key: "keyboard", Value: boolStr(kb != 0)},
		job.KV{Key: "mouse", Value: boolStr(mouse != 0)})

	tid, _, _ := procHookGetCurrentThreadId.Call()
	// Force the thread's message queue to exist before publishing tid, so
	// PostThreadMessageW (stop, watchdog) cannot fail for a missing queue.
	var pm hookMsg
	procHookPeekMessageW.Call(uintptr(unsafe.Pointer(&pm)), 0, 0, 0, 0)
	s.tidCh <- tid
	sentTid = true

	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(HookWatchdogInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				_, _, _ = procHookPostThreadMessageW.Call(tid, wmHookWatchdog, 0, 0)
			case <-done:
				return
			}
		}
	}()
	defer close(done)

	var m hookMsg
	for {
		r, _, _ := procHookGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if r == 0 {
			break
		}
		if int32(r) < 0 {
			break
		}
		if m.Message == wmHookWatchdog {
			reinstallHooksIfNeeded()
			continue
		}
		procHookTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procHookDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	// Cleanup on exit.
	hooksMu.Lock()
	if kbHookHandle != 0 {
		procHookUnhookWindowsHookEx.Call(kbHookHandle)
		kbHookHandle = 0
	}
	if mouseHookHandle != 0 {
		procHookUnhookWindowsHookEx.Call(mouseHookHandle)
		mouseHookHandle = 0
	}
	hooksInstalled = false
	hooksMu.Unlock()
}

func reinstallHooksIfNeeded() {
	hooksMu.Lock()
	needKb := kbHookHandle == 0
	needMouse := mouseHookHandle == 0
	hooksMu.Unlock()

	if !needKb && !needMouse {
		// Neither handle is missing: nothing to reinstall. (Silent
		// unhook detection is best-effort and handle-zero is the only
		// reliable reinstall trigger available here.)
		return
	}

	if needKb {
		newKb, _, _ := procHookSetWindowsHookExW.Call(whKeyboardLLHook, syscall.NewCallback(keyboardHookProc), 0, 0)
		hooksMu.Lock()
		kbHookHandle = newKb
		if newKb != 0 {
			hooksInstalled = true
			hookLog("hook_reinstalled", job.KV{Key: "kind", Value: "keyboard"})
		} else {
			hookLog("hook_reinstall_failed", job.KV{Key: "kind", Value: "keyboard"})
		}
		hooksMu.Unlock()
	}
	if needMouse {
		newMouse, _, _ := procHookSetWindowsHookExW.Call(whMouseLLHook, syscall.NewCallback(mouseHookProc), 0, 0)
		hooksMu.Lock()
		mouseHookHandle = newMouse
		if newMouse != 0 {
			hooksInstalled = true
			hookLog("hook_reinstalled", job.KV{Key: "kind", Value: "mouse"})
		} else {
			hookLog("hook_reinstall_failed", job.KV{Key: "kind", Value: "mouse"})
		}
		hooksMu.Unlock()
	}
}

func keyboardHookProc(nCode int, wParam uintptr, lParam unsafe.Pointer) uintptr {
	atomic.StoreInt64(&lastCallbackNanos, time.Now().UnixNano())
	if nCode >= 0 {
		kb := (*hookKbStruct)(lParam)
		if !KeyInjected(kb.Flags) {
			atomic.StoreInt64(&lastRealInputNanos, time.Now().UnixNano())
		}
	}
	r, _, _ := procHookCallNextHookEx.Call(0, uintptr(nCode), wParam, uintptr(lParam))
	return r
}

func mouseHookProc(nCode int, wParam uintptr, lParam unsafe.Pointer) uintptr {
	atomic.StoreInt64(&lastCallbackNanos, time.Now().UnixNano())
	if nCode >= 0 {
		ms := (*hookMsStruct)(lParam)
		if !MouseInjected(ms.Flags) {
			atomic.StoreInt64(&lastRealInputNanos, time.Now().UnixNano())
		}
	}
	r, _, _ := procHookCallNextHookEx.Call(0, uintptr(nCode), wParam, uintptr(lParam))
	return r
}

// hookSource is the production Windows IdleSource backed by the low-level
// hooks. It falls back to GetLastInputInfo when the hooks are not
// installed (install failure) or have not recorded any input yet.
type hookSource struct{}

func (hookSource) LastRealInput() time.Time {
	hooksMu.Lock()
	installed := hooksInstalled
	hooksMu.Unlock()

	if installed {
		if ns := atomic.LoadInt64(&lastRealInputNanos); ns != 0 {
			return time.Unix(0, ns)
		}
	}
	// Fallback: hook install failed (or not yet ready).
	return (windowsSource{}).LastRealInput()
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
