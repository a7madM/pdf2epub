# pdf2epub

![pdf2epub](.github/social-preview.png)

Converts a scanned (image-only) PDF into a reflowable EPUB that renders
properly on Kindle, by rasterizing each page, running OCR, cleaning up the
extracted text, and assembling the result into an EPUB.

Handles old/poor-quality scans (deskewing, blank-page skipping, OCR-noise
filtering), right-to-left languages like Arabic, chapter splitting, and a
cover image out of the box.

## How it works

Each stage is its own package under `internal/`, run in this order:

1. **`rasterize`** — renders each PDF page to a PNG via `pdftoppm`. The page
   range is split into chunks and rendered by several `pdftoppm` processes
   in parallel (page numbering in the output is absolute, so chunks can't
   collide).
2. **`preprocess`** — deskews each page (ImageMagick `convert`) and measures
   its ink coverage to detect near-blank pages, which are excluded before
   OCR ever sees them. Runs as a concurrent worker pool, one page at a time.
3. **`ocr`** — runs `tesseract` over the surviving pages, also concurrently.
   This is normally the slowest stage per page, so it's the one that
   benefits most from `-concurrency`.
4. **`cleanup`** — turns raw OCR text into paragraphs: rejoins words
   hyphenated across a line break, merges wrapped lines using blank lines
   as paragraph breaks, strips running headers/footers (lines repeated
   across most pages), and drops pages/paragraphs that look like OCR noise
   rather than real text.
5. **`chapters`** — splits the cleaned paragraphs into EPUB sections, either
   by detecting heading words (`-chapter-markers`) or from an explicit
   page-number list you supply (`-chapter-pages`).
6. **`review`** *(optional, `-flag-errors`)* — shells out to a Python script
   that flags likely-wrong words for manual review; never touches the text.
7. **`epubgen`** — assembles the sections (plus cover image, language,
   text direction) into the final `.epub` via `go-epub`.

Steps 1-5 (rasterize through chapters) can be replaced wholesale by
**`plaintext`** — see [Using a pre-extracted text file](#using-a-pre-extracted-text-file)
below — if you already have better-quality text than tesseract can produce
for a given book.

The `rasterize`/`preprocess`/`ocr` stages all report progress through a
small shared `internal/progress` helper, which is what drives the
live-updating `stage: N/M (X%)` lines you see while it runs — each of
those three stages processes pages with a bounded worker pool sized by
`-concurrency`, rather than one page at a time.

## Prerequisites

- Go 1.25+
- [Poppler](https://poppler.freedesktop.org/) (for `pdftoppm`)
- [ImageMagick](https://imagemagick.org/) (for the `convert` CLI, used to
  deskew pages and detect blank ones)
- [Tesseract OCR](https://github.com/tesseract-ocr/tesseract) with the
  language data you need (English, `eng`, is required at minimum)

On macOS:

```sh
brew install poppler imagemagick tesseract
```

Check all three are on your `PATH`:

```sh
pdftoppm -v
convert -version
tesseract --version
```

If you need OCR for a language other than English — Arabic, for example —
install its Tesseract language pack too:

```sh
brew install tesseract-lang   # provides additional tessdata files
tesseract --list-langs        # confirm `ara` (or your language) is listed
```

`-flag-errors` (optional, Arabic only — see below) additionally needs
Python 3 with `torch`, `transformers`, `arabert`, and `pyspellchecker`:

```sh
python3 -m pip install --user torch transformers arabert pyspellchecker
```

The first run downloads the `aubmindlab/bert-base-arabertv2` model
(~250MB) and caches it; subsequent runs are fast.

## 1. Build

From the repo root:

```sh
go build -o pdf2epub ./cmd/pdf2epub
```

This produces a `pdf2epub` binary in the current directory.

## 2. Convert a scanned PDF

```sh
./pdf2epub -title "My Book" -author "Author Name" -o mybook.epub input.pdf
```

Rasterizing, preprocessing, and OCR all run pages in parallel across CPU
cores by default, with a live-updating progress line for each stage:

```
rasterizing: 420/420 (100%)
rasterized 420 pages in 1m32s
preprocessing: 420/420 (100%)
preprocessed pages, skipped 14 blank pages in 2m41s
ocr: 406/406 (100%)
ocr'd 406 pages in 1m58s
cleaned text in 4ms
split into 16 chapter(s)
wrote epub in 21ms
done: mybook.epub (6m32s total)
```

Measured on a real 420-page book: concurrency took a 40-page test range from
1m43s down to 29s (~3.6x) — see `-concurrency` below to tune it.

### Flags

| Flag                | Default        | Description                                            |
|----------------------|-----------------|----------------------------------------------------------|
| `-o`                 | `<input>.epub`  | Output EPUB path                                        |
| `-title`             | input filename  | EPUB title                                               |
| `-author`            | *(none)*        | EPUB author                                               |
| `-dpi`               | `300`           | Page rasterization resolution; higher = better OCR accuracy, slower |
| `-lang`               | `eng`           | Tesseract language code (must be installed, see above)  |
| `-pages`              | *(all pages)*   | Page range to convert, e.g. `1-5` — useful for testing on a subset of a large book |
| `-direction`          | `auto`          | Text direction for the EPUB: `auto` (inferred from `-lang`), `ltr`, or `rtl` |
| `-preprocess`         | `true`          | Deskew pages before OCR; disable with `-preprocess=false` to A/B against raw scans |
| `-blank-threshold`    | `0.01`          | Ink coverage (fraction of non-white pixels) below which a page is treated as blank and skipped |
| `-cover-page`         | `1`             | Page number to use as the EPUB cover image (`0` to disable) |
| `-chapter-markers`    | *(based on `-lang`)* | Comma-separated heading words that start a new chapter, e.g. `"Chapter,Part"`. Defaults to sensible words for `eng`/`ara`; empty string disables auto chapter-splitting |
| `-chapter-pages`      | *(none)*        | Manual chapter boundaries as `"page:title;page:title;..."` (physical PDF page numbers). Overrides `-chapter-markers` — use this when headings use a font OCR can't read (see below) |
| `-flag-errors`        | `false`         | Write a Markdown review report of likely-wrong words alongside the EPUB (Arabic only; does not modify the text; slow, loads a language model) |
| `-flag-errors-script` | `scripts/flag_arabic_errors.py` | Path to the error-flagging script |
| `-concurrency`        | number of CPU cores | Pages to rasterize/preprocess/OCR in parallel. Lower this on a shared machine, or set to `1` to fall back to the old fully-sequential behavior |
| `-text-input`         | *(none)*        | Path to a pre-extracted text file to use instead of rasterize+OCR for the body text — see [Using a pre-extracted text file](#using-a-pre-extracted-text-file) |
| `-text-reference`     | *(none)*        | Path to a pre-extracted text file used as a word-level correction reference for the OCR'd text — see [Correcting OCR against a reference text](#correcting-ocr-against-a-reference-text). Unlike `-text-input`, OCR's paragraph structure is always kept |
| `-text-reference-script` | `scripts/correct_from_reference.py` | Path to the reference-correction script |
| `-text-chapter-lines` | *(none)*        | Chapter boundaries within `-text-input`/`-text-reference` as `"line:title;line:title;..."` (1-based line numbers) |
| `-text-end-line`      | *(whole file)*  | Last line of `-text-input`/`-text-reference` to include (1-based, inclusive) — excludes trailing back matter like photo captions or a duplicate table of contents |

### Arabic and other right-to-left languages

```sh
./pdf2epub -lang ara -title "كتابي" -o mybook.epub input.pdf
```

`-lang ara` (or `fas`, `urd`, `heb`, ...) automatically sets the EPUB's
reading direction to right-to-left — no extra flag needed. Override with
`-direction ltr`/`-direction rtl` if auto-detection guesses wrong.

### Old or poor-quality scans

The pipeline already deskews pages and drops near-blank ones by default.
If a book has unusual page layouts (e.g. very sparse text), watch the
skipped-page count in the progress output — if it looks wrong, tune
`-blank-threshold` (lower = more aggressive skipping) or compare output
with `-preprocess=false`.

Note: `-preprocess` currently only deskews — more aggressive measures
(denoising, binarization/thresholding) were tried and dropped because they
measurably *hurt* OCR accuracy on modern tesseract (see the comment on
`preprocess.Clean`). If your scan needs more than deskewing, that's the
place to experiment, validating any change with a before/after OCR
comparison rather than assuming it helps.

### Cover image

By default, page 1 is rasterized and set as the EPUB cover. If the actual
cover/title page is elsewhere (e.g. after some blank leaves), point at it
directly:

```sh
./pdf2epub -cover-page 5 -o mybook.epub input.pdf
```

### Chapters

Two ways to split the book into chapters, both producing a real navigable
EPUB table of contents:

**Automatic (`-chapter-markers`)**: works when chapter headings are in the
same font as body text — the tool looks for paragraphs that start with a
marker word (default depends on `-lang`: `"Chapter,Part"` for English,
`"الفصل,الباب"` for Arabic) and are short enough to plausibly be a heading.

**Manual (`-chapter-pages`)**: needed when chapter headings use a
decorative/stylized font. This is common enough to design around — OCR can
fail *completely* on a stylized heading while reading the body text on the
same page perfectly, so no amount of text-marker tuning helps if the
marker word never appears in the recognized text at all. Transcribe each
chapter's actual page number and title (e.g. from the book's own table of
contents, which is usually normal typeset text and OCRs fine even when
chapter headings don't) and pass them directly:

```sh
./pdf2epub -lang ara -chapter-pages "9:ابن النيل;29:سنوات الخدمة;65:حرب فلسطين" -o mybook.epub input.pdf
```

Page numbers are physical PDF page numbers, not the book's own printed
page numbers — these can differ (unnumbered front matter, inserted photo
plates, etc.), so check against the actual PDF page, not the printed
footer.

### Using a pre-extracted text file

If you already have better OCR text for a book than tesseract produces —
from a different engine, a paid service, whatever — `-text-input` skips
rasterize/preprocess/OCR/cleanup/chapter-detection entirely and uses that
text as the body content instead. The PDF is still used for the cover
image (`-cover-page`), and `-lang`/`-direction` still control EPUB
metadata (right-to-left, language code).

```sh
./pdf2epub -lang ara -cover-page 5 \
  -text-input better-ocr-output.txt \
  -text-chapter-lines "75:ابن النيل;613:سنوات الخدمة" \
  -text-end-line 10527 \
  -o mybook.epub input.pdf
```

Two things to know before relying on this:

- **No paragraph structure is reconstructed.** A pre-extracted text file
  typically has no blank lines marking paragraph breaks — it's one line
  per original printed line, with no signal distinguishing "new
  paragraph" from "word-wrap continuation" (line length was tried as a
  substitute signal and rejected: the two didn't differ enough to trust).
  Each chapter becomes a single flowing block of text rather than
  fine-grained paragraphs. Safer than guessing wrong, but less visually
  broken up than the OCR pipeline's output.
- **`-text-chapter-lines` boundaries are line numbers into the file you
  pass, and go stale the moment that file changes** — even a re-export
  that only reformats whitespace can shift every line number after the
  edit. Re-locate boundaries against the *current* file before trusting
  them; nothing checks this for you, and a stale boundary silently
  produces the wrong split rather than an error.

Noise filtering here works differently than the OCR pipeline's, since
there's no per-page structure to strip repeated headers/footers from: any
line where Arabic letters make up less than half its characters is
dropped, which catches non-Arabic scanner watermark text and stray
fragments from misread decorative elements/page numbers, without needing
to know what those artifacts say in advance.

### Correcting OCR against a reference text

`-text-reference` is the safer sibling of `-text-input`: instead of
replacing OCR'd content, it uses a second text source to fix individual
words the OCR got wrong, while always keeping OCR's own paragraph
structure (chapter-opening highlight bullets, paragraph breaks, etc.)
exactly as OCR produced it.

```sh
./pdf2epub -lang ara -chapter-pages "9:ابن النيل" \
  -text-reference better-ocr-output.txt \
  -text-chapter-lines "75:ابن النيل" \
  -o mybook.epub input.pdf
```

Each OCR paragraph is aligned against the reference text using
word-level sequence matching, scoped to small (≤3 word) disagreements —
a paragraph present in one source but not the other (like this book's
chapter-opening bullets, which an earlier version of this tool wrongly
merged into flowing prose when the reference text fully replaced OCR's
output instead of just correcting it) is never touched. Reuses
`-text-chapter-lines` and `-text-end-line` to segment the reference the
same way `-text-input` does; the two boundary lists are expected to
describe the same chapters in the same order — chapters beyond whichever
list is shorter are left uncorrected rather than erroring.

Once alignment identifies a corresponding OCR/reference word pair, the
reference text is treated as the source of truth: any disagreement, not
just close OCR-garbled variants, gets corrected. This favors trusting the
reference over caution, so a reference-side typo or extraction error at
an aligned position will overwrite otherwise-correct OCR text. Spot-check
a chapter or two after using this before trusting the whole book to it.

### Error review

For Arabic, `-flag-errors` scans the cleaned text for words that aren't in
an Arabic dictionary, ranks candidate corrections by how well they fit the
surrounding context (using a masked language model), and writes a
`<output>.review.md` report — but **never modifies the EPUB's text**.

```sh
./pdf2epub -lang ara -flag-errors -o mybook.epub input.pdf
```

This is deliberately flag-only. An auto-correcting version was tried and
measurably made real text worse (see `scripts/flag_arabic_errors.py`'s
module docstring for what went wrong and why) — a masked LM judges
fluency, not facts, so it can't reliably tell a real rare word or proper
noun from a similarly-plausible wrong one. Expect real false positives too
(uncommon-but-correct words, foreign names) — treat the report as a list
of places worth a look, not a list of confirmed errors.

Only catches words that fail a dictionary lookup — Arabic attaches
prepositions/conjunctions (و ف ب ك ل) directly onto the next word as one
token, so the lookup also tries stripping one of those (and the definite
article) before giving up, which measurably cut false positives on real
text. What it *can't* catch: a dropped or changed letter that happens to
turn one real word into a different real word (e.g. "اقترب", "I am
drawing near", missing a letter becomes "اقرب", "closer" — both correctly
spelled). A second pass that scored every word's contextual fit to catch
exactly that was tried and dropped — on real book text it flagged a
recurring character's own name as a bigger outlier than the actual error,
with no threshold that kept one without the other. Documented in the
script rather than shipped.

### Example: try it on just the first 5 pages first

Since OCR is the slowest stage, it's worth validating on a small page range
before converting an entire book:

```sh
./pdf2epub -pages 1-5 -o preview.epub input.pdf
```

Open `preview.epub` (e.g. with Apple Books, calibre, or Kindle Previewer) and
check the text quality before running the full conversion.

## 3. Get it onto your Kindle

Either:

- Email the `.epub` file to your `@kindle.com` address (Amazon auto-converts
  EPUB on delivery), or
- Use [calibre](https://calibre-ebook.com/) to convert/transfer it directly,
  or
- Copy it over USB if your Kindle model accepts EPUB directly.

## Known limitations

- Paragraphs that span a page break are not rejoined across pages.
- Embedded images/diagrams in the source PDF (other than the cover) are not
  carried into the EPUB, only OCR'd text.
- Header/footer stripping is heuristic (based on repeated first/last lines
  across pages) and may need tuning for unusual page layouts.
- A repeated non-text artifact that OCR misreads *inconsistently* (e.g. a
  scanner watermark OCR'd in the wrong language) can slip past both the
  header/footer stripper (needs an exact repeated match) and the noise
  filter (the misread text can still look lexically plausible). If you see
  the same kind of garbage recurring across many pages, that's likely why —
  worth checking whether `-lang` covers every script actually present on
  the page, since forcing a single language forces misreads of anything
  outside it.
- Automatic chapter detection (`-chapter-markers`) can't find headings OCR
  can't read in the first place — decorative/stylized chapter-opener fonts
  are common enough in real books that this isn't an edge case. Use
  `-chapter-pages` for those.
- When a manually-specified chapter's heading paragraph was itself OCR'd as
  garbage (same decorative-font problem), that garbled line still shows up
  as a stray body paragraph under the correct `<h1>` title — harmless but
  redundant; not currently auto-stripped.
- `-flag-errors` is Arabic-only and flag-only (see above) — it doesn't
  modify text, and it has a real false-positive rate on uncommon words and
  proper nouns.
- `-text-input` has no paragraph reconstruction and stale line numbers
  fail silently (see [Using a pre-extracted text file](#using-a-pre-extracted-text-file));
  its noise filter also can't fix genuinely degraded source text — a badly
  garbled page in the input stays garbled, it's just no longer full of
  scanner-watermark noise on top of that.

## Development

Run the test suite (includes integration tests that shell out to the real
`pdftoppm`/`tesseract` binaries against the fixtures in `testdata/`, plus
one that loads the real Arabic dictionary + language model):

```sh
go test ./...
```

`internal/review`'s test loads the AraBERT model like `-flag-errors` does,
so it's slower than the rest (~a few seconds once the model is cached,
longer on a cold cache). Skip it with `go test -short ./...`.

Two synthetic "scanned" PDF fixtures live in `testdata/` for exercising the
pipeline without needing a real scan (both image-only, no embedded text
layer):

- `sample_scanned.pdf` — 3-page English fixture with a repeated
  header/footer and no page-spanning paragraphs.
- `sample_scanned_arabic.pdf` — 3-page Arabic fixture (correctly shaped
  RTL text) with a blank middle page and simulated scan grain/noise, for
  exercising blank-page detection and RTL output.

Drop a real scanned PDF anywhere in the repo root to test against it
locally — `.gitignore` keeps anything there out of version control except
the `testdata/` fixtures, since a real book is neither a fixture nor
something to commit.
