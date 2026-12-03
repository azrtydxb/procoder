# `TestMigrateVerifyReportsMismatch`: after a clean `--apply`, `--verify` exits 0; changing one criterion's state on the test server makes it exit 1 naming the item and field — fails if the mismatch passes.

Status: open
Created: 2026-12-03
Epic: orbit-migration
Sprint: -

## Description

[S-5] `--verify` re-reads each item from Orbit and compares every carried field with its file after Markdown normalisation. Done: a criterion state changed on the server is reported by item and field, and a clean run exits 0.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestMigrateVerifyReportsMismatch`: after a clean `--apply`, `--verify` exits 0; changing one criterion's state on the test server makes it exit 1 naming the item and field — fails if the mismatch passes.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
