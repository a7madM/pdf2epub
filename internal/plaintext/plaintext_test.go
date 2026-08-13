package plaintext

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(path, []byte("سطر أول\nسطر ثانى\n\nسطر ثالث"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	got, err := LoadLines(path)
	if err != nil {
		t.Fatalf("LoadLines: %v", err)
	}
	want := []string{"سطر أول", "سطر ثانى", "", "سطر ثالث"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestIsNoiseLine(t *testing.T) {
	tests := []struct {
		line string
		want bool
	}{
		{"", true},
		{"   ", true},
		{"Converted by Tiff Combine - (no stamps are applied by registered version)", true},
		{"cteer", true},
		{"AV", true},
		{"۳۹۴", true}, // Eastern Arabic-Indic digits, no letters
		{"L", true},
		{"اقترب الآن من النهاية .. واحزم حقائبی استعدادا للرحيل", false},
		{"الفصل الأول", false},
		// real line with an embedded page number fragment should still
		// count as real prose (majority Arabic letters)
		{"دخل مدرس اللغة الانجليزية الفصل ، ليوزع علينا كراسات ١٢٣", false},
	}
	for _, tt := range tests {
		if got := IsNoiseLine(tt.line); got != tt.want {
			t.Errorf("IsNoiseLine(%q) = %v, want %v", tt.line, got, tt.want)
		}
	}
}

func TestClean(t *testing.T) {
	lines := []string{
		"  الفصل الأول  ",
		"Converted by Tiff Combine - (no stamps are applied by registered version)",
		"cteer",
		"اقترب الآن من النهاية",
		"",
	}
	got := Clean(lines)
	want := []string{"الفصل الأول", "اقترب الآن من النهاية"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSplitByLineNumbersSplitsParagraphsOnBlankLines(t *testing.T) {
	lines := []string{
		"الفصل الأول",
		"عنوان فرعى قصير",
		"",
		"cteer", // noise inside a paragraph group, dropped, doesn't break it
		"وبدأت القصة هنا",
		"واستمرت على هذا النحو",
		"",
		"",
		"ثم جاء اليوم التالى",
	}
	got := SplitByLineNumbers(lines, nil)
	if len(got) != 1 {
		t.Fatalf("got %d chapters, want 1", len(got))
	}
	want := []string{
		"الفصل الأول عنوان فرعى قصير",
		"وبدأت القصة هنا واستمرت على هذا النحو",
		"ثم جاء اليوم التالى",
	}
	if !reflect.DeepEqual(got[0].Paragraphs, want) {
		t.Errorf("got %v, want %v", got[0].Paragraphs, want)
	}
}

func TestSplitByLineNumbersNoBoundaries(t *testing.T) {
	lines := []string{"الفصل الأول", "cteer", "اقترب الآن من النهاية"}
	got := SplitByLineNumbers(lines, nil)
	if len(got) != 1 || got[0].Title != "" {
		t.Fatalf("got %+v, want single untitled chapter", got)
	}
	want := "الفصل الأول اقترب الآن من النهاية"
	if got[0].Paragraphs[0] != want {
		t.Errorf("paragraph = %q, want %q", got[0].Paragraphs[0], want)
	}
}

func TestSplitByLineNumbersWithFrontMatter(t *testing.T) {
	lines := []string{
		"عنوان الكتاب",       // 1: front matter
		"الناشر",              // 2: front matter
		"الفصل الأول",         // 3: chapter 1 boundary
		"cteer",                // 4: noise, dropped
		"بداية الفصل الأول",   // 5
		"الفصل الثانى",        // 6: chapter 2 boundary
		"بداية الفصل الثانى",  // 7
	}
	got := SplitByLineNumbers(lines, []LineBoundary{
		{Line: 3, Title: "الفصل الأول"},
		{Line: 6, Title: "الفصل الثانى"},
	})

	want := []struct {
		title string
		para  string
	}{
		{"", "عنوان الكتاب الناشر"},
		{"الفصل الأول", "الفصل الأول بداية الفصل الأول"},
		{"الفصل الثانى", "الفصل الثانى بداية الفصل الثانى"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d chapters, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].Title != w.title {
			t.Errorf("chapter %d title = %q, want %q", i, got[i].Title, w.title)
		}
		if got[i].Paragraphs[0] != w.para {
			t.Errorf("chapter %d paragraph = %q, want %q", i, got[i].Paragraphs[0], w.para)
		}
	}
}

func TestSplitByLineNumbersNoFrontMatterWhenBoundaryStartsAtOne(t *testing.T) {
	lines := []string{"الفصل الأول", "بداية الفصل الأول"}
	got := SplitByLineNumbers(lines, []LineBoundary{{Line: 1, Title: "الفصل الأول"}})
	if len(got) != 1 {
		t.Fatalf("got %d chapters, want 1 (no leading empty front matter): %+v", len(got), got)
	}
}

func TestSplitByKeywordsFindsBoundariesAutomatically(t *testing.T) {
	lines := []string{
		"عنوان الكتاب",      // 1: front matter
		"الناشر",             // 2: front matter
		"الفصل الأول",        // 3: chapter 1 boundary (matches marker)
		"cteer",               // 4: noise, dropped
		"بداية الفصل الأول",  // 5: mentions the marker word but is body text, not a boundary line
		"الفصل الثانى",       // 6: chapter 2 boundary
		"بداية الفصل الثانى", // 7
	}
	got := SplitByKeywords(lines, []string{"الفصل", "الباب"})

	want := []struct {
		title string
		para  string
	}{
		{"", "عنوان الكتاب الناشر"},
		{"الفصل الأول", "الفصل الأول بداية الفصل الأول"},
		{"الفصل الثانى", "الفصل الثانى بداية الفصل الثانى"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d chapters, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].Title != w.title {
			t.Errorf("chapter %d title = %q, want %q", i, got[i].Title, w.title)
		}
		if got[i].Paragraphs[0] != w.para {
			t.Errorf("chapter %d paragraph = %q, want %q", i, got[i].Paragraphs[0], w.para)
		}
	}
}

func TestSplitByKeywordsPromotesSubtitleAndDropsDuplicateMarker(t *testing.T) {
	lines := []string{
		"عنوان الكتاب", // 1: front matter
		"الفصل الأول",   // 2: chapter marker, own paragraph group
		"",
		"ابن النيل", // 4: short line right after marker -> promoted to Subtitle
		"",
		"وبدأت القصة هنا وهذه فقرة طويلة بما يكفى لتبقى فقرة عادية", // 6: body, too long to be a heading
	}
	got := SplitByKeywords(lines, []string{"الفصل"})
	if len(got) != 2 {
		t.Fatalf("got %d chapters, want 2: %+v", len(got), got)
	}
	ch := got[1]
	if ch.Title != "الفصل الأول" {
		t.Errorf("title = %q, want الفصل الأول", ch.Title)
	}
	if ch.Subtitle != "ابن النيل" {
		t.Errorf("subtitle = %q, want ابن النيل", ch.Subtitle)
	}
	for _, p := range ch.Paragraphs {
		if p == ch.Title || p == ch.Subtitle {
			t.Errorf("paragraphs still contain heading text: %v", ch.Paragraphs)
		}
	}
	if len(ch.Paragraphs) != 1 || ch.Paragraphs[0] != "وبدأت القصة هنا وهذه فقرة طويلة بما يكفى لتبقى فقرة عادية" {
		t.Errorf("body paragraphs = %v", ch.Paragraphs)
	}
}

func TestSplitByKeywordsNoMatchReturnsSingleChapter(t *testing.T) {
	lines := []string{"سطر بلا كلمة فصل", "سطر آخر أيضا بلا كلمة فصل"}
	got := SplitByKeywords(lines, []string{"الفصل", "الباب"})
	if len(got) != 1 || got[0].Title != "" {
		t.Fatalf("got %+v, want single untitled chapter", got)
	}
}

func TestSplitByKeywordsIgnoresLongLineMentioningMarker(t *testing.T) {
	// a long sentence that happens to start with the marker word should not
	// be mistaken for a heading, same guard as chapters.Split's maxHeadingWords.
	longLine := "الفصل الذي تلا ذلك كان أصعب فصل مررت به في حياتي كلها على الإطلاق"
	lines := []string{longLine, "سطر آخر عادي"}
	got := SplitByKeywords(lines, []string{"الفصل"})
	if len(got) != 1 || got[0].Title != "" {
		t.Fatalf("got %+v, want single untitled chapter (long line is not a heading)", got)
	}
}
