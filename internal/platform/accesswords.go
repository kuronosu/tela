package platform

import (
	"unicode"

	"github.com/go-text/typesetting/segmenter"
)

// AccessWord is a word of a text, or another run of characters without
// white space, in code points.
type AccessWord struct {
	Start, End int
	// Word is false for a run without a letter or a digit: punctuation,
	// symbols, emoji.
	Word bool
}

// AccessWords returns the words of text in order (contract v23, ADR-376),
// for the text an AT moves through by words: those of UAX #29, as Ctrl+arrow
// moves in Tela's own text fields ("can't" and "3.14" are one word, each
// ideograph is), and what is left between them but the white space, each
// run whole. It is safe to call on any goroutine. A bridge passes the whole
// text it gives the AT, since a word may go on from one node to the next.
//
//   - AT-SPI: ATK's words are those with Word set; a word segment goes on to
//     the start of the next one.
//   - UIA: TextUnit_Word starts at every AccessWord and takes the spaces
//     after it, as in Word and Edge.
//   - NSAccessibility has no request for words: VoiceOver finds them.
func AccessWords(text []rune) []AccessWord {
	if len(text) == 0 {
		return nil
	}
	var out []AccessWord
	at := 0
	rest := func(end int) { // the runs in [at, end), without words of their own
		for at < end {
			if unicode.IsSpace(text[at]) {
				at++
				continue
			}
			w := AccessWord{Start: at}
			for ; at < end && !unicode.IsSpace(text[at]); at++ {
				w.Word = w.Word || unicode.IsLetter(text[at]) || unicode.IsNumber(text[at])
			}
			w.End = at
			out = append(out, w)
		}
	}
	var seg segmenter.Segmenter
	seg.Init(text)
	EachWord(&seg, text, func(start, end int) {
		rest(start)
		out = append(out, AccessWord{Start: start, End: end, Word: true})
		at = end
	})
	rest(len(text))
	return out
}

// EachWord calls f with the UAX #29 words of runes (segments that start
// with a letter or a digit), in order, from seg, a Segmenter initialized
// with runes. Package text marks the words of a paragraph with it.
//
// go-text's WordIterator (at e49e2bd) never reports a word that starts
// where the previous reported word ends: after returning a word it moves
// to the next boundary without checking whether the segment it skips is a
// word, so in "日本語" (one word per ideograph) it reports 日 and 語 but not
// 本. Every word it skips that way directly follows a reported one, so
// each is recovered by segmenting a window of the text from the reported
// word's end.
func EachWord(seg *segmenter.Segmenter, runes []rune, f func(start, end int)) {
	wit := seg.WordIterator()
	for wit.Next() {
		w := wit.Word()
		e := w.Offset + len(w.Text)
		f(w.Offset, e)
		if e < len(runes) && (unicode.IsLetter(runes[e]) || unicode.IsNumber(runes[e])) {
			if e2 := firstWordEnd(runes, e); e2 > e {
				f(e, e2)
			}
		}
	}
}

// firstWordEnd returns the end of the word that starts at rune b (b if no
// word starts there), segmenting a window that grows until the end is far
// enough from its edge for the UAX #29 rules (which look two characters
// ahead) to be unaffected by it.
func firstWordEnd(runes []rune, b int) int {
	var seg segmenter.Segmenter
	for win := 32; ; win *= 2 {
		end := min(b+win, len(runes))
		seg.Init(runes[b:end])
		it := seg.WordIterator()
		if !it.Next() || it.Word().Offset != 0 {
			return b
		}
		e := b + len(it.Word().Text)
		if end == len(runes) || e < end-2 {
			return e
		}
	}
}
