// Package review generates a human-reviewable Markdown report flagging
// words in the OCR'd text that are likely wrong, by shelling out to a
// Python script that scores dictionary/language-model candidates. It
// never modifies the text itself — see scripts/flag_arabic_errors.py for
// why an earlier auto-correcting version was abandoned.
package review

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
)

// Generate runs paragraphs through the flagging script at scriptPath and
// returns the Markdown review report.
//
// The script is slow (it loads a language model and scores candidates
// word by word) and already prints its own "scanning paragraph N/M"
// progress to stderr as it goes. If progressOut is non-nil, that output
// is streamed to it live instead of only being visible if the command
// fails; either way it's also captured so a failure's error message
// includes it.
func Generate(ctx context.Context, scriptPath string, paragraphs []string, progressOut io.Writer) (string, error) {
	input, err := json.Marshal(paragraphs)
	if err != nil {
		return "", fmt.Errorf("marshal paragraphs: %w", err)
	}

	cmd := exec.CommandContext(ctx, "python3", scriptPath)
	cmd.Stdin = bytes.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	if progressOut != nil {
		cmd.Stderr = io.MultiWriter(progressOut, &stderr)
	} else {
		cmd.Stderr = &stderr
	}
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s: %w: %s", scriptPath, err, stderr.String())
	}
	return stdout.String(), nil
}
