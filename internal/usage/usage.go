// Package usage holds what an agent run spent (TASK-386). A run reports it
// with a line in its output, like the "remaining work" status line:
//
//	agent usage: in=17784 out=20 cost=0.0123
//
// in and out are tokens, cost is US dollars and may be missing. A run that
// starts several agents prints several lines; they add up.
package usage

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Usage is the sum of a run's usage lines.
type Usage struct {
	In   int64   `json:"in"`
	Out  int64   `json:"out"`
	Cost float64 `json:"cost,omitempty"` // US dollars; 0 = free or not reported
}

var lineRe = regexp.MustCompile(`^agent usage: in=(\d+) out=(\d+)(?: cost=(\d+(?:\.\d+)?))?$`)

// Parse reads one whole output line; ok is false for any other line, an
// indented one too (agentlog indents what an agent read).
func Parse(line string) (u Usage, ok bool) {
	m := lineRe.FindStringSubmatch(strings.TrimRight(line, "\r\n "))
	if m == nil {
		return Usage{}, false
	}
	in, err1 := strconv.ParseInt(m[1], 10, 64)
	out, err2 := strconv.ParseInt(m[2], 10, 64)
	if err1 != nil || err2 != nil {
		return Usage{}, false
	}
	cost, _ := strconv.ParseFloat(m[3], 64)
	return Usage{In: in, Out: out, Cost: cost}, true
}

// String is the line Parse reads.
func (u Usage) String() string {
	return fmt.Sprintf("agent usage: in=%d out=%d cost=%.4f", u.In, u.Out, u.Cost)
}

// Add returns the sum; nil means "not known" and adds nothing.
func Add(a, b *Usage) *Usage {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	return &Usage{In: a.In + b.In, Out: a.Out + b.Out, Cost: a.Cost + b.Cost}
}
