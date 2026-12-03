# `TestMigrateCleanupGuards`: `--cleanup` with an untracked story file, a committed but unmigrated story file, a dirty tree, or a failing verify exits 1 and leaves every file in place; with all clean it stages the removal of exactly the migrated files and the config change, and makes no commit — fails if a file is removed under a failed guard or a commit is created.

Status: open
Created: 2026-12-03
Epic: orbit-migration
Sprint: -

## Description

[S-6] `--cleanup` removes the migrated files so Orbit is the single source of truth, but only after a clean verify, a clean tree and no untracked artifact files; it stages with git rm, writes the config and never commits. Done: every failed guard leaves every file in place.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestMigrateCleanupGuards`: `--cleanup` with an untracked story file, a committed but unmigrated story file, a dirty tree, or a failing verify exits 1 and leaves every file in place; with all clean it stages the removal of exactly the migrated files and the config change, and makes no commit — fails if a file is removed under a failed guard or a commit is created.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
