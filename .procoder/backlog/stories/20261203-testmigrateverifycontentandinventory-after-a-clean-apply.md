# `TestMigrateVerifyContentAndInventory`: after a clean `--apply`, committing an edit to only a story's Evidence text, or committing a new story file, makes `--verify` exit 1 naming the file — fails if either passes.

Status: open
Created: 2026-12-03
Epic: orbit-migration
Sprint: -

## Description

[S-5] `--verify` also checks the local inventory and each file's recorded SHA-256, so a content-only edit or a new file committed after `--apply` is caught before Orbit is read. Done: both make verify exit 1 naming the file.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestMigrateVerifyContentAndInventory`: after a clean `--apply`, committing an edit to only a story's Evidence text, or committing a new story file, makes `--verify` exit 1 naming the file — fails if either passes.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
