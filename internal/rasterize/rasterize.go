// Package rasterize renders PDF pages to PNG images using the pdftoppm CLI.
package rasterize

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"sync"

	"github.com/a7madM/pdf2epub/internal/progress"
)

// Options controls how pages are rendered.
type Options struct {
	DPI       int // resolution in dots per inch, default 300
	FirstPage int // 1-based, 0 means from the start
	LastPage  int // 1-based, 0 means to the end

	// Concurrency is the number of pdftoppm processes to run in parallel,
	// each rendering its own chunk of the page range. Default/<=1 means a
	// single sequential pdftoppm call (today's behavior).
	Concurrency int
	// OnProgress, if set, is called after each page finishes rendering.
	// It may be called concurrently from multiple goroutines. Only
	// engaged when Concurrency > 1, since the sequential path renders
	// via one pdftoppm call with no per-page visibility.
	OnProgress func(done, total int)
}

const defaultDPI = 300

var pageNumRe = regexp.MustCompile(`-(\d+)\.png$`)
var pagesRe = regexp.MustCompile(`(?m)^Pages:\s+(\d+)`)

// PageCount returns the number of pages in pdfPath, via pdfinfo.
func PageCount(ctx context.Context, pdfPath string) (int, error) {
	cmd := exec.CommandContext(ctx, "pdfinfo", pdfPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("pdfinfo: %w: %s", err, stderr.String())
	}
	m := pagesRe.FindStringSubmatch(stdout.String())
	if m == nil {
		return 0, fmt.Errorf("could not find page count in pdfinfo output for %s", pdfPath)
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, fmt.Errorf("parse page count %q: %w", m[1], err)
	}
	return n, nil
}

// PagesToImages renders pages [FirstPage, LastPage] of pdfPath (or the
// whole document if unset) to PNG files in outDir and returns the
// resulting image paths ordered by page number.
//
// When Concurrency > 1, the range is split into that many chunks, each
// rendered by its own concurrent pdftoppm process — pdftoppm numbers its
// output files by absolute page number regardless of the requested range,
// so chunks never collide.
func PagesToImages(ctx context.Context, pdfPath, outDir string, opts Options) ([]string, error) {
	dpi := opts.DPI
	if dpi <= 0 {
		dpi = defaultDPI
	}

	if opts.Concurrency <= 1 {
		if err := renderRange(ctx, pdfPath, outDir, dpi, opts.FirstPage, opts.LastPage); err != nil {
			return nil, err
		}
		return collectImages(outDir)
	}

	first := opts.FirstPage
	if first <= 0 {
		first = 1
	}
	last := opts.LastPage
	if last <= 0 {
		total, err := PageCount(ctx, pdfPath)
		if err != nil {
			return nil, fmt.Errorf("get page count: %w", err)
		}
		last = total
	}

	chunks := splitRange(first, last, opts.Concurrency)
	tick := progress.Track(last-first+1, opts.OnProgress)

	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	for _, c := range chunks {
		wg.Add(1)
		go func(c pageRange) {
			defer wg.Done()
			if err := renderRange(ctx, pdfPath, outDir, dpi, c.first, c.last); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			for i := 0; i < c.last-c.first+1; i++ {
				tick()
			}
		}(c)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}

	return collectImages(outDir)
}

type pageRange struct {
	first, last int
}

// splitRange divides [first, last] into up to n contiguous, roughly-equal
// chunks (fewer than n if the range has fewer pages than n).
func splitRange(first, last, n int) []pageRange {
	total := last - first + 1
	if n > total {
		n = total
	}
	if n < 1 {
		n = 1
	}

	base := total / n
	extra := total % n

	chunks := make([]pageRange, 0, n)
	start := first
	for i := 0; i < n; i++ {
		size := base
		if i < extra {
			size++
		}
		if size == 0 {
			continue
		}
		chunks = append(chunks, pageRange{first: start, last: start + size - 1})
		start += size
	}
	return chunks
}

// renderRange runs pdftoppm for pages [first, last] (0 meaning "from the
// start"/"to the end" respectively) of pdfPath, writing output into outDir.
func renderRange(ctx context.Context, pdfPath, outDir string, dpi, first, last int) error {
	prefix := filepath.Join(outDir, "page")
	args := []string{"-png", "-r", strconv.Itoa(dpi)}
	if first > 0 {
		args = append(args, "-f", strconv.Itoa(first))
	}
	if last > 0 {
		args = append(args, "-l", strconv.Itoa(last))
	}
	args = append(args, pdfPath, prefix)

	cmd := exec.CommandContext(ctx, "pdftoppm", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("pdftoppm: %w: %s", err, out)
	}
	return nil
}

// collectImages globs and numerically sorts the PNG files pdftoppm wrote
// to outDir.
func collectImages(outDir string) ([]string, error) {
	prefix := filepath.Join(outDir, "page")
	matches, err := filepath.Glob(prefix + "-*.png")
	if err != nil {
		return nil, fmt.Errorf("glob rendered pages: %w", err)
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("pdftoppm produced no pages")
	}

	sort.Slice(matches, func(i, j int) bool {
		return pageNumber(matches[i]) < pageNumber(matches[j])
	})
	return matches, nil
}

// pageNumber extracts the trailing page number from a pdftoppm output
// filename (e.g. "page-07.png" -> 7). Padding width isn't guaranteed to be
// consistent across page counts, so we sort numerically rather than
// lexically.
func pageNumber(path string) int {
	m := pageNumRe.FindStringSubmatch(path)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}
