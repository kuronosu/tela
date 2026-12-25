# ADR-387: The rest of what the accessibility bridges need

- **Date:** 2026-12-24
- **Status:** Proposed, the owner reviews. Extends ADR-376.

## Decision

- **Contract v24** (remote protocol 25). On a node: `Scroll`; `ColCount`, `ColIndex`, `RowSpan`, `ColSpan`; the actions cut, copy, paste, delete and select all, and select, add, remove and clear in a list. `AccessUpdate` says what a bridge compares.
- **The nodes carry what the app said; `AccessTree.Table` computes where each cell is**, by Chromium's rules, when an AT asks. A computed column in each node would send a whole row when a cell comes.
- **Selecting does not activate:** `core.OnSelectItems`, in `aria.UseListBox`. Where a click only selects (tabs, a select's options) the bridge clicks.
- **As Chromium:** a widget is stepped without the focus; a region that appears busy is compared with the content it came with, but an alert is announced; an error that is a description and an alert is spoken twice.
- **`tela dev` keeps the reader's place:** the host finds the nodes of a new build in the old tree (key or place in the code, role, name) and keeps their IDs. An action during a swap waits for the new tree and needs a node with the same role and name.

## Why

Three bridges would each count cells and guess at offsets, and differ.

## What it leaves out

The public props of the columns and spans; the rows of `kit.Table`, which the app selects.
