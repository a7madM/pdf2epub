package preprocess

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/a7madM/pdf2epub/internal/rasterize"
)

func TestFilterBlankKeepsOrderAndSkipsBlankPages(t *testing.T) {
	requireConvert(t)
	pdf := filepath.Join("..", "..", "testdata", "sample_scanned_arabic.pdf")
	if _, err := os.Stat(pdf); err != nil {
		t.Skipf("fixture not found: %v", err)
	}

	workDir := t.TempDir()
	images, err := rasterize.PagesToImages(context.Background(), pdf, workDir, rasterize.Options{DPI: 150})
	if err != nil {
		t.Fatalf("PagesToImages: %v", err)
	}
	if len(images) != 3 {
		t.Fatalf("got %d rasterized pages, want 3", len(images))
	}

	var mu sync.Mutex
	var progressCalls []int
	result, err := FilterBlank(context.Background(), images, workDir, FilterOptions{
		Clean:          true,
		BlankThreshold: 0.01,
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
		t.Fatalf("FilterBlank: %v", err)
	}

	// the fixture's middle page is blank; the other two have real content
	if result.BlankCount != 1 {
		t.Errorf("BlankCount = %d, want 1", result.BlankCount)
	}
	if len(result.Images) != 2 {
		t.Fatalf("got %d kept images, want 2: %v", len(result.Images), result.Images)
	}
	if got := result.PageIndex; !(len(got) == 2 && got[0] < got[1]) {
		t.Errorf("PageIndex not in ascending order: %v", got)
	}
	if result.PageIndex[0] != 0 || result.PageIndex[1] != 2 {
		t.Errorf("PageIndex = %v, want [0 2] (page 1 and page 3 kept, page 2 blank)", result.PageIndex)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(progressCalls) != 3 {
		t.Errorf("got %d progress calls, want 3: %v", len(progressCalls), progressCalls)
	}
}

func TestFilterBlankWithoutCleanUsesRawImage(t *testing.T) {
	requireConvert(t)
	pdf := filepath.Join("..", "..", "testdata", "sample_scanned.pdf")
	if _, err := os.Stat(pdf); err != nil {
		t.Skipf("fixture not found: %v", err)
	}

	workDir := t.TempDir()
	images, err := rasterize.PagesToImages(context.Background(), pdf, workDir, rasterize.Options{DPI: 150})
	if err != nil {
		t.Fatalf("PagesToImages: %v", err)
	}

	result, err := FilterBlank(context.Background(), images, workDir, FilterOptions{
		Clean:          false,
		BlankThreshold: 0.01,
	})
	if err != nil {
		t.Fatalf("FilterBlank: %v", err)
	}

	if got := len(result.Images) + result.BlankCount; got != 3 {
		t.Fatalf("kept (%d) + blank (%d) = %d, want 3", len(result.Images), result.BlankCount, got)
	}
	// without Clean, any kept image should be the original rasterized
	// path, not a "clean-*.png" derivative
	for i, img := range result.Images {
		if img != images[result.PageIndex[i]] {
			t.Errorf("kept image %d = %q, want raw image %q", i, img, images[result.PageIndex[i]])
		}
	}
}
