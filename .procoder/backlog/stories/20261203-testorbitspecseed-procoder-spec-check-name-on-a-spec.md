# `TestOrbitSpecSeed`: `procoder spec check <name>` on a spec document served by the test server reports the same findings as on the identical file, and `procoder backlog seed <name>` prints one story draft per criterion with the fingerprint computed from the document — fails if the two checks differ.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-13] Specs and plans in Orbit mode are Orbit documents (kinds `spec` and `plan`). `spec check`, `plan check` and `backlog seed` read the document and apply the existing controllers unchanged, so a spec behaves the same whether it is a file or a document. Done: identical findings for the same spec as a file and as a document, and seed fingerprints the document.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitSpecSeed`: `procoder spec check <name>` on a spec document served by the test server reports the same findings as on the identical file, and `procoder backlog seed <name>` prints one story draft per criterion with the fingerprint computed from the document — fails if the two checks differ.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
