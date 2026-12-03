# `TestOrbitMilestoneNeedsTarget`: `procoder backlog push` on a milestone draft without a `Target:` header exits 1 naming the gap and sends no request; with `Target: 2027-03-01` it sends `targetDate` 2027-03-01 — fails if a draft without a target reaches the server or a date is invented.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-4] Orbit requires a milestone `targetDate` (until Orbit #511). In Orbit mode, a milestone draft must carry `Target: YYYY-MM-DD`. push lists a missing one as a gap and never invents a date. Done: no target, no request; with a target, it is sent as given.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitMilestoneNeedsTarget`: `procoder backlog push` on a milestone draft without a `Target:` header exits 1 naming the gap and sends no request; with `Target: 2027-03-01` it sends `targetDate` 2027-03-01 — fails if a draft without a target reaches the server or a date is invented.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
