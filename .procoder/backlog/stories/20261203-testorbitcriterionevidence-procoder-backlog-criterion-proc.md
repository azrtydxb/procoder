# `TestOrbitCriterionEvidence`: `procoder backlog criterion PROC-1 2 met --commit abc123 --note "suite green"` sends two `createEvidenceRef` requests, both carrying criterion 2's ID (kinds `commit` and `note`), then one `updateAcceptanceCriterion` setting `met` with `If-Match`; `procoder backlog criterion PROC-1 3 met` with no evidence given or linked exits 1 and sends nothing; a note over 8192 bytes exits 1 and sends nothing, and `TestOrbitLongNoteCarriesItsBody` sends a long note with its first line as `source` and the whole note as `text` — fails if a ref lacks the criterion ID, a criterion becomes `met` without evidence, or a note's body is lost or truncated.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-14] Evidence is linked to each criterion, as decided on 2026-12-03. `procoder backlog criterion <KEY>` lists the criteria. `procoder backlog criterion <KEY> <n> met|not_applicable|open` with `--commit`, `--url` or `--note` records Orbit evidence refs carrying that criterion's ID, then sets the state. `met` without any linked evidence is refused, and a note carries its whole text as its body, up to 8192 bytes. Done: refs carry the criterion ID, state changes send If-Match, and nothing becomes met without evidence.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitCriterionEvidence`: `procoder backlog criterion PROC-1 2 met --commit abc123 --note "suite green"` sends two `createEvidenceRef` requests, both carrying criterion 2's ID (kinds `commit` and `note`), then one `updateAcceptanceCriterion` setting `met` with `If-Match`; `procoder backlog criterion PROC-1 3 met` with no evidence given or linked exits 1 and sends nothing; a note over 8192 bytes exits 1 and sends nothing, and `TestOrbitLongNoteCarriesItsBody` sends a long note with its first line as `source` and the whole note as `text` — fails if a ref lacks the criterion ID, a criterion becomes `met` without evidence, or a note's body is lost or truncated.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
