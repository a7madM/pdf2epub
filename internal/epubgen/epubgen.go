// Package epubgen assembles cleaned, chapter-split paragraphs into an EPUB
// file.
package epubgen

import (
	"fmt"
	"html"
	"strings"

	epub "github.com/bmaupin/go-epub"
)

// Options configures the generated EPUB's metadata.
type Options struct {
	Title     string
	Author    string // optional
	Lang      string // BCP47 language code, e.g. "en" or "ar" (optional)
	RTL       bool   // right-to-left script (e.g. Arabic, Hebrew)
	CoverPath string // path to a local cover image file (optional)
}

// Section is a titled run of paragraphs that becomes one EPUB
// section/chapter with its own table-of-contents entry. Title may be
// empty (rendered without an inline heading, falling back to the book
// title for the TOC entry) for untitled front matter or when the caller
// isn't splitting the book into chapters at all. Subtitle is optional,
// rendered as a more prominent heading than Title (e.g. a plain "Chapter
// N" marker paired with the chapter's actual descriptive title).
type Section struct {
	Title      string
	Subtitle   string
	Paragraphs []string
}

// Build assembles sections into an EPUB file at outPath, in order. Each
// section becomes its own EPUB section with a real table-of-contents
// entry, so callers that want chapter detection should pre-split the book
// (see internal/chapters) — a single Section reproduces the old flat,
// single-chapter behavior.
func Build(sections []Section, outPath string, opts Options) error {
	title := opts.Title
	if title == "" {
		title = "Untitled"
	}

	e := epub.NewEpub(title)
	if opts.Author != "" {
		e.SetAuthor(opts.Author)
	}
	if opts.Lang != "" {
		e.SetLang(opts.Lang)
	}
	if opts.RTL {
		// controls the book's page-turn direction; the per-element dir
		// attribute below controls text alignment/flow within a page.
		e.SetPpd("rtl")
	}

	if opts.CoverPath != "" {
		internalPath, err := e.AddImage(opts.CoverPath, "")
		if err != nil {
			return fmt.Errorf("add cover image: %w", err)
		}
		e.SetCover(internalPath, "")
	}

	for i, sec := range sections {
		// The table-of-contents label prefers the chapter's descriptive
		// title (Subtitle, e.g. "حرب فلسطين") over the plain "Chapter N"
		// marker (Title), since a reader scanning the TOC wants to know
		// what each chapter is about, not just its ordinal.
		sectionTitle := sec.Subtitle
		if sectionTitle == "" {
			sectionTitle = sec.Title
		}
		if sectionTitle == "" {
			sectionTitle = title
		}

		var body strings.Builder
		if opts.RTL {
			body.WriteString(`<div dir="rtl">` + "\n")
		}
		if sec.Title != "" {
			body.WriteString("<h6>")
			body.WriteString(html.EscapeString(sec.Title))
			body.WriteString("</h6>\n")
		}
		if sec.Subtitle != "" {
			body.WriteString("<h1>")
			body.WriteString(html.EscapeString(sec.Subtitle))
			body.WriteString("</h1>\n")
		}
		for _, para := range sec.Paragraphs {
			body.WriteString("<p>")
			body.WriteString(html.EscapeString(para))
			body.WriteString("</p>\n")
		}
		if opts.RTL {
			body.WriteString("</div>\n")
		}

		if _, err := e.AddSection(body.String(), sectionTitle, "", ""); err != nil {
			return fmt.Errorf("add section %d: %w", i, err)
		}
	}

	if err := e.Write(outPath); err != nil {
		return fmt.Errorf("write epub: %w", err)
	}
	return nil
}
