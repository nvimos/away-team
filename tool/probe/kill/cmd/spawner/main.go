//go:build windows

// Author: DeepSeek V4.1 Flash Free (opencode/deepseek-v4.1-flash-free)
//
// spawner is the process make runs. It starts sleeper with DETACHED_PROCESS and
// CREATE_NEW_PROCESS_GROUP, releases the child handle and exits, leaving a child
// that no longer has a live parent and no console. That is the "detached
// grandchild" the Job Object must still reap.
//
// -hold keeps the spawner alive for the taskkill fallback test, where the parent
// must exist long enough to be the verified root of the tree.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

const (
	createNewProcessGroup = 0x00000200
	detachedProcess       = 0x00000008
)

func main() {
	sleeper := flag.String("sleeper", "", "path to sleeper.exe")
	pidfile := flag.String("pidfile", "", "sleeper writes its PID here")
	hold := flag.Duration("hold", 0, "stay alive after spawning (fallback test)")
	flag.Parse()
	if *sleeper == "" || *pidfile == "" {
		fmt.Fprintln(os.Stderr, "spawner: -sleeper and -pidfile are required")
		os.Exit(2)
	}
	if err := os.WriteFile(*pidfile+".spawner", []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "spawner: write spawner pidfile: %v\n", err)
		os.Exit(1)
	}

	cmd := exec.Command(*sleeper, "-pidfile", *pidfile, "-seconds", "600")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: detachedProcess | createNewProcessGroup,
		HideWindow:    true,
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "spawner: start sleeper: %v\n", err)
		os.Exit(1)
	}
	// Release closes our handle to the child; the child keeps running detached.
	if err := cmd.Process.Release(); err != nil {
		fmt.Fprintf(os.Stderr, "spawner: release sleeper handle: %v\n", err)
		os.Exit(1)
	}

	if *hold > 0 {
		time.Sleep(*hold)
	}
}
