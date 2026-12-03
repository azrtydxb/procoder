# `docs/orbit-backend.md` has the "Migrating an existing repository" section naming the `transition` and `history` grants, the `history` credential scope, the operator's `history.write` and the resume step, and `procoder docs` reports no broken reference in it — fails if a migrate flag in `cmd/procoder/flags.go` is missing from the section.

Status: open
Created: 2026-12-03
Epic: orbit-migration
Sprint: -

## Description

[S-9] The user guide gains a 'Migrating an existing repository' section covering preview, apply, verify, cleanup, the extra grants and how to resume. Done: every migrate flag is named in the section and `procoder docs` finds no broken reference.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `docs/orbit-backend.md` has the "Migrating an existing repository" section naming the `transition` and `history` grants, the `history` credential scope, the operator's `history.write` and the resume step, and `procoder docs` reports no broken reference in it — fails if a migrate flag in `cmd/procoder/flags.go` is missing from the section.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
