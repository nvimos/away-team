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
	if s := os.Getenv("FAKE_SLEEP"); s != "" {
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
