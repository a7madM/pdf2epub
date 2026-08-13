package preprocess

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a7madM/pdf2epub/internal/ocr"
	"github.com/a7madM/pdf2epub/internal/rasterize"
)

// TestCleanDoesNotDegradeOCR guards against preprocessing steps that look
// reasonable in isolation but erode fine glyph detail on real OCR engines.
// A -despeckle + -lat combination once dropped the page header and garbled
// half the body text on this exact fixture; this test would have caught it.
func TestCleanDoesNotDegradeOCR(t *testing.T) {
	requireConvert(t)
	pdf := filepath.Join("..", "..", "testdata", "sample_scanned.pdf")
	if _, err := os.Stat(pdf); err != nil {
		t.Skipf("fixture not found: %v", err)
	}
	if _, err := exec.LookPath("tesseract"); err != nil {
		t.Skip("tesseract not installed")
	}

	dir := t.TempDir()
	images, err := rasterize.PagesToImages(context.Background(), pdf, dir, rasterize.Options{DPI: 300, FirstPage: 1, LastPage: 1})
	if err != nil {
		t.Fatalf("PagesToImages: %v", err)
	}

	cleaned := filepath.Join(dir, "cleaned.png")
	if err := Clean(context.Background(), images[0], cleaned); err != nil {
		t.Fatalf("Clean: %v", err)
	}

	texts, err := ocr.ImagesToText(context.Background(), []string{cleaned}, ocr.Options{})
	if err != nil {
		t.Fatalf("ImagesToText: %v", err)
	}

	for _, want := range []string{"Chapter One", "quiet morning", "automated library system"} {
		if !strings.Contains(texts[0], want) {
			t.Errorf("preprocessed page OCR missing %q, got: %q", want, texts[0])
		}
	}
}
