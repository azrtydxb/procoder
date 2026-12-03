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
procoder never needs the `transition` grant: a person moves work to done by
approving its review.

### 3. Set the environment

```sh
export PROCODER_ORBIT_TOKEN=orb_agt_…
export PROCODER_ORBIT_URL=https://orbit.azrty.com
```

The token only ever comes from `PROCODER_ORBIT_TOKEN`. `PROCODER_ORBIT_URL`
must name the same Orbit as `orbit_url`. Scheme and host case, a default
port and a trailing slash don't matter. Userinfo, a query or a fragment are
refused. If either variable is missing, or the two URLs disagree, every
Orbit-mode command refuses before it sends a request. procoder also never
follows a redirect to another host.

**What the binding defends against, and what it doesn't.** It stops an edit
to a repository file from sending your token somewhere else: changing
`orbit_url` in `config.toml` alone makes procoder refuse rather than follow
it. It doesn't defend against whoever controls the environment. Anyone who
can set both variables decides where the token goes. That includes an agent
whose shell you let it change.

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
- A milestone needs `Target: YYYY-MM-DD`, because Orbit requires a target
  date (until Orbit #511). procoder never invents one.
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

Close prints "submitted, awaiting review" with the link. procoder never
moves an issue to done. A person does that by approving the review in
Orbit.

If the submission times out, procoder sends it again under the same key, so
Orbit can't record it twice. If Orbit refuses the submission, procoder
releases the claim. A batch close paces its claims under Orbit's limit of
10 per minute.

`backlog close epic <KEY>` refuses while any child isn't done. When every
child is done, it tells you to close the epic in Orbit. `backlog close
milestone` says NOT checked: Orbit's API can't list a milestone's issues
yet (Orbit #516).

### Sprints

```sh
procoder sprint open "ship orbit mode" --ends 2026-12-17
procoder sprint pull PROC-123 PROC-124
procoder sprint carry PROC-124 blocked on Orbit #516
procoder sprint status
procoder sprint close
```

Orbit starts a sprint only with an end date, so `--ends` is required.
`carry` writes its reason under `## Carried` in the story's description.
`close` refuses while a committed story is neither done nor carried, and
names any that are still awaiting review, so a sprint only closes with
nothing unfinished in it. If a story was added in Orbit after procoder read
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

## Not available yet

| What                                       | Why                                                                                                   |
| ------------------------------------------ | ----------------------------------------------------------------------------------------------------- |
| `backlog close milestone`                  | Orbit can't list a milestone's issues (Orbit #516).                                                   |
| Epics nested under milestones on the board | The same.                                                                                             |
| Milestones without a target date           | Orbit requires one (Orbit #511).                                                                      |
| `backlog scope`                            | It compares changed files against plan files; Orbit-mode plans are documents. It says so and exits 2. |
| `backlog stalled`                          | It reads backlog files' git history, which Orbit mode doesn't have. It says NOT checked.              |
| Moving an existing file-mode backlog       | `procoder backlog migrate` (spec `orbit-migration`).                                                  |
