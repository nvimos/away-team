// Package runlock provides the per-project run lock (owner, 2026-12-13):
// one make run at a time per job folder, so unrelated projects run
// concurrently while two runs in the same folder stay mutually
// exclusive. Locks live in the state directory next to tick.lock and
// reuse the store's LockFileEx machinery; the name is derived from the
// job folder.
package runlock

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"

	"away/internal/pathutil"
)

// Name returns the lock name for a job folder: one name for one real
// folder, whichever link leads there.
func Name(dir string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(pathutil.Resolve(dir)))))
	return "run-" + hex.EncodeToString(sum[:6])
}
