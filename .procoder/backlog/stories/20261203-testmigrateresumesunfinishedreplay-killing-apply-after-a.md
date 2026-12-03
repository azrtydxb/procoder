# `TestMigrateResumesUnfinishedReplay`: killing `--apply` after a done story is created but before its done transition leaves it `created`; the rerun sends the transition and only then exits 0 — fails if the rerun skips the item or exits 0 while any item is not `complete`.

Status: open
Created: 2026-12-03
Epic: orbit-migration
Sprint: -

## Description

[S-4] An item created but not finished (for example a done story whose transition never ran) is `created`, not `complete`. The rerun continues it from its first unfinished operation and `--apply` exits 0 only when every item is complete. Done: the rerun sends the missing transition.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestMigrateResumesUnfinishedReplay`: killing `--apply` after a done story is created but before its done transition leaves it `created`; the rerun sends the transition and only then exits 0 — fails if the rerun skips the item or exits 0 while any item is not `complete`.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
