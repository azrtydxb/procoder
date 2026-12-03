# `TestOrbitCloseSubmits`: `procoder backlog close story` on an issue with every criterion met, evidence, a clean gate and a green suite sends one Submission carrying the claim's `claimId` and `fence`, the issue's `acceptanceRevision`, `pass` for each `met` criterion and `unknown` with a note for a `not_applicable` one, the repository and `HEAD`; prints "submitted, awaiting review"; and sends no transition and no claim release; a submission that times out is re-sent with the same `Idempotency-Key` and the replay counts as success — fails if a transition is seen, a `not_applicable` criterion is sent as `pass`, or a timed-out submission leads to a release.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-7] Closing a story or todo in Orbit mode runs procoder's rigor (description, criteria, evidence, gate, suite), then claims the issue and submits evidence for human review: `pass` per met criterion, `unknown` with a note for not-applicable ones, plus the repository and HEAD. procoder never transitions to done, and never releases a submitted claim. A timed-out submit is re-sent with the same key. Done: one correct submission, "submitted, awaiting review".

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitCloseSubmits`: `procoder backlog close story` on an issue with every criterion met, evidence, a clean gate and a green suite sends one Submission carrying the claim's `claimId` and `fence`, the issue's `acceptanceRevision`, `pass` for each `met` criterion and `unknown` with a note for a `not_applicable` one, the repository and `HEAD`; prints "submitted, awaiting review"; and sends no transition and no claim release; a submission that times out is re-sent with the same `Idempotency-Key` and the replay counts as success — fails if a transition is seen, a `not_applicable` criterion is sent as `pass`, or a timed-out submission leads to a release.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
