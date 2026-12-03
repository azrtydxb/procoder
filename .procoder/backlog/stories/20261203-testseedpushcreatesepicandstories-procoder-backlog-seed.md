# `TestSeedPushCreatesEpicAndStories`: `procoder backlog seed <spec>` then `push` creates one epic and one child story per criterion, each story's criterion sent as its Orbit checklist item — fails if a story is created without its parent or criterion.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-5] `backlog seed <spec>` in Orbit mode prints the epic and story drafts as today. Pushing them creates the epic, then each story as its child with the criterion as the Orbit acceptance-checklist item. Done: one epic and one parented story per criterion arrive in Orbit.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestSeedPushCreatesEpicAndStories`: `procoder backlog seed <spec>` then `push` creates one epic and one child story per criterion, each story's criterion sent as its Orbit checklist item — fails if a story is created without its parent or criterion.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
