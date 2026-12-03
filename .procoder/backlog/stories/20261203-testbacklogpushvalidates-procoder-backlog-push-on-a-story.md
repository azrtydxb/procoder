# `TestBacklogPushValidates`: `procoder backlog push` on a story draft with an empty description exits 1, lists the gap and sends no request; a complete draft creates the issue and prints its key; pushed twice it creates one issue; a second draft with the same kind, title and parent is refused naming the existing key; the same draft pushed to a second project creates a second issue there — fails if the empty draft reaches the server, a retry duplicates, or the second project is answered from the first.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-4] In Orbit mode nothing is written to `.procoder/backlog/`: the agent writes a draft anywhere and `procoder backlog push <draft>` validates it with the file-mode rules and creates it in Orbit. A duplicate (same kind, title and parent) is refused naming the existing key, and a retry reuses the idempotency key, so no push ever creates two issues. Done: push validates, creates, refuses duplicates, and is scoped per project.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestBacklogPushValidates`: `procoder backlog push` on a story draft with an empty description exits 1, lists the gap and sends no request; a complete draft creates the issue and prints its key; pushed twice it creates one issue; a second draft with the same kind, title and parent is refused naming the existing key; the same draft pushed to a second project creates a second issue there — fails if the empty draft reaches the server, a retry duplicates, or the second project is answered from the first.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
