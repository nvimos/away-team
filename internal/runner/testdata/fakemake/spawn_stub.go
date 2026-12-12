//go:build !windows && !unix

package main

import (
	"os"
	"os/exec"
)

func execCommand(exe string) *exec.Cmd {
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(),
		"FAKE_SPAWN=0", "FAKE_SLEEP=30", "FAKE_CHILD=1",
		"FAKE_HEARTBEAT="+os.Getenv("FAKE_HEARTBEAT"))
	return cmd
}
