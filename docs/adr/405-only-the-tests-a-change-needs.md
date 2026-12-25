# ADR-405: Only the tests a change needs

- **Date:** 2026-12-24
- **Status:** Accepted. Amends ADR-290 (what agents run before finishing).

## Decision

- An agent runs the tests of what it changed and of what that can break: by name while it works, and those packages once at the end. It runs the gate with `-skip test`, never `./...`.
- One heavy command at a time, at the lowest priority. The limit is for all the agents together, not for each.
- The main session runs the affected packages once at a merge. The full suite runs when a phase or a version closes, and in CI, whose gate and test jobs do not change.

## Why

The agent definitions asked each agent for the whole gate, whose test step is the short suite of the repository, and several agents work at once. On 2026-12-24 five of them took 9 to 12 minutes each, with the load over 100, for packages nobody had touched. The PC also runs the owner's other work.

## What it gives up

A break far from the change is found at the merge or at the close, not by the agent that made it.
