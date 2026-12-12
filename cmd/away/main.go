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

func main() {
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
		case <-done:
		}
	}()
	code := cli.Main(cli.Config{Args: os.Args[1:], Context: ctx, Stdin: os.Stdin})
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
