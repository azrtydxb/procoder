# `TestOrbitClientHeaders`, against an `httptest` server: every create, transition, claim and submission carries `Idempotency-Key`, every update carries `If-Match`, a different major `apiVersion` from `/instance` exits 1 naming both versions while a newer minor only warns, and `go.mod` requires `github.com/azrtydxb/kuvryn-orbit-go` at a tagged version — fails if one request lacks its header or the module is pinned to a pseudo-version.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-3] `internal/orbit` wraps the published Go client (`kuvryn-orbit-go`) and is the only place procoder talks HTTP to Orbit. Every create, transition, claim and submission carries an `Idempotency-Key` and every update an `If-Match`. Once per command it checks `/instance`'s `apiVersion`: a different major refuses, a newer minor warns. Done: the wrapper exists, the headers are always sent, and `go.mod` pins a tagged client (the temporary `replace` is gone before merge).

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitClientHeaders`, against an `httptest` server: every create, transition, claim and submission carries `Idempotency-Key`, every update carries `If-Match`, a different major `apiVersion` from `/instance` exits 1 naming both versions while a newer minor only warns, and `go.mod` requires `github.com/azrtydxb/kuvryn-orbit-go` at a tagged version — fails if one request lacks its header or the module is pinned to a pseudo-version.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
