# ADR-446: Links in the text and the app's selection for assistive technologies

- **Date:** 2026-12-26
- **Status:** Proposed (the owner reviews it). Amends ADR-376 and ADR-387.

## Decision

- **AT-SPI has Hypertext, in GTK 4's form.** An element with text of its own and
  links in its lines, and nothing else, has all the words in its text and the
  links as its children. `GetLink` gives a path of its own: libatspi keeps
  accessibles and hyperlinks in one table by path, and one breaks the other.
- **An assistive technology selects the text outside fields:**
  `AccessActionSetSelection` on the root with `AccessActionEvent.Range` (contract
  v33, remote protocol 35), refused for text that a user cannot select. AT-SPI,
  UI Automation and NSAccessibility use it.
- **The role names that AppKit lacks are labels,** `tela.role.*`, in English until
  a catalog translates them. Tela ships no translations.
- **A UI Automation scroll counts from the one asked for before it,** until the
  tree has another offset, or for a second if the app does not answer.

## Why

Chromium puts U+FFFC where a link is, but outside web pages Orca drops it, and the
link's words with it. Orca adds "link" after words that are in the text.

## Not done

`AXColumn` and scroll bars need elements with no node in the tree, and Chromium's
source, which has them, does not say that VoiceOver uses them. A window has one selection: a client that
selects in each of several AT-SPI objects keeps the last.
