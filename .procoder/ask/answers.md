# What a human decided

Written 2026-12-11 04:47 UTC. procoder reads this
file to avoid asking a question twice; edit an answer here to change what
it believes. Reword the question and it will be asked again.

## (no longer asked)

Key: 00186397d00d
Question: How should the probe items be removed from PROC?

Answer: Try through the agent (Pascal, 2026-12-04)

## (no longer asked)

Key: 04896a8efa23
Question: PR #241 is a probe that must not merge

Answer: Revert all of it, including the runner-cores line, and close #241 unmerged.

## (no longer asked)

Key: 0489b93052fa
Question: Is v3.1.1 tagged once the PRs are merged?

Answer: merge only — do NOT tag. The maintainer will say when.

## [decision] decisions.md

Key: 059da2a995a0
Question: Orbit migration: who removes the local files after migration?

- migrate prints the cleanup (the `git rm` list and the config change) only
  after reconciliation is clean, and you or the agent run it. (recommended)
- `procoder backlog migrate --cleanup` removes the files itself once
  reconciliation is clean.

Answer: migrate removes them itself (`--cleanup`) once reconciliation is clean. (Pascal, 2026-12-02)

## [decision] decisions.md

Key: 0e55323d399a
Question: Orbit backend: sprints and milestones, given Orbit #476?

Orbit refuses bearer tokens on sprints and milestones today (#476).

- phase it: issues, epics, stories, bugs, todos and close in v1; sprint and
  milestone commands refuse with a pointer to #476 until it lands.
  (recommended)
- wait: build nothing until #476 is fixed, then ship it all at once.
- v1 keeps sprints and milestones in files while issues live in Orbit.

Answer: wait: build nothing until Orbit #476 is fixed, then ship sprints and milestones with the rest at once. (Pascal, 2026-12-02)

## [decision] decisions.md

Key: 10d7ec4dad41
Question: Orbit backend: which credential does procoder use?

- an Orbit agent credential (`orb_agt_…`) from an env var, never from
  config.toml: it can claim and submit evidence; it cannot comment (#477).
  (recommended)
- a person API token (`orb_pat_…`): acts as you, but Orbit refuses it on
  claims and submissions, so close could only transition.

Answer: Orbit agent credential (orb_agt_) from an env var, never config.toml. (Pascal, 2026-12-02)

## (no longer asked)

Key: 15d3d463178f
Question: Track the flaky e2eprobe test?

Answer: Fix it now — plant the credential in a temporary repository (Pascal, 2026-12-04)

## [decision] decisions.md

Key: 1fa19a825d48
Question: How procoder follows Orbit's minor API versions

Orbit publishes a client for every API minor version, sometimes several a
day, and procoder warned on every Orbit command whenever the server was a
minor version ahead. Two releases in two days (3.14.1, 3.14.2) existed only
to silence that warning; the client library itself rates a newer minor as
compatible.

- Stop warning on a newer minor (a different major still refuses); a gomod
  Dependabot entry opens client bumps, which merge to main and ship with
  the next release that carries a real change. (recommended)
- Keep the warning; bumps still ride along to the next real release.
- Warn only once procoder falls five or more minor versions behind.

Answer: Stop warning on a newer minor; a gomod Dependabot entry opens client bumps, which merge to main and ship with the next real release. procoder doctor was proposed to show the gap, but doctor never contacts a server, so the red Dependabot PR is the signal instead. 3.14.3 still ships v0.29.0 now. (Pascal, 2026-12-10)

## (no longer asked)

Key: 2101f169020f
Question: #211 asks for a claim the issue record contradicts

Answer: Write it accurately. unlazy and agent-skills are named as SOURCES in influences.md; the convergence argument is made only for the gate and evidence-gated closes, which predate the 2026-08-26 research sweep.

## [decision] decisions.md

Key: 22385ea67300
Question: Orbit backend: how does a create reach Orbit without breaking "procoder never writes behind your back"?

Today `backlog story|epic|bug`, `todo add` and `backlog seed` only print the
file and the agent writes it. In Orbit mode something has to call the API.

- draft-then-push: the command prints the same Markdown template; the agent
  fills it in a draft file and `procoder backlog push <draft>` validates it
  and creates the issue, printing the key. One explicit write step, same
  templates, same validation as today. (recommended)
- direct: `procoder backlog story <title>` creates the issue in Orbit
  immediately and prints the key; the agent then edits it in Orbit.

Answer: draft-then-push: the command prints the template, the agent fills a draft, `procoder backlog push <draft>` validates and creates the issue. (Pascal, 2026-12-02)

## [spec] marketplace-strategy

Key: 2719610abe64
Question: Which version of the Agent Plugins specification is current? (Research indicates v1.0.0 at agent-plugins.org)

Answer: Keep open, deliberately. Not researched now, and the recorded "v1.0.0"

## [spec] marketplace-strategy

Key: 27d0beff60e8
Question: What is the timeline for each marketplace review cycle?

Answer: Keep open, deliberately. Not researched now.

## (no longer asked)

Key: 2d2e81cade64
Question: The tracked-tree gate is 787 gitleaks process startups — batch it?

Answer: Batch above a threshold — one whole-tree gitleaks scan when the path set is large, per-file below it, so a three-file commit does not scan a monorepo.

## (no longer asked)

Key: 2e68c781af56
Question: or automatic (hook/post-tool-use/merge)? -- A: Manual by default, automatic in merge flow only. A periodic background poll is Part B if the user wants it.

Answer: Manual by default, automatic in the merge flow only. A periodic background poll is Part B, only if the user wants it.

## [decision] decisions.md

Key: 2ebf4f884047
Question: The ask queue reports 13 open questions; four of them look answered already. Fix the queue or answer the list?

**Decided: the list was answered directly, and the defects it named were fixed
in #257 (with #256's records).** The round of eight answers was recorded in
`answers.md` (107, 117, 60, the copilot-leak cadence, and the four
marketplace-strategy questions kept open on purpose). The key-instability
mechanism shipped as `answers.KeyStable` + `answers.Settled`: a question is
keyed by its words, not its line breaks, so a reflow keeps its recorded
answer while a reworded question is asked again; stores written under the
legacy key keep reading as settled. The `-F <file>` gap shipped alongside it:
the gate now reads the body of the heredoc the command writes to the named
file, so an acknowledgment in `cat > msg.txt <<'EOF'` reaches the obligation
it was written to clear. The store flake the heading was written about is
issue #255, and the format decision was re-filed under its stable key, since
its original record was keyed by a hash of the section's text as written —
the exact orphaning this fix exists to stop.

Shown the queue to decide what actually needs a human, and the count does not
match its own ledger. Three observations, each from a command:

- The `format` decision is recorded — `.procoder/ask/answers.md` carries it
  under `Key: 87246294ecbe`, question text and all — and `procoder ask` now
  issues the same question under `Key: 5134e4878619`. The lookup misses, so an
  answered question is re-asked.
- Three spec questions (Q6, Q8, Q9 of `auto-copilot-leak`) carry their answer
  _inside the question text_ as `-- A: …` and are still queued. An answer that
  shipped in the question's own body is an answer the matcher cannot see.
- `procoder ask --file` refuses a plain `## <question>`/`Answer:` file and
  demands `Key:` + `Answer:` pairs, then reports "1 of them answer a question
  no domain is asking" when the key is stale. That message is the symptom; the
  stale key is the cause.

So "13 questions need a human" is partly a queue defect wearing a queue. Where
the work goes first changes what the next reading of the queue means: after a
fix it is trustworthy, by observation it is merely shorter. The load-dependent
store test it named is issue #255, and the `-F <file>` message gap it named is
fixed in #257 alongside the key mechanism, so the heading's own "two sharper
things" are both off the list.

- Chase the key instability first: find what the key hashes, make it survive a
  question being reflowed or re-collected, and let the true open list fall out
  of the fix. Costs an investigation in the ask package and a test that a
  prettier rewrap does not orphan an answer.
- Answer Q6–Q9 now under the keys QA.md currently prints, then read the queue
  again. Cheap, and it separates answered-but-re-asked from genuinely open by
  observation rather than by reading code — though it re-answers three things
  the ledger already holds.
- Take the queue at face value and answer all 13 in one pass, defect-hunting
  only what resurfaces afterwards. Never asks a question twice for a bug's
  sake; slowest to the truth about the queue.
- Treat the queue as noise for now and work on something else: the four spec
  questions are attached to specs that are not in this release, and the two
  findings already on record (the load-dependent store test, the `-F <file>`
  message gap) are the sharper things in the tree.

Answer: Fix the queue — its defects shipped as `answers.KeyStable` +

## (no longer asked)

Key: 316e8a1284d0
Question: Finish the live Orbit check's human steps?

Answer: Claude does them itself (Pascal, 2026-12-04): "you do it, do not bother me with this"

## [decision] decisions.md

Key: 31c0cf7eb549
Question: Orbit migration: which artifacts move beyond the backlog?

The backlog (milestones, epics, stories, bugs, sprints, todos) moves.
Orbit has no document store (filed Orbit #489).

- ADRs
- specs
- plans
- none: everything else stays in the repository

Answer: ADRs, specs and plans all move to Orbit (Orbit #491 for decisions, #489 for documents). (Pascal, 2026-12-02)

## [decision] decisions.md

Key: 32c593577d60
Question: #317: how a person consents to self-upgrade from an agent session

`self-upgrade` needs a typed yes on a terminal; an agent's shell has none.
An agent must never be able to consent for itself.

- Checksum handshake: `self-upgrade` prints version, URL and SHA256;
  `self-upgrade --confirm <sha256>` installs only that verified artifact.
- Host consent: allow `--yes` only when the host signals a human approved
  the tool call (varies per host; Claude Code's permission prompt).
- Ask-file: write the pending upgrade to `.procoder/ask/`, install on the
  recorded answer.

Answer: Both the checksum handshake (--confirm <sha256>) and the ask-file path. (Pascal, 2026-10-16)

## (no longer asked)

Key: 32f242effa43
Question: Which of #177 and #181 is next, given #172 and #175 are both in review?

Answer: #181 (procoder prune) — already specified with guardrails agreed, start immediately

## [decision] decisions.md

Key: 3d98119cde0d
Question: Orbit backend: what does a procoder close do in Orbit?

- submit evidence (a Submission with per-criterion results, repo and
  revision) and let a human approve the review in Orbit; procoder reports
  "submitted, awaiting review". (recommended — Orbit's model)
- transition the issue straight to done after procoder's own checks pass.

Answer: submit evidence as an Orbit Submission and let a human approve the review in Orbit. (Pascal, 2026-12-02)

## [decision] decisions.md

Key: 3e1f28ce0ab2
Question: What the release job authenticates to the Homebrew tap with

The fine-grained token behind HOMEBREW_TAP_TOKEN expires in a year at most
(the azrtydxb organization's limit), and the release breaks the day it
lapses.

- A private GitHub App (azrtydxb-tap-updater) installed on the tap alone
  with Actions: write; the release job mints a one-hour token from its
  key, which does not expire. (recommended)
- Lift the organization's token lifetime limit and create a token that
  never expires.

Answer: the GitHub App; an expiring token is not acceptable. (Pascal, 2026-12-11)

## (no longer asked)

Key: 3e59374380b3
Question: Scope of v3.1.1: does it wait for #186 and #188?

Answer: yes — do #186 and #188 too. The maintainer tags, not me.

## [decision] decisions.md

Key: 4418a2a0ea9b
Question: Does Orbit #512 still block merging the Orbit backend?

The spec makes #512 (info.version not bumped for documents and historical
writes) a merge precondition. Since then #508 shipped: kuvryn-orbit-go
v0.2.0 is published from Orbit 1de7751, which has documents, decision
records and note bodies, and production runs that build. procoder requires
that tag. The remaining risk is a different Orbit server that also reports
0.2.0 but predates them: there, document commands say "this Orbit has no
document store" and a note body is refused by Orbit with its reason.
Nothing fails silently.

- Drop it as a merge precondition; keep #512 open as a follow-up in the
  spec. (recommended)
- Keep it: open the PR now, merge only after #512 lands.

Answer: drop #512 as a merge precondition; it stays open in the spec as a follow-up. (Pascal, 2026-12-03)

## (no longer asked)

Key: 4492374ff766
Question: File the two Orbit activity-feed problems?

Answer: File both (Pascal, 2026-12-04)

## (no longer asked)

Key: 50fd66883d00
Question: ST1005: error strings should not be capitalized (staticcheck) (lint) — is this finding worth fixing here, or a false positive to be explained?

Answer: False positive: "Orbit" is the product's name, a proper noun, and every Orbit error procoder prints starts with it. (Pascal, 2026-12-10)

## [decision] decisions.md

Key: 51e30d05938a
Question: Contributor PR #304 (uv.lock scanning, AdamMagued)

- Approve its CI run and review it.
- Leave it for later.

Answer: Approve its CI run and review it. (Pascal, 2026-10-16)

## (no longer asked)

Key: 5517b4921f0f
Question: Does the decisions queue and its principles change ship in v3.1.1, or wait?

Answer: in v3.1.1 — ADR 0003 governs major, and 2.0.1 already shipped new enforcement in a patch

## [decision] decisions.md

Key: 57a40e63cd33
Question: Start building `procoder backlog migrate` now, or after the Orbit PRs land?

The migration spec (orbit-migration) is COMPLETE; building it waited on
Orbit #509, #510 and #511, which are now being implemented as PRs.

- Start now, against the Orbit branches through a temporary client, and
  move to the published tag before the procoder PR merges (the way the
  backend was built). (recommended)
- Wait until the three Orbit PRs are merged, deployed and a client tag is
  published, then build.

Answer: "it should already been merged" — nothing of it was built or merged (Orbit #509/#510/#511 still in progress, no client tag); taken as: do not wait, build migrate now against the Orbit branches. (Pascal, 2026-12-03)

## (no longer asked)

Key: 589e295ae053
Question: How should a re-wrapped open question keep its recorded answer?

Answer: Leave it (Pascal, 2026-12-04)

## [decision] decisions.md

Key: 5a473620fb86
Question: The 3.6.0 changelog is dated a day before the tag — correct it?

The entry reads `## 3.6.0 — 2026-09-09`. The release commit merged on the
9th; the tag went out on the 10th because the first tag run failed on
Windows and had to be re-cut after the fix.

CI extracts that entry verbatim as the release notes, so the published
notes will say the 9th while the GitHub release itself is dated the 10th.
Nobody is misled about what shipped — only about which day.

- leave it: the content was finalised on the 9th, and a one-day
  discrepancy in a date is not worth another PR, another full CI cycle,
  and a third tag re-cut.
- correct it to 2026-09-10 before the release job is allowed to stand:
  the changelog is the release notes, and a date in them should be the
  date. Costs a PR, a CI cycle, and deleting and re-cutting the tag
  again — which is only safe while nothing has been published.
- correct it in the next release instead, so 3.6.0 ships as-is and 3.7.0
  carries a fixed date for its own entry.

Answer: Correct it in the 3.7.0 release PR: the CHANGELOG.md heading becomes 2026-09-10. The published 3.6.0 release notes are left as they are. Chosen by Pascal on 2026-09-23.

## [decision] decisions.md

Key: 5b76032ac137
Question: Which of the pi integration's claims are backed by a measurement?

Three were written down and none of them held, so the honest record is the
correction rather than the claim. What is true now, each with the command that
produced it:

- **The commit gate blocks, live, before the shell runs.** A nested pi session
  asked to `git commit -m x` over a staged unformatted file reported the gate's
  own two findings, and `git log` showed only the prior commit: nothing landed.
  pi's own `agent-loop.js` awaits `beforeToolCall` and returns an error tool
  result on `block` before executing the tool, which is what the run showed.
- **The gate does not check formatting in a repository that has not adopted
  procoder.** In one scratch tree with `.procoder/` absent, a staged file that
  `gofmt -l` names reported `1 file(s) not formatting-checked, 0 blocking`; the
  same tree with `.procoder/config.toml` present reported `1 unformatted` and a
  blocking finding. The scope line in the report says this in as many words.
- **A tool result I described as evidence never existed.** The session record
  for the call in question holds `fixture ready` with `isError: false`, and the
  refusal text I quoted appears nowhere in the session file, the repo, or the
  binary. It was invented, escalated, and put in this file.

No option is offered for the third line: it is recorded so the next session
treats a claim in here as needing a command behind it, and so nobody re-derives
the staged-index story from a run that was actually about gate scope.

Answer: Record the correction rather than the claim. Measured and standing:

## (no longer asked)

Key: 612a37231e9b
Question: Label #209 and #211 roadmap alongside #194?

Answer: yes, label both

## [decision] decisions.md

Key: 635fa182545e
Question: Who releases the sprint-scope verify fix

The fix (branch fix/migrate-sprint-scope-once) unblocks momo's Orbit cleanup;
another agent is also working on procoder.

Pascal (2026-12-07): this session releases it.

- This session merges the PR and cuts the release itself, then updates the
  plugin and finishes the momo cleanup. (recommended)
- This session stops at a merged PR; the other procoder agent ships it in its
  next release.

Answer: This session merges the PR and cuts the release itself (Pascal, 2026-12-07). Done: the fix shipped as #374 in 3.14.0.

## (no longer asked)

Key: 64c8f442aa14
Question: File the delegation-scope bug in Orbit?

Answer: Don't file it (Pascal, 2026-12-04)

## (no longer asked)

Key: 6617364d8670
Question: Which of #177 and #181 is next, given #172 and #175 are both in review?

Answer: #181 (procoder prune) — already specified with guardrails agreed, start immediately

## (no longer asked)

Key: 6625130ff945
Question: The gitleaks batching premise was wrong — batch, or run concurrently?

Answer: Run the per-file scans concurrently. It attacks process startup directly, scans exactly what it scans today, and does not depend on the whole-tree figure I got wrong.

## (no longer asked)

Key: 6684d6433b84
Question: What is next after v3.3.0?

Answer: All six roadmap issues. Done: #194/#209/#211 in #227, #189 in #229, #192 in #228, #190's spec in #232 and #234.

## (no longer asked)

Key: 6a10163993b1
Question: The principles hook delivers 2KB of a 10KB document — what do we do about it?

Answer: Option 1 — measure both mechanisms, then fix the delivery. Done in #266 (merged): the PostToolUse payload is budgeted to the preview size (a keep part competes under the reserved limit, and what cannot fit is named in the omission notice), the SessionStart payload is left whole and made checkable, with the receipt check pinned inside the inlined window.

## [decision] decisions.md

Key: 732ea67b3c2e
Question: How the Homebrew tap learns of a release

azrtydxb/homebrew-tap regenerates its formula with an `update-procoder`
workflow. Its hourly schedule never fired once in eleven hours, including
three hours after it was re-registered, while every run started by hand
succeeded.

- procoder's release job starts the tap workflow after publishing, with a
  fine-grained token (Actions: write on the tap only) in a
  HOMEBREW_TAP_TOKEN secret; the tap's cron goes. (recommended)
- Keep the hourly cron, check again a day later, and start the workflow by
  hand after each release until then.
- Both: the release job triggers the tap and the cron stays as a backup.

Answer: the release job triggers the tap; the cron goes. (Pascal, 2026-12-11)

## (no longer asked)

Key: 7ab37c91b301
Question: Which Orbit issues should be filed from the live check?

Answer: File all four (Pascal, 2026-12-04)

## [decision] decisions.md

Key: 7c2eb008ba5e
Question: PR #349: run /procoder:merge now?

- run it now: watch CI and reviews, address findings, merge when green. (recommended)
- not now: leave #349 open for you to review first.

Answer: run /procoder:merge now. (Pascal, 2026-12-02)

## (no longer asked)

Key: 7fc6bb7f721b
Question: How do the 34 command files reach pi?

Answer: Register the 34 at load as pi extension commands named /procoder:<name>, reading commands/*.md and applying the twin transform in memory, with the launcher resolved from the extension's own module URL. No committed twin set. opencodeTwin moves out of the test file into a shared function both adapters use.

## (no longer asked)

Key: 815c92a8de33
Question: Close #206, whose premise does not hold for procoder?

Answer: not yet — do a deep analysis first, and close only if it is 100% certain

## (no longer asked)

Key: 856460402b0c
Question: Issue #60: who sends the awesome-ai-plugins listing PR, and how far do we go?

Answer: Keep #60 open. No listing PR is sent now, by us or by anyone — none of

## (no longer asked)

Key: 87246294ecbe
Question: `procoder format` prints content in one of four verdicts — fix the command, or the habit?

Answer: Fix the command, the first option. Given as an instruction rather than a

## (no longer asked)

Key: 8cf06ee18e2c
Question: Run a live end-to-end check of procoder's Orbit mode on PROC?

Answer: Run it now (Pascal, 2026-12-04)

## [decision] decisions.md

Key: 958528a7c9e7
Question: Which OpenTofu fix lands for #286: contributor PR #288 or our PR #294?

qinghuanandejiangshi opened #288 on 2026-09-15 ("Fixes #286"). #294 (branch
fix/infra-opentofu, ours, opened 2026-09-23) fixes the same thing. Neither
is merged. #288 is broader: it also detects `.terraform/providers/registry.opentofu.org/`,
prefers tofu when nothing points either way, and reports a missing tofu
instead of falling back to terraform. #294 only reads the lockfile. #295
(configurable binary) goes on top of whichever one lands.

- merge #288 (after review and rebase), close #294, and build #295 on #288
- merge #294, close #288 with thanks and an explanation
- merge #294 and port #288's extra detection into it, crediting the contributor

Answer: Merge #288 (after review and rebase), close #294, and build #295 on top of #288. Chosen by Pascal on 2026-09-23.

## (no longer asked)

Key: 96707612e6f5
Question: Q2: How often should auto-copilot checks run? Manual (`copilot-leak`)

Answer: Follow best practice, which for this command means: no scheduler and no

## (no longer asked)

Key: 9c4955832543
Question: Which agent runs the procoder migration?

Answer: Register a new agent "Claude Code (procoder)" (Pascal, 2026-12-04)

## (no longer asked)

Key: 9cce24f54f87
Question: How should sprint open commit stories before the sprint starts (PROC-343)?

Answer: Stories on open (Pascal, 2026-12-04)

## [decision] decisions.md

Key: 9ddd8f7e1db9
Question: Merging today's PRs

- Merge #307, #308, #311, #312, #313 once CI is green.
- Merge #307, #308, #311, #312 now; hold #313 for the budget decision.
- Hold all for manual review.

Answer: Merge all five immediately, without waiting for CI; issues surface on the last merge and get fixed then. (Pascal, 2026-10-16)

## (no longer asked)

Key: 9ef3041f1f3b
Question: Merge PR #355 (kuvryn-orbit-go v0.7.0)?

Answer: Squash-merge now (Pascal, 2026-12-04)

## (no longer asked)

Key: a3f73c3bc2de
Question: Does the decisions queue and its principles change ship in v3.1.1, or wait?

Answer: in v3.1.1 — ADR 0003 governs major, and 2.0.1 already shipped new enforcement in a patch

## (no longer asked)

Key: a7529f7e0b7d
Question: The principles hook delivers 2KB of a 10KB document — what do we do about it?

Answer: Option 1 — measure both mechanisms, then fix the delivery. Done in #266 (merged): the PostToolUse payload is budgeted to the preview size (a keep part competes under the reserved limit, and what cannot fit is named in the omission notice), the SessionStart payload is left whole and made checkable, with the receipt check pinned inside the inlined window.

## [decision] decisions.md

Key: a9430d3fc3d7
Question: 22 epics record a spec fingerprint that no longer matches — how does the migration treat them?

The dry run on this repository reports 22 epics whose `Spec: <name> @ <fp>`
line no longer matches the spec being migrated (`procoder backlog board`
already flags the same epics as spec drift). The spec says a mismatch is a
dry-run problem, never a silent rewrite, so `--apply` refuses while any
stands.

- Amend each epic's fingerprint to the spec's current one before migrating,
  by hand or with a one-off edit: the epic then records the spec as it is
  now, and the "seeded at" trace is lost. (matches the spec as written)
- Make drift a note instead of a problem in the dry run, carry the recorded
  fingerprint as written in the epic's description, and keep it blocking
  nothing: a change to spec orbit-migration.
- Add a flag (for example `--accept-spec-drift`) that turns the problem into
  a note for one run, so the owner says so per migration.

Answer: drift is a note: change spec orbit-migration so the dry run notes spec drift and the epic carries its recorded fingerprint as written; nothing is blocked. (Pascal, 2026-12-03)

## (no longer asked)

Key: aa8ea1f17c0c
Question: Do the four large features stay open as a roadmap?

Answer: keep open, but label them roadmap/large so they stop reading as queued work

## [decision] decisions.md

Key: b19b96a1457f
Question: Orbit backend: use the published Go client now that #478 is closed?

Orbit now publishes `github.com/azrtydxb/kuvryn-orbit-go` (public,
Apache-2.0, stdlib only, generated from the contract), but it has no tag
yet; tags `v<SpecVersion>` come on the next spec-version bump.

- depend on `kuvryn-orbit-go`, pinned to its first tag; no hand-written
  client. (recommended)
- hand-write a small stdlib client for the ~25 operations, no new
  dependency.

Answer: depend on github.com/azrtydxb/kuvryn-orbit-go, pinned to its first tag; no hand-written client. (Pascal, 2026-12-02)

## (no longer asked)

Key: b2c54f852d82
Question: Remove the cached 3.1.0 plugin too, or keep it as the rollback?

Answer: Keep 3.1.0. prune's active-plus-one-previous policy stands; the rollback is worth ~45 MB.

## [decision] decisions.md

Key: b4f4c20ee5f7
Question: Close #283 when #297 merges, or keep it open?

#297 does what #283 suggested (`procoder test` and the gate carry each
failure's own output) and fixes two real ways the old parser misattributed
failures: a printed `--- FAIL:` line counted as a failure, and a package
that failed outside any test disappeared from the report. It also makes the
guard tolerate a file that vanishes mid-walk. None of this proves which
cause produced the single red CI run (34395461728).

- close it: the suggested next step is done, both plausible causes are
  fixed, and a recurrence would now carry its own diagnosis — file a new
  issue then.
- keep it open until it recurs or a quiet period passes, as the record of
  an unexplained red run.

Answer: Close it when #297 merges: the suggested next step is done and both plausible causes are fixed; a recurrence gets a new issue. Chosen by Pascal on 2026-09-23.

## (no longer asked)

Key: b55269facb93
Question: Rescope #198 and #191, and merge #200 with #201 and #204 with #208?

Answer: yes — rescope and merge now, before anyone starts on a duplicate

## [decision] decisions.md

Key: b57d64a5792e
Question: The principles hook delivers 2KB of a 10KB document — what do we do about it?

`procoder principles --hook` emits 10,281 bytes. Claude Code persists hook
output past roughly 2KB to a file and inlines only a preview, so the model
receives the first 2KB and a path. Observed directly: this session's own
SessionStart reminder reads "Output too large (9.9KB). Full output saved
to... Preview (first 2KB)", and the principles text cut off mid-sentence in
the mutation-testing paragraph. Nothing reads the persisted file, so the
remaining ~8KB never enters context.

The behaviour was documented independently by the kload plugin
(github.com/nightlionsec/kload), which hit the same cap injecting knowledge
files and named the shape: silent, order-dependent loss with a confident
receipt on top.

Two things are unknown and worth separating from what is measured. Whether
the host caps the `additionalContext` JSON field the way it caps stdout is
untested — and `maxInlineBytes` is not the mechanism to look at: in
`internal/hook/hook.go` that constant only decides whether a formatted
file's output is inlined into a message, and `additionalContext` is always
emitted on stdout as JSON, so any limit on it is the host's, not the
hook's. And the exact threshold is not established; 2KB is what one
preview showed.

- Measure both mechanisms, then fix the delivery: establish the real cap for
  stdout and for `additionalContext`, and restructure the principles hook to
  fit under it — a short always-delivered core plus a pointer for the rest,
  rather than a document that is silently cut.
- Measure both mechanisms and file what we find, deciding the fix separately:
  the measurement is cheap and the fix is a design question about what the
  principles must say in 2KB.
- File the evidence as a task and leave it: the persisted file exists, the
  agent layer (AGENTS.md, per-host rule files) carries much of the same
  material, and the loss may be tolerable.
- Do nothing — treat the preview as sufficient.

**Decided: measure, then budget the delivery (first option).** PR #266
measured both mechanisms — 5.2 KB and 7.3 KB arrive whole; 9.9 KB and
10.7 KB are persisted with only the first 2 KB inlined, so 2 KB is the
preview size, not the threshold — and restructured the delivery to fit:
the PostToolUse payload is now budgeted to the preview size (a keep part
competes under the reserved limit, and what cannot fit is named in the
omission notice rather than silently lost), while the SessionStart
payload is left whole and made checkable, with the receipt check pinned
inside the inlined window.

Answer: Option 1 — measure both mechanisms, then fix the delivery. Done in #266 (merged): the PostToolUse payload is budgeted to the preview size (a keep part competes under the reserved limit, and what cannot fit is named in the omission notice), the SessionStart payload is left whole and made checkable, with the receipt check pinned inside the inlined window.

## [decision] decisions.md

Key: b97b3a09929f
Question: An open file sprint has no end date — what does the migration do with it?

Orbit starts a sprint only with an end date. On 2026-12-03 it was decided
that `sprint open` never invents one (`--ends` is required). The migration
build currently gives an open sprint a 14-day end date, with a note: that
invents a date.

- Refuse it in the dry run until the operator states one:
  `--sprint-ends <id>=YYYY-MM-DD` per open sprint (same rule as
  `--ends`). (recommended)
- Migrate it as a future sprint (not started): its stories are carried in
  scope, and a person starts it in Orbit with real dates.
- Keep the 14-day default, printed as a note.

Answer: require a date: the dry run refuses an open sprint until the operator passes --sprint-ends <id>=YYYY-MM-DD; no date is invented. (Pascal, 2026-12-03)

## (no longer asked)

Key: bdef8e3588e5
Question: Does `procoder prune` delete, or print what it would delete?

Answer: report by default, delete on --apply — the safe thing stays the default and the reclaim still happens in one command

## [spec] auto-copilot-leak

Key: be2c71e4e25a
Question: Q2: How often should auto-copilot checks run? Manual (`copilot-leak`) or automatic (hook/post-tool-use/merge)? -- A: Manual by default, automatic in merge flow only. A periodic background poll is Part B if the user wants it.

Answer: Manual by default, automatic in the merge flow only; a periodic background poll is Part B if the user wants it. (Pascal, 2026-12-04, re-recorded after Orbit re-wrapped the question)

## [decision] decisions.md

Key: c02f75b2d860
Question: `procoder format` prints content in one of four verdicts — fix the command, or the habit?

While building the pi adapter, three files were emptied by the documented
workflow: `procoder format <file> > <file>`. `formatCmd` writes the formatted
content only in the `Unformatted` branch; `Clean`, `OutOfScope` and `Unchecked`
each print a one-line banner and no content, so the redirection that is correct
one moment replaces the file with a banner the next. It happened three times in
one session, including to files that had just been checked as clean, and the
recovery for an uncommitted file was to rewrite it from memory.

`procoder check` caught all three (an unformatted markdown file, a package.json
that would not parse, fifteen tests failing) — the gate worked, but after three
writes rather than before any.

- Change the contract: stdout of `procoder format` is always the file's
  formatted bytes, in every verdict, with the banner moved to stderr. The
  documented pipeline then idempotent and safe by construction, and the cost is
  re-printing a file nobody asked to change. Touches AGENTS.md's wording, the
  command's own text in commands/, and the hook docs.
- Keep the contract and only warn: extend the banner to say "no content follows,
  do not redirect this over the file". Costs nothing, prevents nothing — the
  next coder pipes it anyway and reads the banner afterwards.
- Leave the command alone, record this as a lesson, and let the adapters
  (which are the main users) keep handling the four verdicts themselves.

Answer: Fix the command, the first option — given as the instruction "FIX ALL

## (no longer asked)

Key: c649842b7895
Question: Does the pi adapter match the Claude hook set, or use what pi offers?

Answer: Advantage where pi genuinely offers it, parity otherwise — `tool_result` for the post-write findings, per-turn handoff and unasked-decision on `agent_settled`, and docs/portability.md states plainly where pi has more than Claude rather than leaving the rows looking equivalent.

## (no longer asked)

Key: c6ae2c5e09ef
Question: Issue #107 is not reachable — close it, or ship the comment too?

Answer: 1a — close it with the evidence, AND ship the comment. The `.js`

## (no longer asked)

Key: c9c26deda0a7
Question: Which is the next piece of work?

Answer: #193, merge-conflict discipline

## [decision] decisions.md

Key: cea6201f39c8
Question: Orbit backend: what shape does the integration take?

procoder's backlog/sprint/todo is regex-parsed Markdown with no storage
interface; `[planning] method = "bmad"` is the only seam and it is read-only.

- backend mode: `[backlog] backend = "orbit"` — the backlog, sprint and todo
  commands read and write Orbit; close controllers keep their rigor and
  submit evidence there. Files are not written in this mode. (recommended)
- one-way sync: files stay the source of truth, `procoder backlog push`
  mirrors them into Orbit.
- read-only view, like bmad: status and board read Orbit, nothing writes.

Answer: backend mode: [backlog] backend = "orbit"; backlog, sprint and todo commands read and write Orbit, no local files in that mode. (Pascal, 2026-12-02)

## [decision] decisions.md

Key: d085d4432a0f
Question: Who approves agent work in Orbit when procoder's gates pass

Pascal (2026-12-04): the agent should approve its own work when procoder's
gates say it is done, with no person in the loop. Orbit refuses every agent
reviewer, and a designated reviewer service may not approve its own
operator's agents (owner decision 2026-10-27).

- A separate "procoder gate" reviewer service, designated on the project and
  allowed under a new project setting to approve its own operator's agents;
  `procoder` approves with that credential only after the close's gates
  pass; labelled not independent. (recommended)
- Let the submitting agent approve its own submission under a project
  setting; no second identity.

Answer: The submitting agent approves its own submission, and the approval counts as an ordinary one. Whether agents may approve is a per-project setting: off by default (a third-party reviewer is required); when the project turns it on, its agents can approve once procoder's gates pass. (Pascal, 2026-12-04)

## [spec] marketplace-strategy

Key: d7c3720d2ad7
Question: Does the Claude Code marketplace offer a "curated" tier beyond community that requires approval?

Answer: Keep open, deliberately. Not researched now.

## (no longer asked)

Key: d9cc806ecc55
Question: `procoder wizard` (#192): what shape may it take?

Answer: Copy the `procoder run` shape — print by default, execute under an explicit flag, refuse rather than guess. Shipped in #228 as declarative markdown that executes nothing.

## [spec] auto-copilot-leak

Key: da2ab5da8026
Question: Q1: Should COPILOT-LEAKS.md be merged into LESSONS.md, or kept separate? Keeping it separate means two files to check; merging means the lessons check sees raw Copilot findings that need classification first. -- A: Keep separate. Raw Copilot notes need a human step to become a real lesson (classify the class: mechanical/judgment/taste, name the adaptation). Merging skips that step.

Answer: Keep separate. Raw Copilot notes need a human step to become a real lesson (classify the class: mechanical/judgment/taste, name the adaptation). Merging skips that step.

## (no longer asked)

Key: dad17ea6ed22
Question: ST1005: error strings should not be capitalized (staticcheck) (lint) — is this finding worth fixing here, or a false positive to be explained?

Answer: False positive: "Orbit" is the product's name, a proper noun, and every Orbit error procoder prints starts with it. (Pascal, 2026-12-10)

## [spec] marketplace-strategy

Key: de6d0d01265d
Question: Which sections of this spec's Criteria table are release blockers and which are follow-ups? [C-07] cannot be met on our own schedule — it depends on other people's review queues.

Answer: Keep open, deliberately. The spec is not gating this release, so the

## (no longer asked)

Key: de9cf4b2fb97
Question: When to merge the backlog cutover to Orbit?

Answer: Release first (Pascal, 2026-12-04)

## [decision] decisions.md

Key: e23243cc144e
Question: Orbit backend: start building now, or wait for the client tag (Orbit #508)?

Orbit #489, #490 and #491 are closed (PRs #493 and #494). The only blocker
left is that `kuvryn-orbit-go` has never been published: its CI job skips
itself on every run (filed Orbit #508).

- start now: reconcile the specs with the shipped #493/#494 API, seed the
  backlog, and build against Orbit's `pkg/orbitclient` through a temporary
  `replace`. Swap to the tag before the PR merges. (recommended)
- wait: do nothing until #508 is fixed and the first tag exists.

Answer: start now: reconcile the specs with the shipped #493/#494 API, seed the backlog, and build against pkg/orbitclient through a temporary replace; swap to the tag before the PR merges.

## [spec] auto-copilot-leak

Key: e3a6495c7e4b
Question: Q3: The `copilot[bot]` — should we also check for `copilot[bot]` as issue author? Some instances use `copilot-preview[bot]`. -- A: Check for authors matching `copilot.*\[bot\]` regex. Cover both variants.

Answer: Check for authors matching the `copilot.*\[bot\]` regex, covering both `copilot[bot]` and `copilot-preview[bot]`.

## (no longer asked)

Key: e41c4108da55
Question: Where does the pi adapter get installed from?

Answer: Global — `pi install git:github.com/azrtydxb/procoder@vX` at user scope. Nothing committed into a governed repository; the adapter resolves its launcher from its own module URL, so it never depends on what is on PATH.

## (no longer asked)

Key: e721d4e97e3f
Question: Do #210 now, before #193?

Answer: no — #193 as planned

## [decision] decisions.md

Key: ee8e5ac92626
Question: Orbit sprints: where does the end date come from?

procoder sprints are scope-boxed: `sprint open <goal>` has no dates, and
close is decided by the committed stories. Orbit's `startSprint` requires
`startDate` and `endDate`.

- `sprint open <goal> --ends YYYY-MM-DD`, required in Orbit mode; no date
  is invented, the same rule as a milestone's Target:. (recommended)
- a default length (e.g. 14 days) unless `--ends` is given.
- file an Orbit issue for open-ended (scope-boxed) sprints, and refuse
  `sprint open` in Orbit mode until it lands.

Answer: require --ends: `sprint open <goal> --ends YYYY-MM-DD` is required in Orbit mode; no date is invented, the same rule as a milestone's Target:. (Pascal, 2026-12-03)

## [decision] decisions.md

Key: eed878c6c08d
Question: The intent domain was approved before the map existed — build it or not?

**Decided: do not build it.** The fields are covered by the spec, whose
controller refuses to call it complete while any of them is empty; the
distinguishing feature is the product-owner approval, which is `approve`
rights on `spec` in #248. The map's other recommendation — take the eval
gap — stands open in #271 and is not settled by this.

Asked because the answer changed. When the question was "add an intent
stage as its own domain", the answer was yes. That was given before the
stage-by-stage map against the AI-native SDLC playbook
(`.procoder/analysis/ai-native-sdlc-map.md`, #271), which is the evidence
that argues the other way.

What the map found. `intent.md`'s fields — problem statement, proposed
outcome, affected users and systems, constraints, open questions — are
already sections of a procoder spec, and the spec controller refuses to
call a spec complete while any of them is empty. Its one distinguishing
feature over what exists is the product-owner approval before the intent is
committed, and that is `approve` rights on `spec`, already designed and
parked in #248. `analyze` already occupies the slot before the spec, though
it answers a different question: options and a recommendation rather than
the raw ask.

The cost of building it is a fifth document in front of code — intent,
analyze, spec, plan, todo — each with a template, a controller, docs and a
place in the chain every piece of work walks past.

Recorded rather than assumed settled, because a yes was given and the
grounds for it have since moved.

- Do not build it. The fields are covered by the spec, the approval is
  #248's, and the map's recommendation is to take the eval gap instead.
- Build it as its own domain anyway, as originally approved: a raw-ask
  artifact in the originator's words is worth having even where a later
  document repeats its fields, and the chain reads more like the playbook.
- Reshape `analyze` instead: widen its template to open with the raw ask
  before Question / What we know / Options. No new domain, at the cost of
  changing a shipped template every existing analysis was written against.
- Defer until #248 ships. The distinguishing feature is the approval, so
  build the artifact when there is a role that can approve it. (ask)

Answer: Do not build the intent domain — the spec already covers its fields. (Pascal, 2026-10-16)

## [decision] decisions.md

Key: eef78c51ae22
Question: #310: what the gate does when a SAST scan outgrows its 90s budget

PR #313 caps the gate's SAST leg at 90s (under the 120s PreToolUse hook).
A commit over 500 files, a slow runner, or a repo like NovaCRM (8-min
scans) now always ends "SAST was NOT run" — blocking.

- Hook-only cap: 90s when the PreToolUse hook runs the gate, the old 10m
  for a direct `procoder check` / CI.
- Keep 90s everywhere, blocking (as the PR stands).
- 90s everywhere, but an over-budget scan is a non-blocking "not checked".

Answer: Hook-only cap: 90s when the PreToolUse hook runs the gate, the old 10m for a direct procoder check and CI. (Pascal, 2026-10-16)

## (no longer asked)

Key: ef80324d83b4
Question: Error return value of `s.stdout.Write` is not checked (errcheck) (lint) — is this finding worth fixing here, or a false positive to be explained?

Answer: Fix it here: return exit 2 with the error when writing the task fails (Pascal, 2026-12-04)

## (no longer asked)

Key: f13acf27a984
Question: Issue #117 (procoder as a service): the perf case is inverted — what now?

Answer: Verbatim: "i don't care about the speed." The measurements are not the

## (no longer asked)

Key: f4733ae6d75a
Question: How many cached plugin versions does `procoder prune` keep?

Answer: 2 — active + 1 previous

## [decision] decisions.md

Key: f71d06d87d61
Question: Orbit migration: how does the existing backlog reach Orbit in the same state?

Orbit's import pipeline (dry-run, reconciliation, cutover) only takes Jira or
CSV, and CSV cannot set status (filed Orbit #488). The plain API cannot
backdate, and cannot recreate a sprint that closed months ago.

- export package: procoder writes an Orbit export package and drives Orbit's
  import pipeline; status, dates, closed sprints and history survive, and
  Orbit's reconciliation proves it. Waits on #488 and #476. (recommended)
- API replay: create every item through the normal API and transition done
  ones to done; works once #476 lands, loses created/closed dates and
  history, and needs the `transition` grant.

Answer: API replay, but keep backdated created/closed dates and history: Orbit must support historical writes through the API (filed Orbit #490). Decisions must be first-class in Orbit, not files (filed Orbit #491). (Pascal, 2026-12-02)

## [decision] decisions.md

Key: fc50169aaa4f
Question: Orbit close: where do criterion results and evidence come from?

In file mode the agent checks boxes and writes `## Evidence` in the story
file, and close judges that. In Orbit mode the spec ([S-7]) says close needs
"every required criterion met" and evidence, but not how the agent records
either. Orbit criteria carry `open | met | not_applicable`, settable by an
agent with `edit`.

- a close note: the agent writes a local draft shaped like a file-mode
  story (checked criteria + `## Evidence`) and runs
  `procoder backlog close story PROC-12 --note <file>`. procoder matches
  checked boxes to Orbit criteria by text, PATCHes each to `met`, runs the
  rigor and submits. One command, nothing new to learn, nothing stored.
  (recommended)
- separate steps: a new `procoder backlog criterion PROC-12 <n> met`
  marks criteria in Orbit, and close takes only `--evidence <file>`.

Answer: separate steps, but evidence is really linked to each criterion, not a note: `procoder backlog criterion <KEY> <n> met|not_applicable|open` with evidence (--commit/--url/--note) recorded as Orbit evidence refs carrying that criterion's ID; close takes no evidence file and requires every met criterion to carry at least one linked evidence ref. (Pascal, 2026-12-03)
