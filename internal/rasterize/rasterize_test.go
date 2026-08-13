package rasterize

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func TestPagesToImages(t *testing.T) {
	pdf := filepath.Join("..", "..", "testdata", "sample_scanned.pdf")
	if _, err := os.Stat(pdf); err != nil {
		t.Skipf("fixture not found: %v", err)
	}

	outDir := t.TempDir()
	images, err := PagesToImages(context.Background(), pdf, outDir, Options{DPI: 150})
	if err != nil {
		t.Fatalf("PagesToImages: %v", err)
	}

	if len(images) != 3 {
		t.Fatalf("got %d images, want 3", len(images))
	}

	want := []string{"page-1.png", "page-2.png", "page-3.png"}
	for i, img := range images {
		if got := filepath.Base(img); got != want[i] {
			t.Errorf("image %d = %q, want %q", i, got, want[i])
		}
		if info, err := os.Stat(img); err != nil || info.Size() == 0 {
			t.Errorf("image %d %q missing or empty", i, img)
		}
	}
}

func TestPagesToImagesPageRange(t *testing.T) {
	pdf := filepath.Join("..", "..", "testdata", "sample_scanned.pdf")
	if _, err := os.Stat(pdf); err != nil {
		t.Skipf("fixture not found: %v", err)
	}

	outDir := t.TempDir()
	images, err := PagesToImages(context.Background(), pdf, outDir, Options{DPI: 150, FirstPage: 2, LastPage: 2})
	if err != nil {
		t.Fatalf("PagesToImages: %v", err)
	}

	if len(images) != 1 {
		t.Fatalf("got %d images, want 1", len(images))
	}
}

func TestPageCount(t *testing.T) {
	pdf := filepath.Join("..", "..", "testdata", "sample_scanned.pdf")
	if _, err := os.Stat(pdf); err != nil {
		t.Skipf("fixture not found: %v", err)
	}

	n, err := PageCount(context.Background(), pdf)
	if err != nil {
		t.Fatalf("PageCount: %v", err)
	}
	if n != 3 {
		t.Errorf("PageCount = %d, want 3", n)
	}
}

func TestPagesToImagesConcurrent(t *testing.T) {
	pdf := filepath.Join("..", "..", "testdata", "sample_scanned.pdf")
	if _, err := os.Stat(pdf); err != nil {
		t.Skipf("fixture not found: %v", err)
	}

	outDir := t.TempDir()
	var mu sync.Mutex
	var progressCalls []int
	images, err := PagesToImages(context.Background(), pdf, outDir, Options{
		DPI:         150,
		Concurrency: 8, // more than the fixture's 3 pages, should clamp
		OnProgress: func(done, total int) {
			mu.Lock()
			defer mu.Unlock()
			progressCalls = append(progressCalls, done)
			if total != 3 {
				t.Errorf("progress total = %d, want 3", total)
			}
		},
	})
	if err != nil {
		t.Fatalf("PagesToImages: %v", err)
	}

	if len(images) != 3 {
		t.Fatalf("got %d images, want 3", len(images))
	}
	want := []string{"page-1.png", "page-2.png", "page-3.png"}
	for i, img := range images {
		if got := filepath.Base(img); got != want[i] {
			t.Errorf("image %d = %q, want %q", i, got, want[i])
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(progressCalls) != 3 {
		t.Errorf("got %d progress calls, want 3: %v", len(progressCalls), progressCalls)
	}
	if len(progressCalls) > 0 && progressCalls[len(progressCalls)-1] != 3 {
		t.Errorf("final progress call = %d, want 3", progressCalls[len(progressCalls)-1])
	}
}

func TestSplitRange(t *testing.T) {
	tests := []struct {
		name        string
		first, last int
		n           int
		want        []pageRange
	}{
		{"even split", 1, 10, 5, []pageRange{{1, 2}, {3, 4}, {5, 6}, {7, 8}, {9, 10}}},
		{"remainder distributed to first chunks", 1, 10, 3, []pageRange{{1, 4}, {5, 7}, {8, 10}}},
		{"n exceeds range clamps to range size", 5, 7, 10, []pageRange{{5, 5}, {6, 6}, {7, 7}}},
		{"single page", 4, 4, 8, []pageRange{{4, 4}}},
		{"n=1 whole range in one chunk", 1, 20, 1, []pageRange{{1, 20}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := splitRange(tt.first, tt.last, tt.n)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("splitRange(%d, %d, %d) = %v, want %v", tt.first, tt.last, tt.n, got, tt.want)
			}
			// invariant: chunks must partition [first,last] exactly, in order, no gaps/overlaps
			cursor := tt.first
			for _, c := range got {
				if c.first != cursor {
					t.Errorf("chunk %v does not start at expected %d", c, cursor)
				}
				cursor = c.last + 1
			}
			if cursor != tt.last+1 {
				t.Errorf("chunks do not cover through %d, stopped at %d", tt.last, cursor-1)
			}
		})
	}
}
