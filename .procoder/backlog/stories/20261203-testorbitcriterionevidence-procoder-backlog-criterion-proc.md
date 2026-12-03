# `TestOrbitCriterionEvidence`: `procoder backlog criterion PROC-1 2 met --commit abc123 --note "suite green"` sends two `createEvidenceRef` requests, both carrying criterion 2's ID (kinds `commit` and `note`), then one `updateAcceptanceCriterion` setting `met` with `If-Match`; `procoder backlog criterion PROC-1 3 met` with no evidence given or linked exits 1 and sends nothing; a 201-character note exits 1 naming Orbit #514 — fails if a ref lacks the criterion ID, a criterion becomes `met` without evidence, or the long note is truncated.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-14] Evidence is linked to each criterion, as decided on 2026-12-03. `procoder backlog criterion <KEY>` lists the criteria. `procoder backlog criterion <KEY> <n> met|not_applicable|open` with `--commit`, `--url` or `--note` records Orbit evidence refs carrying that criterion's ID, then sets the state. `met` without any linked evidence is refused, and a note over 200 characters is refused naming Orbit #514. Done: refs carry the criterion ID, state changes send If-Match, and nothing becomes met without evidence.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitCriterionEvidence`: `procoder backlog criterion PROC-1 2 met --commit abc123 --note "suite green"` sends two `createEvidenceRef` requests, both carrying criterion 2's ID (kinds `commit` and `note`), then one `updateAcceptanceCriterion` setting `met` with `If-Match`; `procoder backlog criterion PROC-1 3 met` with no evidence given or linked exits 1 and sends nothing; a 201-character note exits 1 naming Orbit #514 — fails if a ref lacks the criterion ID, a criterion becomes `met` without evidence, or the long note is truncated.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
