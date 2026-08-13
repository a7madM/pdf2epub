package cleanup

import (
	"reflect"
	"strings"
	"testing"
)

func TestPagesStripsRunningHeaderFooter(t *testing.T) {
	raw := []string{
		"My Book Title\n\nFirst paragraph on page one.\n\n- 1 -",
		"My Book Title\n\nSecond paragraph on page two.\n\n- 2 -",
		"My Book Title\n\nThird paragraph on page three.\n\n- 3 -",
	}

	pages := Pages(raw, Options{})

	for i, p := range pages {
		if len(p.Paragraphs) != 1 {
			t.Fatalf("page %d: got %d paragraphs, want 1: %v", i, len(p.Paragraphs), p.Paragraphs)
		}
	}

	want := []string{
		"First paragraph on page one.",
		"Second paragraph on page two.",
		"Third paragraph on page three.",
	}
	for i, p := range pages {
		if p.Paragraphs[0] != want[i] {
			t.Errorf("page %d paragraph = %q, want %q", i, p.Paragraphs[0], want[i])
		}
	}
}

func TestJoinParagraphsDehyphenates(t *testing.T) {
	lines := []string{"This is an exam-", "ple sentence that wraps."}
	got := joinParagraphs(lines, "", "")
	want := []string{"This is an example sentence that wraps."}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestJoinParagraphsDoesNotDehyphenateProperNouns(t *testing.T) {
	// next line starting uppercase should NOT be joined without a space,
	// since a trailing hyphen there is more likely a real hyphen/em-dash.
	lines := []string{"End of sentence-", "New Sentence starts here."}
	got := joinParagraphs(lines, "", "")
	want := []string{"End of sentence- New Sentence starts here."}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestJoinParagraphsBlankLineSeparatesParagraphs(t *testing.T) {
	lines := []string{"First paragraph line one.", "", "Second paragraph."}
	got := joinParagraphs(lines, "", "")
	want := []string{"First paragraph line one.", "Second paragraph."}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestPagesStripsEasternArabicIndicPageNumberFooter(t *testing.T) {
	raw := []string{
		"عنوان الكتاب\n\nالفقرة الأولى في الصفحة الأولى.\n\n- ١ -",
		"عنوان الكتاب\n\nالفقرة الثانية في الصفحة الثانية.\n\n- ٢ -",
		"عنوان الكتاب\n\nالفقرة الثالثة في الصفحة الثالثة.\n\n- ٣ -",
	}

	pages := Pages(raw, Options{})

	for i, p := range pages {
		if len(p.Paragraphs) != 1 {
			t.Fatalf("page %d: got %d paragraphs, want 1: %v", i, len(p.Paragraphs), p.Paragraphs)
		}
		if strings.Contains(p.Paragraphs[0], "عنوان الكتاب") {
			t.Errorf("page %d: repeated header leaked into paragraph: %q", i, p.Paragraphs[0])
		}
	}
}

func TestPagesDoesNotStripContentOnSmallSample(t *testing.T) {
	// with too few pages, "repeats on every page" is not meaningful evidence
	// of a running header/footer and must not strip real first/last lines.
	raw := []string{"First line of the only page.\n\nBody.\n\nLast line of the only page."}

	pages := Pages(raw, Options{})

	if len(pages) != 1 || len(pages[0].Paragraphs) != 3 {
		t.Fatalf("got %v, want 3 paragraphs preserved", pages)
	}
}

func TestPagesDropsWholePageOfDigitNoise(t *testing.T) {
	// captured verbatim from OCR on a noisy near-blank scanned page: a few
	// real Arabic letters scattered among mostly digit/symbol garbage. No
	// single paragraph is obviously noise on its own, but the page as a
	// whole doesn't read as real content.
	raw := []string{
		"08 3 1 اا لاسر\n\n5 ده 3 م\n\nا 8 1 0 8 0 ا 101 : 1 0 ا 9 3 2 0",
		"عنوان حقيقي\n\nفقرة حقيقية أخرى بها كلام واضح ومفهوم للقارئ.",
		"عنوان حقيقي\n\nوفقرة ثالثة أيضًا بها نص عربي واضح ومقروء تمامًا.",
	}

	pages := Pages(raw, Options{})

	if len(pages[0].Paragraphs) != 0 {
		t.Errorf("noisy page should be dropped entirely, got %v", pages[0].Paragraphs)
	}
	if len(pages[1].Paragraphs) == 0 {
		t.Errorf("real content page should survive")
	}
}

func TestPagesFiltersNoiseParagraphs(t *testing.T) {
	raw := []string{
		"Real heading\n\n.\n\n|\n\nActual paragraph content here.",
	}

	pages := Pages(raw, Options{})

	if len(pages) != 1 {
		t.Fatalf("got %d pages, want 1", len(pages))
	}
	want := []string{"Real heading", "Actual paragraph content here."}
	if !reflect.DeepEqual(pages[0].Paragraphs, want) {
		t.Errorf("got %v, want %v", pages[0].Paragraphs, want)
	}
}

func TestPagesNormalizesArabicDigitsToWestern(t *testing.T) {
	// ١ ٩ ٤ ٩ = Eastern Arabic-Indic "1949"
	// ۱ ۹ ۴ ۹ = Extended Arabic-Indic (Persian) "1949"
	raw := []string{"بدأت سنوات الثورة من عام ١٩٤٩ والاخرى ۱۹۴۹ ."}

	pages := Pages(raw, Options{})

	if len(pages[0].Paragraphs) != 1 {
		t.Fatalf("got %d paragraphs, want 1: %v", len(pages[0].Paragraphs), pages[0].Paragraphs)
	}
	got := pages[0].Paragraphs[0]
	if strings.Contains(got, "١") || strings.Contains(got, "۱") {
		t.Errorf("Arabic-Indic digits survived normalization: %q", got)
	}
	want := "بدأت سنوات الثورة من عام 1949 والاخرى 1949 ."
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPagesStripsRepeatedNoiseAcrossOCRVariants(t *testing.T) {
	// Simulates a scanner/converter watermark whose OCR misreading
	// varies slightly from page to page and splits into multiple
	// distinct exact strings - none of which alone would cross a naive
	// single-exact-match frequency threshold, even though the
	// underlying noise is present on the large majority of pages. Real
	// case this is modeled on: a "Tiff Combine" watermark, OCR'd with an
	// Arabic-only language model (no Latin alphabet to match against),
	// that split into several distinct Arabic-glyph misreadings.
	varA := "واترمارك نويز ابتم رمز 111"
	varB := "واترمارك نويز ابسن رمز 116"
	raw := []string{
		varA + "\n\nReal paragraph number one is here.",
		varA + "\n\nReal paragraph number two is here.",
		varA + "\n\nReal paragraph number three is here.",
		varB + "\n\nReal paragraph number four is here.",
		varB + "\n\nReal paragraph number five is here.",
		varB + "\n\nReal paragraph number six is here.",
		"مقدمة الكتاب الحقيقية\n\nReal paragraph number seven is here.",
		"عنوان فصل مختلف تماما\n\nReal paragraph number eight is here.",
		"سطر أول غريب آخر\n\nReal paragraph number nine is here.",
		"بداية مختلفة كليا هنا\n\nReal paragraph number ten is here.",
		"نص عشوائي آخر للحشو هنا\n\nReal paragraph number eleven is here.",
	}

	pages := Pages(raw, Options{})

	for i := 0; i < 6; i++ {
		if len(pages[i].Paragraphs) != 1 {
			t.Errorf("page %d: got %d paragraphs, want 1 (watermark variant should be stripped): %v", i, len(pages[i].Paragraphs), pages[i].Paragraphs)
		}
	}
	for i := 6; i < 11; i++ {
		if len(pages[i].Paragraphs) != 2 {
			t.Errorf("page %d: got %d paragraphs, want 2 (unrelated first line must survive): %v", i, len(pages[i].Paragraphs), pages[i].Paragraphs)
		}
	}
}

func TestPagesDoesNotStripStructurallySimilarButUnrelatedSentences(t *testing.T) {
	// Regression test for a false positive found while building fuzzy
	// header/footer matching: two real, unrelated sentences that happen
	// to be structurally similar (same short-sentence shape, some shared
	// function words) scored HIGHER character similarity to each other
	// (0.47) than two real OCR'd watermark variants scored to each other
	// (0.44) - meaning no single similarity threshold can tell them
	// apart. Each of these sentences only occurs once, though, so they
	// must never be treated as a repeated footer just because they
	// resemble each other - see minRepeatsForMerge.
	raw := []string{
		"عنوان حقيقي\n\nفقرة حقيقية أخرى بها كلام واضح ومفهوم للقارئ.",
		"عنوان حقيقي\n\nوفقرة ثالثة أيضًا بها نص عربي واضح ومقروء تمامًا.",
		"عنوان حقيقي\n\nفقرة رابعة مختلفة تماما عن البقية في هذا النص.",
	}

	pages := Pages(raw, Options{})

	for i, p := range pages {
		if len(p.Paragraphs) != 1 {
			t.Errorf("page %d: got %d paragraphs, want 1 (real body content must survive): %v", i, len(p.Paragraphs), p.Paragraphs)
		}
	}
}
