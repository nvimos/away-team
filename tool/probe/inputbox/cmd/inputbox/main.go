//go:build windows

// Author: Claude Opus 5.5 (input-hook probe, TASK-337)
//
// inputbox is a one-field test window for the input-hook probe
// (tool/probe/interactive/run.ps1). It replaces Notepad as the send target:
// a known window title, no tabs or saved sessions, and a log of every
// keyboard message the window receives, so the probe can compare what the
// hook saw with what the window got.
//
//	inputbox -title away-probe-input -keys keys.log -text text.txt -stop stop.file
//
// It writes "ready" to the keys log once the field has focus, logs each
// WM_KEYDOWN / WM_CHAR (time, message, vk or char code), and on exit
// (stop file appears, window closed, or -duration ends) writes the field's
// final text to -text.
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procShowWindow          = user32.NewProc("ShowWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procSetFocus            = user32.NewProc("SetFocus")
	procMoveWindow          = user32.NewProc("MoveWindow")
	procGetClientRect       = user32.NewProc("GetClientRect")
	procGetWindowTextW      = user32.NewProc("GetWindowTextW")
	procGetWindowTextLength = user32.NewProc("GetWindowTextLengthW")
	procSetTimer            = user32.NewProc("SetTimer")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmDestroy    = 0x0002
	wmSize       = 0x0005
	wmSetFocus   = 0x0007
	wmClose      = 0x0010
	wmKeyDown    = 0x0100
	wmChar       = 0x0102
	wmSysKeyDown = 0x0104
	wmTimer      = 0x0113

	wsOverlappedWindow = 0x00CF0000
	wsVisible          = 0x10000000
	wsChild            = 0x40000000
	wsVScroll          = 0x00200000
	esMultiline        = 0x0004
	esAutoVScroll      = 0x0040
	esWantReturn       = 0x1000
	wsExClientEdge     = 0x00000200
	cwUseDefault       = 0x80000000
	swShow             = 5
)

type wndClassEx struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSm     uintptr
}

type point struct{ x, y int32 }

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
	private uint32
}

type rect struct{ left, top, right, bottom int32 }

var (
	edit     uintptr
	keysLog  *os.File
	textPath string
	stopPath string
	deadline time.Time
	start    = time.Now()
)

func logLine(format string, args ...any) {
	if keysLog == nil {
		return
	}
	ms := time.Since(start).Milliseconds()
	fmt.Fprintf(keysLog, "%d\t"+format+"\n", append([]any{ms}, args...)...)
}

func fieldText() string {
	n, _, _ := procGetWindowTextLength.Call(edit)
	buf := make([]uint16, n+1)
	procGetWindowTextW.Call(edit, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return syscall.UTF16ToString(buf)
}

// finish saves the final text and closes the window; safe to call twice.
var finished bool

func finish(hwnd uintptr, why string) {
	if finished {
		return
	}
	finished = true
	if textPath != "" {
		if err := os.WriteFile(textPath, []byte(fieldText()), 0o644); err != nil {
			logLine("error\twrite text: %v", err)
		}
	}
	logLine("exit\t%s", why)
	procDestroyWindow.Call(hwnd)
}

func wndProc(hwnd uintptr, m uint32, wParam, lParam uintptr) uintptr {
	switch m {
	case wmSize:
		var r rect
		procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		procMoveWindow.Call(edit, 0, 0, uintptr(r.right), uintptr(r.bottom), 1)
		return 0
	case wmSetFocus:
		procSetFocus.Call(edit)
		return 0
	case wmTimer:
		if stopPath != "" {
			if _, err := os.Stat(stopPath); err == nil {
				finish(hwnd, "stop-file")
				return 0
			}
		}
		if time.Now().After(deadline) {
			finish(hwnd, "duration")
		}
		return 0
	case wmClose:
		finish(hwnd, "closed")
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(m), wParam, lParam)
	return r
}

func run(title string) error {
	runtime.LockOSThread()
	inst, _, _ := procGetModuleHandleW.Call(0)
	cls, _ := syscall.UTF16PtrFromString("AwayProbeInputBox")
	wc := wndClassEx{
		wndProc:    syscall.NewCallback(wndProc),
		instance:   inst,
		background: 6, // COLOR_WINDOW+1
		className:  cls,
	}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("RegisterClassExW: %v", err)
	}
	t, _ := syscall.UTF16PtrFromString(title)
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(t)),
		wsOverlappedWindow, cwUseDefault, cwUseDefault, 480, 240, 0, 0, inst, 0)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW: %v", err)
	}
	editCls, _ := syscall.UTF16PtrFromString("EDIT")
	edit, _, err = procCreateWindowExW.Call(wsExClientEdge, uintptr(unsafe.Pointer(editCls)), 0,
		wsChild|wsVisible|wsVScroll|esMultiline|esAutoVScroll|esWantReturn,
		0, 0, 480, 240, hwnd, 1, inst, 0)
	if edit == 0 {
		return fmt.Errorf("create edit: %v", err)
	}
	procShowWindow.Call(hwnd, swShow)
	procSetForegroundWindow.Call(hwnd)
	procSetFocus.Call(edit)
	procSetTimer.Call(hwnd, 1, 100, 0)
	logLine("ready\t%s", title)

	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		switch m.message {
		case wmKeyDown, wmSysKeyDown:
			logLine("WM_KEYDOWN\t0x%x", m.wParam)
		case wmChar:
			logLine("WM_CHAR\t0x%x", m.wParam)
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return nil
}

func main() {
	title := flag.String("title", "away-probe-input", "window title (AHK activates it by this)")
	keys := flag.String("keys", "", "file to write ready/key/exit lines to")
	text := flag.String("text", "", "file to write the field's final text to on exit")
	stop := flag.String("stop", "", "when this file appears, save text and exit")
	duration := flag.Duration("duration", 60*time.Second, "exit after this long even without a stop file")
	flag.Parse()

	textPath, stopPath = *text, *stop
	deadline = time.Now().Add(*duration)
	if *keys != "" {
		f, err := os.Create(*keys)
		if err != nil {
			fmt.Fprintln(os.Stderr, "inputbox:", err)
			os.Exit(1)
		}
		defer f.Close()
		keysLog = f
	}
	if err := run(*title); err != nil {
		fmt.Fprintln(os.Stderr, "inputbox:", err)
		os.Exit(1)
	}
}
