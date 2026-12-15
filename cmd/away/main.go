// cmd/away is the away binary: a thin wrapper over internal/cli. Signal
// handling (Ctrl-C -> exit 130) lives here, not in the package.
package main

import (
	"context"
	"os"
	"os/signal"
	"sync/atomic"

	"away/internal/cli"
)

// version is the away version line for `away -V`/`--version`. It is a
// var (not a const) so the Makefile's build target can inject the short
// commit hash at link time with
// -ldflags "-X main.version=<version>"; without the flag the fallback
// below keeps a plain `go build` working.
var version = "v1.0.0-dev"

func main() {
	// The Windows build is a GUI-subsystem binary (TASK-342). Attach to the
	// parent console only when standard handles are missing; tick-all and
	// redirected/piped runs stay windowless and keep their handles.
	cli.EnsureStdio(os.Args[1:])
	ctx, cancel := context.WithCancel(context.Background())
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	done := make(chan struct{})
	var interrupted atomic.Bool
	go func() {
		select {
		case <-sig:
			interrupted.Store(true)
			cancel()
		case <-cli.ConsoleInterrupt():
			interrupted.Store(true)
			cancel()
		case <-done:
		}
	}()
	code := cli.Main(cli.Config{Args: os.Args[1:], Context: ctx, Stdin: os.Stdin, Version: version})
	close(done)
	signal.Stop(sig)
	// Ctrl-C is exit 130 (spec section 3): cli maps the cancelled
	// context to ExitSignal at its guarded points, and an interrupt
	// landing in any other phase is reported here as well instead of
	// letting the process exit 0 after SIGINT.
	if interrupted.Load() {
		os.Exit(cli.ExitSignal)
	}
	os.Exit(code)
}
