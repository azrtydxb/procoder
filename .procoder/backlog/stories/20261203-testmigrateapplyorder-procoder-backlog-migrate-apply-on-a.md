# `TestMigrateApplyOrder`: `procoder backlog migrate --apply` on a fixture with a milestone, epic, two stories, a closed sprint, a todo, two ADRs (one superseding the other), a spec and a plan sends creates in dependency order with every parent and link resolved to the created ID — fails if a child is created before its parent.

Status: open
Created: 2026-12-03
Epic: orbit-migration
Sprint: -

## Description

[S-2] `--apply` replays the whole backlog into Orbit in dependency order so every parent and link points at a created ID. Done: a fixture with one of every kind lands with no child created before its parent.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestMigrateApplyOrder`: `procoder backlog migrate --apply` on a fixture with a milestone, epic, two stories, a closed sprint, a todo, two ADRs (one superseding the other), a spec and a plan sends creates in dependency order with every parent and link resolved to the created ID — fails if a child is created before its parent.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
