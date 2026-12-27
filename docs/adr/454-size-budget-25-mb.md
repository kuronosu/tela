# ADR-454: The size budget of examples/hello is 25 MB

- **Date:** 2026-12-27
- **Status:** Accepted by the owner (amends ADR-290's budget, last raised in ADR-373)

## Decision

`sizeBudget` in `internal/gate/steps.go` goes from 24,000,000 to 25,000,000 bytes.

## Why

`examples/hello` weighs 24,037,518 bytes on linux/amd64. `main` was 28 KB under the budget, and the work on phones adds 66 KB: the painter that goes on under the bars of a phone, the classes `*-safe`, which an app has on every system, and what input and text share. What only phones use is not in it (`core.UsePhone`), nor any package of Android or iOS.

The rest, 962 KB, is room for the next phases, as in ADR-373.

## Changes

`internal/gate`.
