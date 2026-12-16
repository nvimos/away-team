// Disable stop request (away-spec.md sections 6.2 and 8, D60):
// `away disable` writes a persistent marker in the state directory so
// every tick supervisor stops scheduling new runs without interrupting
// the run in flight. `away enable` clears it.
package tick

import (
	"errors"
	"os"
	"path/filepath"
)

// DisableRequestFile is the persistent stop-request file name under the
// state directory.
const DisableRequestFile = "tick.disabled"

// DisableRequestPath returns the stop-request path for stateDir.
func DisableRequestPath(stateDir string) string {
	return filepath.Join(stateDir, DisableRequestFile)
}

// DisableRequested reports whether the stop request is present.
func DisableRequested(stateDir string) bool {
	_, err := os.Stat(DisableRequestPath(stateDir))
	return err == nil
}

// RequestDisable writes the persistent stop request. Supervisors check
// it before starting a run and exit when idle or after the run in flight.
func RequestDisable(stateDir string) error {
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(DisableRequestPath(stateDir), []byte("disabled\n"), 0o644)
}

// ClearDisable removes the stop request; a missing file is not an error.
func ClearDisable(stateDir string) error {
	if err := os.Remove(DisableRequestPath(stateDir)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
