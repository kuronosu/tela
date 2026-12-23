// asciiPairBreaks is ported from Chromium's Blink
// (third_party/blink/renderer/platform/text/character_property_data_generator.cc):
//
// Copyright 2016 The Chromium Authors
// Use of this source code is governed by a BSD-style license that can be
// found in the LICENSE file (see THIRD_PARTY.md).

package text

import "strings"

// asciiBreaks replaces the soft wrap opportunities of UAX #14 with
// Chromium's where it does not follow it, as measured by
// TestChromiumBreaks: there is always one after a run of white space,
// whatever comes next ("a !"), one between a hyphen and a digit only after
// a letter or a digit ("2026-12-23", not " -1"), and between two other
// printable ASCII characters a table decides, so "https://" and "and/or"
// stay together. runes is the text and segs its boundaries (segmentText).
func asciiBreaks(runes []rune, segs []uint8) {
	for i := 1; i < len(runes); i++ {
		last, r := runes[i-1], runes[i]
		if segs[i]&segMandatory != 0 || lineSpace(r) {
			continue
		}
		soft := false
		switch {
		case lineSpace(last):
			soft = true
		case last < '!' || last > 0x7F || r < '!' || r > 0x7F:
			continue
		case last == '-' && '0' <= r && r <= '9':
			// Not when the hyphen can be a minus sign.
			soft = i > 1 && asciiAlnum(runes[i-2])
		default:
			soft = asciiPairBreaks(last, r)
		}
		if soft {
			segs[i] |= segSoft
		} else {
			segs[i] &^= segSoft
		}
	}
}

// asciiPairBreaks reports whether a line can break between two characters
// from "!" to U+007F: before an opening bracket and after "-" and "?", but
// not in every pair (Blink's LineBreakData::FillAscii).
func asciiPairBreaks(last, r rune) bool {
	switch {
	case asciiAlnum(last) || strings.ContainsRune("$'(/<@[^_`{\x7f", last):
		return false
	case strings.ContainsRune("!),./:;?]}", r):
		return false
	case last == '-':
		return r != '$'
	case last == '?':
		return r != '"' && r != '\''
	}
	return strings.ContainsRune("(<[{", r)
}

func asciiAlnum(r rune) bool {
	return '0' <= r && r <= '9' || 'A' <= r && r <= 'Z' || 'a' <= r && r <= 'z'
}

// lineSpace reports the white space after which Blink breaks lines.
func lineSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' }
