# ADR-368: Built-in labels for every text aria and kit say

- **Date:** 2026-12-23
- **Status:** Proposed, the owner reviews. Extends ADR-251.

## Decision

- Every text `aria` and `kit` say by themselves is a built-in label: `tela.color.*`, `tela.calendar.*`, `tela.datepicker.*`, `tela.dialog.close`, `tela.alertdialog.*`, `tela.combobox.showSuggestions`, `tela.video.*`; window controls (and so `TitleBar`) use the `tela.titlebar.*` ones. A component's field still wins.
- Components read them with `i18n.Formatter.Label`, so they follow `i18n.Provider` and a component's `Locale`. English is unchanged. No new kit fields.
- Texts with numbers are one message each (`{value}`, `{n}`); a spoken time has an ID for one and one for other counts, and a catalog may use an ICU plural on `{n}`.
- `LabelOverrides` asks for a label with placeholders only if a backend reads it, so those messages never get a placeholder where a number is due.

## Why

One mechanism (ADR-251) translates an app's catalogs without per-component fields, which missed `TitleBar`'s controls and the value texts made in `aria`.
