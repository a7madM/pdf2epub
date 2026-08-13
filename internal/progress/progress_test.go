package progress

import (
	"sync"
	"testing"
)

func TestTrackReportsEveryCompletionInOrder(t *testing.T) {
	const total = 200
	var mu sync.Mutex
	var seen []int
	var lastDone int

	tick := Track(total, func(done, total int) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, done)
		if done <= lastDone {
			t.Errorf("onProgress called out of order: got done=%d after done=%d", done, lastDone)
		}
		lastDone = done
		if total != 200 {
			t.Errorf("total = %d, want 200", total)
		}
	})

	var wg sync.WaitGroup
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tick()
		}()
	}
	wg.Wait()

	if len(seen) != total {
		t.Fatalf("onProgress called %d times, want %d", len(seen), total)
	}
	if lastDone != total {
		t.Errorf("final done = %d, want %d", lastDone, total)
	}
}

func TestTrackNilCallbackIsNoop(t *testing.T) {
	tick := Track(10, nil)
	for i := 0; i < 10; i++ {
		tick() // must not panic
	}
}
