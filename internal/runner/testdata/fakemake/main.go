// fakemake is a stand-in for GNU make used by the runner tests. Behavior is
// driven by environment variables so one compiled binary serves every test
// case (no shell scripts, portable across OSes):
//
//	FAKE_LINES     |-separated lines printed to stdout
//	FAKE_LINES_<T> like FAKE_LINES but only for target T (upper-case)
//	FAKE_STDERR    |-separated lines printed to stderr
//	FAKE_FLOOD     print N filler lines after FAKE_LINES (bounded-capture test)
//	FAKE_SHOWARGS  print "args <argv...>" to stdout
//	FAKE_SHOWENV   print "MAKEFLAGS <value>" to stdout
//	FAKE_SHOWPATH  print "PATH <value>" to stdout
//	FAKE_SPAWN     start a child copy that sleeps 30s before exiting
//	FAKE_SLEEP     seconds to sleep before exiting
//	FAKE_EXIT      process exit code
//	FAKE_CHILD     set only in the spawned child (by execCommand)
//	FAKE_HEARTBEAT in the child: append a tick every 50ms to this file
//	               instead of sleeping silently (tree-death test)
//	FAKE_HOLD_PIPE spawn the child with stdout/stderr inherited, so it
//	               holds the output pipe after the parent exits
//	               (ErrWaitDelay test); FAKE_CHILD_SLEEP is its sleep
package main

import (
	"fmt"
	"os"
	"os/exec"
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
	if os.Getenv("FAKE_SHOWPATH") == "1" {
		fmt.Printf("PATH %s\n", os.Getenv("PATH"))
	}
	// Rule-database probe (`make -pqRr <probe> away_check=<target>`, the
	// add-time target check): a rule for <target> unless FAKE_EXIT=2.
	if len(os.Args) > 1 && os.Args[1] == "-pqRr" {
		fmt.Print("# Files\n\n")
		for _, a := range os.Args[2:] {
			if t, ok := strings.CutPrefix(a, "away_check="); ok && os.Getenv("FAKE_EXIT") != "2" {
				fmt.Printf("%s:\n#  recipe to execute (from 'Makefile', line 1):\n\t@echo fake\n\n", t)
			}
		}
		fmt.Print("# files hash-table stats:\n")
		os.Exit(2)
	}
	lines := os.Getenv("FAKE_LINES")
	// FAKE_LINES_<TARGET> (target upper-cased, first argument) overrides
	// FAKE_LINES for that target (checker fallback tests).
	if len(os.Args) > 1 {
		if v, ok := os.LookupEnv("FAKE_LINES_" + strings.ToUpper(os.Args[1])); ok {
			lines = v
		}
	}
	for _, l := range strings.Split(lines, "|") {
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
			var cmd *exec.Cmd
			if os.Getenv("FAKE_HOLD_PIPE") == "1" {
				cmd = execCommandHold(exe)
			} else {
				cmd = execCommand(exe)
			}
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

// execCommandHold builds a child that inherits this process's stdout and
// stderr (the same pipes away is capturing), so the child keeps the pipe
// open after the parent exits and Wait trips ErrWaitDelay (F6 test). The
// child prints nothing and sleeps FAKE_CHILD_SLEEP seconds (default 3).
func execCommandHold(exe string) *exec.Cmd {
	sleep := os.Getenv("FAKE_CHILD_SLEEP")
	if sleep == "" {
		sleep = "3"
	}
	cmd := exec.Command(exe)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(),
		"FAKE_SPAWN=0", "FAKE_HOLD_PIPE=0", "FAKE_SLEEP="+sleep,
		"FAKE_LINES=", "FAKE_STDERR=", "FAKE_FLOOD=", "FAKE_EXIT=0")
	return cmd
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
