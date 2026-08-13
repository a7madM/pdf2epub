package refcorrect

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func scriptPath(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
	path := filepath.Join("..", "..", "scripts", "correct_from_reference.py")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("script not found: %v", err)
	}
	return path
}

func TestCorrectFixesWordLevelDisagreement(t *testing.T) {
	script := scriptPath(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	paragraphs := []string{"انني في الأيام التي يكون فيها الانسان معلقا بين الأرض والساء"}
	reference := "انني في الأيام التي يكون فيها الانسان معلقا بين الأرض والسماء"

	got, err := Correct(ctx, script, paragraphs, reference)
	if err != nil {
		t.Fatalf("Correct: %v", err)
	}
	want := []string{"انني في الأيام التي يكون فيها الانسان معلقا بين الأرض والسماء"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestCorrectPreservesParagraphStructure(t *testing.T) {
	script := scriptPath(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// second paragraph (the highlight bullet) has no counterpart in the
	// reference at all -- must survive completely untouched, not get
	// merged into paragraph one or dropped
	paragraphs := []string{
		"مقدمة الفصل",
		"سنتيمتر واحد كان سيمنعنى من أن أكون ضابطا",
		"بداية النص الفعلي للفصل",
	}
	reference := "مقدمة الفصل بداية النص الفعلي للفصل"

	got, err := Correct(ctx, script, paragraphs, reference)
	if err != nil {
		t.Fatalf("Correct: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d paragraphs, want 3: %v", len(got), got)
	}
	if got[1] != paragraphs[1] {
		t.Errorf("bullet paragraph changed: got %q, want unchanged %q", got[1], paragraphs[1])
	}
}

func TestCorrectEmptyInputs(t *testing.T) {
	script := scriptPath(t)
	ctx := context.Background()

	got, err := Correct(ctx, script, nil, "some reference")
	if err != nil {
		t.Fatalf("Correct: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("got %v, want empty", got)
	}

	paragraphs := []string{"نص ما"}
	got, err = Correct(ctx, script, paragraphs, "")
	if err != nil {
		t.Fatalf("Correct: %v", err)
	}
	if !reflect.DeepEqual(got, paragraphs) {
		t.Errorf("got %v, want unchanged %v", got, paragraphs)
	}
}
