//go:build windows

// Author: DeepSeek V4.1 Flash Free (opencode/deepseek-v4.1-flash-free)
//
// supervisor is the "tick process" analogue. It creates the kill-on-close job,
// starts make -f probe.mk inside it, waits for make (whose recipe has already
// exited, leaving a detached sleeper), lingers so the test can observe the
// sleeper alive, and then exits WITHOUT calling TerminateJobObject or Close.
// The kernel reaps the job handle at process exit, which must kill the sleeper.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"away/tool/probe/kill"
)

func main() {
	makeExe := flag.String("make", "make", "make.exe to run")
	dir := flag.String("dir", ".", "directory holding probe.mk")
	linger := flag.Duration("linger", 3*time.Second, "stay alive after make exits so the test can observe the child")
	flag.Parse()

	job, err := kill.NewKillOnCloseJob()
	if err != nil {
		fmt.Fprintf(os.Stderr, "supervisor: create job: %v\n", err)
		os.Exit(2)
	}

	// Inherit the environment the test passed (SPAWNER, SLEEPER, PIDS_FILE).
	cmd, err := kill.StartInJob(job, *dir, os.Environ(), *makeExe, "-f", "probe.mk")
	if err != nil {
		fmt.Fprintf(os.Stderr, "supervisor: start make in job: %v\n", err)
		_ = job.Close()
		os.Exit(2)
	}
	waitErr := cmd.Wait()
	fmt.Fprintf(os.Stderr, "supervisor: make exited (%v); lingering %s\n", waitErr, *linger)
	time.Sleep(*linger)

	// Deliberately no job.Terminate and no job.Close: process exit closes the
	// last job handle and JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE must do the kill.
	fmt.Fprintln(os.Stderr, "supervisor: exiting with the job handle still open")
	os.Exit(0)
}
