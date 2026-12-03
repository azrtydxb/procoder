# `TestMigrateHistoricalDates`: a story with `Created: 2026-08-19` and a git history that changes `Status:` to `done` on 2026-08-26 is created with occurredAt 2026-08-19 and transitioned with occurredAt 2026-08-26; a sprint with `Status: done` and no date takes its close date from git — fails if any write carries the run's own date.

Status: open
Created: 2026-12-03
Epic: orbit-migration
Sprint: -

## Description

[S-3] The reason to migrate through the history API is that sprints and retros keep their dates. Dates come from the file headers first and git second, and every status change in git becomes a dated transition. Done: no write carries the run's own date.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestMigrateHistoricalDates`: a story with `Created: 2026-08-19` and a git history that changes `Status:` to `done` on 2026-08-26 is created with occurredAt 2026-08-19 and transitioned with occurredAt 2026-08-26; a sprint with `Status: done` and no date takes its close date from git — fails if any write carries the run's own date.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
