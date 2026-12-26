# ADR-439: Spans: effects, pages and edges in percent

- **Date:** 2026-12-26
- **Status:** Proposed (the owner reviews it). Amends ADR-066, ADR-268 and ADR-389.

## Decision

- **Pages.** In print and PDF a positioned `Span` is painted among the boxes of its stacking context, as in a window. The exception is a span whose nearest stacking context is outside an `absolute` box around it: it stays painted after its paragraph, because pages can move such a box, with what it paints, to another place than the document's (`printAbs`), and what its stacking context paints of it would stay behind.
- **Effects.** A span with an opacity, a filter, a backdrop filter, a blend mode or `isolate` is a stacking context, as in CSS: what it holds over all its lines is one group, painted among the positioned boxes at z-index 0. It is drawn in the lists of the stacking context around it, not in a layer of its own: a fade records and repaints its paragraph's part, without a layout. A backdrop filter covers the box around all the lines; Chromium's leaves out some of it. A clip path and a mask of a span stay unpainted.
- **Absolute boxes** in an atomic inline (a button) of a span are placed in the innermost positioned span around it, as those directly in the span. A filter makes a span their containing block too. A `fixed` box is still the window's.
- **Percent.** Padding and margins in percent of an inline element are of the width of its paragraph's content box. They count as 0 in the widths the paragraph takes from its content, so a `w-fit` text can wrap once they are known. That is CSS's rule and Chromium's.

## Why

ADR-389 left pages out because a paragraph is split there. Pages draw parts of one list, so the pieces of a span are split with it: 80 random documents of several pages differ from the old order only where boxes overlap.

## What it costs

Only a paragraph with such edges pays: they are given to the text layout for each width, without shaping again. An app that relied on them being 0 looks different.
