//go:build windows

// Author: opencode-go/beam-contributor (builder, hooks v1.1 probe)
//
// Low-level hook installer + logger for Windows. Owner-gated: do not run
// without the owner's explicit go-ahead (see tool/probe/CHECKLISTS.md).
package hooks

import (
	"bufio"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	whKeyboardLL = 13
	whMouseLL    = 14

	wmKeyDown    = 0x0100
	wmKeyUp      = 0x0101
	wmSysKeyDown = 0x0104
	wmSysKeyUp   = 0x0105

	wmMouseMove   = 0x0200
	wmLButtonDown = 0x0201
	wmLButtonUp   = 0x0202
	wmRButtonDown = 0x0204
	wmRButtonUp   = 0x0205
	wmMButtonDown = 0x0207
	wmMButtonUp   = 0x0208
	wmMouseWheel  = 0x020A
	wmXButtonDown = 0x020B
	wmXButtonUp   = 0x020C

	wmQuit = 0x0012
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procSetWindowsHookExW   = user32.NewProc("SetWindowsHookExW")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostThreadMessageW  = user32.NewProc("PostThreadMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")

	procGetCurrentThreadId = kernel32.NewProc("GetCurrentThreadId")
)

type point struct {
	X int32
	Y int32
}

type kbDllHookStruct struct {
	VkCode      uint32
	ScanCode    uint32
	Flags       uint32
	Time        uint32
	DwExtraInfo uintptr
}

type msLLHookStruct struct {
	Pt          point
	MouseData   uint32
	Flags       uint32
	Time        uint32
	DwExtraInfo uintptr
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

var (
	logMu   sync.Mutex
	outFile *os.File
	outBuf  *bufio.Writer

	totalKey, injectedKey     uint64
	totalMouse, injectedMouse uint64
)

// Run logs input events until duration passes, Ctrl+C arrives, or stopFile
// (when non-empty) exists.
func Run(duration time.Duration, outPath, stopFile string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if outPath != "" {
		f, err := os.OpenFile(outPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return fmt.Errorf("open -out file: %w", err)
		}
		outFile = f
		outBuf = bufio.NewWriter(f)
		defer func() {
			if outBuf != nil {
				outBuf.Flush()
			}
			f.Close()
			outFile = nil
			outBuf = nil
		}()
	}

	header := "ts\tkind\tevent\tinjected\tvk\tscan\tbutton\tx\ty\tflags"
	emit(header)

	kbHook, _, _ := procSetWindowsHookExW.Call(whKeyboardLL, syscall.NewCallback(keyboardProc), 0, 0)
	if kbHook == 0 {
		return fmt.Errorf("SetWindowsHookExW(WH_KEYBOARD_LL): %w", syscall.GetLastError())
	}
	defer procUnhookWindowsHookEx.Call(kbHook)

	mouseHook, _, _ := procSetWindowsHookExW.Call(whMouseLL, syscall.NewCallback(mouseProc), 0, 0)
	if mouseHook == 0 {
		return fmt.Errorf("SetWindowsHookExW(WH_MOUSE_LL): %w", syscall.GetLastError())
	}
	defer procUnhookWindowsHookEx.Call(mouseHook)

	tid, _, _ := procGetCurrentThreadId.Call()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt)

	// stopFile: the runner creates it to ask for a clean exit (a separate
	// console process cannot be sent Ctrl+C from pwsh).
	stopTick := time.NewTicker(100 * time.Millisecond)
	go func() {
		defer stopTick.Stop()
		deadline := time.After(duration)
	wait:
		for {
			select {
			case <-deadline:
				break wait
			case <-sigCh:
				break wait
			case <-stopTick.C:
				if stopFile == "" {
					continue
				}
				if _, err := os.Stat(stopFile); err == nil {
					break wait
				}
			}
		}
		procPostThreadMessageW.Call(tid, wmQuit, 0, 0)
	}()

	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if r == 0 {
			break
		}
		if int32(r) < 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	summary := fmt.Sprintf("summary\tkey\ttotal=%d\tinjected=%d\tmouse\ttotal=%d\tinjected=%d",
		totalKey, injectedKey, totalMouse, injectedMouse)
	emit(summary)
	return nil
}

func emit(line string) {
	logMu.Lock()
	defer logMu.Unlock()
	fmt.Println(line)
	if outBuf != nil {
		fmt.Fprintln(outBuf, line)
		// Flush per line: the runner may kill the probe, and a buffered tail
		// would be lost (seen 2026-12-15: log cut at 16384 bytes).
		outBuf.Flush()
	}
}

func keyboardProc(nCode int, wParam uintptr, lParam unsafe.Pointer) uintptr {
	if nCode >= 0 {
		ev := keyEventName(uint32(wParam))
		if ev != "" {
			kb := (*kbDllHookStruct)(lParam)
			injected := KeyInjected(kb.Flags)
			ts := time.Now().Format(time.RFC3339Nano)
			line := fmt.Sprintf("%s\tkey\t%s\t%t\t0x%x\t0x%x\t\t\t\t0x%x",
				ts, ev, injected, kb.VkCode, kb.ScanCode, kb.Flags)
			emit(line)
			totalKey++
			if injected {
				injectedKey++
			}
		}
	}
	r, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, uintptr(lParam))
	return r
}

func mouseProc(nCode int, wParam uintptr, lParam unsafe.Pointer) uintptr {
	if nCode >= 0 {
		ev := mouseEventName(uint32(wParam))
		if ev != "" {
			ms := (*msLLHookStruct)(lParam)
			injected := MouseInjected(ms.Flags)
			ts := time.Now().Format(time.RFC3339Nano)
			btn := mouseButton(uint32(wParam), ms.MouseData)
			line := fmt.Sprintf("%s\tmouse\t%s\t%t\t\t\t%s\t%d\t%d\t0x%x",
				ts, ev, injected, btn, ms.Pt.X, ms.Pt.Y, ms.Flags)
			emit(line)
			totalMouse++
			if injected {
				injectedMouse++
			}
		}
	}
	r, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, uintptr(lParam))
	return r
}

func keyEventName(msg uint32) string {
	switch msg {
	case wmKeyDown:
		return "WM_KEYDOWN"
	case wmKeyUp:
		return "WM_KEYUP"
	case wmSysKeyDown:
		return "WM_SYSKEYDOWN"
	case wmSysKeyUp:
		return "WM_SYSKEYUP"
	}
	return ""
}

func mouseEventName(msg uint32) string {
	switch msg {
	case wmMouseMove:
		return "WM_MOUSEMOVE"
	case wmLButtonDown:
		return "WM_LBUTTONDOWN"
	case wmLButtonUp:
		return "WM_LBUTTONUP"
	case wmRButtonDown:
		return "WM_RBUTTONDOWN"
	case wmRButtonUp:
		return "WM_RBUTTONUP"
	case wmMButtonDown:
		return "WM_MBUTTONDOWN"
	case wmMButtonUp:
		return "WM_MBUTTONUP"
	case wmMouseWheel:
		return "WM_MOUSEWHEEL"
	case wmXButtonDown:
		return "WM_XBUTTONDOWN"
	case wmXButtonUp:
		return "WM_XBUTTONUP"
	}
	return ""
}

func mouseButton(msg uint32, data uint32) string {
	switch msg {
	case wmLButtonDown, wmLButtonUp:
		return "left"
	case wmRButtonDown, wmRButtonUp:
		return "right"
	case wmMButtonDown, wmMButtonUp:
		return "middle"
	case wmMouseWheel:
		return "wheel"
	case wmXButtonDown, wmXButtonUp:
		if (data >> 16) == 1 {
			return "x1"
		}
		return "x2"
	}
	return ""
}
