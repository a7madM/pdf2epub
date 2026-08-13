package cleanup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a7madM/pdf2epub/internal/ocr"
	"github.com/a7madM/pdf2epub/internal/rasterize"
)

func TestPagesAgainstRealOCROutput(t *testing.T) {
	pdf := filepath.Join("..", "..", "testdata", "sample_scanned.pdf")
	if _, err := os.Stat(pdf); err != nil {
		t.Skipf("fixture not found: %v", err)
	}

	outDir := t.TempDir()
	images, err := rasterize.PagesToImages(context.Background(), pdf, outDir, rasterize.Options{DPI: 200})
	if err != nil {
		t.Fatalf("PagesToImages: %v", err)
	}
	rawPages, err := ocr.ImagesToText(context.Background(), images, ocr.Options{})
	if err != nil {
		t.Fatalf("ImagesToText: %v", err)
	}

	pages := Pages(rawPages, Options{})
	if len(pages) != 3 {
		t.Fatalf("got %d pages, want 3", len(pages))
	}

	for i, p := range pages {
		for _, para := range p.Paragraphs {
			if strings.Contains(para, "Digitized Archive") {
				t.Errorf("page %d: repeated header leaked into paragraph: %q", i, para)
			}
			if strings.HasPrefix(strings.TrimSpace(para), "- ") {
				t.Errorf("page %d: repeated footer leaked into paragraph: %q", i, para)
			}
		}
	}

	if len(pages[0].Paragraphs) < 2 {
		t.Errorf("page 1: expected at least 2 paragraphs, got %v", pages[0].Paragraphs)
	}
	if !strings.Contains(pages[0].Paragraphs[0], "Chapter One") {
		t.Errorf("page 1 first paragraph = %q, want it to contain %q", pages[0].Paragraphs[0], "Chapter One")
	}
}
