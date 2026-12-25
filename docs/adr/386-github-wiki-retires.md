# ADR-386: The GitHub wiki retires, and what CI checks more

- **Date:** 2026-12-24
- **Status:** Accepted by the owner. Amends ADR-206.

## Decision

- The documentation is published in one place, <https://telaui.dev/docs/>. With the next release the GitHub wiki becomes one page that says so. The texts stay in `docs/wiki`, with the links and names they have: the site turns them into pages.
- CI has three more checks. `test-browser` runs the tests that need a Chromium, without those that need a GPU. `codec-vectors` runs the decoders against the reference files, kept in the cache of Actions; the tests themselves print the commands that fetch them. Both run where the slow jobs do (ADR-220). `site.yml` builds the site on work branches too.

## Why

Two copies of the same pages, and a reader who does not know which one is of their version. The web layer and the decoders were checked on the owner's machine only, and a broken link was found at the release.
