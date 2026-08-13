// Package preprocess cleans up rasterized page images before OCR: deskewing
// and normalizing contrast via ImageMagick, plus a cheap ink-coverage check
// to identify near-blank pages.
package preprocess

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// Clean writes a deskewed grayscale copy of the page image at inPath to
// outPath, correcting slight page rotation from scanning.
//
// More aggressive measures were tried and dropped after each measurably
// hurt OCR accuracy on testdata/sample_scanned.pdf, caught by comparing
// OCR output before/after:
//   - "-despeckle" + "-lat" (local adaptive threshold/binarization) eroded
//     fine glyph detail and garbled roughly half the body text.
//   - "-normalize" (contrast stretch) alone introduced character-level
//     errors ("morning" -> "moming") and made tesseract's automatic page
//     segmentation unstable, splitting single paragraphs into several by
//     inserting spurious blank lines mid-paragraph.
//
// Grayscale + deskew is the current tested-safe default. Anything more
// aggressive needs the same before/after comparison against a real
// degraded scan before it's trusted — see the -preprocess flag in cmd/
// pdf2epub for how to A/B this against a real book.
func Clean(ctx context.Context, inPath, outPath string) error {
	args := []string{
		inPath,
		"-colorspace", "Gray",
		"-background", "white",
		"-deskew", "40%",
		"+repage",
		outPath,
	}
	cmd := exec.CommandContext(ctx, "convert", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("convert: %w: %s", err, out)
	}
	return nil
}

// InkCoverage returns the fraction of non-white pixels in the image at
// path, in [0, 1]. Near 0 means the page is effectively blank.
func InkCoverage(ctx context.Context, path string) (float64, error) {
	cmd := exec.CommandContext(ctx, "convert", path, "-colorspace", "Gray", "-format", "%[fx:mean]", "info:")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("convert: %w: %s", err, stderr.String())
	}
	mean, err := strconv.ParseFloat(strings.TrimSpace(stdout.String()), 64)
	if err != nil {
		return 0, fmt.Errorf("parse mean brightness %q: %w", stdout.String(), err)
	}
	return 1 - mean, nil
}
