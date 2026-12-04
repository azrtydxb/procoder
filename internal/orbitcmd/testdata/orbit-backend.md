# orbit-backend

Status: complete

## Problem

procoder keeps milestones, epics, stories, bugs, sprints and todos as
Markdown under `.procoder/backlog/` and `.procoder/todo/`. That works for one
repository and one person. It does not work for a team: nobody outside the
repo can see the board, two repos cannot share an epic, and a reviewer has no
place to approve a story except by reading a diff of a Markdown checkbox. The
company already runs Kuvryn Orbit (https://orbit.azrty.com), a tracker with
the same objects (epics, stories, bugs, sprints, milestones) plus the pieces
procoder's close controllers simulate in text: acceptance-criteria
checklists, evidence submissions, and human review. A repository that is
tracked in Orbit should keep procoder's discipline (the close controllers,
the gate, the suite) while the backlog lives in Orbit.

## Users

- Pascal and the team: one board in Orbit for the work procoder governs,
  with stories approved there by a person rather than closed by a checkbox.
- The agent: the same `backlog`, `sprint` and `todo` commands, the same
  refusals, with Orbit behind them. It should never need to know Orbit's API.
- A reviewer in Orbit: a submission per story that carries the per-criterion
  results, the repository and the commit, so approval binds to real evidence.

## In scope

- [S-1] A setting `[backlog] backend = "files" | "orbit"` (default `files`)
  with `[backlog] orbit_url`, `orbit_org`, `orbit_project` and
  `orbit_board`. An unknown value or a missing companion key under `orbit`
  is a config Problem naming the line, like every other key. `orbit_url`
  must be `https` (plain `http` only to a loopback address, for tests).
- [S-2] The credential is an Orbit agent credential read from the
  environment variable `PROCODER_ORBIT_TOKEN`, never from `config.toml` or
  any file procoder writes. A token that appears in `config.toml` is a
  blocking finding. The token's destination comes from the same place:
  `PROCODER_ORBIT_URL` must be set and equal `orbit_url`, otherwise every
  Orbit-mode command refuses before its first request. Both are parsed and
  compared as origin plus path: scheme and host case-insensitive, an
  absent port equal to the scheme's default, a trailing slash ignored. A
  URL with userinfo, a query or a fragment is refused outright. The client
  follows no redirect to a different origin. This defends against an edit
  to a repository file. It does not defend against an environment the
  agent itself controls, and the docs say so.
- [S-3] `internal/orbit` wraps Orbit's published Go client
  (`github.com/azrtydxb/kuvryn-orbit-go`, pinned to a tag) for the
  operations this spec uses. It sends `Idempotency-Key` on every create,
  transition, claim and submission and `If-Match` on every update, and
  checks `GET /api/v1/instance`'s `apiVersion` against the client's
  `SpecVersion` once per command: a different major version refuses, and a
  newer minor version on the server prints a warning and continues.
- [S-4] `procoder backlog push <draft>`: validates a filled-in milestone,
  epic, story, bug, todo, ADR, spec or plan draft with the same checks the file mode applies
  and creates it in Orbit, printing the new key. In Orbit mode,
  `backlog milestone|epic|story|bug` and `todo add` print the same template
  as today and say to write it to a draft file and push it.
- [S-5] `procoder backlog seed <spec>` in Orbit mode prints the epic and
  story drafts, then `push` creates the epic first and its stories as
  children, with acceptance criteria as Orbit's checklist.
- [S-6] `backlog list`, `backlog board`, `todo list`, `todo show` and
  `procoder status` read Orbit in Orbit mode and print the same shapes as
  file mode, with Orbit keys as IDs. procoder's kinds map to Orbit's
  issue-type keys `epic`, `story`, `bug` and `task`, resolved to their IDs
  once per command through `listIssueTypes`. A project missing one of
  those types is a refusal that names it.
- [S-14] **Decided 2026-12-03:** evidence is linked to each criterion,
  not written as one note. `procoder backlog criterion <KEY>` lists the
  issue's criteria with their position, state and linked evidence.
  `procoder backlog criterion <KEY> <n> met|not_applicable|open` sets
  criterion `n`'s state (PATCH with the checklist's `If-Match`). With
  `--commit <sha>`, `--url <https url>` or `--note <text>` (repeatable),
  it first records each as an Orbit evidence ref carrying that
  criterion's ID: a commit as kind `commit`, with the URL built from the
  repository's https remote; a URL as kind `url`; a note as kind `note`.
  `met` refuses unless the criterion ends up with at least one linked
  evidence ref. A note's whole text is its body (`text`, at most 8192
  bytes; Orbit #514, shipped in API 0.2.0) and its first line, cut to 200
  characters, is its `source` label; a note over 8192 bytes is refused.
- [S-7] Story and todo close in Orbit mode take no evidence file. procoder
  reads the issue, its checklist and its evidence refs, and runs its
  existing rigor (`backlog.CloseStoryWith`): a description, every required criterion `met` or
  `not_applicable`, every `met` criterion with at least one linked
  evidence ref ([S-14]), a clean gate, and the suite green under
  `[test] policy = "block"`. When all pass, it claims the
  issue and submits a Submission under that claim (`claimId`, `fence`, and
  evidence carrying `acceptanceRevision`, a result per criterion, the
  repository and the `HEAD` revision). Orbit marks the claim `submitted`;
  procoder does not release it. It reports "submitted, awaiting review in
  Orbit" with the review link and never transitions to done. A criterion
  marked `met` is sent as `pass`, with a note listing its evidence refs.
  One marked `not_applicable` in Orbit is sent as `unknown` with the note
  "not applicable", never as `pass`, so the reviewer sees exactly what was
  claimed.
- [S-8] Epic and milestone close in Orbit mode refuse while a child issue's
  status category is not `done`, same as file mode. When every child is
  done they say so and leave the epic or milestone to a person in Orbit:
  procoder transitions nothing. A milestone's issues cannot be read
  through Orbit's API (Orbit #516), so until that lands a milestone close
  prints NOT checked and exits 1, never "all done".
- [S-9] Sprints in Orbit mode: `sprint open <goal> --ends YYYY-MM-DD`
  creates and starts an Orbit sprint on `orbit_board`. Orbit starts a
  sprint only with an end date, and `--ends` is required (decided
  2026-12-03: no date is invented); `pull` and `carry` change sprint scope; `status`
  reads it; `close` closes it with the same refusals as file mode. Because
  close refuses while a committed story is neither done nor carried, and
  `carry` moves a story out of the sprint's scope, close sends
  `destination` = the backlog with `expectedUnfinished` = the set it just
  read (empty in the normal case). A 409 `sprint_scope_changed` refuses
  with "the sprint changed in Orbit since read; rerun". A story submitted
  but not yet approved is unfinished in Orbit, so close refuses until its
  review is decided. The retrospective is written in Orbit, on the closed
  sprint, by a person; procoder never writes it. The retro gate on `open`
  reads the previous sprint's `retrospective` and refuses while it is
  empty.
- [S-10] Orbit-mode `procoder backlog stalled`, which reads the git history
  of backlog files, prints NOT checked with the reason instead of reporting
  nothing stalled.
- [S-11] Documentation: `docs/orbit-backend.md` on turning Orbit mode on,
  creating the agent credential and the grants it needs, and what is not
  available yet.
- [S-12] ADRs in Orbit mode are Orbit decision records: documents of kind
  `decision` (Orbit #491). `procoder adr new` prints the template for a
  draft. `backlog push` creates the record as `proposed`, with its
  `context`, `decision` and `consequences` sections and, when it
  supersedes one, the `supersedes` field naming that record. Orbit refuses
  an agent that tries to accept, deprecate or supersede a record, so a
  person accepts the record in Orbit, and that acceptance makes the
  supersede take effect. `adr list` reads Orbit and shows each record's
  key (`PROC-ADR-n`) and status. `adr check` applies the existing rules to
  what Orbit returns: no hollow record (an empty section) and no
  `supersedes` that names a record that does not exist. procoder never
  edits a record that is not `proposed`.
- [S-13] Specs and plans in Orbit mode are Orbit documents of kind `spec`
  and `plan` (Orbit #489), with the Markdown as `bodyMarkdown`.
  `spec template` and `plan template` print drafts, and `backlog push`
  creates them, refusing when the project already has a document of the
  same kind and title. `spec check`, `plan check` and `backlog seed` read
  the document by title or ID and apply the existing controllers
  unchanged. An epic's `Spec: <name> @ <fp>` fingerprint is computed from
  the document's criteria. The epic is linked to its spec document with
  relation `relates`. Edits to a pushed spec are made in Orbit.

## Out of scope

- Moving an existing file-mode repository into Orbit: that is
  `.procoder/specs/orbit-migration.md`. Outside migration, a repository is
  one mode or the other.
- Both backends at once, or falling back to files when Orbit is unreachable.
- The ask ledger, lessons, debt markers and `.procoder/state/`: they stay
  files in the repository.
- Approving reviews, answering decisions or transitioning to done from
  procoder: a person does that in Orbit.
- Comments: procoder writes none. A carry reason goes into the carried
  story's description under `## Carried`, where it stays with the story.
- Person API tokens, OAuth or a login flow.
- Webhooks and the event stream.

## Constraints

- **Preconditions. Decided 2026-12-02: this ships whole, not phased.**
  Met: Orbit #476 (bearer auth on sprints, milestones and boards), #477
  (agent comments), #478 (public Go client) and #479 (sprint
  retrospective), all on 2026-12-02; #489 (documents) and #491 (decision
  records) on 2026-12-02 (Orbit PR #494). Nothing open blocks the merge.
  **Decided 2026-12-03:** #512 (`info.version` not
  bumped for #494) was dropped as a merge precondition; it closed the same
  day (Orbit #520: contract 0.3.0, and a CI guard that fails a contract
  change without a version bump). procoder requires `kuvryn-orbit-go`
  `v0.3.0`. #508 closed on 2026-12-03 and `kuvryn-orbit-go` `v0.2.0` is published
  from Orbit 1de7751 (documents, decision records and note bodies
  included); procoder requires it by that tag. **Decided 2026-12-03:** the
  build started against a vendored copy and moved to the tag before the
  pull request. Orbit's contract 0.6.0 makes a milestone's target date
  optional (Orbit #511, merged).
- **Go version.** The client's module declares `go 1.27`, so procoder's
  `go` line rises from 1.23 to 1.27 (accepted 2026-12-03). This is
  procoder's first module dependency.
- **Client, decided 2026-12-02:** depend on
  `github.com/azrtydxb/kuvryn-orbit-go` (public, Apache-2.0, standard library
  only, generated from Orbit's contract), pinned to a tag. procoder writes
  no HTTP client of its own.
- **P-CONTROL.** procoder writes to Orbit only from `backlog push`, the
  close commands and the sprint commands: the explicit, named steps that
  already write in file mode. Reads never write. Nothing writes from a hook.
- **The gate stays offline.** `procoder check` never reaches Orbit; it does
  not read the backlog today and does not start to.
- **No silent green.** Orbit unreachable, a 401/403, a 404 on the project,
  or an incompatible `apiVersion` each print a NOT checked or refusal line
  naming the cause. An unreadable backlog never reads as an empty one.
- **Secrets.** The token never appears in output, errors, `handoff.md`, or
  state files. Error messages redact `Authorization`.
- **Both modes answer the same questions** (from planning-methodology):
  status says where work stands, closes say whether a thing is done.
- Network calls have a timeout (10 s per request) and the session-start
  status read has a total budget of 3 s, after which it prints
  "Orbit: not checked (timeout)".

## Interfaces

- Config in `.procoder/config.toml`:

  ```toml
  [backlog]
  backend = "orbit"
  orbit_url = "https://orbit.azrty.com"
  orbit_org = "<org id>"
  orbit_project = "PROC"
  orbit_board = "<board id>"
  ```

- Environment: `PROCODER_ORBIT_TOKEN=orb_agt_…` and
  `PROCODER_ORBIT_URL=https://orbit.azrty.com`, which must equal
  `orbit_url`. The credential needs the `read`, `edit`, `claim` and
  `submit` grants on the project. `edit` also covers criterion states and
  evidence refs ([S-14]). `orbit_board` must already exist: an
  agent cannot create a board, because creating one needs Orbit's
  project-management permission, which no agent grant carries.
- New command: `procoder backlog push <draft.md>`. It exits 0 and prints
  `created PROC-123 <url>`, or exits 1 and lists every gap.
- Existing commands keep their names, flags and exit codes. IDs in Orbit
  mode are issue keys (`PROC-123`); sprint IDs are Orbit sprint names.
- Orbit operations used: `GET /instance`; issues list/search/get/create/
  patch; `PUT /issues/{ref}/parent`; acceptance criteria get/put/patch;
  `POST /issues/{ref}/claims`, `/claims/{id}/release`;
  `POST /issues/{ref}/submissions`; sprints create/start/scope/close/get;
  milestones create/get/issues; boards get; `listIssueTypes`; documents
  list/get/create and `changeDocumentLinks`.

## Data

| procoder            | Orbit                                                                                 |
| ------------------- | ------------------------------------------------------------------------------------- |
| milestone           | Milestone (`name`, `outcome` ← Goal, `targetDate` ← a required `Target:` header)      |
| epic                | issue, type `epic`; `Spec: <name> @ <fp>` kept as the last line of the description    |
| story               | issue, type `story`, parent = epic                                                    |
| (any issue kind)    | `issueTypeId` resolved from the type key through `listIssueTypes`                     |
| bug                 | issue, type `bug`, label `severity-s1`…`severity-s4`                                  |
| todo                | issue, type `task`, no parent, label `procoder-todo`                                  |
| Description         | `descriptionMarkdown`                                                                 |
| Acceptance criteria | acceptance-criteria checklist, one criterion per line, all `required`                 |
| Criterion result    | `met` → `pass`; `not_applicable` → `unknown` with note "not applicable"               |
| Evidence            | the Submission's `evidence`; a `Fingerprint: sha256:` line becomes an artifact digest |
| Status `done`       | status category `done` (set by Orbit on review approval)                              |
| sprint, Goal        | Sprint `name`, `goal`, on `orbit_board`                                               |
| Retro               | the sprint retrospective (Orbit #479)                                                 |
| ADR                 | document, kind `decision`, created `proposed`; `supersedes` set at create time        |
| spec, plan          | document, kind `spec` / `plan`, `bodyMarkdown`; linked `relates` to its seeded epics  |

Orbit owns all of it in this mode. procoder stores nothing locally; a
draft is a file the agent writes wherever it likes and `push` reads it
without changing or deleting it. The one exception is a repository that
was migrated: it keeps the committed `.procoder/orbit-map.json` from
`.procoder/specs/orbit-migration.md`.

## Edge cases

- A draft pushed twice: before creating, `push` searches the project for
  an issue of the same kind, title and parent. If one exists, it refuses
  and names that key: rename the draft, or use the existing issue. So two
  same-titled siblings need distinct titles in Orbit mode. The
  `Idempotency-Key` is the SHA-256 of the project, kind, title and parent,
  not the path or body. A retry after a timeout, which the search may not
  see yet, returns the original key. The same retry with an edited body
  gets 409 `idempotency_conflict`, reported as "this draft was already
  pushed; find it with `procoder backlog list`". The search is the
  project's issues filtered by `parentId` plus OQL `type = <key> AND
summary ~ "<title>"`, compared exactly after the search. Neither case creates a
  duplicate, and two projects never share a key.
- An issue edited in Orbit between read and write: `If-Match` returns 412.
  procoder reports "changed in Orbit since read; rerun" and writes nothing.
- An issue already claimed by another agent: close refuses and names the
  claim holder and expiry.
- A submission that Orbit rejects: 409 `evidence_stale` (criteria or
  description edited since the read) or 422 `evidence_incomplete`. Close
  reports the problem detail, releases the claim, and does not retry. A
  409 `claim_not_current` or `claim_paused` means no claim is left to
  release: close says so and does not report one as released.
- A submission that times out may have succeeded. Close re-sends it with
  the same `Idempotency-Key`. A replay returns the existing submission and
  counts as success. Only a refusal leads to a release.
- `unknown` on a required criterion passes Orbit's completeness check.
  Whether a reviewer approves a review containing one is Orbit's review
  rule, not procoder's. procoder only guarantees it never sends `pass`
  for a criterion that was not met.
- A closed issue reopened in Orbit: list and board show it open; no cache.
- Criteria marked `not_applicable` in Orbit count as satisfied for close
  and are sent as `unknown` with a note; `open` blocks the close.
- More than 200 results: list pages through `nextCursor` until done.
- A milestone draft may state `Target: YYYY-MM-DD`; without one the
  milestone is created with no target date, and a `Target:` that is not a
  date is a gap that `push` lists. File mode is unchanged.
- An Orbit whose `apiVersion` matches but which has no document store
  answers 404 on the documents route. That reads "this Orbit has no
  document store", never an empty ADR or spec list. Since Orbit #512 a
  server reporting 0.3.0 or later has the document store, so this path
  meets only an older server.
- A project key renamed in Orbit: old keys resolve through aliases.

## Failure modes

- `PROCODER_ORBIT_TOKEN` or `PROCODER_ORBIT_URL` unset: every Orbit-mode
  command exits 1 naming the variable, and sends no request. Status prints
  "Orbit: not checked".
- Orbit down or slow: the 10 s timeout, then a NOT checked or refusal line.
  No partial write is reported as success.
- 401/403: "Orbit refused the credential: <problem code>". Never retried.
- 429: one retry after `Retry-After` if it is ≤ 10 s; otherwise refuse.
  Claims are limited to 10 per minute per agent, so a batch
  `procoder backlog close story <id>...` paces its claims under that
  limit instead of failing on the eleventh.
- A different major `apiVersion`: refuse, naming both versions. A newer
  minor version: warn and continue.
- A close that claimed but whose submission was refused: the claim is
  released before exiting, and the output says so. If the release fails, the claim's lease
  expires on its own (300 s), and the output says that too.

## Acceptance criteria

- [ ] [S-1] `TestOrbitConfigProblems`: with `backend = "orbit"` and no `orbit_project`, `procoder check` reports a config Problem naming the line; with `backend = "jira"` it reports an unknown value — fails if either key is accepted silently.
- [ ] [S-2] `TestOrbitURLMustMatchEnv`: with `PROCODER_ORBIT_URL` unset, differing from `orbit_url` in `config.toml`, carrying userinfo (`https://orbit.azrty.com@evil.example`), or a non-loopback `http` URL, every Orbit-mode command exits 1; a 302 from the test server to another origin is not followed; `https://Orbit.azrty.com/` and `https://orbit.azrty.com:443` match `https://orbit.azrty.com` and the `httptest` server records zero requests — fails if any request carries the token.
- [ ] [S-2] `TestOrbitTokenNeverPrinted`: a `config.toml` holding an `orb_agt_` token fails `procoder check`, and a planted token value appears in no captured stdout, stderr or `.procoder/state/handoff.md` across every Orbit-mode command — fails if any output path echoes it.
- [ ] [S-3] `TestOrbitClientHeaders`, against an `httptest` server: every create, transition, claim and submission carries `Idempotency-Key`, every update carries `If-Match`, a different major `apiVersion` from `/instance` exits 1 naming both versions while a newer minor only warns, and `go.mod` requires `github.com/azrtydxb/kuvryn-orbit-go` at a tagged version — fails if one request lacks its header or the module is pinned to a pseudo-version.
- [ ] [S-4] `TestBacklogPushValidates`: `procoder backlog push` on a story draft with an empty description exits 1, lists the gap and sends no request; a complete draft creates the issue and prints its key; pushed twice it creates one issue; a second draft with the same kind, title and parent is refused naming the existing key; the same draft pushed to a second project creates a second issue there — fails if the empty draft reaches the server, a retry duplicates, or the second project is answered from the first.
- [ ] [S-5] `TestSeedPushCreatesEpicAndStories`: `procoder backlog seed <spec>` then `push` creates one epic and one child story per criterion, each story's criterion sent as its Orbit checklist item — fails if a story is created without its parent or criterion.
- [ ] [S-6] `TestOrbitBoardUnreachable`: `procoder backlog board` and `procoder status` show the open stories the test server returns; with the server down they print "Orbit: not checked" — fails if an unreachable Orbit prints an empty board.
- [ ] [S-7] `TestOrbitCloseSubmits`: `procoder backlog close story` on an issue with every criterion met, evidence, a clean gate and a green suite sends one Submission carrying the claim's `claimId` and `fence`, the issue's `acceptanceRevision`, `pass` for each `met` criterion and `unknown` with a note for a `not_applicable` one, the repository and `HEAD`; prints "submitted, awaiting review"; and sends no transition and no claim release; a submission that times out is re-sent with the same `Idempotency-Key` and the replay counts as success — fails if a transition is seen, a `not_applicable` criterion is sent as `pass`, or a timed-out submission leads to a release.
- [ ] [S-7] `TestOrbitCloseRefusesUnmet`: the same close with one criterion `open`, or with one `met` criterion that has no linked evidence ref, exits 1, names the criterion, and sends no claim — fails if a claim request is seen.
- [ ] [S-14] `TestOrbitCriterionEvidence`: `procoder backlog criterion PROC-1 2 met --commit abc123 --note "suite green"` sends two `createEvidenceRef` requests, both carrying criterion 2's ID (kinds `commit` and `note`), then one `updateAcceptanceCriterion` setting `met` with `If-Match`; `procoder backlog criterion PROC-1 3 met` with no evidence given or linked exits 1 and sends nothing; a note over 8192 bytes exits 1 and sends nothing, and `TestOrbitLongNoteCarriesItsBody` sends a long note with its first line as `source` and the whole note as `text` — fails if a ref lacks the criterion ID, a criterion becomes `met` without evidence, or a note's body is lost or truncated.
- [ ] [S-8] `TestOrbitEpicCloseRefuses`: `procoder backlog close epic` with one child not in status category `done` exits 1 naming the child — fails if the epic closes.
- [ ] [S-9] `TestOrbitSprintLifecycle`: `procoder sprint open` without `--ends` exits 2 and sends nothing; `procoder sprint open`, `pull`, `carry` and `close` send the matching sprint create/start, scope and close requests; `close` exits 1 while a committed story is neither done nor carried; `open` exits 1 while the previous sprint's retrospective is empty; a close answered with 409 `sprint_scope_changed` exits 1 asking for a rerun; a close with a committed story whose submission is still pending review exits 1 naming it — fails if either refusal is skipped or the close is retried.
- [ ] [S-10] `TestOrbitStalledNotChecked`: `procoder backlog stalled` in Orbit mode prints a NOT checked line with the reason and exits 1 — fails if it prints an empty stalled list.
- [ ] [S-4] `TestOrbitMilestoneTargetIsOptional`: `procoder backlog push` on a milestone draft without a `Target:` header sends a milestone with no `targetDate`; with `Target: 2027-03-01` it sends `targetDate` 2027-03-01; a `Target:` that is not a date exits 1 and sends no request — fails if a target is required or invented, or an empty one is sent.
- [ ] [S-11] `docs/orbit-backend.md` exists and names the four grants, `PROCODER_ORBIT_TOKEN`, `PROCODER_ORBIT_URL` and what the URL binding does and does not defend against, and every `[backlog]` key; `procoder docs` reports no broken reference in it — fails if a config key in `internal/config` is missing from the page.
- [ ] [S-12] `TestOrbitADRSupersede`: `procoder backlog push` on an ADR draft that supersedes record 2 sends one `createDocument` of kind `decision` with status `proposed` and `supersedes` set to record 2's ID, and sends no request that writes record 2; `procoder adr check` exits 1 on a record whose `supersedes` target does not exist on the test server — fails if record 2 is written, the new record is sent as `accepted`, or the dangling target passes.
- [ ] [S-13] `TestOrbitSpecSeed`: `procoder spec check <name>` on a spec document served by the test server reports the same findings as on the identical file, and `procoder backlog seed <name>` prints one story draft per criterion with the fingerprint computed from the document — fails if the two checks differ.

## Open questions

<!-- none — decisions recorded in .procoder/ask/answers.md, 2026-12-02 -->
