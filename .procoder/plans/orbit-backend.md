# orbit-backend — implementation plan

Status: draft
Spec: .procoder/specs/orbit-backend.md

## Goal

With `[backlog] backend = "orbit"`, procoder's backlog, sprint, todo, ADR,
spec and plan commands keep their refusals while the objects live in Kuvryn
Orbit, and story and todo closes submit per-criterion evidence for human
review there.

## Architecture

`internal/orbit` is the only package that talks to Orbit. It binds the
token to its URL, builds the published Go client, checks the API version,
resolves the project and its issue types, and turns Orbit problems into
messages. `internal/orbitcmd` holds the Orbit-mode implementation of each
command, built on `internal/orbit` and on rigor helpers factored out of
`internal/backlog`, so both modes judge with the same code.
`cmd/procoder/main.go` loads the config once per command and dispatches to
`orbitcmd` when `cfg.BacklogBackend == "orbit"`. File mode is untouched.

## Constraints

- P-CONTROL: Orbit is written only from `backlog push`, `backlog criterion`,
  the close commands and the sprint commands. Reads never write. Nothing
  writes from a hook. `procoder check` never reaches Orbit.
- The token comes only from `PROCODER_ORBIT_TOKEN`. It never appears in
  output, errors, `handoff.md` or state files.
- No silent green: an unreachable Orbit, 401/403, 404 or an incompatible
  `apiVersion` each print a NOT checked or refusal line naming the cause.
  An unreadable backlog never reads as an empty one.
- 10 s per request. The session-start status read has a 3 s total budget.
- Every create, transition, claim and submission carries an
  `Idempotency-Key`; every update an `If-Match`.
- The Go floor becomes `go 1.27` (accepted 2026-12-03).
- Until Orbit #508 publishes `kuvryn-orbit-go`, the client is the tree
  Orbit's `tools/publishclient` generates, kept in `third_party/` behind a
  `replace`. It is removed before the pull request merges.
- Every new test runs against `net/http/httptest`, never a real Orbit.

## Task 1: Vendor the client temporarily

Files: `third_party/kuvryn-orbit-go/` (generated tree: `go.mod`,
`orbitclient/*.go`, `LICENSE`, `NOTICE`, `README.md`), `go.mod`, `go.sum`.
Interfaces: import path `github.com/azrtydxb/kuvryn-orbit-go/orbitclient`,
`orbitclient.SpecVersion == "0.2.0"`.

- [ ] In a detached worktree of Orbit `origin/main`, run
      `go run ./tools/publishclient -out <dir>`; expect it to print `v0.2.0`.
- [ ] Copy `<dir>` to `third_party/kuvryn-orbit-go/`.
- [ ] In `go.mod`, set `go 1.27`, add
      `require github.com/azrtydxb/kuvryn-orbit-go v0.2.0` and
      `replace github.com/azrtydxb/kuvryn-orbit-go => ./third_party/kuvryn-orbit-go`,
      with a `debt:` comment naming the ceiling (an unpublished client in
      the tree) and the revisit condition (Orbit #508 publishes a tag).
- [ ] Exclude `third_party/` from procoder's own lint and format scope if
      the gate scans it, so generated code is not judged as ours.
- [ ] `go build ./... && go vet ./...` succeeds.

## Task 2: Config keys and the token finding ([S-1], [S-2])

Files: `internal/config/config.go`, `internal/config/config_test.go`.
Interfaces: `Config.BacklogBackend string` ("files" | "orbit", default
"files"), `Config.OrbitURL`, `Config.OrbitOrg`, `Config.OrbitProject`,
`Config.OrbitBoard string`.

- [ ] Parse `backlog.backend`, `backlog.orbit_url`, `backlog.orbit_org`,
      `backlog.orbit_project` and `backlog.orbit_board`. An unknown
      backend is a Problem listing `files, orbit`.
- [ ] After the loop, when the backend is `orbit`, each missing companion
      key is a Problem naming the `backend` line. A non-https `orbit_url`
      is a Problem unless the host is a loopback address.
- [ ] Any line whose value contains `orb_agt_` or `orb_pat_` is a Problem,
      "an Orbit token in config.toml — use PROCODER_ORBIT_TOKEN", whose
      `Text` is the key with the value replaced by `<redacted>`.
- [ ] `TestOrbitConfigProblems`: no `orbit_project` is a Problem naming
      the line, and `backend = "jira"` is an unknown value.

## Task 3: The Orbit connection ([S-2], [S-3])

Files: `internal/orbit/orbit.go`, `internal/orbit/url.go`,
`internal/orbit/problem.go`, `internal/orbit/orbit_test.go`,
`internal/host/host.go`.
Interfaces:
`func Bind(cfg config.Config, env func(string) string) (Target, error)`
where `Target{URL, Token string}`;
`func Open(ctx context.Context, cfg config.Config, env func(string) string, cliVersion string, warn func(string)) (*Conn, error)`;
`type Conn struct{ C *orbitclient.Client; Org, ProjectKey, ProjectID, BoardID string; Types map[string]string /* key → issueTypeId */; WebBase string }`;
`func Describe(err error) string`;
`func Key(parts ...string) string` (hex SHA-256 of the parts joined with NUL).

- [ ] Add `PROCODER_ORBIT_TOKEN` and `PROCODER_ORBIT_URL` to
      `host.envKeys`, so the daemon receives them from the CLI.
- [ ] `Bind`: refuse an unset variable, naming it. Parse both URLs and
      refuse userinfo, a query or a fragment. Compare scheme and host
      case-insensitively, an absent port equal to the scheme default, and
      the path without its trailing slash. A mismatch refuses, naming both
      URLs without the token.
- [ ] `Open`: `orbitclient.New(url, org, WithToken, WithHTTPClient(&http.Client{Timeout: 10 * time.Second, CheckRedirect: refuse}), WithUserAgent("procoder/"+v))`.
      Then `CheckCompatibility`, with the warning going to `warn`;
      `GetProject` by `orbit_project` for its ID; `ListIssueTypes` into
      `Types`, refusing when `epic`, `story`, `bug` or `task` is missing.
- [ ] `Describe`: `*orbitclient.Problem` reads "Orbit refused: <code> —
      <detail>"; 401/403 read "Orbit refused the credential: <code>";
      `*orbitclient.NetworkError` and timeouts read "Orbit: not checked
      (<cause>)". Strip anything matching `orb_[a-z]+_\S+`.
- [ ] `TestOrbitURLMustMatchEnv`, as the spec states: every refusal case
      sends zero requests to the `httptest` server, and the 302 is not
      followed.
- [ ] `TestOrbitClientHeaders`: the major-version mismatch exits with
      both versions named; a newer minor only warns.

## Task 4: Shared rigor and drafts ([S-4], [S-5])

Files: `internal/backlog/rigor.go`, `internal/backlog/close.go`,
`internal/backlog/items.go`, `internal/orbitcmd/draft.go`,
`internal/orbitcmd/draft_test.go`.
Interfaces: `func backlog.StoryTextGaps(text string) []string` (the
description, placeholder, severity and section checks of
`CloseStoryWith`, minus checkboxes, evidence, gate and suite);
`type Draft struct{ Kind, Title string; Headers map[string]string; Text string }`;
`func ParseDraft(text string) (Draft, []string)`.

- [ ] Move the text checks out of `CloseStoryWith` into `StoryTextGaps`
      without changing file-mode output. The existing close tests stay
      green unchanged.
- [ ] In Orbit mode the templates gain a first header line
      `Kind: milestone|epic|story|bug|todo|adr|spec|plan`. `ParseDraft`
      requires it, and applies `StoryTextGaps` to story, bug and todo,
      the ADR hollow-record rule to adr, `spec.check` rules to spec, and
      `plan.check` rules to plan. A milestone may state `Target: YYYY-MM-DD`;
      a `Target:` that is not a date is a gap.
- [ ] `TestOrbitMilestoneTargetIsOptional` and the validation half of
      `TestBacklogPushValidates`.

## Task 5: `backlog push` ([S-4], [S-5], [S-12], [S-13])

Files: `internal/orbitcmd/push.go`, `internal/orbitcmd/push_test.go`,
`cmd/procoder/main.go`.
Interfaces: `func Push(ctx context.Context, c *orbit.Conn, path string, out func(string)) int`.

- [ ] Issues: search with `ListIssues{ProjectID, ParentID, Q: type = <key> AND summary ~ "<title>"}`
      and compare titles exactly. A match refuses, naming its key.
      Otherwise `CreateIssue` with `issueTypeId`, `summary`,
      `descriptionMarkdown`, `parentId` (resolving `Epic:` and
      `Milestone:` by key) and labels (`severity-sN`, `procoder-todo`).
      Then `ReplaceAcceptanceCriteria` with every criterion `required`.
      `Idempotency-Key = orbit.Key(projectID, kind, title, parentID)`.
- [ ] A 409 `idempotency_conflict` reads "this draft was already pushed;
      find it with `procoder backlog list`".
- [ ] Milestones: `CreateMilestone{projectId, name, outcome, targetDate}`.
- [ ] ADR: `CreateDocument{kind: decision, title, record: {status: proposed, context/decision/consequences Markdown, supersedes}}`,
      with `supersedes` resolved from `Supersedes: PROJ-ADR-n`.
- [ ] Spec and plan: `CreateDocument{kind: spec|plan, title, bodyMarkdown}`,
      after a `ListDocuments{kind, q: title}` duplicate check.
- [ ] An epic with `Spec:` is linked to the spec document by
      `ChangeDocumentLinks` (relation `relates`).
- [ ] Print `created <KEY> <url>`.
- [ ] `TestBacklogPushValidates`, `TestSeedPushCreatesEpicAndStories`,
      `TestOrbitADRSupersede` (the push half).

## Task 6: Reads ([S-6], [S-10])

Files: `internal/orbitcmd/read.go`, `internal/orbitcmd/read_test.go`,
`internal/status/status.go`, `cmd/procoder/main.go`.
Interfaces: `func List(ctx, c, out) int`, `func Board(ctx, c, out) int`,
`func TodoList(ctx, c, out) int`, `func TodoShow(ctx, c, key, out) int`,
`func StatusLine(ctx, cfg, env, version) string` (3 s budget).

- [ ] List and board page through `nextCursor` and print the file-mode
      shapes, with Orbit keys and status categories.
- [ ] Todos are type `task` with label `procoder-todo`.
- [ ] Any read failure prints `Orbit: not checked (<cause>)` and exits 1.
      It never prints an empty board.
- [ ] `backlog stalled` in Orbit mode prints "stalled NOT checked — Orbit
      mode has no backlog files in git history" and exits 1.
- [ ] `TestOrbitBoardUnreachable`, `TestOrbitStalledNotChecked`.

## Task 7: `backlog criterion` ([S-14])

Files: `internal/orbitcmd/criterion.go`,
`internal/orbitcmd/criterion_test.go`, `cmd/procoder/main.go`.
Interfaces: `func Criterion(ctx, c *orbit.Conn, root, key string, n int, state string, ev []Evidence, out func(string)) int`
where `Evidence{Kind, Value string}`.

- [ ] With no `n`, list the criteria: position, state, required and
      linked refs.
- [ ] `--commit <sha>`: the URL is `<https remote>/commit/<sha>`, from
      `git remote get-url origin` (an ssh remote is rewritten to https).
      No https remote refuses. `--url` must be https. `--note` is sent as
      `text` (at most 8192 bytes) with its first line, cut to 200
      characters, as `source`.
- [ ] Send `CreateEvidenceRef{criterionId, kind, url|nil, source, revision}`
      with `Key(issueID, criterionID, kind, value)`. Then
      `UpdateAcceptanceCriterion{state}` with `If-Match` set to the
      checklist ETag.
- [ ] `met` with no ref linked after the adds refuses before any write.
- [ ] `TestOrbitCriterionEvidence`.

## Task 8: Close ([S-7], [S-8])

Files: `internal/orbitcmd/close.go`, `internal/orbitcmd/close_test.go`,
`cmd/procoder/main.go`.
Interfaces: `func CloseStories(ctx, c, root string, keys []string, gateClean func() bool, suite func() (bool, string), out func(string)) int`,
`func CloseEpic(ctx, c, key, out) int`,
`func CloseMilestone(ctx, c, key, out) int`.

- [ ] Gaps: an empty description; required criteria still `open`; `met`
      criteria with no linked ref; a dirty gate; a red suite. Any gap exits
      1 before a claim is taken.
- [ ] `ClaimIssue{leaseSeconds: 300}` with a key. 409
      `issue_already_claimed` names the holder and the expiry.
- [ ] `CreateSubmission{claimId, fence, evidence{schemaVersion 1, issueVersion, acceptanceRevision, criteria[{id, pass|unknown, note}], collectedAt, repository, revision: HEAD}}`
      with `Key(issueID, claimID)`. A network timeout re-sends with the
      same key, and a replay is success.
- [ ] A refusal (`evidence_stale`, `evidence_incomplete`) releases the
      claim and says so. `claim_not_current` or `claim_paused` says no
      claim is left.
- [ ] Batch closes pace claims at 10 per minute.
- [ ] Epic and milestone closes refuse while a child (`parentId` for an
      epic, `ListMilestones` issues for a milestone) is not in status
      category `done`.
- [ ] `TestOrbitCloseSubmits`, `TestOrbitCloseRefusesUnmet`,
      `TestOrbitEpicCloseRefuses`.

## Task 9: Sprints ([S-9])

Files: `internal/orbitcmd/sprint.go`, `internal/orbitcmd/sprint_test.go`,
`cmd/procoder/main.go`.
Interfaces: `SprintOpen`, `SprintPull`, `SprintCarry`, `SprintStatus` and
`SprintClose`, each `(ctx, c, …, out) int`, mirroring
`internal/backlog/sprint.go`.

- [ ] open: refuse while a sprint on the board is active. Under
      `sprint.retro = on`, refuse while the last closed sprint's
      `retrospective` is empty. Then `CreateSprint` and `StartSprint`
      (If-Match is the created ETag).
- [ ] pull and carry: `ChangeSprintScope`. Carry appends the reason under
      `## Carried` in the description, with `UpdateIssue` and If-Match.
- [ ] close: refuse while a committed story is neither done nor carried;
      name any story whose submission awaits review. Send
      `CloseSprint{destination: {kind: backlog}, expectedUnfinished}`.
      A 409 `sprint_scope_changed` exits 1, "the sprint changed in Orbit
      since read; rerun".
- [ ] `TestOrbitSprintLifecycle`.

## Task 10: ADRs, specs and plans as documents ([S-12], [S-13])

Files: `internal/orbitcmd/docs.go`, `internal/orbitcmd/docs_test.go`,
`internal/spec/spec.go`, `internal/plan/plan.go`, `internal/adr/adr.go`,
`internal/backlog/seed.go`, `cmd/procoder/main.go`.
Interfaces: `spec.CheckText(name string, text []byte, out func(string)) int`,
`plan.CheckText(name string, text []byte, out func(string)) int`,
`adr.CheckRecords(recs []adr.Record, out func(string)) []adr.Finding`,
`backlog.SeedText(name string, text []byte, milestone string, out func(string)) int`.

- [ ] Factor the text-only half of each controller out of its file walk,
      keeping file-mode output identical.
- [ ] In Orbit mode, `spec check`, `plan check` and `backlog seed` fetch
      the document by title or ID and call the text functions. `adr list`
      and `adr check` read `ListDocuments{kind: decision}`.
- [ ] A 404 on the documents route reads "this Orbit has no document
      store".
- [ ] `TestOrbitSpecSeed`, `TestOrbitADRSupersede` (the check half).

## Task 11: Documentation ([S-11])

Files: `docs/orbit-backend.md`, `README.md` (one link), `AGENTS.md` if
the command table names `backlog criterion` and `backlog push`.
Interfaces: none.

- [ ] Write the page: every `[backlog]` key, both variables, the
      credential and its four grants, that the board must already exist,
      what the URL binding does and does not defend against, the
      per-criterion evidence flow, and what is not available yet (Orbit
      #516).
- [ ] `procoder docs` reports nothing broken, and `procoder agents`
      shows no drift.

## Task 12: Swap to the tag and finish

Files: `go.mod`, `go.sum`, `third_party/` (deleted).
Interfaces: none.

- [x] When Orbit #508 publishes a tag, run
      `go get github.com/azrtydxb/kuvryn-orbit-go@<tag>`, drop the
      `replace` and its `debt:` line, and delete `third_party/`.
- [x] `procoder test` and `procoder check` are green, and the
      `TestOrbitClientHeaders` module-pin assertion passes.
