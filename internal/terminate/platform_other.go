//go:build !windows && !unix

package terminate

import "os"

// Unsupported platforms: registration still writes its file, but there
// is no named event and no safe cross-process signal; Watch covers
// the parent context and console Interrupt only.

type eventHandle int

func createStopEvent(string) (eventHandle, error) { return 0, nil }

func closeStopEvent(eventHandle) {}

func waitStopEvent(_ eventHandle, stop <-chan struct{}) bool {
	<-stop
	return false
}

func stopSignals() []os.Signal { return []os.Signal{os.Interrupt} }

func signalEntry(Entry) bool { return false }

func processIdentity(int) int64 { return 0 }

func classifyAlive(pid int, _ int64) AliveState {
	if pid <= 0 {
		return Gone
	}
	return AliveUnknown
}

func ancestorsOf(int) map[int]int64 { return map[int]int64{} }

// processes is not built here: away ps then shows the run process alone.
func processes() ([]Process, bool) { return nil, false }
