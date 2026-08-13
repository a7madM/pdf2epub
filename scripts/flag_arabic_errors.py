#!/usr/bin/env python3
"""Flags likely OCR errors in Arabic paragraphs for manual review.

Reads a JSON array of paragraph strings from stdin. For every word that
isn't a real Arabic dictionary word, looks up candidate corrections from a
frequency/edit-distance spell-checker and ranks them by how well they fit
the surrounding context (scored by a masked language model). Writes a
Markdown review report to stdout — it never modifies the paragraph text.

This is deliberately flag-only, not auto-correct. An earlier auto-apply
version was tested against real OCR'd text from the book this was built
for and measurably made things worse: it left real errors untouched while
"correcting" legitimate words (e.g. a modern term not in the dictionary)
into wrong ones, and mangled already-garbled words into different
nonsense rather than the intended word. Two root causes: heavy diacritic
use in the source text subtly breaks candidate/context token alignment,
and no general-purpose dictionary covers enough real vocabulary to safely
treat "not in the dictionary" as "wrong". A masked LM also judges fluency,
not facts, so it can't reliably tell a real rare proper noun from a
similarly-plausible-sounding wrong one. Surfacing suspicious words for a
human to skim sidesteps all of that; auto-applying a "fix" does not.

A second detection pass was also tried and dropped: scoring every
dictionary-valid word's contextual log-likelihood, to catch errors where a
dropped/changed letter produces a *different real word* rather than
gibberish (e.g. "اقترب", "I am drawing near", missing a letter becomes
"اقرب", "closer" — both correctly spelled, only one fits the sentence).
It worked on that one example, but on real book text it also flagged a
recurring character's proper name and a common function word as bigger
outliers than the actual error — there was no threshold that kept the
real catch without also keeping those false positives, since the false
positives scored as more extreme outliers than the genuine error did. Not
a reliable enough signal to ship.
"""
import argparse
import json
import re
import sys
import warnings
from typing import Optional

warnings.filterwarnings("ignore")

CONTEXT_RADIUS = 40  # tokens (words+punctuation+spaces) of context on each side
MAX_CANDIDATES = 8    # cap per-word candidate scoring cost
MIN_WORD_LEN = 3       # skip very short words: too many spurious flags

# \w doesn't match Arabic diacritics (tashkeel combining marks) since
# they're marks rather than letters, so a plain \w+ tokenizer chops a
# diacritized word in two right at the mark (e.g. "هادئًا"
# splits into two tokens instead of staying one word). Treat diacritics
# and tatweel as word characters too so words with tashkeel stay intact.
# Ranges: Arabic honorific signs, combining tashkeel marks, superscript
# alef, small Quranic marks, and tatweel (elongation).
ARABIC_DIACRITICS = (
    "ؐ-ؚ"
    "ً-ٟ"
    "ٰ"
    "ۖ-ۜ"
    "۟-ۨ"
    "۪-ۭ"
    "ـ"
)
WORD_CHAR = rf"[^\W\d_]|[{ARABIC_DIACRITICS}]"
TOKEN_RE = re.compile(rf"(?:{WORD_CHAR})+|[^\w\s]+|\s+", re.UNICODE)
LATIN_RE = re.compile(r"[A-Za-z]")


def is_word_token(tok: str) -> bool:
    return tok[0].isalnum() and not tok.isdigit() and not LATIN_RE.search(tok)


DIACRITIC_RE = re.compile(f"[{ARABIC_DIACRITICS}]")


def strip_diacritics(word: str) -> str:
    # the dictionary is built from undiacritized text, so a correctly
    # spelled diacritized word (e.g. "صباحًا") would otherwise look
    # unknown next to its dictionary entry ("صباحا") and get flagged as
    # a false positive. Look words up by their base letters only.
    return DIACRITIC_RE.sub("", word)


PREFIX_LETTER_RE = re.compile(r"^[وفبكل]")


def is_known(word: str, sp) -> bool:
    # Arabic attaches single-letter prepositions/conjunctions (و ف ب ك ل)
    # directly onto the following word as one token (e.g. "كمصرى" = "as
    # an Egyptian" = ك + مصرى), and the dictionary doesn't include every
    # prefixed form even when the base word is common — measured on real
    # book text, this alone was most of the false-positive flags.
    #
    # This has to stay conservative: chaining a prefix-letter strip with a
    # definite-article strip (checking the last 3+ letters of an 5-letter
    # word) coincidentally matched a real short word inside a genuinely
    # broken one during testing ("والساء", missing a letter from
    # "والسماء", stripped down to the real word "ساء" and wrongly passed
    # as known). Each stripping rule is therefore checked independently
    # against the original word only, never chained, and the definite
    # article is required to leave at least 4 letters behind.
    if word in sp:
        return True
    m = PREFIX_LETTER_RE.match(word)
    if m and word[1:] in sp:
        return True
    if word.startswith("ال") and len(word) >= 6 and word[2:] in sp:
        return True
    return False


def load_model():
    import torch
    from transformers import AutoModelForMaskedLM, AutoTokenizer

    model_name = "aubmindlab/bert-base-arabertv2"
    tok = AutoTokenizer.from_pretrained(model_name)
    model = AutoModelForMaskedLM.from_pretrained(model_name)
    model.eval()
    return tok, model, torch


def score_candidate(tok, model, torch, context_before: str, candidate: str, context_after: str) -> Optional[float]:
    text = context_before + candidate + context_after
    enc = tok(text, return_tensors="pt", truncation=True, max_length=512)
    input_ids = enc["input_ids"][0]
    cand_ids = tok(candidate, add_special_tokens=False)["input_ids"]
    n = len(cand_ids)
    if n == 0:
        return None

    start = None
    for i in range(len(input_ids) - n + 1):
        if input_ids[i : i + n].tolist() == cand_ids:
            start = i
            break
    if start is None:
        return None  # candidate tokenized differently in context; skip scoring it

    total_logprob = 0.0
    for pos in range(start, start + n):
        masked = input_ids.clone()
        masked[pos] = tok.mask_token_id
        with torch.no_grad():
            logits = model(input_ids=masked.unsqueeze(0), attention_mask=enc["attention_mask"])[0][0, pos]
        logprobs = torch.log_softmax(logits, dim=-1)
        total_logprob += logprobs[input_ids[pos]].item()
    return total_logprob / n


def flag_paragraph(para_num: int, paragraph: str, sp, tok, model, torch, entries: list):
    tokens = TOKEN_RE.findall(paragraph)
    word_positions = [i for i, t in enumerate(tokens) if is_word_token(t)]

    for idx in word_positions:
        word = tokens[idx]
        if len(word) < MIN_WORD_LEN:
            continue
        lookup_word = strip_diacritics(word)
        if is_known(lookup_word, sp):
            continue
        candidates = sp.candidates(lookup_word)
        if not candidates:
            continue
        candidates = sorted(candidates - {lookup_word, word})[:MAX_CANDIDATES]
        if not candidates:
            continue

        start = max(0, idx - CONTEXT_RADIUS)
        end = min(len(tokens), idx + CONTEXT_RADIUS)
        before = "".join(tokens[start:idx])
        after = "".join(tokens[idx + 1 : end])

        scored = []
        for cand in candidates:
            score = score_candidate(tok, model, torch, before, cand, after)
            if score is not None:
                scored.append((cand, score))
        scored.sort(key=lambda x: -x[1])

        entries.append(
            {
                "paragraph": para_num,
                "word": word,
                "context": before + f"**[{word}]**" + after,
                "suggestions": [c for c, _ in scored] or candidates,
            }
        )


def write_report(entries: list, total_paragraphs: int, out):
    out.write(f"# OCR review — {len(entries)} suspicious word(s) across {total_paragraphs} paragraph(s)\n\n")
    if not entries:
        out.write("No suspicious words found.\n")
        return
    out.write(
        "Suggestions are ranked by how well they fit the surrounding context, "
        "but are **not applied** — verify against the source scan before changing anything. "
        "Rare real names/terms not in the dictionary will show up here too; that's expected.\n\n"
    )
    for e in entries:
        out.write(f"## Paragraph {e['paragraph']}: {e['word']}\n\n")
        out.write(f"> {e['context']}\n\n")
        out.write(f"Suggestions: {', '.join(e['suggestions'])}\n\n")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.parse_args()

    from spellchecker import SpellChecker

    paragraphs = json.load(sys.stdin)

    print("loading Arabic dictionary and language model...", file=sys.stderr)
    sp = SpellChecker(language="ar")
    tok, model, torch = load_model()

    entries = []
    total = len(paragraphs)
    for i, para in enumerate(paragraphs):
        print(f"scanning paragraph {i + 1}/{total}...", file=sys.stderr, end="\r")
        flag_paragraph(i + 1, para, sp, tok, model, torch, entries)
    print(file=sys.stderr)

    write_report(entries, total, sys.stdout)


if __name__ == "__main__":
    main()
