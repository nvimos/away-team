package terminate

import (
	"os"
	"runtime"
	"testing"
)

func TestTreeOrderAndReusedParent(t *testing.T) {
	t.Parallel()
	procs := []Process{{1, 0, "root"}, {2, 1, "a"}, {3, 2, "b"}, {4, 1, "c"}, {5, 1, "older than root"}, {9, 8, "other"}}
	born := map[int]int64{1: 10, 2: 11, 3: 12, 4: 0, 5: 3}
	var got []TreeNode = Tree(procs, 1, func(pid int) int64 { return born[pid] })
	want := []struct{ pid, depth int }{{1, 0}, {2, 1}, {3, 2}, {4, 1}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i, w := range want {
		if got[i].PID != w.pid || got[i].Depth != w.depth {
			t.Errorf("node %d: %+v, want %+v", i, got[i], w)
		}
	}
	if Tree(procs, 77, func(int) int64 { return 0 }) != nil {
		t.Error("a root that is gone has no tree")
	}
	// a loop of parents ends
	if n := len(Tree([]Process{{1, 2, "x"}, {2, 1, "y"}}, 1, func(int) int64 { return 0 })); n != 2 {
		t.Errorf("loop: %d nodes", n)
	}
}

func TestProcessesFindsThisProcess(t *testing.T) {
	t.Parallel()
	procs, ok := Processes()
	if runtime.GOOS != "windows" {
		if ok {
			t.Error("no discovery is built here")
		}
		return
	}
	for _, p := range procs {
		if p.PID == os.Getpid() {
			if p.PPID != os.Getppid() || p.Name == "" {
				t.Errorf("%+v, want parent %d", p, os.Getppid())
			}
			return
		}
	}
	t.Error("this process is not in the snapshot")
}

func TestParsePs(t *testing.T) {
	t.Parallel()
	got := parsePs("    1     0 systemd\n  812     1 /Applications/My App/tool\nbad line here\n")
	want := []Process{{1, 0, "systemd"}, {812, 1, "tool"}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
