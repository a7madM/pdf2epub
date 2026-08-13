// Package plaintext loads a pre-extracted text file (e.g. from an OCR
// engine run outside this tool) as an alternative to rasterize+ocr, for
// when a better extraction already exists than tesseract can produce.
//
// Unlike tesseract's per-page output, a plain text dump like this
// typically carries no blank-line paragraph markers — it's one line per
// original printed line, with no signal distinguishing "new paragraph"
// from "word-wrapped continuation". There's no reliable way to
// reconstruct paragraph boundaries from that (line length was tried as a
// proxy and rejected: word-wrapped continuation lines and genuine
// paragraph-ending lines didn't differ enough to trust). So each chapter
// becomes a single flowing block of text rather than fine-grained
// paragraphs — safe, if less visually broken up than the OCR pipeline's
// output.
package plaintext

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"
	"unicode"

	"github.com/a7madM/pdf2epub/internal/chapters"
)

// LoadLines reads a text file and returns its lines, without trailing
// newlines.
func LoadLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	var lines []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return lines, nil
}

// arabicLetterRe matches core Arabic-script letters (not digits or
// combining diacritics), used to judge whether a line is genuine Arabic
// prose versus noise.
var arabicLetterRe = regexp.MustCompile(`[\x{0621}-\x{064A}\x{066E}-\x{06D3}]`)

// minArabicRatio is the minimum fraction of non-space characters in a
// line that must be Arabic letters for it to be kept. This catches two
// things this text source is prone to: scanner watermark text picked up
// in English ("Converted by Tiff Combine..."), and stray fragments from
// misread decorative elements or page-number artifacts (e.g. "cteer",
// "AV", lone Latin/digit runs) — both are overwhelmingly non-Arabic-letter
// text, while every real line of this Arabic book's prose is dominated by
// Arabic letters.
const minArabicRatio = 0.5

// IsNoiseLine reports whether line looks like scanner/OCR noise rather
// than real Arabic prose.
func IsNoiseLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return true
	}

	arabicLetters := len(arabicLetterRe.FindAllString(trimmed, -1))
	nonSpace := 0
	for _, r := range trimmed {
		if !unicode.IsSpace(r) {
			nonSpace++
		}
	}
	if nonSpace == 0 {
		return true
	}
	return float64(arabicLetters)/float64(nonSpace) < minArabicRatio
}

// Clean drops noise lines (see IsNoiseLine) and trims the rest.
func Clean(lines []string) []string {
	var out []string
	for _, l := range lines {
		if IsNoiseLine(l) {
			continue
		}
		out = append(out, strings.TrimSpace(l))
	}
	return out
}

// LineBoundary marks a manually-supplied chapter start: line Line (1-based,
// into the *original* uncleaned line slice) begins a chapter titled Title.
type LineBoundary struct {
	Line  int
	Title string
}

// SplitByLineNumbers groups lines into chapters using explicit 1-based
// line-number boundaries into the original (pre-Clean) line slice, noise
// filtering each chapter's lines and joining what's left into a single
// flowing paragraph per chapter.
//
// If boundaries is empty, the whole (cleaned) text becomes one untitled
// chapter.
func SplitByLineNumbers(lines []string, boundaries []LineBoundary) []chapters.Chapter {
	if len(boundaries) == 0 {
		return []chapters.Chapter{{Paragraphs: joinCleaned(lines)}}
	}

	var result []chapters.Chapter
	for i, b := range boundaries {
		start := b.Line - 1 // to 0-based
		if start < 0 {
			start = 0
		}
		end := len(lines)
		if i+1 < len(boundaries) {
			end = boundaries[i+1].Line - 1
		}
		if start >= len(lines) {
			continue
		}
		if end > len(lines) {
			end = len(lines)
		}
		result = append(result, chapters.Chapter{
			Title:      b.Title,
			Paragraphs: joinCleaned(lines[start:end]),
		})
	}

	if boundaries[0].Line > 1 {
		front := chapters.Chapter{Paragraphs: joinCleaned(lines[:boundaries[0].Line-1])}
		if len(front.Paragraphs) > 0 {
			result = append([]chapters.Chapter{front}, result...)
		}
	}

	return result
}

// maxHeadingWords caps how long a line can be and still be treated as a
// chapter heading, mirroring chapters.maxHeadingWords — a line that merely
// starts with a marker word (e.g. "الفصل الأول من حياته كان...") isn't
// mistaken for a heading just because it's a short line by coincidence.
const maxHeadingWords = 8

// SplitByKeywords automatically finds chapter boundaries in lines by
// looking for short lines that start with one of markers (e.g. "الفصل"),
// then delegates to SplitByLineNumbers with those boundaries.
//
// Unlike SplitByLineNumbers, this needs no manual page-by-page
// transcription — it trusts the extracted text's own chapter headings
// verbatim. That trust is exactly why this exists as a separate,
// opt-in path rather than the default: it's only safe when the line
// source didn't fabricate, drop, or garble marker words, which is a much
// better bet for verbatim reference text than for tesseract's own OCR.
func SplitByKeywords(lines []string, markers []string) []chapters.Chapter {
	var boundaries []LineBoundary
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || len(strings.Fields(trimmed)) > maxHeadingWords {
			continue
		}
		for _, m := range markers {
			if m != "" && strings.HasPrefix(trimmed, m) {
				boundaries = append(boundaries, LineBoundary{Line: i + 1, Title: trimmed})
				break
			}
		}
	}
	result := SplitByLineNumbers(lines, boundaries)
	for i := range result {
		extractHeading(&result[i])
	}
	return result
}

// extractHeading pulls the marker line out of c's body paragraphs -- unlike
// SplitByLineNumbers' general (manual-boundary) contract, a keyword-detected
// boundary's Title is always the verbatim text of Paragraphs[0], so leaving
// it in place would duplicate it right below the heading it already became.
// If the next paragraph is also short enough to plausibly be a heading, it's
// promoted to Subtitle so it renders prominently instead of at body-text
// size.
func extractHeading(c *chapters.Chapter) {
	if c.Title == "" || len(c.Paragraphs) == 0 || c.Paragraphs[0] != c.Title {
		return
	}
	c.Paragraphs = c.Paragraphs[1:]
	if len(c.Paragraphs) > 0 && len(strings.Fields(c.Paragraphs[0])) <= maxHeadingWords {
		c.Subtitle = c.Paragraphs[0]
		c.Paragraphs = c.Paragraphs[1:]
	}
}

// joinCleaned splits lines into paragraphs at blank-line boundaries,
// filters noise out of each paragraph's lines, and joins what survives in
// each group into one flowing line. A source with no blank lines produces
// a single paragraph, same as before blank lines were treated specially;
// a curated source with blank lines between paragraphs (e.g. -text-input
// text hand-edited to mark paragraph and heading-bullet breaks) produces
// one paragraph per group instead of flattening the whole chapter.
func joinCleaned(lines []string) []string {
	var paragraphs []string
	var current []string

	flush := func() {
		if cleaned := Clean(current); len(cleaned) > 0 {
			paragraphs = append(paragraphs, strings.Join(cleaned, " "))
		}
		current = nil
	}

	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			flush()
			continue
		}
		current = append(current, l)
	}
	flush()

	return paragraphs
}
