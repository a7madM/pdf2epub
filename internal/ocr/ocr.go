// Package ocr extracts text from page images using the tesseract CLI.
package ocr

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"sync"

	"github.com/a7madM/pdf2epub/internal/progress"
)

// Options controls OCR behavior.
type Options struct {
	Lang        string // tesseract language code, default "eng"
	Concurrency int    // worker pool size, default runtime.NumCPU()
	// OnProgress, if set, is called after each page finishes OCR. It may
	// be called concurrently from multiple goroutines.
	OnProgress func(done, total int)
}

const defaultLang = "eng"

// ImagesToText runs OCR over imagePaths concurrently and returns the
// recognized text for each image, in the same order as imagePaths.
func ImagesToText(ctx context.Context, imagePaths []string, opts Options) ([]string, error) {
	lang := opts.Lang
	if lang == "" {
		lang = defaultLang
	}
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = runtime.NumCPU()
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	results := make([]string, len(imagePaths))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var once sync.Once
	var firstErr error
	tick := progress.Track(len(imagePaths), opts.OnProgress)

	for i, path := range imagePaths {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, path string) {
			defer wg.Done()
			defer func() { <-sem }()
			defer tick()

			text, err := ocrPage(ctx, path, lang)
			if err != nil {
				once.Do(func() {
					firstErr = fmt.Errorf("ocr page %d (%s): %w", i+1, path, err)
					cancel()
				})
				return
			}
			results[i] = text
		}(i, path)
	}

	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return results, nil
}

// ocrPage runs tesseract on a single image and returns the recognized text.
// "stdout" as the output base tells tesseract to print the result instead
// of writing a .txt file.
func ocrPage(ctx context.Context, imagePath, lang string) (string, error) {
	cmd := exec.CommandContext(ctx, "tesseract", imagePath, "stdout", "-l", lang)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%w: %s", err, stderr.String())
	}
	return stdout.String(), nil
}
