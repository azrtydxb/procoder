# `TestOrbitStalledNotChecked`: `procoder backlog stalled` in Orbit mode prints a NOT checked line with the reason and exits 1 — fails if it prints an empty stalled list.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-10] `backlog stalled` reads the git history of backlog files, which Orbit mode does not have. It must say NOT checked with the reason, not report "nothing stalled". Done: Orbit mode prints the NOT checked line and exits 1.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitStalledNotChecked`: `procoder backlog stalled` in Orbit mode prints a NOT checked line with the reason and exits 1 — fails if it prints an empty stalled list.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
