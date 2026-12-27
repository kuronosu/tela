# ADR-453: A finger that slides off does not click

- **Date:** 2026-12-27
- **Status:** Proposed; amends ADR-055

## Decision

A touch or a pen that moved more than the slop (18 px) clicks the nearest element that contains both what it pressed and what is under it when it is lifted, as a mouse does. Its pointer events still go to what it pressed (implicit capture).

## Why

With the capture, the target of the release was always that of the press, so a finger that pressed "Delete" and slid off it to think again deleted. Browsers, Android and iOS let go of the button. Within the slop nothing changes: a finger shakes, and small buttons keep its click.

## Changes

`click` in `internal/core/input.go`; `slideoff_test.go` has the cases.
