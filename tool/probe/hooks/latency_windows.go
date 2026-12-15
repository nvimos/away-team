//go:build windows

// Latency probe for the low-level hook callback (TASK-362): measure the
// old-style logging callback ("before") against the fast atomic callback
// ("after") with injected keystrokes. The after callback takes no locks,
// writes no logs and mirrors internal/idle/hook_windows.go.
package hooks

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	latencyKeyVK = 0x41 // 'A'
	latencyCap   = 200000

	wmQuitLatency = 0x0012
)

var (
	latUser32   = syscall.NewLazyDLL("user32.dll")
	latKernel32 = syscall.NewLazyDLL("kernel32.dll")

	latSetHook       = latUser32.NewProc("SetWindowsHookExW")
	latCallNext      = latUser32.NewProc("CallNextHookEx")
	latUnhook        = latUser32.NewProc("UnhookWindowsHookEx")
	latGetMessage    = latUser32.NewProc("GetMessageW")
	latPostThreadMsg = latUser32.NewProc("PostThreadMessageW")
	latKeybdEvent    = latUser32.NewProc("keybd_event")
	latGetTid        = latKernel32.NewProc("GetCurrentThreadId")
	latQPC           = latKernel32.NewProc("QueryPerformanceCounter")
	latQPF           = latKernel32.NewProc("QueryPerformanceFrequency")

	latCallNextAddr = latCallNext.Addr()
	latQPCAddr      = latQPC.Addr()

	latMu      sync.Mutex
	latFile    *os.File
	latBuf     *bufio.Writer
	latMode    string
	latSamples []int64
	latIndex   int
	latStore   int64

	latPerfFreq int64
	latT0       int64
	latT1       int64
)

// LatencyResult is the measured callback latency distribution for one mode.
type LatencyResult struct {
	Mode    string
	Samples int
	P50     time.Duration
	P99     time.Duration
	Max     time.Duration
}

func init() {
	_, _, _ = latQPF.Call(uintptr(unsafe.Pointer(&latPerfFreq)))
	if latPerfFreq <= 0 {
		latPerfFreq = 10_000_000
	}
}

// MeasureLatency installs a low-level keyboard hook, injects repeated
// keystrokes for duration and measures callback latency. mode is "before"
// (format + log write inside the callback) or "after" (atomic store only).
func MeasureLatency(mode string, duration time.Duration) (LatencyResult, error) {
	if mode != "before" && mode != "after" {
		return LatencyResult{}, fmt.Errorf("mode must be before or after")
	}
	if duration <= 0 {
		duration = 2 * time.Second
	}
	latMu.Lock()
	latMode = mode
	latSamples = make([]int64, 0, latencyCap)
	latIndex = 0
	latMu.Unlock()

	if mode == "before" {
		f, err := os.CreateTemp("", "away-hook-latency-*.log")
		if err != nil {
			return LatencyResult{}, err
		}
		latFile = f
		latBuf = bufio.NewWriter(f)
		defer func() {
			name := f.Name()
			_ = latBuf.Flush()
			_ = f.Close()
			_ = os.Remove(name)
			latFile = nil
			latBuf = nil
		}()
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hook, _, callErr := latSetHook.Call(whKeyboardLL, syscall.NewCallback(latencyHookProc), 0, 0)
	if hook == 0 {
		return LatencyResult{}, fmt.Errorf("SetWindowsHookExW: %w", callErr)
	}
	defer latUnhook.Call(hook)

	tid, _, _ := latGetTid.Call()
	stop := make(chan struct{})
	var senderWG sync.WaitGroup
	senderWG.Add(1)
	go func() {
		defer senderWG.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			latKeybdEvent.Call(latencyKeyVK, 0, 0, 0)
			latKeybdEvent.Call(latencyKeyVK, 0, 2, 0) // KEYEVENTF_KEYUP
			time.Sleep(time.Millisecond)
		}
	}()
	timer := time.AfterFunc(duration, func() {
		latPostThreadMsg.Call(tid, wmQuitLatency, 0, 0)
	})
	var m msg
	for {
		r, _, _ := latGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if r == 0 || int32(r) < 0 {
			break
		}
		if m.Message == wmQuitLatency {
			break
		}
	}
	timer.Stop()
	close(stop)
	senderWG.Wait()

	latMu.Lock()
	raw := append([]int64(nil), latSamples...)
	latMu.Unlock()
	if len(raw) == 0 {
		return LatencyResult{}, fmt.Errorf("no hook callbacks observed in %s mode (no interactive input?)", mode)
	}
	sort.Slice(raw, func(i, j int) bool { return raw[i] < raw[j] })
	pct := func(p float64) time.Duration {
		idx := int(float64(len(raw))*p+0.999999) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(raw) {
			idx = len(raw) - 1
		}
		ns := raw[idx] * int64(time.Second) / latPerfFreq
		return time.Duration(ns)
	}
	res := LatencyResult{Mode: mode, Samples: len(raw), P50: pct(0.50), P99: pct(0.99), Max: pct(1)}
	return res, nil
}

func latencyHookProc(nCode int, wParam uintptr, lParam unsafe.Pointer) uintptr {
	_, _, _ = syscall.Syscall(latQPCAddr, 1, uintptr(unsafe.Pointer(&latT0)), 0, 0)
	if nCode >= 0 {
		if latMode == "before" {
			kb := (*kbDllHookStruct)(lParam)
			line := fmt.Sprintf("%s\tkey\t0x%x\t0x%x\t0x%x", time.Now().Format(time.RFC3339Nano), kb.VkCode, kb.ScanCode, kb.Flags)
			logMu.Lock()
			if latBuf != nil {
				_, _ = fmt.Fprintln(latBuf, line)
				_ = latBuf.Flush()
			}
			logMu.Unlock()
		} else {
			now := time.Now().UnixNano()
			kb := (*kbDllHookStruct)(lParam)
			if !KeyInjected(kb.Flags) {
				atomic.StoreInt64(&latStore, now)
			}
		}
	}
	// Measure the work this callback does before handing off to the next
	// hook. Downstream third-party hooks (browser, task manager, ...) are
	// outside our control and dominate whole-chain time; CallNextHookEx is
	// still always called, right after the sample is closed.
	_, _, _ = syscall.Syscall(latQPCAddr, 1, uintptr(unsafe.Pointer(&latT1)), 0, 0)
	if latIndex < latencyCap {
		latSamples = append(latSamples, latT1-latT0)
		latIndex++
	}
	r, _, _ := syscall.Syscall6(latCallNextAddr, 4, 0, uintptr(nCode), wParam, uintptr(lParam), 0, 0)
	return r
}
