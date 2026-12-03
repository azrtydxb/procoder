# `TestMigrateResumes`: killing `--apply` after the third create and rerunning it creates each item exactly once, and every create carries an `Idempotency-Key` derived from the procoder ID — fails if the server sees a duplicate create.

Status: open
Created: 2026-12-03
Epic: orbit-migration
Sprint: -

## Description

[S-4] A run of hundreds of writes will be interrupted. `.procoder/orbit-map.json` records each item before its create is sent, with a deterministic Idempotency-Key, so a rerun creates each item exactly once. Done: killing the run after the third create and rerunning yields no duplicate.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestMigrateResumes`: killing `--apply` after the third create and rerunning it creates each item exactly once, and every create carries an `Idempotency-Key` derived from the procoder ID — fails if the server sees a duplicate create.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
