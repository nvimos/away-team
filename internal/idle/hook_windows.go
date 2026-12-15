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

	// callNextHookExAddr is resolved once so the hook callbacks can call it
	// with the fixed-argument Syscall6 path (no variadic slice allocation).
	callNextHookExAddr = procHookCallNextHookEx.Addr()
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

// hookLogEvent is a queued log record. Logging happens on a dedicated
// goroutine so the hook thread never touches a lock or the disk.
type hookLogEvent struct {
	event string
	kv    []job.KV
}

// Hook state. Handles and flags are atomic so the hook thread, watchdog and
// readers never take a lock on the input path; hooksMu only guards session
// ownership in StartHook/stop.
var (
	hooksMu         sync.Mutex
	hookSession     *hookRun
	kbHookHandle    atomic.Uintptr
	mouseHookHandle atomic.Uintptr
	hooksInstalled  atomic.Bool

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
	s := &hookRun{
		tidCh:   make(chan uintptr, 1),
		exited:  make(chan struct{}),
		logCh:   make(chan hookLogEvent, 16),
		logDone: make(chan struct{}),
	}
	hookSession = s
	hooksMu.Unlock()
	// Seed with GetLastInputInfo on the caller's thread so a freshly
	// started source does not report "no input ever" before the first
	// hook event; this also keeps the syscall off the hook thread.
	atomic.StoreInt64(&lastRealInputNanos, 0)
	if seed := (windowsSource{}).LastRealInput(); !seed.IsZero() {
		atomic.StoreInt64(&lastRealInputNanos, seed.UnixNano())
	}
	go s.logLoop()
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
			select {
			case <-s.logDone:
			case <-time.After(hookStopTimeout):
				hookLog("hook_stop_timeout",
					job.KV{Key: "reason", Value: "hook logger did not exit"})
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
	tidCh   chan uintptr
	exited  chan struct{}
	logCh   chan hookLogEvent
	logDone chan struct{}
}

// logLoop drains queued hook log events on its own goroutine (off the hook
// thread). It exits when the hook thread closes logCh.
func (s *hookRun) logLoop() {
	defer close(s.logDone)
	for ev := range s.logCh {
		hookLog(ev.event, ev.kv...)
	}
}

// queueLog records a hook event without blocking the hook thread: logging
// is best-effort and must never delay input.
func (s *hookRun) queueLog(event string, kv ...job.KV) {
	select {
	case s.logCh <- hookLogEvent{event: event, kv: kv}:
	default:
	}
}

func runHookThread(s *hookRun) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(s.exited)
	defer close(s.logCh)
	sentTid := false
	defer func() {
		if !sentTid {
			s.tidCh <- 0
		}
	}()

	kb, mouse := installHooksFn()

	kbHookHandle.Store(kb)
	mouseHookHandle.Store(mouse)
	hooksInstalled.Store(kb != 0 || mouse != 0)

	if kb == 0 && mouse == 0 {
		s.queueLog("hook_install_failed",
			job.KV{Key: "reason", Value: "SetWindowsHookExW returned 0 for both hooks"})
		return
	}
	s.queueLog("hook_installed",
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
	go s.watchdog(tid, done)
	defer close(done)

	// The hook thread only pumps messages. All Windows callback delivery
	// needs is a GetMessage loop; logging happens in logLoop and the
	// watchdog runs in its own goroutine.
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
			reinstallHooksIfNeeded(s)
			continue
		}
		procHookTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procHookDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	// Cleanup on exit.
	if h := kbHookHandle.Swap(0); h != 0 {
		procHookUnhookWindowsHookEx.Call(h)
	}
	if h := mouseHookHandle.Swap(0); h != 0 {
		procHookUnhookWindowsHookEx.Call(h)
	}
	hooksInstalled.Store(false)
}

// watchdog runs off the hook thread; it checks the atomic handles and
// only wakes the hook thread when a reinstall is actually needed.
func (s *hookRun) watchdog(tid uintptr, done <-chan struct{}) {
	ticker := time.NewTicker(HookWatchdogInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if hookReinstallNeeded(kbHookHandle.Load(), mouseHookHandle.Load()) {
				_, _, _ = procHookPostThreadMessageW.Call(tid, wmHookWatchdog, 0, 0)
			}
		case <-done:
			return
		}
	}
}

func reinstallHooksIfNeeded(s *hookRun) {
	needKb := kbHookHandle.Load() == 0
	needMouse := mouseHookHandle.Load() == 0

	if !needKb && !needMouse {
		// Neither handle is missing: nothing to reinstall. (Silent
		// unhook detection is best-effort and handle-zero is the only
		// reliable reinstall trigger available here.)
		return
	}

	if needKb {
		newKb, _, _ := procHookSetWindowsHookExW.Call(whKeyboardLLHook, syscall.NewCallback(keyboardHookProc), 0, 0)
		kbHookHandle.Store(newKb)
		if newKb != 0 {
			hooksInstalled.Store(true)
			s.queueLog("hook_reinstalled", job.KV{Key: "kind", Value: "keyboard"})
		} else {
			s.queueLog("hook_reinstall_failed", job.KV{Key: "kind", Value: "keyboard"})
		}
	}
	if needMouse {
		newMouse, _, _ := procHookSetWindowsHookExW.Call(whMouseLLHook, syscall.NewCallback(mouseHookProc), 0, 0)
		mouseHookHandle.Store(newMouse)
		if newMouse != 0 {
			hooksInstalled.Store(true)
			s.queueLog("hook_reinstalled", job.KV{Key: "kind", Value: "mouse"})
		} else {
			s.queueLog("hook_reinstall_failed", job.KV{Key: "kind", Value: "mouse"})
		}
	}
}

// keyboardHookProc is the low-level keyboard callback. It must stay
// allocation- and lock-free: one timestamp, the injected bit test, one
// atomic store and CallNextHookEx. No logging or Go locks belong here.
func keyboardHookProc(nCode int, wParam uintptr, lParam unsafe.Pointer) uintptr {
	now := time.Now().UnixNano()
	atomic.StoreInt64(&lastCallbackNanos, now)
	if nCode >= 0 {
		kb := (*hookKbStruct)(lParam)
		if !KeyInjected(kb.Flags) {
			atomic.StoreInt64(&lastRealInputNanos, now)
		}
	}
	r, _, _ := syscall.Syscall6(callNextHookExAddr, 4, 0, uintptr(nCode), wParam, uintptr(lParam), 0, 0)
	return r
}

// mouseHookProc is the low-level mouse callback; same lock-free contract
// as keyboardHookProc.
func mouseHookProc(nCode int, wParam uintptr, lParam unsafe.Pointer) uintptr {
	now := time.Now().UnixNano()
	atomic.StoreInt64(&lastCallbackNanos, now)
	if nCode >= 0 {
		ms := (*hookMsStruct)(lParam)
		if !MouseInjected(ms.Flags) {
			atomic.StoreInt64(&lastRealInputNanos, now)
		}
	}
	r, _, _ := syscall.Syscall6(callNextHookExAddr, 4, 0, uintptr(nCode), wParam, uintptr(lParam), 0, 0)
	return r
}

// hookSource is the production Windows IdleSource backed by the low-level
// hooks. It falls back to GetLastInputInfo when the hooks are not
// installed (install failure) or have not recorded any input yet.
type hookSource struct{}

func (hookSource) LastRealInput() time.Time {
	if hooksInstalled.Load() {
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
