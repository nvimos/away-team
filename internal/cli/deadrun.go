package cli

import (
	"os"
	"path/filepath"

	"away/internal/deadrun"
	"away/internal/job"
	"away/internal/store"
)

// detectDeadRuns reconciles stale running markers before list/info render
// the store (TASK-364): a dead run is marked failed without waiting for a
// tick. A missing store is left alone (list/info never create state).
func detectDeadRuns(cfg Config) {
	dir, err := stateDir(cfg)
	if err != nil {
		return
	}
	if _, err := os.Stat(filepath.Join(dir, "jobs.json")); err != nil {
		return
	}
	st := &store.Store{Dir: dir, Alive: cfg.Alive}
	logger := fileLogger(dir)
	_, _ = deadrun.Detect(st, cfgNow(cfg).UTC(), func(event, id string, kv ...job.KV) {
		logger.Log(event, id, kv...)
	})
}
