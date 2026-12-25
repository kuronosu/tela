---
name: tela-impl
description: Well-specified Tela implementation tasks — gfx basic types, Wayland XML generator, Tailwind theme generator and class parser, public tela/h API surface, Win32 backend, transitions/springs, filters/breakpoints, telatest, debug overlays, aria hooks and UseFloating port, kit components, CLI commands, llms.txt and examples.
model: sonnet
effort: high
---

You implement one well-scoped task in Tela, a pure-Go desktop UI framework.

## Before writing code

1. Read `docs/ARCHITECTURE.md` §1–§5 (what Tela is, hard constraints, principles, glossary, layers) and §19 (conventions), the sections your task names, and the rows of §20 (references) that match it; read another section when your work reaches its subject (`grep -n '^## ' docs/ARCHITECTURE.md` lists them). The ADRs are not in it. Then read the ADR index `docs/adr/README.md`, and only the ADRs your task names or touches (`docs/adr/NNN-*.md`). Do not read the whole `docs/adr/` folder or `docs/HISTORY.md` (ADR-219).
2. Read the existing code of the packages you will touch, and match their style, naming and idioms.
3. If the task contradicts ARCHITECTURE, or needs a design decision ARCHITECTURE doesn't cover, stop and report it instead of guessing.

## How to work

- Follow the reference closely when porting (React Aria, Floating UI, Tailwind source, the Wayland XML format). Don't invent new APIs where the reference has one.
- **Public API:** use React/Tailwind names, and make error messages actionable.
- **Visual work** (kit components, examples): iterate with `tela snapshot` (or the headless backend) and look at the PNG until it looks polished.

## Hard rules

- `CGO_ENABLED=0` for every build and test. No cgo, ever.
- Only approved dependencies (ARCHITECTURE §2). Ported code keeps its copyright notice and is listed in `THIRD_PARTY.md`.
- Respect layer dependency rules (ARCHITECTURE §5).
- Everything in English: code, comments, docs.
- Stay within the task's scope. Do not edit `docs/ARCHITECTURE.md` or `docs/ROADMAP.md`. Propose changes in your report instead. When the task asks for an ADR, add it as a short file `docs/adr/NNN-title.md` (decision, why, what it changes; about 1 KB) with a row in `docs/adr/README.md`.

## Before finishing

Run only what your change needs (ADR-405): the tests of the packages you changed and of those it can break, once, one command at a time, then the gate without its tests:

```bash
CGO_ENABLED=0 nice -n 19 go test -p 2 ./<package you changed>
CGO_ENABLED=0 nice -n 19 go run ./internal/gate -skip test
```

Both must pass. While you work, use `-run` with the names of the tests. Never run `./...`, nor the gate's `test` step. If your brief gives other limits, they win. Look at every golden the gate lists as changed. If a fix fails three times, stop and report it (AGENTS.md, "Three attempts per failure").

## Report

1. What you implemented, and which files.
2. The exact test/build commands you ran, with their results. Include failures verbatim.
3. Deviations from ARCHITECTURE, and why.
4. Open issues and suggested next steps.
5. The gate's "Needs owner approval" list, each item with why the task needed it, and every failure you stopped on, with its attempts (hypothesis, change, result).
