# `TestOrbitBoardUnreachable`: `procoder backlog board` and `procoder status` show the open stories the test server returns; with the server down they print "Orbit: not checked" — fails if an unreachable Orbit prints an empty board.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-6] `backlog list`, `backlog board`, `todo list/show` and `procoder status` read Orbit in Orbit mode and print the file-mode shapes with Orbit keys. An unreachable Orbit prints "Orbit: not checked", never an empty board, because an unreadable backlog must not read as an empty one. Done: both the reachable and the unreachable case print the right thing.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitBoardUnreachable`: `procoder backlog board` and `procoder status` show the open stories the test server returns; with the server down they print "Orbit: not checked" — fails if an unreachable Orbit prints an empty board.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
