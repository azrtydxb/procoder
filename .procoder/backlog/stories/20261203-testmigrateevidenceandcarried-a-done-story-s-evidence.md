# `TestMigrateEvidenceAndCarried`: a done story's Evidence section arrives as one `note` evidence ref with its text unchanged, and a `Carried:` line arrives under `## Carried` in the description — fails if either is dropped.

Status: open
Created: 2026-12-03
Epic: orbit-migration
Sprint: -

## Description

[S-8] A done story's Evidence section is carried as one note evidence ref with its text unchanged, and Carried and Blocked-by lines go to the issue description. Done: neither is dropped, and an Evidence section too long for a note is reported by the dry run as uncarriable.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestMigrateEvidenceAndCarried`: a done story's Evidence section arrives as one `note` evidence ref with its text unchanged, and a `Carried:` line arrives under `## Carried` in the description — fails if either is dropped.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
