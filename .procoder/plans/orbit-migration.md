# orbit-migration — implementation plan

Status: draft
Spec: .procoder/specs/orbit-migration.md

## Goal

`procoder backlog migrate` moves a repository's file-based procoder backlog
into Kuvryn Orbit with its history intact: a dry run, a resumable replay, a
three-part verification, and a cleanup that stages the removal of the files
and never commits.

## Architecture

`internal/migrate` reads the files into items (`Read`), dates them from the
files first and git second, and replays them through the Orbit client held by
`internal/orbit` (`Runner`). Every create is recorded `pending` in
`.procoder/orbit-map.json` before it is sent, and every later step after it,
so a rerun continues instead of duplicating. `cmd/procoder/migrate.go` parses
the flags and calls `Apply`, `Verify` and `Cleanup`; `cmd/procoder/orbit.go`
resolves old procoder IDs through the map. The fake Orbit in
`internal/orbit/orbittest` enforces the historical-write rules of Orbit's
ADR 0087 so the replay is tested against Orbit's contract, not ours.

## Constraints

- The token comes only from `PROCODER_ORBIT_TOKEN`, is never printed or
  written, and goes only to `PROCODER_ORBIT_URL`. Where `orbit_url` is set
  they must be equal; where it is not, the environment variable defines it.
- Every write to a migrated issue goes through the historical path, in date
  order: create, checklist, criterion states, transitions, evidence. A live
  write to a migrated issue during the run is a bug in the run.
- No silent loss: `--apply` refuses while the dry run reports any field it
  cannot carry. A file that cannot be read or dated is listed, never skipped.
- `--cleanup` removes files only with `git rm` on tracked files, after a
  clean verify, a clean tree and no untracked artifact file; it never commits.
- Orbit's agent write limit is 300 a minute; the run paces itself under it and
  waits out a 429.
- Nothing here runs from a hook, and the gate stays offline. A file an agent
  wrote is read as data and sent as text; nothing in it is executed.
- Until the Orbit pull requests for #509, #510 and #511 merge and a client tag
  is published, the client is the tree Orbit's `tools/publishclient` generates
  from the #509 branch, kept in `third_party/kuvryn-orbit-go/` behind a
  `replace` with a `debt:` comment. #510 and #511 are isolated in
  `internal/migrate/pending510.go` and `pending511.go`.
- Every new test runs against `net/http/httptest` (the fake Orbit), never a
  real Orbit.

## Task 1: Vendor the client with historical fields

Files: `third_party/kuvryn-orbit-go/` (generated), `go.mod`,
`internal/orbitcmd/headers_test.go`.
Interfaces: `orbitclient.SpecVersion == "0.4.0"`;
`AcceptanceChecklistReplace.OccurredAt`, `EvidenceRefCreate.OccurredAt`.

- [ ] In `/Users/pascal/Development/orbit-509-historical-checklist` run
      `go run ./tools/publishclient -out <dir>` with `<dir>` existing and
      empty; expect it to print `v0.4.0`.
- [ ] Copy `<dir>` to `third_party/kuvryn-orbit-go/`.
- [ ] Add a `replace` line to `go.mod` pointing the client module at
      `./third_party/kuvryn-orbit-go`, preceded by a `debt:` comment naming
      the ceiling (an unpublished client) and the revisit condition (the Orbit
      PRs merge and a tag is published).
- [ ] In `TestOrbitClientHeaders` keep asserting the require is at a tag, and
      skip only the "unreplaced" half while the replace stands, with a `debt:`
      comment and a skip message that says so.
- [ ] `go build ./... && go test ./internal/store -run TestNoModuleDependencies`
      passes: the vendored module has no dependencies.

## Task 2: The fake Orbit enforces ADR 0087

Files: `internal/orbit/orbittest/backlog.go`, `internal/orbit/orbittest/orbittest.go`.
Interfaces: `Backlog.NoHistory`, `Backlog.StrictWorkflow`, `Backlog.Now`,
`Backlog.TargetOptional`; `Server.DropResponse(method, path, n)`,
`Server.Throttle(method, path, n)`.

- [ ] An issue records whether it has live history; a write with `occurredAt`
      on an issue created or edited live is 409 `live_history_exists`; a time
      before the issue's latest history or in the future is 422; without the
      grant (`NoHistory`) it is 403.
- [ ] Add transitions (list and execute, with resolution), issue history,
      `PATCH /milestones/{id}`, `POST /documents/markdown:export`; sprint
      create, start and close take their historical times and the 56-day,
      scope-size and "close of a live-started sprint" rules.
- [ ] A reused Idempotency-Key on a different body is 409
      `idempotency_conflict`; a replay returns the first status and body.
- [ ] `DropResponse` commits a request and closes the connection without a
      response; `Throttle` answers 429 with `Retry-After: 0`.
- [ ] `go test ./internal/orbit/... ./internal/orbitcmd/...` stays green.

## Task 3: Read the backlog into items, with their dates

Files: `internal/migrate/item.go`, `parse.go`, `dates.go`, `mapping.go`,
`pending510.go`, `pending511.go`.
Interfaces: `func Read(root string) *Inventory`; `type Item`; `func
(*Inventory) Clean() bool`; `func TimelineOf(it *Item) Timeline`.

- [ ] Parse every file under the eight migrated directories: title, header
      block, `##` sections, criteria with continuation lines, the Evidence
      section, `Carried:` lines, `Blocked-by:`, an ADR's number and its
      `superseded-by-NNNN` status. An unreadable or untitled file is a
      problem naming it.
- [ ] Report as problems: a broken Epic/Sprint/Milestone/Spec reference, a
      second open sprint, an epic whose `Spec:` fingerprint differs from the
      spec being migrated, a file with no date source, a date in the future.
- [ ] Note, never block: an epic whose `Spec:` fingerprint differs from the
      spec being migrated; its recorded line is carried as written.
- [ ] Report as uncarriable: an unknown header, a criteria line that is not a
      `- [ ]` line, an Evidence section over 8192 bytes, a title over 500
      characters, a sprint goal over 2000, a status Orbit has no name for,
      and what waits on #510 and #511.
- [ ] Date each item: `Created:`/`Date:` first, git's first commit second;
      each Status change in `git log -p` becomes a dated event, the file's own
      `done <date>` winning over the commit's. Every step of an issue's replay
      is strictly after the one before (`gap`).
- [ ] `TestMigrateHistoricalDates`, `TestMigrateDryRunMakesNoWrites`.

## Task 4: The map

Files: `internal/migrate/mapfile.go`.
Interfaces: `LoadMap(root) (*Map, error)`, `(*Map).Save() error`,
`Resolve(root, kind, id string) (string, bool)`.

- [ ] Read and write `.procoder/orbit-map.json` (schema 1) through
      `store.WriteFile`; a map that exists and cannot be read is an error, not
      an empty map.
- [ ] An entry holds key, id, idempotencyKey, sourceSha256, state, done and
      sentAt; `done` holds finished steps and `op:N` progress for stepped ones.
- [ ] `Resolve` answers only for an item with an identity; a `pending` item
      has none.

## Task 5: The replay

Files: `internal/migrate/runner.go`, `issue.go`, `sprint.go`, `milestone.go`,
`doc.go`, `record.go`, `apply.go`.
Interfaces: `func Apply(ctx, conn *orbit.Conn, root string, opt Options, out
func(string)) int`; `func Foreign(ctx, conn, root) (int, error)`;
`func CreateKey(repo, project, ref string) string`.

- [ ] Refuse before the first write while the inventory has a problem or an
      uncarriable field, and while the project holds issues that are neither in
      the map nor carry the marker of a pending item.
- [ ] Order: milestones, epics, stories and todos (create, checklist), then
      for each sprint create, scope, start, its stories finished (criterion
      states, transitions, evidence), close; then the remaining stories, the
      epics' transitions and milestone membership, milestones reached, ADRs
      in number order, specs, plans, and the spec/plan links to their epics.
- [ ] Record each create `pending` with its key and send time before sending;
      record the identity after the response; record each later step. A pending
      item is resent with its recorded key inside 23 hours and found by its
      `procoder-id:` marker after; it never creates twice.
- [ ] Pace to 280 writes a minute; on 429 wait `Retry-After` and resend.
- [ ] Exit 0 only when every item is `complete`; otherwise name the count.
- [ ] `TestMigrateApplyOrder`, `TestMigrateApplyRefusesLoss`,
      `TestMigrateResumes`, `TestMigrateResumesUnfinishedReplay`,
      `TestMigrateLostCreateResponse`, `TestMigrateEvidenceAndCarried`.

## Task 6: Verify

Files: `internal/migrate/verify.go`.
Interfaces: `func Verify(ctx, conn *orbit.Conn, root string, out func(string)) int`.

- [ ] Inventory: the files under the migrated directories equal the map's
      complete items; a file with no entry, an entry with no file and a stray
      non-Markdown file are mismatches.
- [ ] Freshness: each file's SHA-256 equals the recorded one.
- [ ] Content: re-read each item from Orbit and compare title, type, parent,
      status category, description (through Orbit's Markdown export, after
      `NormaliseMarkdown`), labels, criteria text and state, evidence, history
      entries, sprint goal, scope, state, dates and retrospective, ADR record
      and supersedes, spec and plan bodies, milestone name, outcome and state.
- [ ] `TestMigrateVerifyReportsMismatch`, `TestMigrateVerifyContentAndInventory`.

## Task 7: Cleanup

Files: `internal/migrate/cleanup.go`.
Interfaces: `func Cleanup(ctx, conn *orbit.Conn, root string, out func(string)) int`;
`func SetBacklogConfig(text string, kv map[string]string) string`.

- [ ] Run `Verify`; refuse on any mismatch. Refuse when any artifact file
      under the migrated directories is untracked, when the tree is not clean,
      or when any such file is not tracked. Each refusal says nothing was removed.
- [ ] `git rm` the files in chunks; on a failure say how many were removed and
      print `git checkout HEAD -- <dirs>`.
- [ ] Write the `[backlog]` keys into `.procoder/config.toml`, stage it, check
      `config.Load` reports no problem, and print the commit command. Never run
      it.
- [ ] `TestMigrateCleanupGuards`, `TestSetBacklogConfig`.

## Task 8: The command and old IDs

Files: `cmd/procoder/migrate.go`, `cmd/procoder/main.go`,
`cmd/procoder/flags.go`, `cmd/procoder/orbit.go`.
Interfaces: `func (s session) migrateCmd(args []string) int`;
`var migrateFlags []string`.

- [ ] `backlog migrate` takes at most one of `--apply`, `--verify` and
      `--cleanup`, and `--org`, `--project` and `--board`: a stray flag is
      exit 2, a missing target for a mode that needs one is exit 2. The dry
      run needs no token and says `Orbit: not checked` when it cannot check.
- [ ] In Orbit mode `backlog close`, `todo close|show`, `backlog criterion`,
      `sprint pull|carry` replace an old procoder ID with its mapped key and say
      so; a pending item and a key are left alone.
- [ ] `TestOldIDResolves`, `TestMigrateFlags`, `TestMigrateBindsTheTokenToItsURL`.

## Task 9: Documentation

Files: `docs/orbit-backend.md`.

- [ ] Add "Migrating an existing repository": the grants (`transition`,
      `history`), the `history` credential scope, the operator's
      `history.write`, preview, apply, resuming, verify, cleanup, old IDs.
- [ ] Update the "Not available yet" rows for the milestone target and for
      moving a file backlog.
- [ ] `TestMigrateGuideNamesEveryFlag` fails if a flag in `migrateFlags` is not
      in the section; `procoder docs` reports no blocking finding.
