// fakemake is a stand-in for GNU make used by the runner tests. Behavior is
// driven by environment variables so one compiled binary serves every test
// case (no shell scripts, portable across OSes):
//
//	FAKE_LINES     |-separated lines printed to stdout
//	FAKE_STDERR    |-separated lines printed to stderr
//	FAKE_FLOOD     print N filler lines after FAKE_LINES (bounded-capture test)
//	FAKE_SHOWARGS  print "args <argv...>" to stdout
//	FAKE_SHOWENV   print "MAKEFLAGS <value>" to stdout
//	FAKE_SPAWN     start a child copy that sleeps 30s before exiting
//	FAKE_SLEEP     seconds to sleep before exiting
//	FAKE_EXIT      process exit code
//	FAKE_CHILD     set only in the spawned child (by execCommand)
//	FAKE_HEARTBEAT in the child: append a tick every 50ms to this file
//	               instead of sleeping silently (tree-death test)
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

func main() {
	if os.Getenv("FAKE_SHOWARGS") == "1" {
		fmt.Printf("args %s\n", strings.Join(os.Args[1:], " "))
	}
	if os.Getenv("FAKE_SHOWENV") == "1" {
		fmt.Printf("MAKEFLAGS %s\n", os.Getenv("MAKEFLAGS"))
	}
	for _, l := range strings.Split(os.Getenv("FAKE_LINES"), "|") {
		if l != "" {
			fmt.Println(l)
		}
	}
	if s := os.Getenv("FAKE_FLOOD"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			for i := 1; i <= n; i++ {
				fmt.Printf("flood line %d xxxxxxxxxxxxxxxxxxxx\n", i)
			}
		}
	}
	for _, l := range strings.Split(os.Getenv("FAKE_STDERR"), "|") {
		if l != "" {
			fmt.Fprintln(os.Stderr, l)
		}
	}
	if os.Getenv("FAKE_SPAWN") == "1" {
		exe, err := os.Executable()
		if err == nil {
			cmd := execCommand(exe)
			if cmd != nil {
				_ = cmd.Start()
			}
		}
	}
	if os.Getenv("FAKE_CHILD") == "1" && os.Getenv("FAKE_HEARTBEAT") != "" {
		sleepWithHeartbeat(os.Getenv("FAKE_HEARTBEAT"), os.Getenv("FAKE_SLEEP"))
	} else if s := os.Getenv("FAKE_SLEEP"); s != "" {
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			time.Sleep(time.Duration(f * float64(time.Second)))
		}
	}
	code := 0
	if s := os.Getenv("FAKE_EXIT"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			code = n
		}
	}
	os.Exit(code)
}

// sleepWithHeartbeat ticks into path every 50ms for the FAKE_SLEEP
// duration (default 30s). The tree-death test proves the spawned child
// died by observing that the heartbeat stops.
func sleepWithHeartbeat(path, sleep string) {
	dur := 30 * time.Second
	if f, err := strconv.ParseFloat(sleep, 64); err == nil {
		dur = time.Duration(f * float64(time.Second))
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		time.Sleep(dur)
		return
	}
	defer file.Close()
	deadline := time.Now().Add(dur)
	for time.Now().Before(deadline) {
		fmt.Fprintln(file, "tick")
		time.Sleep(50 * time.Millisecond)
	}
}
