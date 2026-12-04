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
  historical timestamp (Orbit #490). Orbit refuses a historical write to
  an issue once it has any live history entry (409
  `live_history_exists`), so every write to a migrated issue goes through
  the historical path, in date order: create with its criteria, then
  criterion states, then transitions, then evidence. A live write to a
  migrated issue during the run is a bug in the run.
- [S-3] Historical dates come from the file first and git second: `Created:`
  and `Date:` headers; the date in `Status: done <date>` /
  `Status: closed <date>`; otherwise the commit that introduced the file or
  changed its `Status:` line. Each status change in the file's git history
  becomes a transition dated through its `occurredAt` field.
- [S-4] The run is resumable and idempotent. `.procoder/orbit-map.json`
  records, per item, its replay state, not just its identity. Each write
  goes through `internal/store`'s atomic write.
  - Before a create is sent, the item is recorded as `pending` with its
    `Idempotency-Key`. The key derives from the repository identity and
    the procoder ID.
  - After the response, it records the Orbit key and id.
  - After each later operation (criterion states, history entries,
    transitions, sprint scope and close, links, evidence), it records that
    operation as done, and the item becomes `complete` when the last one is.

  A rerun re-sends every `pending` create with its recorded key, and Orbit
  replays it to the original issue within 24 h. Past 24 h it finds the
  issue by the `procoder-id` marker every migrated item carries (see
  Data). It then continues every item that is not `complete` from its
  first unfinished operation. `--apply` succeeds only when every item in
  the local inventory is `complete`.

- [S-5] `procoder backlog migrate --verify` has three checks and prints
  every mismatch, exiting 1 on any.
  - **Inventory.** The current local inventory, every artifact file under
    the migrated directories, must equal the set of `complete` items in
    the map. A file with no entry, or an entry with no file, is a
    mismatch.
  - **Local freshness.** Each file's SHA-256 must equal the one recorded
    when it was applied, so a content-only edit after `--apply` is caught
    before Orbit is even read.
  - **Orbit content.** Each item is re-read from Orbit and every carried
    field is compared to its file, after the same Markdown normalisation
    Orbit's `documents/markdown:export` applies. That covers title, type,
    parent, status category, description, criteria text and state,
    evidence text, the `## Carried` and `## Blocked by` sections, sprint
    goal, scope, state, result and retrospective, ADR status, body and
    supersedes, spec and plan bodies, dates, and history entries.
- [S-6] `procoder backlog migrate --cleanup` runs `--verify` first,
  including its inventory check, and continues only when it is clean, the working tree is clean, and no
  artifact file under the migrated directories is untracked. It then
  `git rm`s every migrated file, sets `[backlog] backend = "orbit"` and its
  companion keys in `.procoder/config.toml`, leaves all of it staged and
  uncommitted, and prints the commit command.
- [S-7] `.procoder/orbit-map.json` stays committed after cleanup. In Orbit
  mode, any command given an old procoder ID where it takes one (a story,
  todo or epic file name, or a spec or plan name) resolves it through the
  map and names the Orbit key; a name that is both a story and a todo is
  refused, naming both. No command takes an ADR number or a sprint ID, so
  those stay in the map file for reference.
- [S-8] Evidence on done stories and todos is carried as Orbit evidence
  refs of kind `note` holding the Evidence section's text, with a
  `Fingerprint:` line kept as written, one per item. A procoder Evidence
  section is one block for the whole story, so it is not linked to a
  single criterion. A note's only text today is a 200-character `source`,
  so this waits on Orbit #514 (a note body). Until then, an Evidence
  section longer than that is a field the dry run reports it cannot
  carry. Carried reasons and blocked-by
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

- **Precondition: `orbit-backend` is built.** Met: Orbit #476 (bearer auth)
  and #479 (sprint retrospective), and #489, #490 and #491 (Orbit PRs #493
  and #494), all on 2026-12-02. What shipped left three gaps, filed on
  2026-12-03 and since merged (Orbit PRs #523, #524 and #525, contract
  0.6.0, client v0.6.0), which this spec builds on:
  - #509: acceptance criteria and evidence cannot be written historically,
    and any live write ends an issue's historical writes. Without it, no
    story with criteria keeps its history.
  - #510: documents take no historical date, and only a person can create
    an accepted decision record or set `decidedAt`. Without it, specs,
    plans and ADRs lose their dates, and an agent cannot import an ADR as
    accepted.
  - #511: milestones require a `targetDate`, which procoder milestones do
    not have.
  - #514: a `note` evidence ref has no body, so Evidence sections cannot
    be carried whole ([S-8]).
- **Route, decided 2026-12-02:** the regular API with historical writes,
  not Orbit's import pipeline.
- **No silent loss.** `--apply` refuses while the dry run reports any field
  it cannot carry. "Same state" means nothing is quietly dropped.
- **Cleanup, decided 2026-12-02:** migrate removes the files itself, but
  only through `git rm` on tracked files, never on untracked ones, and
  never commits. Every deleted file is recoverable from `HEAD` until the
  user commits.
- The credential is an agent credential with the `read`, `edit` and
  `transition` grants and the `history` grant, plus the `history`
  credential scope. Its operator must hold `history.write` on the
  project, which Owner, Administrator and Project administrator have. It is read from
  `PROCODER_ORBIT_TOKEN` like the backend's. Its destination is
  `PROCODER_ORBIT_URL` alone. On a repository with no `orbit_url` yet, the
  env var defines it. Where `orbit_url` is set, the backend's binding
  applies: they must be equal.
- Orbit's agent write limit is 300 per minute. The run paces itself under
  it and prints progress per kind, instead of failing on 429.
- The gate stays offline. Nothing here runs from a hook.

## Interfaces

- `procoder backlog migrate [--apply | --verify | --cleanup]`, with
  `--sprint-ends <id>=YYYY-MM-DD` once per open sprint. The dry run
  and `--verify` exit 0 when clean and 1 on any problem. `--apply` exits 0
  when every item in the local inventory is `complete` and 1 otherwise,
  naming the first failure and the count of items not complete. `--cleanup` exits 1 without touching anything when its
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
        "id": "<uuid>",
        "sourceSha256": "<sha256 of the file when applied>",
        "state": "complete",
        "done": ["create", "criteria", "transitions", "evidence"]
      },
      "adr/0002": {
        "key": null,
        "id": null,
        "idempotencyKey": "<sha256>",
        "sourceSha256": "<sha256>",
        "state": "pending",
        "done": []
      }
    }
  }
  ```

  `state` is `pending` (create sent, response not recorded), `created`
  (identity known, operations left) or `complete`. A decision record's
  `key` is Orbit's `PROC-ADR-<n>`. ADRs are created in number order, so
  the Orbit numbers follow procoder's, and the map is what ties them
  together if they do not. `idempotencyKey` is kept only while an item is
  in flight. A complete entry drops it, since it sends nothing more and the
  key is derived again from the repository, project and ref. A hex value
  under a "key" name reads to the secret scan as a credential, and the map
  has to be committable. Short arrays are written on one line, as Prettier
  formats JSON.

- Config, written by `--cleanup`: `[backlog] backend = "orbit"` plus
  `orbit_url` (from `PROCODER_ORBIT_URL`), `orbit_org`, `orbit_project` and
  `orbit_board` (from the `--apply` run's flags or existing config).

## Data

| File        | Orbit                                                                                                                           | History source                                    |
| ----------- | ------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------- |
| milestone   | Milestone, `targetDate` only if the file states one (#511), `reached` when its epics are all done                               | `Created:`, last epic's done date                 |
| epic        | issue `epic`, `Spec:` line kept                                                                                                 | `Created:`, `Status: done <date>`                 |
| story / bug | issue `story` / `bug`, parent epic, criteria with state, severity label                                                         | `Created:`, status changes in git                 |
| todo        | issue `task`, label `procoder-todo`                                                                                             | `Created:`, `Status: closed <date>`               |
| sprint      | Sprint on `orbit_board`: goal, scope, start, close, `## Result`, retro (#479)                                                   | `Created:`, `Status: closed <date>`, first commit |
| ADR         | document kind `decision`, created accepted (or proposed) with `supersedes`; a superseded one is flipped by its successor (#510) | `Date:` as `decidedAt`                            |
| spec / plan | document kind `spec` / `plan`, epic and plan linked to it                                                                       | first commit (#510)                               |

Every migrated item carries a `procoder-id: <kind>/<id>` marker: the last
line of its description, or of its body for a decision record or
document. Resume uses it to find its own items after the 24 h idempotency
window. The foreign-issue preflight uses it to tell its own items from
other people's.

Orbit owns everything after cleanup. procoder keeps only
`.procoder/orbit-map.json`.

## Edge cases

- Hand-edited statuses: `done`, `done 2026-…`, `closed …` all count as
  done. 5 sprints say `Status: done` rather than `closed <date>`; their
  close date comes from git.
- A story whose `Sprint:` or `Epic:` names an item that does not exist:
  listed by the dry run as a broken reference; `--apply` refuses.
- A sprint that was never closed (the active one): migrated as Orbit's
  active sprint. A second open sprint is a dry-run problem. Orbit starts a
  sprint only with an end date and procoder sprints carry none, so no date
  is invented (the rule of `sprint open --ends`, decided 2026-12-03): the
  dry run refuses each open sprint, as a problem naming it, until the
  operator passes `--sprint-ends <sprint-id>=YYYY-MM-DD`, once per open
  sprint. The date must parse, must not be before the sprint's start, and
  must be at most 55 days after it (Orbit's 56-day limit counts both dates:
  refused, never cut); an
  id that names no open sprint is an error.
- A file with no `Created:` header and no git history (untracked): the dry
  run lists it, since it has no date to carry.
- Two items with the same title: allowed; identity is the procoder ID.
- The run stops halfway (network, Ctrl-C, 412): the map holds every
  item's state; the rerun re-sends `pending` creates with their recorded
  key and continues each `created` item from its first unfinished
  operation.
- The server commits a create and the response is lost: the item is
  `pending`, and the resend with the same key returns the original issue.
  Past 24 h, the `procoder-id` marker finds it.
- A file added and committed after `--apply`: the inventory check reports
  it unmigrated; cleanup refuses until `--apply` runs again.
- The target project already holds issues that are neither in the map
  nor carry a `procoder-id` marker naming a `pending` item: `--apply`
  refuses before its first write, naming the count.
- A file changes after `--apply` and before `--cleanup`, even only its
  Evidence text: its SHA-256 no longer matches, `--verify` reports it, and
  cleanup refuses until `--apply` replays the change.
- An epic's `Spec: <name> @ <fp>`: the fingerprint is recomputed from the
  migrated spec document. A mismatch is a NOTE in the dry run, never a
  problem: it blocks nothing (owner decision, 2026-12-03). The epic's
  description carries the recorded line as written, so the drift stays
  visible in Orbit; nothing is rewritten.

## Failure modes

- Orbit unreachable or the token unset: the dry run still reads and maps
  the files, and prints "Orbit: not checked" for the target checks.
  `--apply`, `--verify` and `--cleanup` exit 1.
- A missing grant (`transition`, `history`, or the `history` scope): the first refused
  write stops the run with Orbit's problem code. Earlier writes stay
  mapped and resumable.
- 429: pause for `Retry-After`, then continue; it never counts as a
  failure.
- 409 `lock_timeout`: another change held the same object. Retry the
  write as built (keyed or If-Match guarded), backing off 1s, 2s, 4s up to
  16s; after six tries stop with the problem code, resumable.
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
- [ ] [S-4] `TestMigrateResumesUnfinishedReplay`: killing `--apply` after a done story is created but before its done transition leaves it `created`; the rerun sends the transition and only then exits 0 — fails if the rerun skips the item or exits 0 while any item is not `complete`.
- [ ] [S-4] `TestMigrateLostCreateResponse`: the test server commits a create and drops the response; the rerun re-sends it with the recorded key, records the original issue, and the foreign-issue preflight does not count it — fails if the preflight refuses or a second issue is created.
- [ ] [S-5] `TestMigrateVerifyReportsMismatch`: after a clean `--apply`, `--verify` exits 0; changing one criterion's state on the test server makes it exit 1 naming the item and field — fails if the mismatch passes.
- [ ] [S-5] `TestMigrateVerifyContentAndInventory`: after a clean `--apply`, committing an edit to only a story's Evidence text, or committing a new story file, makes `--verify` exit 1 naming the file — fails if either passes.
- [ ] [S-6] `TestMigrateCleanupGuards`: `--cleanup` with an untracked story file, a committed but unmigrated story file, a dirty tree, or a failing verify exits 1 and leaves every file in place; with all clean it stages the removal of exactly the migrated files and the config change, and makes no commit — fails if a file is removed under a failed guard or a commit is created.
- [ ] [S-7] `TestOldIDResolves`: in Orbit mode, `procoder backlog close story <old procoder id>` resolves through `.procoder/orbit-map.json` and acts on the mapped Orbit key — fails if the old ID is reported unknown.
- [ ] [S-8] `TestMigrateEvidenceAndCarried`: a done story's Evidence section arrives as one `note` evidence ref with its text unchanged, and a `Carried:` line arrives under `## Carried` in the description — fails if either is dropped.
- [ ] [S-9] `docs/orbit-backend.md` has the "Migrating an existing repository" section naming the `transition` and `history` grants, the `history` credential scope, the operator's `history.write` and the resume step, and `procoder docs` reports no broken reference in it — fails if a migrate flag in `cmd/procoder/flags.go` is missing from the section.

## Open questions

<!-- none — decisions recorded in .procoder/ask/answers.md, 2026-12-02 -->
