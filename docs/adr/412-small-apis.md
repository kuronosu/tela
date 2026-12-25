# ADR-412: The small APIs that were left

- **Date:** 2026-12-25
- **Status:** Accepted (the owner lets the main session design the API of the open limitations). Amends ADR-270, ADR-380 and ADR-387.

## Decision

- **`kit.NumberInput.BindOptional`** takes a `Binding[*T]`: nil is a number that nobody wrote. Not a `NumberInput[*int]`, whose `Min` would be a `**int`, nor a flag, with which 0 and nothing are the same.
- **`Form.Validate(fields...)`** shows and checks the fields given, for the Next of a form in steps; without any, the whole form. A list counts with its rows.
- **`h.BindValue`** takes any `tela.Binding[string]`, such as a field of a form.
- **`kit.UseMarkdown`** returns a `*MarkdownDoc`: its `Headings`, `ScrollTo(anchor)`, and `Markdown{Doc: doc}` shows it.
- **`oauth.Config.Issuer`** gives the endpoints that the server publishes and checks who answers. One that the app gives goes before.
- **`h.AriaColCount`, `AriaColIndex`, `AriaColSpan`, `AriaRowSpan`**, with ARIA's meaning.
- **`h.ID` reaches the accessibility trees**: UIA's AutomationId, AXIdentifier, and AT-SPI's AccessibleId and attribute `id`, as in Chromium. One of `UseID` does not: another run gives another.
- **`telatest`**: `App.SetAccessKeyCues` and `App.PrimarySelection`.
- **The caret of an `Input` that appears with text is at its end**, and a `Textarea`'s at its start, as React leaves them in Chromium.
- **`hyphen/de`**: Chromium's de-1996, for every region.

## Why

Each one was a limitation that an app could not work around, or only with code of its own.

## What it changes

Nothing breaks. Platform contract v29 and remote protocol 31, for `AccessNode.AutomationID`. The caret is the one change in what an app does already.
