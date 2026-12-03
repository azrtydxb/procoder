# `TestOldIDResolves`: in Orbit mode, `procoder backlog close story <old procoder id>` resolves through `.procoder/orbit-map.json` and acts on the mapped Orbit key — fails if the old ID is reported unknown.

Status: open
Created: 2026-12-03
Epic: orbit-migration
Sprint: -

## Description

[S-7] Old references (a commit naming a story ID, a doc naming ADR 0002) must still resolve. `orbit-map.json` stays committed and Orbit-mode commands resolve an old procoder ID through it to the Orbit key. Done: `backlog close story <old id>` acts on the mapped key.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOldIDResolves`: in Orbit mode, `procoder backlog close story <old procoder id>` resolves through `.procoder/orbit-map.json` and acts on the mapped Orbit key — fails if the old ID is reported unknown.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
