package preprocess

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/a7madM/pdf2epub/internal/progress"
)

// FilterOptions controls FilterBlank.
type FilterOptions struct {
	// Clean, if true, deskews each page (via Clean) before measuring ink
	// coverage and before OCR. If false, the raw rasterized image is used
	// for both.
	Clean bool
	// BlankThreshold is the ink coverage below which a page is treated as
	// blank and excluded from the result.
	BlankThreshold float64
	// Concurrency is the number of pages processed in parallel. Default
	// (<=0) is runtime.NumCPU().
	Concurrency int
	// OnProgress, if set, is called after each page finishes being
	// checked (cleaned + measured). It may be called concurrently from
	// multiple goroutines.
	OnProgress func(done, total int)
}

// FilterResult holds the subset of page images worth sending to OCR,
// alongside the original index each one came from.
type FilterResult struct {
	Images     []string
	PageIndex  []int
	BlankCount int
}

// FilterBlank preprocesses each page image (deskewing it first if
// opts.Clean is set) and excludes pages whose ink coverage falls below
// opts.BlankThreshold, so OCR only runs on pages likely to actually
// contain content. Pages are processed concurrently.
func FilterBlank(ctx context.Context, images []string, workDir string, opts FilterOptions) (FilterResult, error) {
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = runtime.NumCPU()
	}

	type outcome struct {
		source string
		blank  bool
	}
	results := make([]outcome, len(images))
	tick := progress.Track(len(images), opts.OnProgress)

	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error

	for i, img := range images {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, img string) {
			defer wg.Done()
			defer func() { <-sem }()
			defer tick()

			source := img
			if opts.Clean {
				cleaned := filepath.Join(workDir, fmt.Sprintf("clean-%04d.png", i))
				if err := Clean(ctx, img, cleaned); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("clean page %d: %w", i+1, err)
					}
					mu.Unlock()
					return
				}
				source = cleaned
			}

			coverage, err := InkCoverage(ctx, source)
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("ink coverage page %d: %w", i+1, err)
				}
				mu.Unlock()
				return
			}

			results[i] = outcome{source: source, blank: coverage < opts.BlankThreshold}
		}(i, img)
	}
	wg.Wait()

	if firstErr != nil {
		return FilterResult{}, firstErr
	}

	var result FilterResult
	for i, r := range results {
		if r.blank {
			result.BlankCount++
			continue
		}
		result.Images = append(result.Images, r.source)
		result.PageIndex = append(result.PageIndex, i)
	}
	return result, nil
}
