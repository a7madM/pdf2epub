// Package cleanup turns raw per-page OCR text into readable paragraphs:
// stripping repeated running headers/footers, dehyphenating words split
// across a line wrap, and joining wrapped lines back into paragraphs.
package cleanup

import (
	"regexp"
	"strings"
	"unicode"
)

// Options controls cleanup behavior.
type Options struct {
	// HeaderFooterThreshold is the minimum fraction of pages a line must
	// repeat on (as the page's first or last line) to be treated as a
	// running header/footer and stripped. Default defaultHeaderFooterThreshold.
	HeaderFooterThreshold float64
}

// Page holds the cleaned paragraphs extracted from one OCR'd page.
type Page struct {
	Paragraphs []string
}

// \d only matches ASCII digits; old Arabic (and Persian/Urdu) books commonly
// number pages with Eastern Arabic-Indic numerals (٠-٩, U+0660-0669) instead,
// so page-number footers like "- ١ -" need to normalize the same way
// Western ones do.
var digitsRe = regexp.MustCompile(`[\d\x{0660}-\x{0669}]+`)

// arabicDigitReplacer maps Eastern Arabic-Indic digits (٠-٩, U+0660-0669)
// and Extended Arabic-Indic/Persian digits (۰-۹, U+06F0-06F9) to Western
// digits in the final paragraph text — not just for header/footer
// comparison like digitsRe above, but in the actual output, so numbers
// read consistently regardless of which digit style the source used. This
// also matters when the output is later checked word-for-word against a
// reference text (see internal/refcorrect): "١٩٤٩" and "1949" are the same
// number but different tokens, and would otherwise never align.
var arabicDigitReplacer = strings.NewReplacer(
	"٠", "0", "١", "1", "٢", "2", "٣", "3", "٤", "4",
	"٥", "5", "٦", "6", "٧", "7", "٨", "8", "٩", "9",
	"۰", "0", "۱", "1", "۲", "2", "۳", "3", "۴", "4",
	"۵", "5", "۶", "6", "۷", "7", "۸", "8", "۹", "9",
)

// Pages cleans raw OCR text for every page.
//
// Known v1 limitation: paragraphs that span a page break are not rejoined
// across pages, since each page is cleaned independently.
func Pages(rawPages []string, opts Options) []Page {
	threshold := opts.HeaderFooterThreshold
	if threshold <= 0 {
		threshold = defaultHeaderFooterThreshold
	}

	pageLines := make([][]string, len(rawPages))
	for i, raw := range rawPages {
		pageLines[i] = trimmedLines(raw)
	}

	header, footer := detectRunningLines(pageLines, threshold)

	pages := make([]Page, len(pageLines))
	for i, lines := range pageLines {
		paras := filterNoise(joinParagraphs(lines, header, footer))
		if letterDensity(paras) < minPageLetterDensity {
			// Almost certainly not a real content page: e.g. a blank or
			// illustration-only page whose paper grain/dust OCR
			// hallucinated into digit/symbol noise. Individual fragments
			// can look plausible enough to survive filterNoise, but the
			// page as a whole won't read as real prose. Drop the whole
			// page rather than keep cherry-picked garbage.
			paras = nil
		}
		for j, p := range paras {
			paras[j] = arabicDigitReplacer.Replace(p)
		}
		pages[i] = Page{Paragraphs: paras}
	}
	return pages
}

// trimmedLines splits raw OCR text into lines, trimming each one but
// preserving blank lines since they mark paragraph boundaries.
func trimmedLines(raw string) []string {
	split := strings.Split(raw, "\n")
	lines := make([]string, len(split))
	for i, l := range split {
		lines[i] = strings.TrimSpace(l)
	}
	return lines
}

// minPagesForHeaderFooterDetection is the minimum sample size before a
// repeated first/last line is trusted as a running header/footer. Below
// this, "repeats on every page" is statistically meaningless (with 1 page,
// literally any first/last line trivially "repeats" 100% of the time) and
// would wrongly strip real content.
const minPagesForHeaderFooterDetection = 3

// minRepeatsForMerge is the minimum number of exact-match occurrences a
// candidate header/footer line must have before it's eligible to be
// fuzzy-merged with another candidate (see mergeSimilarityThreshold).
// This is the key safety gate: a coincidental one-off similarity between
// two unrelated real sentences (found in testing - two hand-written
// sentences scored 0.47 character similarity to each other, higher than
// two real OCR'd watermark variants scored against each other) never
// gets a chance to be compared at all, because real prose essentially
// never repeats byte-for-byte 3+ times across different pages by
// coincidence - only a genuine repeating element (a header, footer, or a
// watermark misread inconsistently by OCR) does. Fuzzy matching only
// runs on candidates that already cleared this bar on their own.
const minRepeatsForMerge = 3

// mergeSimilarityThreshold is the minimum character-level similarity
// (see similarity) for two already-qualified (see minRepeatsForMerge)
// candidates, or a candidate pattern and an arbitrary page's first/last
// line, to be treated as the same underlying line. Calibrated against a
// real scanner/converter watermark that tesseract, run with an
// Arabic-only language model, misread differently across pages (no Latin
// alphabet available to match Latin source text against): its real OCR
// variants scored 0.45-0.71 similarity to each other, while real
// unrelated body-text lines compared against the detected pattern scored
// 0.10-0.19 - comfortable margin below 0.4 either way.
const mergeSimilarityThreshold = 0.4

// defaultHeaderFooterThreshold is lower than a naive single-exact-match
// design would need, because by the time a pattern reaches this check it
// has already passed the minRepeatsForMerge gate per variant - a much
// stronger signal than raw frequency alone. Calibrated against the real
// watermark above: its two dominant OCR variants combined for ~40% of
// sampled pages, well under a naive 60% bar despite being unambiguous,
// systemic noise.
const defaultHeaderFooterThreshold = 0.3

// detectRunningLines finds a normalized first-line and last-line pattern
// that repeats across most pages, indicating a running header/footer.
func detectRunningLines(pageLines [][]string, threshold float64) (header, footer string) {
	var headerLines, footerLines []string
	for _, lines := range pageLines {
		first, ok1 := firstNonBlank(lines)
		last, ok2 := lastNonBlank(lines)
		if !ok1 || !ok2 {
			continue
		}
		headerLines = append(headerLines, normalize(first))
		footerLines = append(footerLines, normalize(last))
	}
	total := len(headerLines)
	if total < minPagesForHeaderFooterDetection {
		return "", ""
	}
	return detectPattern(headerLines, total, threshold), detectPattern(footerLines, total, threshold)
}

// patternGroup tracks a set of exact-match candidates merged together as
// OCR variants of the same underlying repeated line.
type patternGroup struct {
	representative string // most frequent member seen so far
	repCount       int
	total          int // combined count across all merged variants
}

// detectPattern finds a normalized line that, alone or combined with
// near-identical OCR variants of itself (see minRepeatsForMerge and
// mergeSimilarityThreshold), repeats across at least threshold fraction
// of pages.
func detectPattern(lines []string, total int, threshold float64) string {
	exact := map[string]int{}
	for _, l := range lines {
		if l != "" {
			exact[l]++
		}
	}

	var groups []patternGroup
	for text, count := range exact {
		if count < minRepeatsForMerge {
			continue
		}
		merged := false
		for i := range groups {
			if similarity(text, groups[i].representative) >= mergeSimilarityThreshold {
				groups[i].total += count
				if count > groups[i].repCount {
					groups[i].representative = text
					groups[i].repCount = count
				}
				merged = true
				break
			}
		}
		if !merged {
			groups = append(groups, patternGroup{representative: text, repCount: count, total: count})
		}
	}

	var best string
	var bestTotal int
	for _, g := range groups {
		if float64(g.total)/float64(total) >= threshold && g.total > bestTotal {
			best = g.representative
			bestTotal = g.total
		}
	}
	return best
}

func firstNonBlank(lines []string) (string, bool) {
	for _, l := range lines {
		if l != "" {
			return l, true
		}
	}
	return "", false
}

func lastNonBlank(lines []string) (string, bool) {
	for i := len(lines) - 1; i >= 0; i-- {
		if lines[i] != "" {
			return lines[i], true
		}
	}
	return "", false
}

// normalize collapses whitespace and replaces digit runs with "#" so that
// e.g. "- 1 -" and "- 2 -" compare equal.
func normalize(line string) string {
	line = strings.Join(strings.Fields(line), " ")
	return digitsRe.ReplaceAllString(line, "#")
}

// levenshtein computes the edit distance between two rune slices.
func levenshtein(a, b []rune) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	curr := make([]int, len(b)+1)
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			curr[j] = min3(del, ins, sub)
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}

func min3(a, b, c int) int {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}

// similarity reports character-level similarity between two strings as a
// ratio in [0, 1] (1 = identical), based on Levenshtein edit distance
// normalized by the longer string's length.
func similarity(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	maxLen := len(ra)
	if len(rb) > maxLen {
		maxLen = len(rb)
	}
	if maxLen == 0 {
		return 1
	}
	return 1 - float64(levenshtein(ra, rb))/float64(maxLen)
}

// joinParagraphs merges wrapped lines into paragraphs using blank lines as
// paragraph boundaries, dehyphenating words split across a line wrap, and
// dropping the page's first/last line if it fuzzy-matches a detected
// running header/footer pattern.
//
// The fuzzy check (see mergeSimilarityThreshold) is deliberately scoped
// to only the page's first and last non-blank line - a running
// header/footer can only ever appear there by definition, and restricting
// the check to those two lines (instead of every line on the page) keeps
// the false-positive surface small: real body text is never a candidate,
// no matter how much it might coincidentally resemble the pattern.
func joinParagraphs(lines []string, header, footer string) []string {
	var paragraphs []string
	var buf strings.Builder

	flush := func() {
		if buf.Len() > 0 {
			paragraphs = append(paragraphs, buf.String())
			buf.Reset()
		}
	}

	firstIdx, lastIdx := -1, -1
	for i, l := range lines {
		if l != "" {
			if firstIdx == -1 {
				firstIdx = i
			}
			lastIdx = i
		}
	}

	for i, line := range lines {
		if line == "" {
			flush()
			continue
		}
		if i == firstIdx || i == lastIdx {
			// Check both detected patterns against both boundary
			// positions, not strictly header-vs-first/footer-vs-last:
			// the same repeated noise line can land in either position
			// depending on how OCR's reading order handles a given
			// page's layout (found in practice - a scanner watermark
			// landed as the first line on most pages but the last line
			// on a minority of them). A real book title header and a
			// real page-number footer are similar enough to each other
			// in that only meaningfully similar strings match anyway.
			n := normalize(line)
			if (header != "" && similarity(n, header) >= mergeSimilarityThreshold) ||
				(footer != "" && similarity(n, footer) >= mergeSimilarityThreshold) {
				continue
			}
		}

		if buf.Len() == 0 {
			buf.WriteString(line)
			continue
		}

		prev := buf.String()
		if endsHyphenated(prev) && startsLowercase(line) {
			buf.Reset()
			buf.WriteString(strings.TrimSuffix(prev, "-"))
			buf.WriteString(line)
		} else {
			buf.WriteString(" ")
			buf.WriteString(line)
		}
	}
	flush()

	return paragraphs
}

// endsHyphenated reports whether s ends in a single hyphen preceded by a
// letter, i.e. a word wrapped across the line break rather than an em-dash
// or a genuine hyphenated compound at end of sentence.
func endsHyphenated(s string) bool {
	r := []rune(s)
	if len(r) < 2 {
		return false
	}
	last := r[len(r)-1]
	prev := r[len(r)-2]
	return last == '-' && unicode.IsLetter(prev)
}

func startsLowercase(s string) bool {
	r := []rune(s)
	if len(r) == 0 {
		return false
	}
	return unicode.IsLower(r[0])
}

// filterNoise drops paragraphs that are almost certainly OCR garbage rather
// than real content, e.g. a stray symbol or two picked up off a mostly
// blank or illustration-only page. The bar is deliberately low (2 letters)
// so real short content (a one-word heading, a page divider) survives.
func filterNoise(paragraphs []string) []string {
	var out []string
	for _, p := range paragraphs {
		if !isNoise(p) {
			out = append(out, p)
		}
	}
	return out
}

func isNoise(s string) bool {
	letters := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
			if letters >= 2 {
				return false
			}
		}
	}
	return true
}

// minPageLetterDensity is the minimum fraction of non-space characters
// that must be letters for a page's OCR output to be trusted at all. Real
// prose runs 90%+; a page whose OCR is mostly digits/symbols (typical of
// noise hallucinated from a blank or illustration-only page) falls well
// short.
const minPageLetterDensity = 0.5

// letterDensity reports the fraction of non-space characters across all of
// a page's paragraphs that are letters. A page with no paragraphs at all
// reports 1 (not noisy, just empty) rather than 0, since emptiness isn't
// what this check is guarding against.
func letterDensity(paragraphs []string) float64 {
	var letters, total int
	for _, p := range paragraphs {
		for _, r := range p {
			if unicode.IsSpace(r) {
				continue
			}
			total++
			if unicode.IsLetter(r) {
				letters++
			}
		}
	}
	if total == 0 {
		return 1
	}
	return float64(letters) / float64(total)
}
