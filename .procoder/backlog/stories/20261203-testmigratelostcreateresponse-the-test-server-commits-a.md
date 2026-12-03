# `TestMigrateLostCreateResponse`: the test server commits a create and drops the response; the rerun re-sends it with the recorded key, records the original issue, and the foreign-issue preflight does not count it — fails if the preflight refuses or a second issue is created.

Status: open
Created: 2026-12-03
Epic: orbit-migration
Sprint: -

## Description

[S-4] A create the server committed but whose response was lost leaves the item `pending`. The rerun resends the recorded key and the original issue comes back; past 24 h the procoder-id marker finds it. Done: no second issue, and the foreign-issue preflight does not count it.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestMigrateLostCreateResponse`: the test server commits a create and drops the response; the rerun re-sends it with the recorded key, records the original issue, and the foreign-issue preflight does not count it — fails if the preflight refuses or a second issue is created.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
