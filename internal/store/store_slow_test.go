//go:build slow

package store

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"away/internal/job"
)

func TestConcurrentAdds(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir, LockTimeout: 15 * time.Second, RetryDelay: time.Millisecond}
	var wg sync.WaitGroup
	errs := make(chan error, 32)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			j := sampleJob("")
			j.Target = fmt.Sprintf("t%d", i)
			if _, _, err := s.Add(j); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 16 {
		t.Fatalf("concurrent adds lost updates: %d jobs, want 16", len(got))
	}
	ids := map[string]bool{}
	for _, j := range got {
		if ids[j.ID] {
			t.Errorf("duplicate id %s", j.ID)
		}
		ids[j.ID] = true
	}
}