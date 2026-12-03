# `TestOrbitADRSupersede`: `procoder backlog push` on an ADR draft that supersedes record 2 sends one `createDocument` of kind `decision` with status `proposed` and `supersedes` set to record 2's ID, and sends no request that writes record 2; `procoder adr check` exits 1 on a record whose `supersedes` target does not exist on the test server — fails if record 2 is written, the new record is sent as `accepted`, or the dangling target passes.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-12] ADRs in Orbit mode are Orbit decision records. An agent can only create them as `proposed`; a person accepts them in Orbit, which also makes a `supersedes` take effect. push sends the record with its three sections and `supersedes`, never writes the superseded record, and `adr check` applies the hollow-record and dangling-supersede rules to what Orbit returns. Done: the create request is correct and the check catches a dangling target.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitADRSupersede`: `procoder backlog push` on an ADR draft that supersedes record 2 sends one `createDocument` of kind `decision` with status `proposed` and `supersedes` set to record 2's ID, and sends no request that writes record 2; `procoder adr check` exits 1 on a record whose `supersedes` target does not exist on the test server — fails if record 2 is written, the new record is sent as `accepted`, or the dangling target passes.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
