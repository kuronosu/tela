# ADR-443: All of `i18n` is in the visitor's language in a page

- **Date:** 2026-12-26
- **Status:** Proposed (the owner reviews it). Amends ADR-362.

## Decision

- **While a component is built for a page, and in what its canvases draw, `i18n.Locale` is the visitor's**, and so are `T`, the `Format` functions and Tela's own labels. A goroutine, a function of `web.Query` and a text made once keep the server's.
- **The build phase has the locale.** Builds run one at a time in a process already, so it is one variable. A caller on another goroutine is told apart by its stack, as `DevNow` and the guard of canvases do: only the goroutine of the build has its frame.

- **A `tela.FontURL` of a `//go:build js` file is not in the pages, and `tela build -web` says so**, with the file and the line. The app as built for another system makes the pages. Reading the fonts out of the source would cover constants only, and running the program at build time needs a JavaScript engine. `telatest.SiteJSON` takes an app that declares one without the tag, as `web.Pages` did.

## Why

`T` is what a component without state calls, and the program reads it in the visitor's language: the page changed under the visitor. A locale in each call would be another API, and a lock around each page would make its queries wait for one another.

## Cost

A program that makes no pages does one atomic read, too little to measure in `T` (about 0.1 µs). In a page of a visitor, each call that is not a hook's looks at the stack: 2 to 3 µs on a busy machine, so a page that is 200 such calls takes 1.5 ms and not 1. `UseT` and `UseFormatter` do not.

## Changes

`core.PageLocale`. No public API.
