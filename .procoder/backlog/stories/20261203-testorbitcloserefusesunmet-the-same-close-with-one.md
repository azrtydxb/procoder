# `TestOrbitCloseRefusesUnmet`: the same close with one criterion `open`, or with one `met` criterion that has no linked evidence ref, exits 1, names the criterion, and sends no claim — fails if a claim request is seen.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-7] The close controller refuses before touching Orbit when a criterion is still open. No claim is taken for work that is not finished. Done: exit 1 lists the open criterion, and the server sees no claim.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitCloseRefusesUnmet`: the same close with one criterion `open`, or with one `met` criterion that has no linked evidence ref, exits 1, names the criterion, and sends no claim — fails if a claim request is seen.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
