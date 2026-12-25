# ADR-389: Positioned spans in their stacking context

- **Date:** 2026-12-24
- **Status:** Accepted. Amends ADR-268.

## Decision

A `relative` or `sticky` inline element is painted, and takes the pointer, among the positioned boxes of its stacking context: in the order of the tree, by its `z-index`, which makes it a stacking context for what it holds. Before, its paragraph painted it after the rest of its own text, so any later box covered it.

On pages (printing and PDF) the old order stays: a paragraph is split there, and its parts have no stacking context of their own.

## Why

It is CSS's order (appendix E, step 8) and Chromium's, and an app that places a badge or a tooltip's arrow with a `Span` could not raise it above the next block.

## What it costs

Only a paragraph with such an element pays: it is recorded in one part per element, and its stacking context sorts them with its boxes. The `opacity` and the filters of an inline element are still not painted.
