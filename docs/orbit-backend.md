# Run the backlog in Kuvryn Orbit

By default procoder keeps milestones, epics, stories, bugs, sprints and
todos as Markdown under `.procoder/backlog/` and `.procoder/todo/`. A
repository whose team tracks work in [Kuvryn Orbit](https://orbit.azrty.com)
can keep the backlog there instead. The commands stay the same and so do
their refusals, but the objects live in Orbit. A story is approved by a
person reviewing its evidence in Orbit, not by a checkbox in a diff.

Orbit mode covers the backlog, sprints, todos, ADRs, specs and plans. The
ask ledger, lessons, debt markers and `.procoder/state/` stay files in the
repository either way.

## Turn it on

### 1. Configure the repository

In `.procoder/config.toml`:

```toml
[backlog]
backend = "orbit"
orbit_url = "https://orbit.azrty.com"
orbit_org = "<organization id>"
orbit_project = "PROC"
orbit_board = "<board id>"
```

| Key             | What it is                                                                                   |
| --------------- | -------------------------------------------------------------------------------------------- |
| `backend`       | `files` (the default) or `orbit`.                                                            |
| `orbit_url`     | The Orbit instance. It must be `https`; plain `http` is accepted only to a loopback address. |
| `orbit_org`     | The organization ID.                                                                         |
| `orbit_project` | The project key, such as `PROC`.                                                             |
| `orbit_board`   | The ID of the board sprints run on. It must already exist (see below).                       |

With `backend = "orbit"`, a missing `orbit_*` key is a blocking finding on
the `backend` line. So is any Orbit token found in `config.toml`. The
finding names the key and never prints the value. Revoke that token in
Orbit.

### 2. Create the agent credential

In Orbit, create an agent credential (`orb_agt_…`) on the project with
four grants:

| Grant    | What procoder uses it for                                                                    |
| -------- | -------------------------------------------------------------------------------------------- |
| `read`   | Every list, board, status, check and show.                                                   |
| `edit`   | Creating issues, criteria, documents and milestones; criterion states and evidence; sprints. |
| `claim`  | Claiming a story or todo before submitting it.                                               |
| `submit` | Submitting a story's evidence for review.                                                    |

An agent can't create a board, so create `orbit_board` in Orbit first.
Where the project allows agent review (see Closing below), also grant
`transition`: procoder moves the story it approved to done. Without agent
review it never needs `transition`, since a person moves the work to done.

### 3. Give procoder the credential

On a machine where procoder works in one Orbit project, the environment is
enough:

```sh
export PROCODER_ORBIT_TOKEN=orb_agt_…
export PROCODER_ORBIT_URL=https://orbit.azrty.com
```

`PROCODER_ORBIT_URL` must name the same Orbit as `orbit_url`. Scheme and
host case, a default port and a trailing slash don't matter. Userinfo, a
query or a fragment are refused. If the token is set and the URL is missing,
or the two URLs disagree, every Orbit-mode command refuses before it sends a
request. procoder also never follows a redirect to another host.

Where procoder works in several repositories, each bound to its own project
and agent, one variable can't hold every credential. Store each one in the
operating system's keychain instead, from inside the repository:

```sh
procoder orbit login
# Store this repository's Orbit agent credential (https://orbit.azrty.com:443/<org>/PROC) — run it yourself and paste the token at its prompt:
#   security add-generic-password -U -s procoder-orbit -a 'https://orbit.azrty.com:443/<org>/PROC' -w
```

procoder prints the command and never runs it. You paste the token at the
keychain's prompt, so it never appears in procoder, your shell history or the
process list. On macOS the keychain is read with `security`, on Linux with
`secret-tool` (the Secret Service). Elsewhere, use the environment.

When `PROCODER_ORBIT_TOKEN` is unset, procoder reads the credential stored
for this repository's `orbit_url`, `orbit_org` and `orbit_project`, and sends
it only to that `orbit_url`. `PROCODER_ORBIT_URL` is then optional, and must
agree if set. A token in the environment always wins over the keychain.

**What the binding defends against, and what it doesn't.** It stops an edit
to a repository file from sending your token somewhere else: changing
`orbit_url` in `config.toml` alone makes procoder refuse rather than follow
it. From the keychain, the credential is stored under `orbit_url` itself, so
an edited `orbit_url` finds nothing stored. Changing `orbit_project` reads the
credential you stored for that other project, sent to the same Orbit. The
whole `orbit_url`, path included, is part of what the credential is stored
under, so an Orbit served under a path never shares one with another on the
same host. `orbit_org` and `orbit_project` may not hold a `/`, a space or a
control character, so two bindings never share a keychain item.

It doesn't defend against whoever controls the environment or the keychain.
Anyone who can set both variables, or store a keychain item, decides where
the token goes. That includes an agent whose shell you let it change. The
keychain isn't a wall against an agent either: an item stored with the
command above is readable by any process running as you, without a prompt.
The procoder daemon reads it too when a command it runs has no token in the
environment. Its socket is yours alone, so that gives no one a credential
they couldn't already read.

### Which Orbit versions work

Every Orbit-mode command first reads the server's API version. A server on
a different major version is refused, naming both versions. A server newer
only in its minor version works without a word: procoder uses only what its
client was built against, and the newer client reaches procoder as a
dependency update on main, shipped with the next release that carries a
real change. So an Orbit upgrade within one major version does not need a
procoder upgrade.

## Day to day

### Creating work: draft, then push

In Orbit mode, `backlog milestone|epic|story|bug`, `todo add`, `adr new`,
`spec template` and `plan template` print a draft with a `Kind:` header.
You fill it in, keep it wherever you like, and push it:

```sh
procoder backlog push story.md
# created PROC-123 https://orbit.azrty.com/issue/PROC-123
```

`push` applies the same checks file mode applies: a real description,
testable criteria, a severity on a bug, the spec and plan controllers on a
spec or plan. A draft with any gap sends nothing. Before creating anything,
`push` searches the project for the same kind, title and parent, and
refuses with that key if it already exists. If a push is interrupted
between creating the issue and adding its criteria, pushing the draft again
finishes it.

- A story's `Epic:` names the epic by key (`PROC-12`) or by its exact
  title.
- An epic's `Milestone:` adds the epic to that milestone.
- A milestone may state `Target: YYYY-MM-DD`. Without one it is created with
  no target date; procoder never invents one.
- An ADR is created as a `proposed` decision record. Only a person can
  accept it in Orbit. `Supersedes: PROC-ADR-n` takes effect when they do.

`backlog seed <spec>` reads the spec document, applies the spec controller,
and prints an epic draft plus one story draft per criterion. The stories
name the epic by title, so you can push the epic first and the stories
after it.

### Recording evidence per criterion

In Orbit, each acceptance criterion has its own state and its own evidence.

```sh
procoder backlog criterion PROC-123                 # list the criteria
procoder backlog criterion PROC-123 2 met \
  --commit 4f1c2a9 --url https://ci.example/run/88 --note "suite green"
procoder backlog criterion PROC-123 3 not_applicable
```

Each `--commit`, `--url` or `--note` becomes an Orbit evidence ref linked to
that criterion, and then the criterion's state changes:

- `--commit` must name a commit in this repository. procoder links it
  through the https address of the `origin` remote.
- `--url` must be https.
- `--note` holds up to 8192 bytes. Its first line is the note's label
  in Orbit, and the whole text is its body.

A criterion can't become `met` without at least one linked piece of
evidence.

### Closing

`backlog close story <KEY>...` and `todo close <KEY>` read the issue from
Orbit and refuse unless:

- it has a description;
- every required criterion is `met` or `not_applicable`;
- every `met` criterion has evidence linked;
- the gate is clean;
- the suite is green, under `[test] policy = "block"`.

Then procoder claims the issue and submits its evidence once:

- `pass` for each `met` criterion, with its evidence listed;
- `unknown` with the note "not applicable" for a `not_applicable` one,
  never `pass`;
- the repository and `HEAD`.

What happens next depends on the project's agent policy in Orbit (Project
settings → Agent work):

- **Agent review allowed** ("Let an agent approve its own work"): the
  agent that submitted approves its own review, and procoder then moves the
  story to done through the workflow's transition that resolves it as done.
  Close prints "approved" and "is done in Orbit". Orbit counts it as an
  ordinary approval and its audit log records that the agent made it.
- **Agent review refused** (the default): close prints "submitted, awaiting
  review" with the link, and a person decides in Orbit. Who may is the
  project's call: by default someone other than the person who operates the
  agent, unless the project also allows operator review.

Until the review is decided, Orbit refuses every agent write to the issue,
so a submitted story can't be edited or carried. A close rerun on a story
awaiting review approves it where agent review is allowed, after judging
the gates again, and otherwise reports it still awaiting review. procoder
approves only its own submission: another agent's stays with its reviewer,
and the close exits 0 without judging the gates.

When the approval lands but the move to done does not, close prints
"approved but not done" and exits 1. Rerun it: a story this agent approved,
with no claim still open on it, is moved to done without a second claim or
submission. The transition it takes resolves the story as done: one whose
default resolution is "done", or one into a done status that asks for no
resolution. Where the workflow offers neither, move it in Orbit.

If the submission times out, procoder sends it again under the same key, so
Orbit can't record it twice. If Orbit refuses the submission, procoder
releases the claim. A batch close paces its claims under Orbit's limit of
10 per minute.

`backlog close epic <KEY>` refuses while any child isn't done. When every
child is done, it tells you to close the epic in Orbit. `backlog close
milestone <id>` does the same one level up: it lists the milestone's
issues, refuses while any isn't done and names them, and when all are done
tells you to mark the milestone reached in Orbit. procoder never moves an
epic to done or a milestone to reached; the only issue it ever moves is a
story it just approved under agent review.

### Sprints

```sh
procoder sprint open "ship orbit mode" --ends 2026-12-17 PROC-123 PROC-124
procoder sprint pull PROC-125
procoder sprint carry PROC-124 blocked on the auth rework
procoder sprint status
procoder sprint close
```

Orbit starts a sprint only with an end date, so `--ends` is required.
The stories named after the date are added while the sprint is still
planned and then it starts, so Orbit counts them as committed at start.
If any of them is done, missing, or in another sprint, nothing is created.
A story pulled after the start is a late add in Orbit's sprint report, as
it should be; pull the plan on `open`, not after it.

`carry` writes its reason under `## Carried` in the story's description.
A story awaiting review can't be carried: `carry` says so before writing
anything. `close` refuses while a committed story is neither done nor
carried, and names any that are still awaiting review, so a sprint only
closes with nothing unfinished in it. If a story was added in Orbit after procoder read
the sprint, Orbit refuses the close rather than moving that story, and
procoder asks you to rerun. `pull` judges each story on its own: a done or
unknown one is refused by name while the rest still pull. Orbit runs a
sprint for at most 56 days, counting today and the end date, so `--ends` may
be at most 55 days away; a later date is refused before anything is
created. A person writes the
retrospective in Orbit, and the next `sprint open` refuses while it's empty
(`[sprint] retro = "off"` turns that off).

### Reading

`backlog list`, `backlog board`, `todo list`, `todo show <KEY>`,
`spec|plan list|check`, `adr list|check` and `procoder status` read Orbit.
They print the same shapes as file mode, with Orbit keys as IDs. If Orbit
can't be read, they print NOT checked, never an empty board. `procoder
status` reads Orbit within its 3-second budget. `procoder check`, the gate,
never contacts Orbit.

Orbit stores a spec or plan as a document and hands its Markdown back with
backslash escapes added: `[S-1]` comes back as `\[S-1\]`. `spec check`,
`plan check` and `backlog seed` remove those escapes outside code before
the controllers read the text, so a spec that passed when you pushed it
still passes. A migrated document ends in a `procoder-id:` line; it is
dropped before checking, and the name in it is the name the spec's
recorded answers are found under. `procoder ask` reads the same documents
and puts their open questions to you with everything else it asks; when
Orbit can't be read it says so and asks the rest. The gate and the hooks
never contact Orbit, so they don't see those questions.

## Migrating an existing repository

A repository that already has a file backlog moves into Orbit with
`procoder backlog migrate`. It keeps the history: each story is created on
the day its file says, finished on the day git says, and a closed sprint
keeps its real start and close. The velocity and sprint reports then
describe past work as it happened, not as of migration day. One command
previews, one runs, one proves, and one removes the files.

**What it needs, beyond the day-to-day setup.** Migrating writes history, so
the credential needs more than the four grants above:

- the `transition` grant, because finished stories are moved to done;
- the `history` grant, and the `history` credential scope on the credential;
- an operator who holds `history.write` on the project. The built-in Owner,
  Administrator and Project administrator roles have it; nobody else does by
  default. Without it the first historical write is refused with a 403 and
  the run stops, with everything before it recorded.

Set `PROCODER_ORBIT_TOKEN` and `PROCODER_ORBIT_URL` as in step 3. A
repository with no `orbit_url` yet takes its Orbit from `PROCODER_ORBIT_URL`
alone, and can't use the keychain until it has one; a repository that has it
must agree. Name the target with `--org`, `--project`
and `--board` (or the `[backlog]` keys). Create the board in Orbit first.

### 1. Preview

```sh
procoder backlog migrate
```

This reads every milestone, epic, story, bug, sprint, todo, ADR, spec and
plan, prints the Orbit object each becomes and a count per kind, and sends
no write request. It lists, and exits 1 on, anything that would stop an
apply:

- a file it could not read or parse;
- a broken reference (a story naming an epic or sprint that is not there), or
  a second open sprint;
- an open sprint with no stated end date (see below);
- a done story or todo with an unchecked (`- [ ]`) criterion, or one that was
  done in git history over a criterion still open, named by file.
  Orbit refuses to complete an issue while a criterion is open
  (`checklist_incomplete`), which used to surface only part-way through
  `--apply`. Mark the criterion `- [-]` (not applicable) if the work was
  finished without it, or make the item `Status: cancelled YYYY-MM-DD` if
  it was dropped;
- a field Orbit cannot carry. `--apply` refuses while one stands, so nothing
  is quietly dropped. Examples: a header with no place in Orbit, an Evidence
  section over 8192 bytes, a sprint goal over 2000 characters, a closed
  sprint that ran longer than 55 days. (A title over 500 characters is
  carried: the summary is cut, the description starts with the full title,
  and the preview notes it.)
- a target project that already holds issues this migration did not create,
  which `--apply` refuses before its first write;
- a story committed to a sprint that an earlier run already closed in Orbit,
  which can no longer be scoped.

Orbit must speak API 0.6.0 or newer (historical documents and decision
records, and a milestone without a target date). Against an older Orbit the
preview says so, and `--apply` and `--verify` refuse before anything is sent.
**Dropped work and criteria that do not apply.** A story or todo with
`Status: cancelled YYYY-MM-DD` (a bug is a story) is moved through the
workflow's transition into its cancelled category, resolved `wont_do` unless
the transition names a default, dated on the file's date the way `done` is.
Its criteria are carried as they stand, so one still `- [ ]` stays open.
An epic, milestone or sprint with that status is reported, not carried, and
so is any other spelling (`canceled`). A criterion written `- [-]` is sent as
`not_applicable`, keeping its text and note. `--verify` accepts a cancelled
issue for a cancelled file and still reports a file that says done against an
issue Orbit holds cancelled, or the reverse. A cancelled story committed to a
sprint the migration closes is not unfinished: Orbit's close counts it as
cancelled and expects only the rest. A story that git saw done and the file
now says open or cancelled is carried in its history, with one rule about
criteria. A criterion git first saw after the last done step was added with
what came next, so it is added to the checklist as a dated write on the day
the line appeared, after the done step replays. A criterion that was already
in the file at the done step and is still `- [ ]` is something Orbit cannot
record, since it refuses a done step over an open criterion and marking it
met would be false: the preview names the file and criterion as a problem, and
`--apply` writes nothing. Mark it `- [-]`, or the item `Status: cancelled`
if it was dropped.

In Orbit mode a cancelled issue is finished, not done: `close` says it is
cancelled and leaves it, epic and milestone closes and `sprint close` do not
wait on it, and the status lines count it apart. A pushed draft's `- [-]`
criterion is created as `not_applicable`; `seed` makes no story for a `- [-]`
line in a spec.

A milestone file may state `Target: YYYY-MM-DD`; one that does not is created
with no target date. An ADR is carried as a decision record dated on its
`Date:`:

| The file says        | Orbit gets                                                            |
| -------------------- | --------------------------------------------------------------------- |
| `accepted`           | an accepted record, decided on its date                               |
| `proposed`           | a proposed record (it has no decision date)                           |
| `rejected`           | a rejected record, decided on its date                                |
| `deprecated`         | a deprecated record, decided on its date                              |
| `superseded-by-NNNN` | an accepted record; Orbit flips it to superseded when NNNN is created |
| anything else        | a problem the preview names (a bare `superseded` has no successor)    |

A record that replaces an older one (by `Supersedes:` or the older file's
`superseded-by-NNNN`) is created with `supersedes`, and Orbit applies it when
the successor is accepted. Orbit refuses a record created superseded, so the
migration never sends one. The preview reports as problems what Orbit would
refuse: a successor dated before the record it supersedes, one that supersedes
a record that is not accepted (or deprecated), a second successor of the same
record, and an older file that says `superseded-by-NNNN` while NNNN is not
accepted (it would stay accepted in Orbit).

An epic whose `Spec:` fingerprint no longer matches the spec is a note, not
a problem: the epic carries its recorded line as written, so the drift stays
visible in Orbit.

**Open sprints need an end date.** Orbit starts a sprint only with one, and
procoder sprints carry none, so none is invented. For each open sprint pass
`--sprint-ends <sprint-id>=YYYY-MM-DD` (repeatable, to the preview and to
`--apply`). The date must parse, must not be before the sprint's start and
must be at most 55 days after it: Orbit's 56-day sprint limit counts both
dates, and a date past it is refused, never cut. An id that names no open
sprint is an error.

If Orbit cannot be reached, or the token is not set, the preview still reads
and maps the files and prints `Orbit: not checked`.

### 2. Apply

```sh
procoder backlog migrate --apply
```

This replays everything in dependency order: milestones, epics, stories and
bugs with their criteria, todos, each sprint (created, scoped, started, its
stories finished, closed), then ADRs in number order with their supersedes
links, specs, and plans. Every write carries its historical time. The run
paces itself under Orbit's 300 writes a minute, prints progress per kind, and
waits out a 429 instead of failing on it. A `409 lock_timeout` (another
change held the same object) is retried too, backing off from one second,
and stops the run after six tries.

Before its first write it refuses if the project already holds issues that
this migration did not create, and says how many.

It records every step in `.procoder/orbit-map.json`: each item before its
create is sent, with the `Idempotency-Key` derived from the repository and the
procoder ID, and again after each later step. Once an item is complete its
entry keeps no key, so the finished map passes the gate's secret scan and
formatting as written. Commit that file; it stays after cleanup so an old ID
still resolves.

**Resuming.** If the run stops (network, Ctrl-C, a refused grant, a 412),
fix the cause and run the same command again. It resends every `pending`
create with its recorded key, which Orbit replays to the original issue
within 24 hours, and past 24 hours finds the issue by the `procoder-id:` line
every migrated item ends with. It then continues each unfinished item from
its first unfinished step. `--apply` exits 0 only when every item is
complete, and names how many are not when it stops.

### 3. Verify

```sh
procoder backlog migrate --verify
```

Three checks, and every mismatch is printed: the files under the migrated
directories must be exactly the items the map holds complete; each file's
SHA-256 must be the one recorded when it was applied (so an edit made after
`--apply` is caught); and each item is read back from Orbit and compared field
by field with its file. Orbit stores rich text as a document and hands back
its own spelling of it: a soft line break comes back as a space, and `&` or a
leading `--` comes back escaped. When a field differs, the file's text is put
through Orbit's own Markdown import and export and compared again, so only a
change in content counts. That comparison trusts Orbit's conversion: text the
conversion itself would drop is dropped on both sides. A field Orbit could not
convert is reported as not compared, never as a match. Exit 1 on any mismatch.

### 4. Clean up

```sh
procoder backlog migrate --cleanup
```

This runs `--verify` first and continues only if it is clean, the working tree
is clean (commit `.procoder/orbit-map.json` first), and no artifact file under
the migrated directories is untracked. It then `git rm`s every migrated file,
sets `[backlog] backend = "orbit"` and its companion keys in
`.procoder/config.toml`, and leaves all of it **staged and uncommitted**. It
prints the commit command and never runs it. Until you commit, everything it
removed is recoverable from `HEAD`.

### Afterwards

In Orbit mode a command given an old procoder ID resolves it through
`orbit-map.json` and says what it acted on. What resolves, exactly: a story,
todo or epic file name where a command takes a key (`backlog close story|epic`,
`todo close|show`, `backlog criterion`, `sprint pull|carry`) becomes its Orbit
key; a spec or plan name given to `spec check`, `plan check` or `backlog seed`
becomes its document. A name that is both a story and a todo is refused,
naming both, until you pass the key. No command takes an ADR number or a
sprint ID; those are in the map file (`adr/0002`, `sprint/<file>`) for anyone
who needs the key. The ask ledger, lessons, debt markers and `.procoder/state/`
stay files.

## Not available yet

| What              | Why                                                                                                   |
| ----------------- | ----------------------------------------------------------------------------------------------------- |
| `backlog scope`   | It compares changed files against plan files; Orbit-mode plans are documents. It says so and exits 2. |
| `backlog stalled` | It reads backlog files' git history, which Orbit mode doesn't have. It says NOT checked.              |
