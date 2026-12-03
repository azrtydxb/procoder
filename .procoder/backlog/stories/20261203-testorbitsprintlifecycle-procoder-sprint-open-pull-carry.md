# `TestOrbitSprintLifecycle`: `procoder sprint open` without `--ends` exits 2 and sends nothing; `procoder sprint open`, `pull`, `carry` and `close` send the matching sprint create/start, scope and close requests; `close` exits 1 while a committed story is neither done nor carried; `open` exits 1 while the previous sprint's retrospective is empty; a close answered with 409 `sprint_scope_changed` exits 1 asking for a rerun; a close with a committed story whose submission is still pending review exits 1 naming it — fails if either refusal is skipped or the close is retried.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-9] `sprint open/pull/carry/status/close` drive an Orbit sprint on `orbit_board` with the file-mode refusals. Close sends `destination` = backlog with `expectedUnfinished`, refuses on 409 `sprint_scope_changed`, and refuses while a committed story awaits review. `open` refuses while the previous sprint's retrospective (written in Orbit by a person) is empty. Done: the request sequence and every refusal are covered.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitSprintLifecycle`: `procoder sprint open` without `--ends` exits 2 and sends nothing; `procoder sprint open`, `pull`, `carry` and `close` send the matching sprint create/start, scope and close requests; `close` exits 1 while a committed story is neither done nor carried; `open` exits 1 while the previous sprint's retrospective is empty; a close answered with 409 `sprint_scope_changed` exits 1 asking for a rerun; a close with a committed story whose submission is still pending review exits 1 naming it — fails if either refusal is skipped or the close is retried.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
