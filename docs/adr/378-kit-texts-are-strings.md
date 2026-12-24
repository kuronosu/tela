# ADR-378: The texts of kit are strings

- **Date:** 2026-12-24
- **Status:** Accepted by the owner. Amends ADR-129.

## Decision

- `Button`, `Badge`, `Toggle`, `Label`, `Tooltip` and `router.Link` have a `Text string`. `Children` (`Content` in `Tooltip`) stays, and is drawn in its place.
- `Title` and `Description` of `Card`, `Alert`, `Dialog` and `AlertDialog`, `AlertDialog`'s `Cancel` and `Action`, `TitleBar.Title` and `Separator.Caption` are strings. A component goes in the field of the same name and `Content`, as `Field.Label` and `LabelContent` already did.
- With both, the component wins and nothing panics: a text can stay as the default of a component that only some cases give.
- Slots that usually hold components keep one field: `Popover.Children`, `Card.Children` and `Footer`, `Alert.Action`, `Table.Empty`.

## Why

In the examples, the tests and the site, more than nine in ten of these labels and titles were `Text(...)` around a string. A string is shorter, compares with `==`, so a component that has it can skip a build, and leaves one way to write a title.

## What it costs

A break in every app that uses `kit`. `tela lint -fix` rewrites it (`kit-text-fields`), `Textf` to `fmt.Sprintf` too.
