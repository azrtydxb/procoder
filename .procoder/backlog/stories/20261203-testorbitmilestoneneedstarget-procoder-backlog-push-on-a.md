# `TestOrbitMilestoneTargetIsOptional`: `procoder backlog push` on a milestone draft without a `Target:` header sends a milestone with no `targetDate`; with `Target: 2027-03-01` it sends `targetDate` 2027-03-01; a `Target:` that is not a date exits 1 and sends no request — fails if a target is required or invented, or an empty one is sent.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-4] A milestone's `targetDate` is optional (Orbit contract 0.6.0). A milestone draft may carry `Target: YYYY-MM-DD`; push sends it as given, sends none when the draft has none, never invents a date, and lists a non-date as a gap. Done: an undated milestone is created without a target; a bad one sends no request.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitMilestoneTargetIsOptional`: `procoder backlog push` on a milestone draft without a `Target:` header sends a milestone with no `targetDate`; with `Target: 2027-03-01` it sends `targetDate` 2027-03-01; a `Target:` that is not a date exits 1 and sends no request — fails if a target is required or invented, or an empty one is sent.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
