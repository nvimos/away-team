// cmd/away is the away binary: a thin wrapper over internal/cli. Signal
// handling (Ctrl-C -> exit 130) lives here, not in the package.
package main

import (
	"context"
	"os"
	"os/signal"

	"away/internal/cli"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	done := make(chan struct{})
	go func() {
		select {
		case <-sig:
			cancel()
		case <-done:
		}
	}()
	code := cli.Main(cli.Config{Args: os.Args[1:], Context: ctx, Stdin: os.Stdin})
	close(done)
	os.Exit(code)
}
