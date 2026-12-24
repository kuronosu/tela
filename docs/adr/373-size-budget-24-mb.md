# ADR-373: The size budget of examples/hello is 24 MB

- **Date:** 2026-12-23
- **Status:** Accepted by the owner (amends ADR-290's budget, last raised in ADR-336)

## Decision

`sizeBudget` in `internal/gate/steps.go` goes from 23,200,000 to 24,000,000 bytes.

## Why

`examples/hello` weighs 23,250,213 bytes on linux/amd64. It was 46 KB under the budget before the work on the web's limitations, which added 55 KB with no single cause: the cache of shaped text and the ASCII paths (a list's first frame takes 40% less time), layout as browsers do it, forms that need no program, and long dashed lines on the GPU.

The rest, 750 KB, is room for the next phases, so that the check stops a mistake (a package linked by accident) and not each feature. What makes the binary smaller stays in the roadmap ("A smaller binary").

## Changes

`internal/gate`.
