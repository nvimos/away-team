//go:build windows

// hook callback latency probe (TASK-362): runs before and after callbacks
// and reports p50/p99 latency.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"away/tool/probe/hooks"
)

func main() {
	duration := flag.Duration("duration", 2*time.Second, "measurement time per mode")
	both := flag.Bool("both", true, "measure before and after (false: use -mode)")
	mode := flag.String("mode", "after", "before or after when -both=false")
	flag.Parse()

	modes := []string{"before", "after"}
	if !*both {
		modes = []string{*mode}
	}
	failed := false
	for _, m := range modes {
		res, err := hooks.MeasureLatency(m, *duration)
		if err != nil {
			fmt.Fprintf(os.Stderr, "latency %s: %v\n", m, err)
			os.Exit(1)
		}
		under := res.P99 < time.Millisecond
		fmt.Printf("mode=%s samples=%d p50_us=%.1f p99_us=%.1f max_us=%.1f p99_under_1ms=%t\n",
			res.Mode, res.Samples,
			float64(res.P50)/float64(time.Microsecond),
			float64(res.P99)/float64(time.Microsecond),
			float64(res.Max)/float64(time.Microsecond), under)
		if m == "after" && !under {
			failed = true
		}
	}
	if failed {
		fmt.Fprintln(os.Stderr, "FAIL: after callback p99 is not under 1 ms")
		os.Exit(1)
	}
}
