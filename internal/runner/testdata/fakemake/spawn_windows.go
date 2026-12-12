//go:build windows

package main

import (
	"os"
	"os/exec"
)

func execCommand(exe string) *exec.Cmd {
	env := os.Environ()
	env = append(env, "FAKE_SPAWN=0", "FAKE_SLEEP=30")
	cmd := exec.Command(exe)
	cmd.Env = env
	return cmd
}
