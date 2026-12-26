# ADR-448: Hyphens inside ligatures, and the font of kana and Hangul

- **Date:** 2026-12-26
- **Status:** Proposed (the owner reviews it). Amends ADR-269 and ADR-270.

## Decision

- **Hyphenation.** When a soft hyphen or a dictionary's point falls inside a ligature (`of-fice`, one glyph for ffi), the two parts of the word are shaped again, and undone at the next width. Only a word that ends a line there pays; every other text is still shaped once.
- **Fallback fonts.** In text of another language, kana say Japanese, Bopomofo Traditional Chinese and Hangul Korean: a family of that region goes first if it has half of the characters and lacks fewer than say so. Han characters alone say nothing.
- **Bold.** One rule on every system: from 600, when the font has nothing from 600.

## Why

- Blink shapes both sides of such a break again, and breaks at the same places in the test's paragraphs.
- Chromium on Linux asks fontconfig for one character in the page's language, so the order of the configuration decides. Tela has no such order to follow, and the text says more: Japanese with a Chinese name in it stays in its Japanese font, and Chinese with one の stays in a Chinese one.
- Tela's bold rule is Chromium's on Windows, for `@font-face` and for fallback on Linux; only a family named on Linux differs there.

## What it changes

`Layout.BreakLines` may shape. Paragraphs of mixed Chinese and Japanese without a language may change font.
