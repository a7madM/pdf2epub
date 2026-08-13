// Command pdf2epub converts a scanned (image-only) PDF into a reflowable
// EPUB by rasterizing each page, running OCR, cleaning up the extracted
// text, and assembling the result into a single-flow EPUB.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/a7madM/pdf2epub/internal/chapters"
	"github.com/a7madM/pdf2epub/internal/cleanup"
	"github.com/a7madM/pdf2epub/internal/epubgen"
	"github.com/a7madM/pdf2epub/internal/ocr"
	"github.com/a7madM/pdf2epub/internal/plaintext"
	"github.com/a7madM/pdf2epub/internal/preprocess"
	"github.com/a7madM/pdf2epub/internal/rasterize"
	"github.com/a7madM/pdf2epub/internal/refcorrect"
	"github.com/a7madM/pdf2epub/internal/review"
)

// rtlLangs holds tesseract language codes that are written right-to-left,
// used to auto-select EPUB text direction from -lang.
var rtlLangs = map[string]bool{
	"ara": true,
	"fas": true,
	"urd": true,
	"heb": true,
	"pus": true,
	"snd": true,
	"div": true,
	"syr": true,
}

// tesseractToBCP47 maps tesseract's 3-letter language codes to the BCP47
// codes EPUB metadata expects. Codes with no entry are passed through
// as-is, which most reading systems tolerate.
var tesseractToBCP47 = map[string]string{
	"eng": "en",
	"ara": "ar",
	"fas": "fa",
	"urd": "ur",
	"heb": "he",
	"deu": "de",
	"fra": "fr",
	"spa": "es",
}

// chapterMarkers holds, per primary language, the heading words this tool
// looks for to split a book into chapters (e.g. "الفصل" = "chapter" in
// Arabic). Unlisted languages get no chapter splitting by default — the
// whole book stays one section, same as before chapter detection existed.
var chapterMarkers = map[string][]string{
	"eng": {"Chapter", "Part"},
	"ara": {"الفصل", "الباب"},
}

// blankPageInkThreshold is the fraction of non-white pixels below which a
// page is treated as blank and skipped entirely, saving an OCR call and
// keeping stray noise out of the EPUB. Measured against testdata's blank
// page (~0.5% ink from simulated scan grain/dust) vs. a real content page
// (~1.8%) — 1% sits safely between the two. Real scans vary more than a
// synthetic fixture can capture, so this is also backstopped by
// cleanup's page-level letter-density filter for pages that slip past.
const blankPageInkThreshold = 0.01

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "pdf2epub:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("pdf2epub", flag.ExitOnError)
	out := fs.String("o", "", "output EPUB path (default: input filename with .epub extension)")
	dpi := fs.Int("dpi", 300, "rasterization resolution in DPI")
	lang := fs.String("lang", "eng", "tesseract language code")
	pages := fs.String("pages", "", "page range to convert, e.g. 1-5 (default: all pages)")
	title := fs.String("title", "", "EPUB title (default: input filename)")
	author := fs.String("author", "", "EPUB author (optional)")
	doPreprocess := fs.Bool("preprocess", true, "deskew/normalize/binarize pages before OCR (helps old or poor-quality scans)")
	direction := fs.String("direction", "auto", "text direction for the EPUB: auto, ltr, or rtl")
	blankThreshold := fs.Float64("blank-threshold", blankPageInkThreshold, "ink coverage below which a page is treated as blank and skipped")
	coverPage := fs.Int("cover-page", 1, "page number to use as the EPUB cover image (0 to disable)")
	chapterMarkersFlag := fs.String("chapter-markers", "", "comma-separated heading words that start a new chapter, e.g. \"Chapter,Part\" (default: based on -lang; empty disables chapter splitting)")
	chapterPagesFlag := fs.String("chapter-pages", "", "manual chapter boundaries as \"page:title;page:title;...\" (physical PDF page numbers); overrides -chapter-markers auto-detection, for books whose headings use a font OCR can't read")
	flagErrors := fs.Bool("flag-errors", false, "write a Markdown review report of likely OCR errors alongside the EPUB (Arabic only, does not modify the text; slow — loads a language model)")
	flagErrorsScript := fs.String("flag-errors-script", "scripts/flag_arabic_errors.py", "path to the error-flagging script")
	concurrency := fs.Int("concurrency", runtime.NumCPU(), "number of pages to rasterize/preprocess/OCR in parallel")
	textInput := fs.String("text-input", "", "path to a pre-extracted text file to use instead of rasterize+OCR for the body text (e.g. from a better external OCR run); the PDF is still used for the cover image")
	textReference := fs.String("text-reference", "", "path to a pre-extracted text file used as a word-level correction reference for the OCR'd text (unlike -text-input, this does not replace OCR's paragraph structure — only clean word-for-word disagreements get corrected)")
	textReferenceScript := fs.String("text-reference-script", "scripts/correct_from_reference.py", "path to the reference-correction script")
	textChapterLinesFlag := fs.String("text-chapter-lines", "", "chapter boundaries within -text-input/-text-reference as \"line:title;line:title;...\" (1-based line numbers)")
	textEndLine := fs.Int("text-end-line", 0, "last line of -text-input/-text-reference to include (1-based, inclusive; 0 means the whole file) — use to exclude trailing back matter like photo captions or a duplicate table of contents")
	fs.Parse(args)

	if fs.NArg() != 1 {
		return fmt.Errorf("usage: pdf2epub [flags] <input.pdf>")
	}
	inPath := fs.Arg(0)
	if _, err := os.Stat(inPath); err != nil {
		return fmt.Errorf("input pdf: %w", err)
	}

	outPath := *out
	if outPath == "" {
		base := strings.TrimSuffix(filepath.Base(inPath), filepath.Ext(inPath))
		outPath = base + ".epub"
	}
	bookTitle := *title
	if bookTitle == "" {
		bookTitle = strings.TrimSuffix(filepath.Base(inPath), filepath.Ext(inPath))
	}

	firstPage, lastPage, err := parsePageRange(*pages)
	if err != nil {
		return err
	}

	// tesseract accepts multi-language values like "ara+eng"; direction and
	// EPUB metadata only care about the primary (first) language.
	primaryLang, _, _ := strings.Cut(*lang, "+")

	rtl, err := resolveDirection(*direction, primaryLang)
	if err != nil {
		return err
	}

	if *flagErrors && primaryLang != "ara" {
		return fmt.Errorf("-flag-errors currently only supports Arabic (-lang ara), got -lang %s", *lang)
	}

	ctx := context.Background()

	workDir, err := os.MkdirTemp("", "pdf2epub-*")
	if err != nil {
		return fmt.Errorf("create work dir: %w", err)
	}
	defer os.RemoveAll(workDir)

	start := time.Now()
	stepStart := start

	var coverPath string
	if *coverPage > 0 {
		coverImages, err := rasterize.PagesToImages(ctx, inPath, workDir, rasterize.Options{
			DPI:       *dpi,
			FirstPage: *coverPage,
			LastPage:  *coverPage,
		})
		if err != nil {
			return fmt.Errorf("rasterize cover page: %w", err)
		}
		coverPath = coverImages[0]
		fmt.Fprintf(os.Stderr, "rasterized cover page in %s\n", time.Since(stepStart))
	}

	markers := resolveChapterMarkers(*chapterMarkersFlag, primaryLang)

	var bookChapters []chapters.Chapter
	if *textInput != "" {
		bookChapters, err = buildChaptersFromTextInput(*textInput, *textChapterLinesFlag, *textEndLine, markers)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "loaded %s, split into %d chapter(s)\n", *textInput, len(bookChapters))
	} else {
		stepStart = time.Now()
		images, err := rasterize.PagesToImages(ctx, inPath, workDir, rasterize.Options{
			DPI:         *dpi,
			FirstPage:   firstPage,
			LastPage:    lastPage,
			Concurrency: *concurrency,
			OnProgress:  printProgress("rasterizing"),
		})
		if err != nil {
			return fmt.Errorf("rasterize: %w", err)
		}
		fmt.Fprintf(os.Stderr, "rasterized %d pages in %s\n", len(images), time.Since(stepStart))

		stepStart = time.Now()
		filterResult, err := preprocess.FilterBlank(ctx, images, workDir, preprocess.FilterOptions{
			Clean:          *doPreprocess,
			BlankThreshold: *blankThreshold,
			Concurrency:    *concurrency,
			OnProgress:     printProgress("preprocessing"),
		})
		if err != nil {
			return fmt.Errorf("preprocess: %w", err)
		}
		fmt.Fprintf(os.Stderr, "preprocessed pages, skipped %d blank pages in %s\n", filterResult.BlankCount, time.Since(stepStart))

		stepStart = time.Now()
		ocrTexts, err := ocr.ImagesToText(ctx, filterResult.Images, ocr.Options{
			Lang:        *lang,
			Concurrency: *concurrency,
			OnProgress:  printProgress("ocr"),
		})
		if err != nil {
			return fmt.Errorf("ocr: %w", err)
		}
		rawText := make([]string, len(images))
		for i, pageIdx := range filterResult.PageIndex {
			rawText[pageIdx] = ocrTexts[i]
		}
		fmt.Fprintf(os.Stderr, "ocr'd %d pages in %s\n", len(ocrTexts), time.Since(stepStart))

		stepStart = time.Now()
		cleanedPages := cleanup.Pages(rawText, cleanup.Options{})
		paragraphs := make([][]string, len(cleanedPages))
		for i, p := range cleanedPages {
			paragraphs[i] = p.Paragraphs
		}
		fmt.Fprintf(os.Stderr, "cleaned text in %s\n", time.Since(stepStart))

		chapterPages, err := parseChapterPages(*chapterPagesFlag)
		if err != nil {
			return err
		}
		if len(chapterPages) > 0 {
			startPage := firstPage
			if startPage == 0 {
				startPage = 1
			}
			bookChapters = chapters.SplitByPageNumbers(paragraphs, startPage, chapterPages)
		} else {
			bookChapters = chapters.Split(paragraphs, markers)
		}
		fmt.Fprintf(os.Stderr, "split into %d chapter(s)\n", len(bookChapters))
	}

	if *textReference != "" {
		stepStart = time.Now()
		n, err := applyReferenceCorrection(ctx, bookChapters, *textReference, *textChapterLinesFlag, *textEndLine, markers, *textReferenceScript)
		if err != nil {
			return fmt.Errorf("reference correction: %w", err)
		}
		fmt.Fprintf(os.Stderr, "corrected against %s (%d/%d chapters matched) in %s\n", *textReference, n, len(bookChapters), time.Since(stepStart))
	}

	sections := make([]epubgen.Section, len(bookChapters))
	for i, c := range bookChapters {
		sections[i] = epubgen.Section{Title: c.Title, Subtitle: c.Subtitle, Paragraphs: c.Paragraphs}
	}

	if *flagErrors {
		stepStart = time.Now()
		var flat []string
		for _, sec := range sections {
			flat = append(flat, sec.Paragraphs...)
		}
		report, err := review.Generate(ctx, *flagErrorsScript, flat, os.Stderr)
		if err != nil {
			return fmt.Errorf("flag errors: %w", err)
		}
		reviewPath := strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".review.md"
		if err := os.WriteFile(reviewPath, []byte(report), 0o644); err != nil {
			return fmt.Errorf("write review report: %w", err)
		}
		fmt.Fprintf(os.Stderr, "wrote review report %s in %s\n", reviewPath, time.Since(stepStart))
	}

	stepStart = time.Now()
	epubOpts := epubgen.Options{
		Title:     bookTitle,
		Author:    *author,
		Lang:      epubLangCode(primaryLang),
		RTL:       rtl,
		CoverPath: coverPath,
	}
	if err := epubgen.Build(sections, outPath, epubOpts); err != nil {
		return fmt.Errorf("build epub: %w", err)
	}
	fmt.Fprintf(os.Stderr, "wrote epub in %s\n", time.Since(stepStart))

	fmt.Fprintf(os.Stderr, "done: %s (%s total)\n", outPath, time.Since(start))
	return nil
}

// parsePageRange parses a "first-last" page range flag, e.g. "1-5".
// An empty string means the full document (0, 0).
func parsePageRange(s string) (first, last int, err error) {
	if s == "" {
		return 0, 0, nil
	}
	f, l, ok := strings.Cut(s, "-")
	if !ok {
		return 0, 0, fmt.Errorf("invalid -pages %q, expected format like 1-5", s)
	}
	first, err = strconv.Atoi(strings.TrimSpace(f))
	if err != nil {
		return 0, 0, fmt.Errorf("invalid -pages %q: %w", s, err)
	}
	last, err = strconv.Atoi(strings.TrimSpace(l))
	if err != nil {
		return 0, 0, fmt.Errorf("invalid -pages %q: %w", s, err)
	}
	return first, last, nil
}

// resolveDirection turns the -direction flag into an RTL bool, defaulting
// to the script direction implied by -lang when set to "auto".
func resolveDirection(direction, lang string) (bool, error) {
	switch direction {
	case "auto":
		return rtlLangs[lang], nil
	case "rtl":
		return true, nil
	case "ltr":
		return false, nil
	default:
		return false, fmt.Errorf("invalid -direction %q, want auto, ltr, or rtl", direction)
	}
}

// parseChapterPages parses the -chapter-pages flag, formatted as
// "page:title;page:title;...".
func parseChapterPages(s string) ([]chapters.PageBoundary, error) {
	if s == "" {
		return nil, nil
	}
	var boundaries []chapters.PageBoundary
	for _, entry := range strings.Split(s, ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		pageStr, title, ok := strings.Cut(entry, ":")
		if !ok {
			return nil, fmt.Errorf("invalid -chapter-pages entry %q, expected page:title", entry)
		}
		page, err := strconv.Atoi(strings.TrimSpace(pageStr))
		if err != nil {
			return nil, fmt.Errorf("invalid page number in -chapter-pages entry %q: %w", entry, err)
		}
		boundaries = append(boundaries, chapters.PageBoundary{Page: page, Title: strings.TrimSpace(title)})
	}
	return boundaries, nil
}

// buildChaptersFromTextInput loads a pre-extracted text file, truncates it
// to endLine (1-based, inclusive; 0 means the whole file), then splits it
// into chapters. If chapterLinesFlag is set, boundaries come from it
// (manual, exact); otherwise boundaries are auto-detected from markers
// (e.g. "الفصل") appearing as short lines in the text itself.
func buildChaptersFromTextInput(path, chapterLinesFlag string, endLine int, markers []string) ([]chapters.Chapter, error) {
	lines, err := plaintext.LoadLines(path)
	if err != nil {
		return nil, err
	}
	if endLine > 0 && endLine < len(lines) {
		lines = lines[:endLine]
	}
	if chapterLinesFlag != "" {
		boundaries, err := parseTextChapterLines(chapterLinesFlag)
		if err != nil {
			return nil, err
		}
		return plaintext.SplitByLineNumbers(lines, boundaries), nil
	}
	return plaintext.SplitByKeywords(lines, markers), nil
}

// applyReferenceCorrection loads a reference text file, splits it into
// chapters the same way -text-input does, and corrects bookChapters'
// paragraphs in place against the matching reference chapter (by index —
// both boundary lists are expected to describe the same chapters in the
// same order). Chapters beyond whichever list is shorter are left
// untouched rather than erroring, since a boundary-count mismatch is far
// more likely to be a chapter dropped/added on one side than something
// worth aborting the whole run over. Returns how many chapters were
// actually corrected.
func applyReferenceCorrection(ctx context.Context, bookChapters []chapters.Chapter, path, chapterLinesFlag string, endLine int, markers []string, scriptPath string) (int, error) {
	refChapters, err := buildChaptersFromTextInput(path, chapterLinesFlag, endLine, markers)
	if err != nil {
		return 0, err
	}

	n := len(bookChapters)
	if len(refChapters) < n {
		n = len(refChapters)
	}
	for i := 0; i < n; i++ {
		if len(refChapters[i].Paragraphs) == 0 {
			continue
		}
		corrected, err := refcorrect.Correct(ctx, scriptPath, bookChapters[i].Paragraphs, refChapters[i].Paragraphs[0])
		if err != nil {
			return i, fmt.Errorf("chapter %d (%s): %w", i+1, bookChapters[i].Title, err)
		}
		bookChapters[i].Paragraphs = corrected
	}
	return n, nil
}

// parseTextChapterLines parses the -text-chapter-lines flag, formatted as
// "line:title;line:title;..." (1-based line numbers into -text-input).
func parseTextChapterLines(s string) ([]plaintext.LineBoundary, error) {
	if s == "" {
		return nil, nil
	}
	var boundaries []plaintext.LineBoundary
	for _, entry := range strings.Split(s, ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		lineStr, title, ok := strings.Cut(entry, ":")
		if !ok {
			return nil, fmt.Errorf("invalid -text-chapter-lines entry %q, expected line:title", entry)
		}
		lineNum, err := strconv.Atoi(strings.TrimSpace(lineStr))
		if err != nil {
			return nil, fmt.Errorf("invalid line number in -text-chapter-lines entry %q: %w", entry, err)
		}
		boundaries = append(boundaries, plaintext.LineBoundary{Line: lineNum, Title: strings.TrimSpace(title)})
	}
	return boundaries, nil
}

// resolveChapterMarkers parses the -chapter-markers flag if set, otherwise
// falls back to chapterMarkers[lang] (nil for an unlisted language, which
// correctly disables chapter splitting).
func resolveChapterMarkers(flagVal, lang string) []string {
	if flagVal == "" {
		return chapterMarkers[lang]
	}
	parts := strings.Split(flagVal, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

// epubLangCode maps a tesseract language code to the BCP47 code EPUB
// metadata expects, passing unknown codes through unchanged.
func epubLangCode(tesseractLang string) string {
	if code, ok := tesseractToBCP47[tesseractLang]; ok {
		return code
	}
	return tesseractLang
}

// printProgress returns an OnProgress callback that redraws a single
// live-updating stderr line for the given stage, e.g.
// "ocr: 140/420 (33%)", finishing with a newline once done.
func printProgress(stage string) func(done, total int) {
	return func(done, total int) {
		pct := 100 * float64(done) / float64(total)
		fmt.Fprintf(os.Stderr, "\r%s: %d/%d (%.0f%%)", stage, done, total, pct)
		if done == total {
			fmt.Fprintln(os.Stderr)
		}
	}
}
