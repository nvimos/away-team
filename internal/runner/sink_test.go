// Sink test (run-logs proposal): the runner streams the combined output
// to Options.Sink in addition to the bounded capture, and both streams
// (stdout and stderr) reach it.
package runner

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

func TestSinkReceivesCombinedOutput(t *testing.T) {
	bin := fakeMake(t)
	dir := t.TempDir()
	var sink bytes.Buffer
	res, err := Run(context.Background(), Options{
		Dir:     dir,
		MakeBin: bin,
		Target:  "all",
		Env:     []string{"FAKE_LINES=to stdout|to stderr", "FAKE_STDERR=err line"},
		Sink:    &sink,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	for _, want := range []string{"to stdout", "to stderr", "err line"} {
		if !strings.Contains(sink.String(), want) {
			t.Fatalf("sink lacks %q:\n%s", want, sink.String())
		}
	}
	if res.Tail == nil || !strings.Contains(strings.Join(res.Tail, "\n"), "to stdout") {
		t.Fatalf("capture tail lost: %v", res.Tail)
	}
}

// TestSinkNilDefault pins that without a Sink the run behaves exactly as
// before (no sink wiring, no error).
func TestSinkNilDefault(t *testing.T) {
	bin := fakeMake(t)
	res, err := Run(context.Background(), Options{
		Dir:     t.TempDir(),
		MakeBin: bin,
		Target:  "all",
		Env:     []string{"FAKE_LINES=plain"},
		Cap:     10 * time.Second,
	})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("run: %v %+v", err, res)
	}
}
