// Package chapters groups cleaned per-page paragraphs into chapters by
// recognizing heading words this book uses to introduce a new chapter
// (e.g. "الفصل", "Chapter").
package chapters

import (
	"sort"
	"strings"
)

// Chapter is a titled run of paragraphs. Title is empty for untitled front
// matter (content before the first detected heading) or for the single
// chapter returned when no heading markers matched anywhere. Subtitle is
// optional, second-level heading text (e.g. a descriptive chapter title
// following a plain "Chapter N" marker) that should render more prominently
// than a body paragraph but isn't the chapter's primary Title.
type Chapter struct {
	Title      string
	Subtitle   string
	Paragraphs []string
}

// maxHeadingWords caps how long a paragraph can be and still be treated as
// a chapter heading, so a sentence that merely starts with a marker word
// (e.g. "الفصل الأول من حياته كان...") isn't mistaken for one.
const maxHeadingWords = 8

// Split groups per-page paragraphs into chapters using marker words that
// start a chapter heading. A paragraph is treated as a heading if it
// starts with one of markers and is short enough to plausibly be a
// heading rather than body prose.
//
// If markers is empty, or none of them match anywhere in the book, Split
// returns the whole book as a single untitled chapter — the same flat
// structure as before chapter detection existed.
func Split(pages [][]string, markers []string) []Chapter {
	if len(markers) == 0 {
		return []Chapter{{Paragraphs: flatten(pages)}}
	}

	var result []Chapter
	var currentTitle string
	var currentParas []string
	foundHeading := false

	flush := func() {
		result = append(result, Chapter{Title: currentTitle, Paragraphs: currentParas})
	}

	for _, page := range pages {
		for _, para := range page {
			if title, ok := matchHeading(para, markers); ok {
				flush()
				currentTitle = title
				currentParas = nil
				foundHeading = true
				continue
			}
			currentParas = append(currentParas, para)
		}
	}
	flush()

	if !foundHeading {
		return []Chapter{{Paragraphs: flatten(pages)}}
	}

	// drop a leading untitled front-matter chapter if nothing preceded the
	// first heading
	if len(result) > 0 && result[0].Title == "" && len(result[0].Paragraphs) == 0 {
		result = result[1:]
	}
	return result
}

// PageBoundary marks a manually-supplied chapter start: physical PDF page
// Page begins a chapter titled Title.
type PageBoundary struct {
	Page  int
	Title string
}

// SplitByPageNumbers groups per-page paragraphs into chapters using
// explicit physical page numbers rather than detecting headings in the
// OCR'd text. This exists for books whose chapter headings use a
// decorative font that OCR can't read at all — no amount of text-marker
// matching helps when the marker word never appears in the recognized
// text to begin with, so the boundaries have to come from the reader
// instead (e.g. transcribed from the book's own table of contents).
//
// startPage is the physical page number of pages[0] (i.e. -pages' first
// page, or 1 if converting the whole document). If boundaries is empty,
// the whole book comes back as a single untitled chapter.
func SplitByPageNumbers(pages [][]string, startPage int, boundaries []PageBoundary) []Chapter {
	if len(boundaries) == 0 {
		return []Chapter{{Paragraphs: flatten(pages)}}
	}

	sorted := append([]PageBoundary(nil), boundaries...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Page < sorted[j].Page })

	var result []Chapter
	var currentTitle string
	var currentParas []string
	started := false
	next := 0

	flush := func() {
		if started {
			result = append(result, Chapter{Title: currentTitle, Paragraphs: currentParas})
		}
	}

	for i, page := range pages {
		physicalPage := startPage + i
		for next < len(sorted) && sorted[next].Page <= physicalPage {
			flush()
			currentTitle = sorted[next].Title
			currentParas = nil
			started = true
			next++
		}
		if !started {
			started = true // untitled front matter before the first boundary
		}
		currentParas = append(currentParas, page...)
	}
	flush()

	return result
}

func matchHeading(para string, markers []string) (string, bool) {
	if len(strings.Fields(para)) > maxHeadingWords {
		return "", false
	}
	for _, m := range markers {
		if m != "" && strings.HasPrefix(para, m) {
			return para, true
		}
	}
	return "", false
}

func flatten(pages [][]string) []string {
	var out []string
	for _, p := range pages {
		out = append(out, p...)
	}
	return out
}
