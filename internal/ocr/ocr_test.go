package ocr

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/a7madM/pdf2epub/internal/rasterize"
)

func TestImagesToText(t *testing.T) {
	pdf := filepath.Join("..", "..", "testdata", "sample_scanned.pdf")
	if _, err := os.Stat(pdf); err != nil {
		t.Skipf("fixture not found: %v", err)
	}

	outDir := t.TempDir()
	images, err := rasterize.PagesToImages(context.Background(), pdf, outDir, rasterize.Options{DPI: 200})
	if err != nil {
		t.Fatalf("PagesToImages: %v", err)
	}

	texts, err := ImagesToText(context.Background(), images, Options{})
	if err != nil {
		t.Fatalf("ImagesToText: %v", err)
	}

	if len(texts) != len(images) {
		t.Fatalf("got %d texts, want %d", len(texts), len(images))
	}

	// page 1 should contain the known chapter heading and repeated header
	if !strings.Contains(texts[0], "Chapter One") {
		t.Errorf("page 1 missing expected content, got: %q", texts[0])
	}
	if !strings.Contains(texts[0], "Digitized Archive") {
		t.Errorf("page 1 missing repeated header, got: %q", texts[0])
	}
	// page 3 should contain the second chapter heading
	if !strings.Contains(texts[2], "Chapter Two") {
		t.Errorf("page 3 missing expected content, got: %q", texts[2])
	}
}

func TestImagesToTextReportsProgress(t *testing.T) {
	pdf := filepath.Join("..", "..", "testdata", "sample_scanned.pdf")
	if _, err := os.Stat(pdf); err != nil {
		t.Skipf("fixture not found: %v", err)
	}

	outDir := t.TempDir()
	images, err := rasterize.PagesToImages(context.Background(), pdf, outDir, rasterize.Options{DPI: 150})
	if err != nil {
		t.Fatalf("PagesToImages: %v", err)
	}

	var mu sync.Mutex
	var calls []int
	_, err = ImagesToText(context.Background(), images, Options{
		OnProgress: func(done, total int) {
			mu.Lock()
			defer mu.Unlock()
			calls = append(calls, done)
			if total != len(images) {
				t.Errorf("progress total = %d, want %d", total, len(images))
			}
		},
	})
	if err != nil {
		t.Fatalf("ImagesToText: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(calls) != len(images) {
		t.Errorf("got %d progress calls, want %d: %v", len(calls), len(images), calls)
	}
	if len(calls) > 0 && calls[len(calls)-1] != len(images) {
		t.Errorf("final progress call = %d, want %d", calls[len(calls)-1], len(images))
	}
}
