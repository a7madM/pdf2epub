package epubgen

import (
	"archive/zip"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuild(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "out.epub")
	sections := []Section{
		{Paragraphs: []string{"First paragraph.", "Second paragraph.", "Third paragraph on page two."}},
	}

	if err := Build(sections, outPath, Options{Title: "Test Book", Author: "Jane Doe"}); err != nil {
		t.Fatalf("Build: %v", err)
	}

	combined := readEpubContents(t, outPath)

	for _, want := range []string{"First paragraph.", "Second paragraph.", "Third paragraph on page two.", "Test Book", "Jane Doe"} {
		if !strings.Contains(combined, want) {
			t.Errorf("epub contents missing %q", want)
		}
	}
	if strings.Contains(combined, `dir="rtl"`) {
		t.Errorf("non-RTL book should not contain dir=\"rtl\"")
	}
}

func TestBuildRTL(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "out.epub")
	sections := []Section{{Paragraphs: []string{"فقرة أولى.", "فقرة ثانية."}}}

	if err := Build(sections, outPath, Options{Title: "كتاب", Lang: "ar", RTL: true}); err != nil {
		t.Fatalf("Build: %v", err)
	}

	combined := readEpubContents(t, outPath)

	for _, want := range []string{"فقرة أولى.", `dir="rtl"`, `page-progression-direction="rtl"`, "<dc:language>ar</dc:language>"} {
		if !strings.Contains(combined, want) {
			t.Errorf("RTL epub contents missing %q", want)
		}
	}
}

func TestBuildMultipleSectionsGetTitledTOCEntries(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "out.epub")
	sections := []Section{
		{Paragraphs: []string{"Front matter text."}},
		{Title: "Chapter One", Paragraphs: []string{"Body of chapter one."}},
		{Title: "Chapter Two", Paragraphs: []string{"Body of chapter two."}},
	}

	if err := Build(sections, outPath, Options{Title: "Test Book"}); err != nil {
		t.Fatalf("Build: %v", err)
	}

	combined := readEpubContents(t, outPath)

	for _, want := range []string{
		"Front matter text.", "Body of chapter one.", "Body of chapter two.",
		"<h6>Chapter One</h6>", "<h6>Chapter Two</h6>",
	} {
		if !strings.Contains(combined, want) {
			t.Errorf("epub contents missing %q", want)
		}
	}
	// front matter section has no title, so it must not render its own
	// heading
	if strings.Contains(combined, "<h6></h6>") {
		t.Errorf("front matter section should not render an empty <h6>")
	}
}

func TestBuildSectionWithSubtitleRendersBothHeadings(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "out.epub")
	sections := []Section{
		{Title: "الفصل الأول", Subtitle: "ابن النيل", Paragraphs: []string{"Body text."}},
	}

	if err := Build(sections, outPath, Options{Title: "Test Book"}); err != nil {
		t.Fatalf("Build: %v", err)
	}

	combined := readEpubContents(t, outPath)
	for _, want := range []string{"<h6>الفصل الأول</h6>", "<h1>ابن النيل</h1>", "Body text."} {
		if !strings.Contains(combined, want) {
			t.Errorf("epub contents missing %q", want)
		}
	}
	// the TOC entry should show the descriptive subtitle, not the plain
	// "Chapter N" marker, so a reader scanning the TOC knows what each
	// chapter is about
	if !strings.Contains(combined, ">ابن النيل<") {
		t.Errorf("TOC entry should use the section's Subtitle, not its Title")
	}
}

func TestBuildWithCover(t *testing.T) {
	coverPath := filepath.Join(t.TempDir(), "cover.png")
	if out, err := exec.Command("convert", "-size", "10x10", "xc:white", coverPath).CombinedOutput(); err != nil {
		t.Skipf("imagemagick not available to generate cover fixture: %v: %s", err, out)
	}

	outPath := filepath.Join(t.TempDir(), "out.epub")
	sections := []Section{{Paragraphs: []string{"Body text."}}}

	if err := Build(sections, outPath, Options{Title: "Test Book", CoverPath: coverPath}); err != nil {
		t.Fatalf("Build: %v", err)
	}

	combined := readEpubContents(t, outPath)
	if !strings.Contains(combined, "cover-image") && !strings.Contains(combined, `properties="cover-image"`) {
		t.Errorf("epub does not appear to declare a cover image")
	}
}

func readEpubContents(t *testing.T, path string) string {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 {
		t.Fatalf("output epub missing or empty: %v", err)
	}

	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("epub is not a valid zip: %v", err)
	}
	defer r.Close()

	var combined strings.Builder
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %s: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read zip entry %s: %v", f.Name, err)
		}
		combined.Write(b)
	}
	return combined.String()
}
