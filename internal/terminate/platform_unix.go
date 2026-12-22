//go:build unix

package terminate

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// Unix transport: SIGTERM (the signaler writes the cause file first,
// so a SIGTERM from `away terminate`/`away stop` is recorded as such;
// a bare external SIGTERM records "sigterm").

type eventHandle int

func createStopEvent(string) (eventHandle, error) { return 0, nil }

func closeStopEvent(eventHandle) {}

func waitStopEvent(_ eventHandle, stop <-chan struct{}) bool {
	<-stop
	return false
}

func stopSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM}
}

func signalEntry(e Entry) bool {
	if e.PID <= 0 {
		return false
	}
	err := syscall.Kill(e.PID, syscall.SIGTERM)
	return err == nil
}

// procStat reads field 22 (starttime) and the ppid from /proc where
// available (Linux); elsewhere creation is unknown (0) and liveness
// degrades to kill(pid, 0).
func procStat(pid int) (start int64, ppid int, state byte, ok bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, 0, 0, false
	}
	s := string(data)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0, 0, 0, false
	}
	// Fields after comm start at field 3 (state): index 0 = state,
	// index 1 = ppid, index 19 = starttime.
	f := strings.Fields(s[i+1:])
	if len(f) < 20 {
		return 0, 0, 0, false
	}
	start, _ = strconv.ParseInt(f[19], 10, 64)
	ppid, _ = strconv.Atoi(f[1])
	if len(f[0]) > 0 {
		state = f[0][0]
	}
	return start, ppid, state, true
}

func processIdentity(pid int) int64 {
	if start, _, _, ok := procStat(pid); ok {
		return start
	}
	return 0
}

func classifyAlive(pid int, created int64) AliveState {
	if pid <= 0 {
		return Gone
	}
	if start, _, state, ok := procStat(pid); ok {
		if state == 'Z' || state == 'X' {
			return Gone
		}
		if created != 0 && start != created {
			return Reused
		}
		return Alive
	}
	err := syscall.Kill(pid, 0)
	if err == nil {
		return Alive
	}
	if errors.Is(err, syscall.ESRCH) {
		return Gone
	}
	return AliveUnknown // EPERM: exists, unverifiable
}

func ancestorsOf(pid int) map[int]int64 {
	out := map[int]int64{}
	seen := map[int]bool{pid: true}
	cur := pid
	for hop := 0; hop < 128; hop++ {
		_, ppid, _, ok := procStat(cur)
		if !ok || ppid <= 0 {
			if hop == 0 {
				// No /proc (e.g. darwin): at least the direct
				// parent is known via getppid.
				if p := syscall.Getppid(); p > 0 && !seen[p] {
					out[p] = 0
				}
			}
			break
		}
		if seen[ppid] {
			break
		}
		seen[ppid] = true
		out[ppid] = processIdentity(ppid)
		cur = ppid
	}
	return out
}

// processes asks ps, which Linux and macOS both have.
func processes() ([]Process, bool) {
	out, err := exec.Command("ps", "-A", "-o", "pid=,ppid=,comm=").Output()
	if err != nil {
		return nil, false
	}
	return parsePs(string(out)), true
}
