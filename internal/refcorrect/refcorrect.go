// Package refcorrect corrects OCR'd paragraph text using a pre-extracted
// reference text as a word-level cross-check, by shelling out to a Python
// script that aligns the two via sequence matching.
//
// This is a correction, not a replacement: the OCR'd paragraph structure
// (paragraph breaks, chapter-opening highlight bullets, etc.) is always
// preserved exactly — only individual words that cleanly disagree between
// the two sources get swapped in from the reference. An earlier version
// of this tool used the reference text as a wholesale replacement for
// OCR'd content, which silently merged structural elements (like
// per-chapter highlight bullets) into the flowing body text since the
// reference has no paragraph markers of its own to keep them separate.
package refcorrect

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
)

type request struct {
	Paragraphs []string `json:"paragraphs"`
	Reference  string   `json:"reference"`
}

// Correct aligns paragraphs against reference (a single flowing chunk of
// pre-extracted text covering the same content, e.g. one book chapter)
// and returns a corrected copy of the same length and order: clean
// word-for-word disagreements are replaced with the reference's wording,
// but paragraph structure and anything that differs beyond a small
// word-for-word swap is left exactly as paragraphs had it.
func Correct(ctx context.Context, scriptPath string, paragraphs []string, reference string) ([]string, error) {
	if len(paragraphs) == 0 || reference == "" {
		return paragraphs, nil
	}

	input, err := json.Marshal(request{Paragraphs: paragraphs, Reference: reference})
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	cmd := exec.CommandContext(ctx, "python3", scriptPath)
	cmd.Stdin = bytes.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w: %s", scriptPath, err, stderr.String())
	}

	var corrected []string
	if err := json.Unmarshal(stdout.Bytes(), &corrected); err != nil {
		return nil, fmt.Errorf("parse corrected paragraphs: %w", err)
	}
	if len(corrected) != len(paragraphs) {
		return nil, fmt.Errorf("correction script returned %d paragraphs, want %d", len(corrected), len(paragraphs))
	}
	return corrected, nil
}
