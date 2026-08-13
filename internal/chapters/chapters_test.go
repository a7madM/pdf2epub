package chapters

import (
	"reflect"
	"testing"
)

func TestSplitNoMarkersReturnsSingleChapter(t *testing.T) {
	pages := [][]string{{"Intro para."}, {"Chapter One", "Body one."}}
	got := Split(pages, nil)
	want := []Chapter{{Paragraphs: []string{"Intro para.", "Chapter One", "Body one."}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSplitNoMatchReturnsSingleChapter(t *testing.T) {
	pages := [][]string{{"Some prose."}, {"More prose."}}
	got := Split(pages, []string{"Chapter"})
	want := []Chapter{{Paragraphs: []string{"Some prose.", "More prose."}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSplitEnglishChapters(t *testing.T) {
	pages := [][]string{
		{"Chapter One", "First body paragraph.", "Second body paragraph."},
		{"Chapter Two", "Third body paragraph."},
	}
	got := Split(pages, []string{"Chapter"})
	want := []Chapter{
		{Title: "Chapter One", Paragraphs: []string{"First body paragraph.", "Second body paragraph."}},
		{Title: "Chapter Two", Paragraphs: []string{"Third body paragraph."}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSplitKeepsFrontMatterAsUntitledChapter(t *testing.T) {
	pages := [][]string{
		{"Title page text.", "Copyright notice."},
		{"Chapter One", "Body."},
	}
	got := Split(pages, []string{"Chapter"})
	want := []Chapter{
		{Title: "", Paragraphs: []string{"Title page text.", "Copyright notice."}},
		{Title: "Chapter One", Paragraphs: []string{"Body."}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSplitArabicChapters(t *testing.T) {
	// verbatim headings observed in the real book this feature was built for
	pages := [][]string{
		{"الفصل الأول", "كان صباحًا هادئًا."},
		{"الفصل الثاني", "بحلول فترة بعد الظهر."},
	}
	got := Split(pages, []string{"الفصل", "الباب"})
	want := []Chapter{
		{Title: "الفصل الأول", Paragraphs: []string{"كان صباحًا هادئًا."}},
		{Title: "الفصل الثاني", Paragraphs: []string{"بحلول فترة بعد الظهر."}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSplitByPageNumbersNoBoundariesReturnsSingleChapter(t *testing.T) {
	pages := [][]string{{"Page one text."}, {"Page two text."}}
	got := SplitByPageNumbers(pages, 1, nil)
	want := []Chapter{{Paragraphs: []string{"Page one text.", "Page two text."}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSplitByPageNumbersSplitsAtPhysicalPages(t *testing.T) {
	// pages[0] is physical page 5, pages[1] is 6, pages[2] is 7
	pages := [][]string{
		{"Front matter."},
		{"Chapter one body."},
		{"Chapter two body."},
	}
	got := SplitByPageNumbers(pages, 5, []PageBoundary{
		{Page: 6, Title: "Chapter One"},
		{Page: 7, Title: "Chapter Two"},
	})
	want := []Chapter{
		{Title: "", Paragraphs: []string{"Front matter."}},
		{Title: "Chapter One", Paragraphs: []string{"Chapter one body."}},
		{Title: "Chapter Two", Paragraphs: []string{"Chapter two body."}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSplitByPageNumbersBoundaryBeforeFirstPage(t *testing.T) {
	// chapter boundary at or before pages[0]'s physical page means no
	// leading untitled front-matter chapter
	pages := [][]string{{"Chapter one body."}, {"more body."}}
	got := SplitByPageNumbers(pages, 10, []PageBoundary{{Page: 10, Title: "Chapter One"}})
	want := []Chapter{
		{Title: "Chapter One", Paragraphs: []string{"Chapter one body.", "more body."}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSplitByPageNumbersMultipleBoundariesOnSamePage(t *testing.T) {
	pages := [][]string{{"Short page with two chapter starts."}}
	got := SplitByPageNumbers(pages, 1, []PageBoundary{
		{Page: 1, Title: "Chapter One"},
		{Page: 1, Title: "Chapter Two"},
	})
	want := []Chapter{
		{Title: "Chapter One", Paragraphs: nil},
		{Title: "Chapter Two", Paragraphs: []string{"Short page with two chapter starts."}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSplitDoesNotTreatLongSentenceAsHeading(t *testing.T) {
	longPara := "Chapter after chapter of hardship passed before things finally got better for everyone involved."
	pages := [][]string{{"Chapter One", "Body."}, {longPara}}
	got := Split(pages, []string{"Chapter"})
	want := []Chapter{
		{Title: "Chapter One", Paragraphs: []string{"Body.", longPara}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
