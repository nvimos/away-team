//go:build windows

// Author: opencode-go/beam-contributor (builder, hooks v1.1 spike)
//
// hook logger entry point. Owner-gated: do not run without the owner's
// explicit go-ahead (see tool/spike/CHECKLISTS.md).
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"away/tool/spike/hooks"
)

func main() {
	duration := flag.Duration("duration", 30*time.Second, "how long to log input events")
	out := flag.String("out", "", "optional file to append events to")
	flag.Parse()

	if err := hooks.Run(*duration, *out); err != nil {
		fmt.Fprintln(os.Stderr, "hooks:", err)
		os.Exit(1)
	}
}
