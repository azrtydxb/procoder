# `TestMigrateDryRunMakesNoWrites`: `procoder backlog migrate` on a fixture backlog prints one target per item and the counts per kind, the `httptest` server records zero non-GET requests, and an unparseable story makes it exit 1 naming the file — fails if any write request is seen.

Status: open
Created: 2026-12-03
Epic: orbit-migration
Sprint: -

## Description

[S-1] A person switching a repository to Orbit needs to see what will happen before anything is written. The dry run reads every backlog, sprint, todo, ADR, spec and plan file, prints the Orbit object each becomes with counts per kind and every field that cannot be carried, and makes no write request. Done: the dry run is provably read-only and an unreadable file exits 1 by name.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestMigrateDryRunMakesNoWrites`: `procoder backlog migrate` on a fixture backlog prints one target per item and the counts per kind, the `httptest` server records zero non-GET requests, and an unparseable story makes it exit 1 naming the file — fails if any write request is seen.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
