// Portions of this file are ported from Chromium's Blink
// (third_party/blink/renderer/core/layout/inline/score_line_breaker.cc,
// paragraph_line_breaker.cc, line_break_candidate.cc and the hyphenation
// candidates of line_breaker.cc):
//
// Copyright 2023 The Chromium Authors
// Use of this source code is governed by a BSD-style license that can be
// found in the LICENSE file (see THIRD_PARTY.md).

package text

import (
	"math"
	"sort"
	"unicode/utf16"
)

// This file holds text-wrap-style (ParagraphStyle.WrapStyle): balanced and
// pretty lines, as Blink chooses them. Both start from the greedy lines
// that BreakLines computed and only move line breaks, reusing the shaping,
// the clusters and the break opportunities (nothing is shaped again but a word
// cut inside a ligature, cut.go); the lines are then built, truncated and aligned in the full width like
// greedy ones. The intrinsic widths never go through here.
//
// Balance (Blink's LineBreakStrategy::Balance) tries two algorithms:
//
//  1. The score line breaker (ScoreLineBreaker::BalanceBreakPoints), a
//     Knuth-Plass-style search after Android's Minikin: over the break
//     opportunities of the lines up to the first forced break (or the
//     first LineClamp lines), it minimizes the sum of the squared free
//     space of every line, the last one included, plus a line penalty
//     (four times the width times the font size, none when justified) and
//     an orphan penalty of 10000 on the last opportunity. It gives up
//     with more than 6 lines (kMaxLinesForBalance), fewer than 3 break
//     opportunities, preserved tabs, negative inline edges, or a result
//     with a different number of lines than greedy breaking. Only the
//     first part of a paragraph with forced breaks is balanced: Blink
//     starts balancing only at the start of the block.
//  2. Else, bisection of the available width
//     (ParagraphLineBreaker::AttemptParagraphBalancing), unless the
//     paragraph has a forced break: greedy breaking at the available width
//     must give 2 to 6 lines (or LineClamp lines, which then bound what is
//     balanced), and a rough estimate of the number of lines (characters
//     over the advance of a space) at most 12; the narrowest width, to
//     1 px in LayoutUnits (1/64 px), between 80% of the mean line width and
//     the available width at which greedy breaking still gives that many
//     lines breaks every line.
//
// Neither applies when a line overflows or ends in an emergency break
// (overflow-wrap): Blink's line breaker disables both on an overflowing
// line and on the second pass that breaks inside words.
//
// Pretty (ScoreLineBreaker::OptimalBreakPoints) uses the same search on the
// last 4 lines of every part of the paragraph (the lines up to a forced
// break or the end), when the last line has a single word and less than a
// third of the width; its last line has no free-space score.
//
// Cost: nothing for other paragraphs (BreakLines checks WrapStyle). For a
// balanced or pretty one, one pass over the clusters of the lines it
// chooses again, a search over their break opportunities that the line
// width bounds, and, when bisecting, about 8 greedy breakings of the
// paragraph (which bisection limits to 6 lines). perf: the trials could
// stop at the line limit instead of breaking the whole paragraph.
//
// Blink lays out in device pixels with the zoom set to the display scale
// and divides its scores by the zoom, so its choices do not depend on the
// scale; this file works in logical px at zoom 1 and is the same at every
// scale. Fusion safety (ADR-041): every product is rounded explicitly.

const (
	// balanceMaxLines is Blink's kMaxLinesForBalance: longer paragraphs
	// wrap greedily.
	balanceMaxLines = 6
	// prettyMaxLines is Blink's kMaxLinesForOptimal: text-wrap: pretty
	// chooses the breaks of the last lines of a paragraph only.
	prettyMaxLines = 4
	// scoreOverfull is the score of a line that does not fit (Blink's
	// kScoreOverfull).
	scoreOverfull = float32(1e12)
	// orphanPenalty is added to the last break opportunity, to keep a
	// word alone on the last line (Blink's kOrphansPenalty at zoom 1).
	orphanPenalty = float32(10000)
	// lastLinePenalty multiplies the penalty of the break before the last
	// line when the last line has no width score (Blink's
	// kLastLinePenaltyMultiplier).
	lastLinePenalty = float32(4)
)

// wrapCand is a break candidate (Blink's LineBreakCandidate): a line can
// end before rune r. Positions are from the start of the lines being
// broken: noBreak is where the next line starts (after the white space
// that hangs or is removed at the break), ifBreak where this line's
// content ends if it breaks here (before that white space; its hyphen
// included). penalty is added to the score of a line that ends here; hy
// reports a line that ends with a hyphen (after a soft hyphen or at a
// hyphenation point).
type wrapCand struct {
	r                int32
	noBreak, ifBreak float32
	penalty          float32
	hy               bool
}

// applyWrapStyle chooses the line breaks of text-wrap: balance and pretty
// over the greedy lines in l.lines, broken at maxW; tabs holds the tab
// advances of those lines (see breakLines).
func (l *Layout) applyWrapStyle(maxW float32, tabs []float32) {
	if !l.para.WhiteSpace.wraps() || math.IsInf(float64(maxW), 1) || len(l.lines) < 2 {
		return
	}
	switch l.para.WrapStyle {
	case TextWrapBalance:
		l.balance(maxW, tabs)
	case TextWrapPretty:
		l.pretty(maxW)
	}
}

// advFunc returns the advance of each cluster for line widths: tab
// advances from tabs, the clusters' own otherwise.
func (l *Layout) advFunc(tabs []float32) func(i int32) float32 {
	return func(i int32) float32 {
		if tabs != nil && l.clusters[i].flags&cfTab != 0 {
			return tabs[i]
		}
		return l.clusters[i].adv
	}
}

// overflows reports whether one of the lines [la, lb) of l.lines is
// wider than w (content without a break opportunity that does not fit) or
// ends in an emergency break (overflow-wrap). Blink's paragraph-level
// breakers handle neither: an overflowing line, and the second pass of
// LineBreaker::RetryAfterOverflow that breaks inside words, disable both.
func (l *Layout) overflows(la, lb int, w float32, adv func(int32) float32) bool {
	for li := la; li < lb; li++ {
		ln := &l.lines[li]
		if l.overflowing(ln.c0, ln.c1, ln.reason, ln.hyphen >= 0, w, adv) {
			return true
		}
	}
	return false
}

// overflowing reports whether the line [c0, c1) broken at width w ends in
// an emergency break or is wider than w, its hyphen included when hy is
// set (see overflows).
func (l *Layout) overflowing(c0, c1 int32, reason BreakReason, hy bool, w float32, adv func(int32) float32) bool {
	if reason == BreakEmergency {
		return true
	}
	lw, _, _ := l.lineWidth(c0, c1, reason, w, adv)
	if hy {
		lw += l.hyphenFor(l.hyphenStyle(c0, c1)).width
	}
	return lw > w+fitEpsilon
}

// scoreDisabled reports what keeps Blink's score line breaker away from a
// whole paragraph: preserved tabs (InlineItemsBuilder disables it) and
// inline edges of negative width (break positions must not decrease).
func (l *Layout) scoreDisabled() bool {
	for i := range l.clusters {
		if l.clusters[i].flags&cfTab != 0 {
			return true
		}
	}
	for _, e := range l.ext {
		if e < 0 {
			return true
		}
	}
	return false
}

// hasForcedBreak reports a forced break anywhere in the paragraph, which
// keeps Blink from bisecting its width.
func (l *Layout) hasForcedBreak() bool {
	for i := range l.clusters {
		if l.clusters[i].flags&(cfMustBefore|cfNewline) != 0 {
			return true
		}
	}
	return false
}

// balance implements text-wrap: balance (see the top of the file).
func (l *Layout) balance(maxW float32, tabs []float32) {
	adv := l.advFunc(tabs)
	clamp := l.para.LineClamp
	// The lines the score line breaker balances: up to the first forced
	// break or the clamp, whichever comes first.
	m := 0
	for m < len(l.lines) {
		m++
		if l.lines[m-1].reason == BreakForced || (clamp > 0 && m == clamp) {
			break
		}
	}
	if m > 1 && m <= balanceMaxLines && !l.scoreDisabled() && !l.overflows(0, m, maxW, adv) {
		ends := l.lineEnds()
		l.uncut(0)
		ok := l.scoreBreaks(ends, 0, m, maxW, true)
		l.setLines(ends)
		if ok {
			return
		}
	}

	// Bisection of the available width.
	if l.hasForcedBreak() || !(maxW > 0) {
		return
	}
	num, stopAt := 0, int32(len(l.text.runes))
	if clamp > 0 && clamp <= balanceMaxLines {
		if clamp == 1 {
			return
		}
		num = min(clamp, len(l.lines))
		if len(l.lines) > clamp {
			stopAt = l.startRune(l.lines[clamp].c0)
		}
	} else {
		// Because this is an estimate, it may be twice the limit.
		if l.estimateLines(maxW) > 2*balanceMaxLines || len(l.lines) > balanceMaxLines {
			return
		}
		num = len(l.lines)
	}
	if num <= 1 || l.overflows(0, num, maxW, adv) {
		return
	}
	greedy := l.lineEnds()
	w, ok := l.bisectWidth(maxW, num, stopAt, adv)
	if !ok {
		l.setLines(greedy)
		return
	}
	l.uncut(0)
	l.lines = l.lines[:0]
	l.breakLines(w, false, boxOwn, tabs, func(c0, c1 int32, reason BreakReason, hy bool) {
		l.lines = append(l.lines, l.newLine(c0, c1, reason, hy))
	})
}

// pretty implements text-wrap: pretty (see the top of the file).
func (l *Layout) pretty(maxW float32) {
	if l.scoreDisabled() {
		return
	}
	adv := l.advFunc(nil) // no tabs: scoreDisabled
	clamp := l.para.LineClamp
	var parts [][2]int // the lines to choose again
	for s := 0; s < len(l.lines); {
		e := s + 1 // the part [s, e): up to a forced break or the end
		for e < len(l.lines) && l.lines[e-1].reason != BreakForced {
			e++
		}
		end := e
		if clamp > 0 && end > clamp {
			// Blink ends the part at the clamp; the lines after it are
			// hidden.
			end = clamp
		}
		if start := max(s, end-prettyMaxLines); end-start > 1 && !l.overflows(s, end, maxW, adv) && l.prettyWorth(start, end, maxW) {
			parts = append(parts, [2]int{start, end})
		}
		if end < e {
			break
		}
		s = e
	}
	if len(parts) == 0 {
		return
	}
	ends := l.lineEnds()
	l.uncut(0)
	for _, p := range parts {
		l.scoreBreaks(ends, p[0], p[1], maxW, false)
	}
	l.setLines(ends)
}

// prettyWorth reports whether the lines [start, end) are worth
// prettifying (Blink's ShouldOptimize): the last one is short
// (prettyLastLine), or the two before it both end with a hyphen.
func (l *Layout) prettyWorth(start, end int, maxW float32) bool {
	if l.prettyLastLine(end-1, maxW) {
		return true
	}
	return end-start >= 3 && l.lines[end-2].hyphen >= 0 && l.lines[end-3].hyphen >= 0
}

// prettyLastLine reports whether line li is worth prettifying (Blink's
// ShouldOptimize): it holds less than a third of the width and has no
// break opportunity inside.
func (l *Layout) prettyLastLine(li int, maxW float32) bool {
	ln := &l.lines[li]
	w, trail, hang := l.lineWidth(ln.c0, ln.c1, ln.reason, maxW, l.advFunc(nil))
	if layoutUnitsCeil(float32(w+hang)) >= layoutUnitsFloor(maxW)/3 {
		return false
	}
	for i := ln.c0 + 1; i < trail; i++ {
		if l.clusters[i].flags&cfSoftBefore != 0 {
			return false
		}
	}
	return true
}

// layoutUnitsFloor and layoutUnitsCeil convert px to Blink's LayoutUnits
// (1/64 px), rounding down and up.
func layoutUnitsFloor(v float32) int64 { return int64(math.Floor(float64(v) * 64)) }
func layoutUnitsCeil(v float32) int64  { return int64(math.Ceil(float64(v) * 64)) }

// scoreBreaks chooses the breaks of the lines [la, lb), whose ends are in
// ends, by scores (Blink's ScoreLineBreaker::Optimize) and replaces them there,
// when the result has as many lines. No cluster may be cut. balanced selects text-wrap: balance (the last
// line is scored like the others) over pretty.
func (l *Layout) scoreBreaks(lines []lineEnd, la, lb int, maxW float32, balanced bool) bool {
	start := int32(0)
	if la > 0 {
		start = lines[la-1].r
	}
	cands := l.wrapCandidates(start, lines[lb-1].r)
	// The sentinels at both ends and at least 3 break opportunities.
	if len(cands) < 5 {
		return false
	}
	// Minikin's hyphen penalty (computePenalties, Blink's
	// SetupParameters): twice the width times the font size, half that
	// when justified.
	wfs := float32(maxW * l.sinfo[0].size)
	hyphenPenalty := float32(wfs * 2)
	if l.para.Align == AlignJustify {
		hyphenPenalty = float32(wfs / 2)
	}
	for i := range cands {
		if cands[i].hy {
			cands[i].penalty += hyphenPenalty
		}
	}
	// The orphan penalty goes to the last opportunity and to the
	// hyphenated ones before it, up to one that is not.
	for i := len(cands) - 2; i >= 0; i-- {
		cands[i].penalty += orphanPenalty
		if !cands[i].hy {
			break
		}
	}
	ends := l.scoreLines(cands, maxW, balanced)
	if len(ends) != lb-la {
		return false
	}
	for k, ci := range ends[:len(ends)-1] { // the last end stays
		lines[la+k] = lineEnd{cands[ci].r, BreakSoft, cands[ci].hy}
	}
	return true
}

// wrapCandidates returns the break candidates of the lines from rune r0 to
// rune r1 (Blink's LineBreakCandidateContext): a sentinel at their start,
// every soft wrap opportunity inside them, and their end. One inside a cluster
// (cut.go) is at the x of the cluster's start. Like Blink's, an
// opportunity before white space that hangs at a break (after an inline
// box) is the one after that white space. Line widths follow lineWidth:
// the advances without the white space that hangs at the break, plus every
// inline edge on the line. The greedy lines end at soft opportunities:
// emergency breaks keep balancing away (overflows).
func (l *Layout) wrapCandidates(r0, r1 int32) []wrapCand {
	cl := l.clusters
	c0 := int32(sort.Search(len(cl), func(i int) bool { return cl[i].r1 > r0 }))
	c1 := int32(sort.Search(len(cl), func(i int) bool { return cl[i].r1 > r1 }))
	// Prefix sums of the advances and of the inline edges from c0.
	n := c1 - c0
	adv := make([]float32, n+1)
	ext := make([]float32, n+1)
	for i := c0; i < c1; i++ {
		adv[i-c0+1] = adv[i-c0] + cl[i].adv
		ext[i-c0+1] = ext[i-c0] + l.extAt(i)
	}
	cand := func(at, prev int32) wrapCand {
		t := at
		for t > prev && (l.hangable(cl[t-1].flags) || cl[t-1].flags&cfTag != 0) {
			t--
		}
		for t < at && cl[t].flags&cfTag != 0 {
			t++ // trailing placeholders alone hang nothing (lineWidth)
		}
		e := ext[at-c0]
		return wrapCand{r: l.startRune(at), noBreak: adv[at-c0] + e, ifBreak: adv[t-c0] + e}
	}
	cands := []wrapCand{{r: r0}}
	// hyphenated adds a candidate before rune r, of cluster k, whose line ends
	// with a hyphen.
	hyphenated := func(k, r int32, style uint16) {
		x := adv[k-c0] + ext[k-c0]
		cands = append(cands, wrapCand{r: r, noBreak: x, ifBreak: x + l.hyphenFor(style).width, hy: true})
	}
	// inside adds the opportunities inside cluster i.
	inside := func(i int32) {
		if cl[i].flags&cfSoftInside == 0 {
			return
		}
		for r := max(cl[i].r0, r0) + 1; r < cl[i].r1; r++ {
			if !l.softInside(i, r) {
				continue
			}
			if l.text.runes[r-1] == softHyphen {
				hyphenated(i, r, cl[i].style)
			} else {
				x := adv[i-c0] + ext[i-c0]
				cands = append(cands, wrapCand{r: r, noBreak: x, ifBreak: x})
			}
		}
	}
	// points adds the hyphenation points of the word [ws, end) (hyphens:
	// auto; Blink's LineBreaker::AppendCandidates), each a candidate whose
	// line ends with a hyphen. White space and placeholders at its ends
	// are not part of it (hyphenWord). Unlike the greedy breaker
	// (lastWord, Blink's ShouldHyphenate), AppendCandidates hyphenates the
	// paragraph's last word too, and Chromium's balanced and pretty lines
	// break it (TestChromiumHyphens, auto-balance-last-word).
	points := func(ws, end int32) {
		we := end
		for we > ws && outsideWord(cl[we-1].flags) {
			we--
		}
		for ws < we && outsideWord(cl[ws].flags) {
			ws++
		}
		if !l.hyphenates || we <= ws || cl[we-1].r1-cl[ws].r0 < hyphenMinWord {
			return
		}
		for _, p := range l.hyphenPoints(max(cl[ws].r0, r0), ws, we) {
			if p.in > 0 {
				hyphenated(p.c, p.in, cl[p.c].style)
			} else {
				hyphenated(p.c, cl[p.c].r0, l.hyphenStyle(ws, p.c))
			}
		}
	}
	// soft marks a candidate after a soft hyphen: its line ends with a
	// hyphen.
	soft := func(c wrapCand, at int32) wrapCand {
		if l.softHyphenBefore(at) {
			c.ifBreak += l.hyphenFor(l.hyphenStyle(c0, at)).width
			c.hy = true
		}
		return c
	}
	prev := c0
	if c0 < c1 {
		inside(c0)
	}
	for i := c0 + 1; i < c1; i++ {
		if cl[i].flags&cfSoftBefore == 0 {
			inside(i)
			continue
		}
		points(prev, i)
		at := i
		for at < c1 && l.hangable(cl[at].flags) {
			at++ // Blink's AppendTrailingSpaces
		}
		if at == c1 {
			break // the end of the lines is the last candidate
		}
		cands = append(cands, soft(cand(at, prev), at))
		prev, i = at, at // an opportunity at the end of the white space is this one
		inside(at)
	}
	if prev < c1 {
		points(prev, c1)
	}
	last := cand(c1, prev)
	last.r = r1
	return append(cands, last)
}

// scoreLines is Blink's ScoreLineBreaker::ComputeScores and
// ComputeBreakPoints at zoom 1, for lines of width maxW (no text-indent,
// no exclusions): it returns the indices of the candidates that end the
// lines of the best score. Float operations are those of Blink, in
// float32, including its pruning (best_hope, active), which decides ties.
func (l *Layout) scoreLines(c []wrapCand, maxW float32, balanced bool) []int {
	justified := l.para.Align == AlignJustify
	// Minikin's computePenalties: the hyphen penalty is twice the width
	// times the font size (half when justified) and the line penalty
	// twice that (none when justified).
	var linePenalty float32
	if !justified {
		wfs := float32(maxW * l.sinfo[0].size)
		linePenalty = float32(float32(wfs*2) * 2)
	}
	fit := maxW + fitEpsilon // Blink's AvailableWidthToFit
	type lineScore struct {
		score      float32
		prev, line int
	}
	scores := make([]lineScore, 1, len(c))
	active := 0
	for end := 1; end < len(c); end++ {
		ec := &c[end]
		last := end == len(c)-1
		best, bestPrev := float32(math.MaxFloat32), 0
		startEdge := ec.ifBreak - fit
		var hope float32
		for start := active; start < end; start++ {
			ss := scores[start].score
			if ss+hope >= best {
				continue
			}
			delta := c[start].noBreak - startEdge
			var width, extra float32
			switch {
			case (last || !justified) && delta < 0:
				width = scoreOverfull
			case last && !balanced:
				extra = float32(lastLinePenalty * c[start].penalty)
			case delta < 0:
				width = scoreOverfull
			default:
				width = float32(delta * delta)
			}
			if delta < 0 {
				active = start + 1
			} else {
				hope = width
			}
			if s := ss + width + extra; s <= best {
				best, bestPrev = s, start
			}
		}
		scores = append(scores, lineScore{best + ec.penalty + linePenalty, bestPrev, scores[bestPrev].line + 1})
	}
	n := scores[len(scores)-1].line
	ends := make([]int, n)
	for i, k := len(c)-1, n-1; i > 0 && k >= 0; i, k = scores[i].prev, k-1 {
		ends[k] = i
	}
	return ends
}

// estimateLines is Blink's EstimateNumLines: the number of lines the text
// would take with every character as wide as a space of the block's font
// (0 when that font has no space).
func (l *Layout) estimateLines(maxW float32) int {
	si := &l.sinfo[0]
	space := spaceAdvance(si.face, si.size)
	if !(space > 0) {
		return 0
	}
	perLine := int(float32(float32(layoutUnitsFloor(maxW))/64) / space)
	if perLine <= 0 {
		return math.MaxInt
	}
	// The length of Blink's text content, in UTF-16 code units: the text
	// after white-space processing, an object replacement character per
	// atomic inline and nothing for empty inlines.
	chars := 0
	for i, r := range l.text.runes {
		if b := l.text.box[i]; b >= int32(l.nboxes) {
			continue
		}
		chars += max(1, utf16.RuneLen(r))
	}
	return (chars + perLine - 1) / perLine
}

// bisectWidth is Blink's BisectAvailableWidth: the narrowest width,
// between 80% of the mean width of the first num greedy lines and maxW,
// at which greedy breaking still reaches rune stopAt (the end of the
// paragraph, or of a clamp) within num lines and without
// overflow, to 1 px, in LayoutUnits. The lines must be set again after it. It reports false when that is maxW
// itself: the greedy lines stay.
func (l *Layout) bisectWidth(maxW float32, num int, stopAt int32, adv func(int32) float32) (float32, bool) {
	var sum int64
	for li := range num {
		ln := &l.lines[li]
		w, _, hang := l.lineWidth(ln.c0, ln.c1, ln.reason, maxW, adv)
		if ln.hyphen >= 0 {
			w += l.hyphenFor(uint16(ln.hyphen)).width
		}
		sum += layoutUnitsCeil(float32(w + hang)) // LineInfo::Width, hanging space and hyphen included
	}
	avg := sum / int64(num)
	lower := int64(math.Round(float64(float32(float32(float32(avg)/64)*0.8)) * 64))
	upper := layoutUnitsFloor(maxW)
	top := upper
	const epsilon = 64 // 1 px: narrower steps are worthless
	tabs := make([]float32, len(l.clusters))
	tadv := l.advFunc(tabs)
	for lower+epsilon < upper {
		mid := (upper + lower) / 2
		w := float32(mid) / 64
		count, done, ok := 0, false, true
		l.uncut(0)
		l.breakLines(w, false, boxOwn, tabs, func(c0, c1 int32, reason BreakReason, hy bool) {
			if done || !ok {
				return
			}
			count++
			if l.overflowing(c0, c1, reason, hy, w, tadv) {
				ok = false
				return
			}
			if l.startRune(c1) >= stopAt {
				done = true
			} else if count == num {
				ok = false
			}
		})
		if ok && done {
			upper = mid
		} else {
			lower = mid
		}
	}
	if upper == top {
		return 0, false
	}
	return float32(upper) / 64, true
}
