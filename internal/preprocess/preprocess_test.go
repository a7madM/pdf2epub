package preprocess

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func requireConvert(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("convert"); err != nil {
		t.Skip("imagemagick 'convert' not installed")
	}
}

func TestInkCoverageDistinguishesBlankFromInk(t *testing.T) {
	requireConvert(t)
	dir := t.TempDir()

	blank := filepath.Join(dir, "blank.png")
	if out, err := exec.Command("convert", "-size", "200x200", "xc:white", blank).CombinedOutput(); err != nil {
		t.Fatalf("generate blank fixture: %v: %s", err, out)
	}

	inked := filepath.Join(dir, "inked.png")
	// a black rectangle covering the left half of a white background, ~50% ink coverage
	if out, err := exec.Command("convert", "-size", "200x200", "xc:white",
		"-fill", "black", "-draw", "rectangle 0,0 100,200", inked).CombinedOutput(); err != nil {
		t.Fatalf("generate inked fixture: %v: %s", err, out)
	}

	blankCoverage, err := InkCoverage(context.Background(), blank)
	if err != nil {
		t.Fatalf("InkCoverage(blank): %v", err)
	}
	inkedCoverage, err := InkCoverage(context.Background(), inked)
	if err != nil {
		t.Fatalf("InkCoverage(inked): %v", err)
	}

	if blankCoverage > 0.01 {
		t.Errorf("blank page coverage = %f, want near 0", blankCoverage)
	}
	if inkedCoverage < 0.45 || inkedCoverage > 0.55 {
		t.Errorf("inked page coverage = %f, want ~0.5", inkedCoverage)
	}
}

func TestCleanProducesValidImage(t *testing.T) {
	requireConvert(t)
	dir := t.TempDir()

	in := filepath.Join(dir, "in.png")
	if out, err := exec.Command("convert", "-size", "300x300", "xc:white",
		"-fill", "black", "-draw", "rectangle 50,50 150,250", in).CombinedOutput(); err != nil {
		t.Fatalf("generate fixture: %v: %s", err, out)
	}

	out := filepath.Join(dir, "out.png")
	if err := Clean(context.Background(), in, out); err != nil {
		t.Fatalf("Clean: %v", err)
	}

	info, err := os.Stat(out)
	if err != nil || info.Size() == 0 {
		t.Fatalf("cleaned output missing or empty: %v", err)
	}
}
