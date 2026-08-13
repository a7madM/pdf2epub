package review

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGenerate(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping: loads a real Arabic dictionary + language model")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
	scriptPath := filepath.Join("..", "..", "scripts", "flag_arabic_errors.py")
	if _, err := os.Stat(scriptPath); err != nil {
		t.Skipf("script not found: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	paragraphs := []string{"كان صباحًا هادنًا عندما انتهى نظام المكتبة الآلي أخيرًا من رقمنة آخر المخطوطات القديمة."}

	report, err := Generate(ctx, scriptPath, paragraphs, nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	if !strings.Contains(report, "Paragraph 1: هادنًا") {
		t.Errorf("report should flag the known garbled word as its own heading, got:\n%s", report)
	}
	// صباحًا is correctly spelled (just diacritized) and appears in the
	// context around the real flag above; it must not get its own heading
	if strings.Contains(report, "Paragraph 1: صباحًا") {
		t.Errorf("report should not flag the correctly-spelled diacritized word صباحًا, got:\n%s", report)
	}
}

func TestGenerateStreamsProgressLive(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping: loads a real Arabic dictionary + language model")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
	scriptPath := filepath.Join("..", "..", "scripts", "flag_arabic_errors.py")
	if _, err := os.Stat(scriptPath); err != nil {
		t.Skipf("script not found: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	var progress strings.Builder
	_, err := Generate(ctx, scriptPath, []string{"نص عربي قصير للاختبار."}, &progress)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	if !strings.Contains(progress.String(), "scanning paragraph") {
		t.Errorf("progressOut should have received the script's progress output, got:\n%s", progress.String())
	}
}
