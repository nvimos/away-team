//go:build windows

// Author: DeepSeek V4.1 Flash Free (opencode/deepseek-v4.1-flash-free)
//
// sleeper is the detached child the W0 kill probe builds for itself. It writes
// its PID and then does nothing for a long time, so the test can prove the job
// object killed it rather than the mere departure of its parent.
package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"time"
)

func main() {
	pidfile := flag.String("pidfile", "", "file to write this process's PID to")
	seconds := flag.Int("seconds", 600, "how long to sleep")
	flag.Parse()
	if *pidfile == "" {
		fmt.Fprintln(os.Stderr, "sleeper: -pidfile is required")
		os.Exit(2)
	}
	if err := os.WriteFile(*pidfile, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "sleeper: write pidfile: %v\n", err)
		os.Exit(1)
	}
	time.Sleep(time.Duration(*seconds) * time.Second)
}
