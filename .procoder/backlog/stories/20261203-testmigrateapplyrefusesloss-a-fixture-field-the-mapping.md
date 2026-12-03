# `TestMigrateApplyRefusesLoss`: a fixture field the mapping cannot carry makes `--apply` exit 1 before any write — fails if a write is seen.

Status: open
Created: 2026-12-03
Epic: orbit-migration
Sprint: -

## Description

[S-2] 'Same state' means nothing is quietly dropped. `--apply` refuses, before its first write, while the dry run reports any field the mapping cannot carry. Done: a fixture with an uncarriable field makes `--apply` exit 1 with zero writes.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestMigrateApplyRefusesLoss`: a fixture field the mapping cannot carry makes `--apply` exit 1 before any write — fails if a write is seen.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
