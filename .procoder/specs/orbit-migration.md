# orbit-migration

Status: complete

## Problem

`orbit-backend` lets a repository keep its backlog in Orbit, but only a
repository that starts there. procoder itself has 6 milestones, 29 epics,
251 stories, 25 sprints, 25 todos, 5 ADRs, about 35 specs and 7 plans in
`.procoder/` (counted 2026-12-02), most of it finished months ago. Switching it to Orbit by hand
is not realistic. Switching it by re-creating items today would make every
story look created and finished on migration day, which destroys the
history the sprints and retros recorded. A repository needs one command
that moves everything into Orbit in the same state, proves it arrived, and
removes the files so there is only one source of truth.

## Users

- Pascal, switching an existing procoder repository to Orbit: one command
  to preview, one to run, one to verify, and the files gone at the end.
- The team reading Orbit afterwards: past sprints, velocity and decisions
  that look as they happened, not as of migration day.
- Anyone following an old reference (a commit message naming a story ID, a
  doc naming `ADR 0002`): it still resolves to the Orbit key.

## In scope

- [S-1] `procoder backlog migrate` (no flag) is a dry run. It reads every
  milestone, epic, story, bug, sprint, todo, ADR, spec and plan, prints the
  Orbit object each one becomes, counts per kind, and every field it cannot
  carry. It makes no write request. An unreadable or unparseable file is
  listed and makes the run exit 1.
- [S-2] `procoder backlog migrate --apply` replays everything through the
  Orbit API in dependency order: milestones, epics, stories and bugs (with
  parent, criteria and criterion state), todos, sprints (create, scope,
  start, close, carried-to), done transitions, ADRs in number order with
  their supersede links, specs, then plans. Every write carries its
  historical timestamp (Orbit #490).
- [S-3] Historical dates come from the file first and git second: `Created:`
  and `Date:` headers; the date in `Status: done <date>` /
  `Status: closed <date>`; otherwise the commit that introduced the file or
  changed its `Status:` line. Each status change in the file's git history
  becomes a dated history entry.
- [S-4] The run is resumable and idempotent. After each created item it
  appends the procoder ID, Orbit key and Orbit id to `.procoder/orbit-map.json` (an
  atomic write through `internal/store`). A rerun skips mapped items. Each
  create's `Idempotency-Key` derives from the repository identity and the
  procoder ID, so a timed-out request is never duplicated.
- [S-5] `procoder backlog migrate --verify` re-reads every mapped item from
  Orbit and compares it field by field to its file: title, type, parent,
  status category, criteria text and state, evidence present, sprint scope
  and state, dates, ADR status and supersedes, and the body hash of each
  spec and plan. It prints every mismatch and exits 1 on any.
- [S-6] `procoder backlog migrate --cleanup` runs `--verify` first and
  continues only when it is clean, the working tree is clean, and no
  artifact file under the migrated directories is untracked. It then
  `git rm`s every migrated file, sets `[backlog] backend = "orbit"` and its
  companion keys in `.procoder/config.toml`, leaves all of it staged and
  uncommitted, and prints the commit command.
- [S-7] `.procoder/orbit-map.json` stays committed after cleanup. In Orbit
  mode, any command given an old procoder ID (story, epic, sprint, todo,
  ADR number, spec or plan name) resolves it through the map and names the
  Orbit key.
- [S-8] Evidence on done stories and todos is carried as Orbit evidence
  refs (kind `note`, the Evidence section's text, with a `Fingerprint:`
  line kept as written), one per item. Carried reasons and blocked-by
  lines go to the issue description under `## Carried` / `## Blocked by`.
- [S-9] Documentation: a "Migrating an existing repository" section in
  `docs/orbit-backend.md`, covering preview, apply, verify, cleanup, the
  extra grant migration needs, and how to resume.

## Out of scope

- Migrating back from Orbit to files.
- Migrating into an Orbit project that already holds issues procoder did
  not create: refused (see Edge cases).
- The ask ledger, lessons, debt markers, `.procoder/state/`, and analysis
  briefs: they stay in the repository.
- Rewriting old commit messages or docs to name Orbit keys: the map
  resolves them instead.
- Comments: procoder writes none; carried reasons go to the description
  ([S-8]).

## Constraints

- **Precondition: `orbit-backend` is built.** Orbit #476 (bearer auth) and
  #479 (sprint retrospective) were fixed on 2026-12-02. Still open: #489
  (documents, for specs and plans), #490 (historical writes) and #491
  (decision records, for ADRs). Building waits on those three.
- **Route, decided 2026-12-02:** the regular API with historical writes,
  not Orbit's import pipeline.
- **No silent loss.** `--apply` refuses while the dry run reports any field
  it cannot carry. "Same state" means nothing is quietly dropped.
- **Cleanup, decided 2026-12-02:** migrate removes the files itself, but
  only through `git rm` on tracked files, never on untracked ones, and
  never commits. Every deleted file is recoverable from `HEAD` until the
  user commits.
- The credential needs `read`, `edit`, `transition` and Orbit's
  historical-write permission (#490) on the project. It is read from
  `PROCODER_ORBIT_TOKEN` like the backend's. Its destination is
  `PROCODER_ORBIT_URL` alone. On a repository with no `orbit_url` yet, the
  env var defines it. Where `orbit_url` is set, the backend's binding
  applies: they must be equal.
- Orbit's agent write limit is 300 per minute. The run paces itself under
  it and prints progress per kind, instead of failing on 429.
- The gate stays offline. Nothing here runs from a hook.

## Interfaces

- `procoder backlog migrate [--apply | --verify | --cleanup]`. The dry run
  and `--verify` exit 0 when clean and 1 on any problem. `--apply` exits 0
  when every item is mapped and 1 otherwise, naming the first failure and
  the count left. `--cleanup` exits 1 without touching anything when its
  preconditions fail.
- `.procoder/orbit-map.json`, committed:

  ```json
  {
    "schema": 1,
    "orbit": "https://orbit.azrty.com",
    "project": "PROC",
    "items": {
      "story/20260826-with-an-unanswered-decision": {
        "key": "PROC-212",
        "id": "<uuid>"
      },
      "adr/0002": { "key": "PROC-ADR-2", "id": "<uuid>" }
    }
  }
  ```

  The `PROC-ADR-2` key shape is a placeholder until Orbit #491 settles how
  decision records are keyed.

- Config, written by `--cleanup`: `[backlog] backend = "orbit"` plus
  `orbit_url` (from `PROCODER_ORBIT_URL`), `orbit_org`, `orbit_project` and
  `orbit_board` (from the `--apply` run's flags or existing config).

## Data

| File        | Orbit                                                                         | History source                                    |
| ----------- | ----------------------------------------------------------------------------- | ------------------------------------------------- |
| milestone   | Milestone, `reached` when its epics are all done                              | `Created:`, last epic's done date                 |
| epic        | issue `epic`, `Spec:` line kept                                               | `Created:`, `Status: done <date>`                 |
| story / bug | issue `story` / `bug`, parent epic, criteria with state, severity label       | `Created:`, status changes in git                 |
| todo        | issue `task`, label `procoder-todo`                                           | `Created:`, `Status: closed <date>`               |
| sprint      | Sprint on `orbit_board`: goal, scope, start, close, `## Result`, retro (#479) | `Created:`, `Status: closed <date>`, first commit |
| ADR         | decision record (#491), supersede links                                       | `Date:`                                           |
| spec / plan | document (#489), epic and plan linked to it                                   | first and last commit                             |

Orbit owns everything after cleanup. procoder keeps only
`.procoder/orbit-map.json`.

## Edge cases

- Hand-edited statuses: `done`, `done 2026-…`, `closed …` all count as
  done. 5 sprints say `Status: done` rather than `closed <date>`; their
  close date comes from git.
- A story whose `Sprint:` or `Epic:` names an item that does not exist:
  listed by the dry run as a broken reference; `--apply` refuses.
- A sprint that was never closed (the active one): migrated as Orbit's
  active sprint. A second open sprint is a dry-run problem.
- A file with no `Created:` header and no git history (untracked): the dry
  run lists it, since it has no date to carry.
- Two items with the same title: allowed; identity is the procoder ID.
- The run stops halfway (network, Ctrl-C, 412): the map holds everything
  created so far; the rerun continues from there.
- The target project already holds issues not in the map: `--apply`
  refuses before its first write, naming the count.
- A file changes after `--apply` and before `--cleanup`: `--verify`
  reports the mismatch and cleanup refuses.
- An epic's `Spec: <name> @ <fp>`: the fingerprint is recomputed from the
  migrated spec document, and a mismatch is a dry-run problem, never a
  silent rewrite.

## Failure modes

- Orbit unreachable or the token unset: the dry run still reads and maps
  the files, and prints "Orbit: not checked" for the target checks.
  `--apply`, `--verify` and `--cleanup` exit 1.
- A missing grant (`transition` or historical write): the first refused
  write stops the run with Orbit's problem code. Earlier writes stay
  mapped and resumable.
- 429: pause for `Retry-After`, then continue; it never counts as a
  failure.
- `git rm` fails partway through cleanup: report which files were removed
  and stop; `git checkout HEAD -- <paths>` restores them, and the output
  prints that command.
- An unwritable `orbit-map.json`: stop before the next write, since an
  unmapped create would be duplicated on resume.

## Acceptance criteria

- [ ] [S-1] `TestMigrateDryRunMakesNoWrites`: `procoder backlog migrate` on a fixture backlog prints one target per item and the counts per kind, the `httptest` server records zero non-GET requests, and an unparseable story makes it exit 1 naming the file — fails if any write request is seen.
- [ ] [S-2] `TestMigrateApplyOrder`: `procoder backlog migrate --apply` on a fixture with a milestone, epic, two stories, a closed sprint, a todo, two ADRs (one superseding the other), a spec and a plan sends creates in dependency order with every parent and link resolved to the created ID — fails if a child is created before its parent.
- [ ] [S-2] `TestMigrateApplyRefusesLoss`: a fixture field the mapping cannot carry makes `--apply` exit 1 before any write — fails if a write is seen.
- [ ] [S-3] `TestMigrateHistoricalDates`: a story with `Created: 2026-08-19` and a git history that changes `Status:` to `done` on 2026-08-26 is created with occurredAt 2026-08-19 and transitioned with occurredAt 2026-08-26; a sprint with `Status: done` and no date takes its close date from git — fails if any write carries the run's own date.
- [ ] [S-4] `TestMigrateResumes`: killing `--apply` after the third create and rerunning it creates each item exactly once, and every create carries an `Idempotency-Key` derived from the procoder ID — fails if the server sees a duplicate create.
- [ ] [S-5] `TestMigrateVerifyReportsMismatch`: after a clean `--apply`, `--verify` exits 0; changing one criterion's state on the test server makes it exit 1 naming the item and field — fails if the mismatch passes.
- [ ] [S-6] `TestMigrateCleanupGuards`: `--cleanup` with an untracked story file, a dirty tree, or a failing verify exits 1 and leaves every file in place; with all clean it stages the removal of exactly the migrated files and the config change, and makes no commit — fails if a file is removed under a failed guard or a commit is created.
- [ ] [S-7] `TestOldIDResolves`: in Orbit mode, `procoder backlog close story <old procoder id>` resolves through `.procoder/orbit-map.json` and acts on the mapped Orbit key — fails if the old ID is reported unknown.
- [ ] [S-8] `TestMigrateEvidenceAndCarried`: a done story's Evidence section arrives as one `note` evidence ref with its text unchanged, and a `Carried:` line arrives under `## Carried` in the description — fails if either is dropped.
- [ ] [S-9] `docs/orbit-backend.md` has the "Migrating an existing repository" section naming the `transition` and historical-write grants and the resume step, and `procoder docs` reports no broken reference in it — fails if a migrate flag in `cmd/procoder/flags.go` is missing from the section.

## Open questions

<!-- none — decisions recorded in .procoder/ask/answers.md, 2026-12-02 -->
