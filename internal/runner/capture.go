package runner

import (
	"strconv"
	"strings"
	"sync"

	"away/internal/usage"
)

// maxCapturedBytes bounds the combined output retained in memory per run
// (away-spec.md §11 per-run capped output policy; progress D13). Only the
// last maxCapturedBytes are kept; the middle of a long run's output is
// discarded instead of growing memory without bound in the long-lived
// tick supervisor. The status line is tracked as the stream arrives, so a
// status line scrolled out of the retained tail is still reported.
const maxCapturedBytes = 64 << 10

// boundedCapture is the combined stdout+stderr sink for one run. os/exec
// guarantees at most one goroutine calls Write when both streams are the
// same comparable writer (the same *boundedCapture here); the mutex makes
// the sink safe regardless, and covers the ErrWaitDelay path where a copy
// goroutine may write briefly after Wait has returned.
type boundedCapture struct {
	mu sync.Mutex

	buf          []byte // last maxCapturedBytes of output
	line         []byte // current partial line (no '\n' yet)
	lineOverflow bool   // line exceeded maxCapturedBytes; rest discarded

	remaining string
	count     *int
	hasStatus bool
	usage     *usage.Usage
}

func newBoundedCapture() *boundedCapture {
	return &boundedCapture{buf: make([]byte, 0, maxCapturedBytes)}
}

// Write retains the last maxCapturedBytes seen and feeds the line splitter
// that tracks the status line. It never fails and never blocks the child
// beyond copying the chunk.
func (c *boundedCapture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(p) >= maxCapturedBytes {
		c.buf = append(c.buf[:0], p[len(p)-maxCapturedBytes:]...)
	} else {
		if len(c.buf)+len(p) > maxCapturedBytes {
			excess := len(c.buf) + len(p) - maxCapturedBytes
			copy(c.buf, c.buf[excess:])
			c.buf = c.buf[:len(c.buf)-excess]
		}
		c.buf = append(c.buf, p...)
	}

	for _, b := range p {
		if b == '\n' {
			c.finishLine()
			continue
		}
		if c.lineOverflow {
			continue
		}
		if len(c.line) >= maxCapturedBytes {
			c.lineOverflow = true
			continue
		}
		c.line = append(c.line, b)
	}
	return len(p), nil
}

// finishLine evaluates the completed line for the status-line contract.
// Caller holds c.mu.
func (c *boundedCapture) finishLine() {
	if !c.lineOverflow {
		if rem, cnt, ok := parseStatusLine(string(c.line)); ok {
			c.remaining, c.count, c.hasStatus = rem, cnt, true
		}
		c.usage = usage.Add(c.usage, parseUsage(c.line))
	}
	c.line = c.line[:0]
	c.lineOverflow = false
}

// snapshot returns the retained output tail and the last status line seen,
// including an unterminated final line (a run whose last output carries no
// trailing newline still counts, matching the previous whole-buffer parse).
func (c *boundedCapture) snapshot() (output string, remaining string, count *int, hasStatus bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	output = string(c.buf)
	remaining, count, hasStatus = c.remaining, c.count, c.hasStatus
	if len(c.line) > 0 && !c.lineOverflow {
		if rem, cnt, ok := parseStatusLine(string(c.line)); ok {
			remaining, count, hasStatus = rem, cnt, true
		}
	}
	return output, remaining, count, hasStatus
}

// used returns the sum of the usage lines, an unterminated last one too;
// nil when the run printed none.
func (c *boundedCapture) used() *usage.Usage {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lineOverflow {
		return c.usage
	}
	return usage.Add(c.usage, parseUsage(c.line))
}

func parseUsage(line []byte) *usage.Usage {
	if u, ok := usage.Parse(string(line)); ok {
		return &u
	}
	return nil
}

// parseStatusLine applies the D1 status-line rule to one line: it returns
// the remaining-work value and count (nil when absent or unparseable).
func parseStatusLine(line string) (string, *int, bool) {
	m := statusLineRe.FindStringSubmatch(strings.TrimRight(line, "\r"))
	if m == nil {
		return "", nil, false
	}
	var count *int
	if m[2] != "" {
		if n, err := strconv.Atoi(m[2]); err == nil {
			count = &n
		}
	}
	return strings.ToLower(m[1]), count, true
}
