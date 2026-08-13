// Package progress provides a minimal thread-safe way for a concurrent
// worker pool to report completion progress to a single caller-supplied
// callback.
package progress

import "sync"

// Track returns a function that, each time it's called, increments a
// completed count out of total and reports it via onProgress. The
// returned function is safe to call concurrently from multiple
// goroutines; onProgress itself is always invoked serially, in strictly
// increasing order of done, so it doesn't need its own synchronization.
//
// The increment and the onProgress call happen under the same lock
// (rather than an atomic increment followed by a separate lock) on
// purpose: splitting them lets one goroutine increment before another but
// lose the race to report it, which would call onProgress out of order.
//
// If onProgress is nil, the returned function is a cheap no-op.
func Track(total int, onProgress func(done, total int)) func() {
	if onProgress == nil {
		return func() {}
	}
	var mu sync.Mutex
	done := 0
	return func() {
		mu.Lock()
		defer mu.Unlock()
		done++
		onProgress(done, total)
	}
}
