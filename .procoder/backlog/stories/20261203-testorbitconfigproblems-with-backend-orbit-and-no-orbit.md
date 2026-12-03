# `TestOrbitConfigProblems`: with `backend = "orbit"` and no `orbit_project`, `procoder check` reports a config Problem naming the line; with `backend = "jira"` it reports an unknown value — fails if either key is accepted silently.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-1] A repository opts into Orbit with `[backlog] backend = "orbit"` and the `orbit_url`, `orbit_org`, `orbit_project` and `orbit_board` keys. A typo or a missing companion key must surface as a config Problem naming the line, as every other key does, so a writer never believes Orbit mode is on when it is not. `orbit_url` must be https (loopback http only, for tests). Done: config parses the keys and `procoder check` reports each defect.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitConfigProblems`: with `backend = "orbit"` and no `orbit_project`, `procoder check` reports a config Problem naming the line; with `backend = "jira"` it reports an unknown value — fails if either key is accepted silently.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
