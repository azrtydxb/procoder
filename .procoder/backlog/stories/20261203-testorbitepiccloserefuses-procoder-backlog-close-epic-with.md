# `TestOrbitEpicCloseRefuses`: `procoder backlog close epic` with one child not in status category `done` exits 1 naming the child — fails if the epic closes.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-8] Epic and milestone closes in Orbit mode refuse while any child issue's status category is not `done`, the same rule as file mode. Done: an open child blocks the epic close and is named.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitEpicCloseRefuses`: `procoder backlog close epic` with one child not in status category `done` exits 1 naming the child — fails if the epic closes.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
