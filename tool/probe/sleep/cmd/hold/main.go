//go:build windows

// Author: DeepSeek V4.1 Flash Free (opencode/deepseek-v4.1-flash-free)
//
// hold is the manual holder used by the owner-gated sleep checklist. It locks
// the OS thread (SetThreadExecutionState is per-thread), requests
// ES_CONTINUOUS|ES_SYSTEM_REQUIRED for the given duration, and releases it.
// Do not run this without the owner's explicit go; see CHECKLISTS.md.
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"time"

	"away/tool/probe/sleep"
)

func main() {
	duration := flag.Duration("duration", 10*time.Minute, "how long to hold the system awake")
	flag.Parse()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	prev, err := sleep.State()
	if err != nil {
		fmt.Fprintf(os.Stderr, "hold: read state: %v\n", err)
		os.Exit(1)
	}
	if err := sleep.Hold(); err != nil {
		fmt.Fprintf(os.Stderr, "hold: request: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("holding ES_CONTINUOUS|ES_SYSTEM_REQUIRED for %s (previous state 0x%x); display not requested\n", *duration, prev)

	timer := time.NewTimer(*duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		fmt.Println("hold duration elapsed; releasing")
	}
	if err := sleep.Release(); err != nil {
		fmt.Fprintf(os.Stderr, "hold: release: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("released; normal sleep behaviour restored")
}
