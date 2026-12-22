package runner

import (
	"strings"
	"testing"
)

func TestBoundedCaptureRing(t *testing.T) {
	c := newBoundedCapture()
	if _, err := c.Write([]byte("remaining work = yes count=2\n")); err != nil {
		t.Fatal(err)
	}
	// Flood well past the cap: the status line scrolls out of the ring.
	flood := strings.Repeat("flood line xxxxxxxxxxxxxxxxxxxx\n", 8000)
	if _, err := c.Write([]byte(flood)); err != nil {
		t.Fatal(err)
	}
	out, rem, cnt, ok := c.snapshot()
	if len(out) > maxCapturedBytes {
		t.Fatalf("retained = %d bytes, want <= %d", len(out), maxCapturedBytes)
	}
	if strings.Contains(out, "remaining work") {
		t.Fatal("status line should have scrolled out of the retained tail")
	}
	if !ok || rem != "yes" || cnt == nil || *cnt != 2 {
		t.Fatalf("status = %q/%v/%v, want yes/2/true (tracked while streaming)", rem, cnt, ok)
	}

	// One chunk bigger than the whole ring keeps only its tail.
	c2 := newBoundedCapture()
	big := "head\n" + strings.Repeat("y", maxCapturedBytes) + "tail\n"
	if _, err := c2.Write([]byte(big)); err != nil {
		t.Fatal(err)
	}
	out2, _, _, _ := c2.snapshot()
	if len(out2) != maxCapturedBytes || !strings.HasSuffix(out2, "tail\n") {
		t.Fatalf("big chunk: retained = %d bytes suffix %q, want %d ending tail", len(out2), out2[max(0, len(out2)-8):], maxCapturedBytes)
	}
}

func TestBoundedCaptureLines(t *testing.T) {
	// Unterminated final status line still counts.
	c := newBoundedCapture()
	_, _ = c.Write([]byte("noise\nremaining work = no [count=7]"))
	_, rem, cnt, ok := c.snapshot()
	if !ok || rem != "no" || cnt == nil || *cnt != 7 {
		t.Fatalf("unterminated status = %q/%v/%v, want no/7/true", rem, cnt, ok)
	}

	// An over-long line is discarded, not matched, and does not poison
	// the following line.
	c2 := newBoundedCapture()
	_, _ = c2.Write([]byte(strings.Repeat("z", maxCapturedBytes+10) + "\nremaining work = yes\n"))
	_, rem2, _, ok2 := c2.snapshot()
	if !ok2 || rem2 != "yes" {
		t.Fatalf("after overflow status = %q/%v, want yes/true", rem2, ok2)
	}

	// Small output is retained verbatim.
	c3 := newBoundedCapture()
	_, _ = c3.Write([]byte("one\ntwo\n"))
	out3, _, _, ok3 := c3.snapshot()
	if out3 != "one\ntwo\n" || ok3 {
		t.Fatalf("small snapshot = %q/%v, want verbatim/no-status", out3, ok3)
	}
}

// Usage lines add up over the whole output, the unterminated last one too.
func TestCaptureSumsUsageLines(t *testing.T) {
	t.Parallel()
	c := newBoundedCapture()
	if c.used() != nil {
		t.Error("no usage line: want nil")
	}
	for _, s := range []string{"agent usage: in=100 out", "=20 cost=0.5\r\n", "remaining work = yes\n", "agent usage: in=1 out=2"} {
		if _, err := c.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	if u := c.used(); u == nil || u.In != 101 || u.Out != 22 || u.Cost != 0.5 {
		t.Errorf("usage = %+v", u)
	}
}
