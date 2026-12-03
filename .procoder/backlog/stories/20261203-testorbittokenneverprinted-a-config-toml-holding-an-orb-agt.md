# `TestOrbitTokenNeverPrinted`: a `config.toml` holding an `orb_agt_` token fails `procoder check`, and a planted token value appears in no captured stdout, stderr or `.procoder/state/handoff.md` across every Orbit-mode command — fails if any output path echoes it.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-2] The credential lives only in `PROCODER_ORBIT_TOKEN`. A token committed to `config.toml` is a blocking gate finding, and no output path (stdout, stderr, handoff, state) ever echoes the token, including in error messages. Done: the gate blocks the planted token and the token appears nowhere in captured output.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitTokenNeverPrinted`: a `config.toml` holding an `orb_agt_` token fails `procoder check`, and a planted token value appears in no captured stdout, stderr or `.procoder/state/handoff.md` across every Orbit-mode command — fails if any output path echoes it.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
