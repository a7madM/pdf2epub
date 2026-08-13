#!/usr/bin/env python3
"""Corrects OCR paragraph text using a pre-extracted reference text as a
word-level cross-check - not a wholesale replacement.

Reads a JSON object from stdin: {"paragraphs": [...], "reference": "..."}.
Writes a JSON array of corrected paragraphs to stdout, same length and
order as the input paragraphs.

Paragraphs are processed in order against a sliding window of the
reference text, advancing a cursor as each paragraph is matched, rather
than aligning against the whole reference every time. Two problems found
by testing against this book's real OCR output drove that design:

  - Structural noise anywhere in a paragraph (a stray OCR-misread
    watermark line with no reference counterpart, or this book's
    chapter-opening highlight bullets - which an earlier version of this
    tool wrongly merged when the reference text fully replaced OCR output
    instead of just correcting it) must not throw off correction for any
    other paragraph, which per-paragraph (rather than whole-chapter)
    alignment handles.
  - Per-paragraph alignment against the *whole* reference text still fails
    whenever a mismatched word is near a paragraph's start: with nothing
    before it to anchor on, SequenceMatcher lumps all the unrelated
    preceding reference text into one giant replace block instead of a
    clean one-word swap. A cursor-tracked window (widened after
    consecutive non-matching paragraphs, since we don't know how many
    reference-side words were skipped) limits how much unrelated text a
    paragraph can see.

A structural problem remains even with windowing: difflib.SequenceMatcher
diffs by exact token equality, so a "replace" block spans from wherever it
starts through to the next confirmed anchor match, even when only one word
within that span is the actual correction target. To recover that: for a
short (<=MAX_REPLACE_LEN) OCR-side replace segment, pair its words against
the reference segment from both ends (tail first, closest to the next
anchor - then head, closest to the previous one) and correct word-by-word.

Policy: wherever this alignment identifies a corresponding OCR/reference
word pair and they differ, the reference text is treated as the source of
truth and its wording is used - not just for close OCR-garbled variants,
any disagreement at an aligned position. This trades some precision for
trusting the reference more; the safety net is entirely structural (only
short, per-paragraph, windowed, position-anchored blocks are ever touched,
and the tool never inserts reference-only content that has no
corresponding OCR word), not a similarity check on individual words.
"""
import json
import sys

MAX_REPLACE_LEN = 3
# how far past a paragraph's own word count the search window extends,
# to tolerate the OCR and reference drifting out of sync over many
# paragraphs (dropped/extra words upstream) without the window becoming
# so wide that unrelated text starts getting matched again
WINDOW_SLACK = 30
LOOKBACK = 5


def align_replace_block(ocr_seg, ref_seg):
    """Corrects individual words within a short (already length-capped by
    the caller) OCR replace segment, by pairing it word-for-word against
    ref_seg from both ends.

    The two sides of a replace block are rarely both exactly the
    correction target: usually one has extra content the other doesn't -
    unrelated reference text sitting in the same gap before the real
    correspondence (there was no further anchor match to bound it
    tightly), or OCR-only trailing punctuation the reference extraction
    dropped. Substitution is decided per word pair, not as an all-or-
    nothing block: e.g. for ocr_seg ["والساء", "."] matched against a
    much longer ref_seg starting ["والسماء", "فتلك", ...], the first pair
    is the real correspondence and the second isn't - "." has no
    counterpart in the reference at all, and must be left alone rather
    than either blocking the first word's correction or getting
    overwritten with unrelated reference text.

    Any word pair that disagrees is corrected unconditionally (the
    reference is the source of truth on a mismatch); returns a corrected
    copy of ocr_seg, or None if every paired word already agreed (i.e.
    nothing to change).
    """
    k = min(len(ocr_seg), len(ref_seg))
    if k == 0:
        return None

    for ocr_slice, ref_slice in (
        (slice(len(ocr_seg) - k, None), slice(len(ref_seg) - k, None)),  # tail: closest to the next anchor
        (slice(0, k), slice(0, k)),  # head: closest to the previous anchor
    ):
        result = list(ocr_seg)
        changed = False
        for o_idx, r_idx in zip(range(len(ocr_seg))[ocr_slice], range(len(ref_seg))[ref_slice]):
            if ocr_seg[o_idx] != ref_seg[r_idx]:
                result[o_idx] = ref_seg[r_idx]
                changed = True
        if changed:
            return result
    return None


def correct_paragraph(words, ref_words):
    import difflib

    if not words:
        return words, 0

    sm = difflib.SequenceMatcher(a=words, b=ref_words, autojunk=False)
    out = []
    last_j = 0
    for tag, i1, i2, j1, j2 in sm.get_opcodes():
        if tag == "equal":
            out.extend(words[i1:i2])
            last_j = max(last_j, j2)
            continue

        ocr_seg = words[i1:i2]
        ref_seg = ref_words[j1:j2]

        if tag == "replace" and 1 <= len(ocr_seg) <= MAX_REPLACE_LEN:
            fixed = align_replace_block(ocr_seg, ref_seg)
            if fixed is not None:
                out.extend(fixed)
                last_j = max(last_j, j2)
                continue

        out.extend(ocr_seg)
        # no confident correspondence - don't advance the cursor on the
        # strength of a block we're not even using
    return out, last_j


def correct(paragraphs, reference):
    ref_words = reference.split()
    cursor = 0
    stall = 0  # consecutive paragraphs with no confident match
    corrected = []
    for p in paragraphs:
        words = p.split()
        if not words:
            corrected.append(p)
            continue

        # a paragraph with no reference counterpart at all correctly never
        # advances the cursor, but that means the *next* real paragraph's
        # window would still start from a stale cursor position too far
        # behind its actual content. Widen the window each time a
        # paragraph fails to match anything, so the search net grows
        # until it reaches real content again; reset on the next match.
        slack = WINDOW_SLACK * (1 + stall)
        window_start = max(0, cursor - LOOKBACK)
        window_end = min(len(ref_words), cursor + len(words) + slack)
        window = ref_words[window_start:window_end]

        fixed_words, last_j = correct_paragraph(words, window)
        corrected.append(" ".join(fixed_words))

        # a wide (post-stall) window can make SequenceMatcher latch onto a
        # spurious match on a common short word far into the window,
        # overshooting the cursor way past this paragraph's real end and
        # corrupting every paragraph after it. Search wide to find a
        # match, but only ever trust advancing the cursor by roughly this
        # paragraph's own length - the *unwidened* slack, not however far
        # the actual search window extended.
        last_j = min(last_j, len(words) + WINDOW_SLACK)

        if last_j > 0:
            cursor = window_start + last_j
            stall = 0
        else:
            stall += 1
    return corrected


def main():
    payload = json.load(sys.stdin)
    result = correct(payload["paragraphs"], payload["reference"])
    json.dump(result, sys.stdout, ensure_ascii=False)


if __name__ == "__main__":
    main()
