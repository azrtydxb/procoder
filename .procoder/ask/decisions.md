# Decisions waiting on a human

## Close #206, whose premise does not hold for procoder?

#206 asks for ReDoS defence — bounded, sandboxed regex evaluation — because
procoder "evaluates regex in several places that ultimately read
repo-controlled or config-controlled text".

Checked rather than taken on trust, the way #201's premise was:

- there is no `regexp.Compile` anywhere in the tree;
- the only two `MustCompile` calls with a non-literal argument build their
  pattern from constants in source (`gitx.aiIdentities`,
  `security.pyDeps`);
- `.procoder/lint/RULES.md`'s `checks` list is passed to clang-tidy as its
  `--checks` value. It never reaches a Go regex engine.

So no repository- or config-controlled text becomes a pattern procoder
compiles. The exposure the issue describes is not there.

- close it, with the evidence recorded, and reopen if a runtime-compiled
  pattern is ever introduced.
- keep it open as a standing constraint on future work — a reminder not to
  add one.

## Do #210 now, before #193?

`docs/influences.md` credits superpowers, ponytail and serena. BMad appears
in it zero times, while `internal/planning/bmad.go` has shipped since 2.0.0
and `[planning] method = "bmad"` reads BMad's own artifacts. Verified: the
integration is real and the doc gap is real.

Small, factual, and the trademark constraint is already understood — BMad
is named to describe interoperation, never as a procoder feature name.

- do it now: ten minutes, and it closes a verified gap in a provenance
  record that is currently wrong by omission.
- after #193: #193 was already chosen as the next piece of work.

## Label #209 and #211 roadmap alongside #194?

All three are documentation-positioning work: an evidence bibliography, a
comparable-projects doc, and the docs-hardening issue already labelled
roadmap. They are one cluster and none is small.

- label both roadmap: the cluster reads as direction rather than queued
  work, which is what the label was created for.
- leave them unlabelled: they stay in the ordinary queue.

## Remove the cached 3.1.0 plugin too, or keep it as the rollback?

**Decided: keep 3.1.0.** The rollback is worth 45 MB; prune's
active-plus-one-previous policy stands as written.

`procoder prune --apply` removed 3.0.0 and reclaimed 45 MB. It kept 3.1.0
deliberately: the policy is the active version plus one previous, so a
release that misbehaves has somewhere to fall back to. Removing 3.1.0 is
outside what prune will do — it would be a manual `rm -rf` of
`~/.claude/plugins/cache/procoder/procoder/3.1.0`.

The trade is a fixed ~45 MB against the one-step rollback. Note that 3.1.0
is now three releases behind and predates `release.maintainers`, so as a
rollback target it would reintroduce the false positive that blocked the
3.3.0 release commit.

- keep 3.1.0: prune's own policy, and a rollback that costs 45 MB.
- remove 3.1.0: reclaims the space; rollback then means reinstalling from
  the marketplace rather than a local directory.

## `procoder wizard` (#192): what shape may it take?

CORRECTED after reading the code. An earlier pass here claimed #192
contradicts AGENTS.md and that #200 shipped a fingerprinted approval to
gate it on. Both were wrong, and both came from grepping a summary line
instead of reading what shipped.

The rule reads "never executed AUTOMATICALLY", and it names `procoder run`
as the shape to copy: prints the candidates, executes only under `--exec`,
refuses when more than one candidate exists. `procoder run --exec` already
executes a command the repository declared. So a human typing
`procoder wizard run <name>` is the sanctioned shape, not a violation.

What #200 actually shipped is ten lines in internal/runcmd/runcmd.go that
print which binary `--exec` resolved to on PATH. There is no fingerprint
store and no approval record. Anything needing one builds it first.

**Decided: the `procoder run` shape.** Print by default, execute under an
explicit flag, refuse rather than guess. No new boundary, no new mechanism.

- build it in the `procoder run` shape: print by default, execute under an
  explicit flag, refuse rather than guess. No new boundary needed.
- build the fingerprinted approval first, then the wizard on top of it.
- close #192: the manual procedures it targets (#66-#73) are one-offs.

## What is next after v3.3.0?

**Decided: all of them.** Working the six roadmap issues in dependency
order: #194, then #211, then #209 (the docs cluster, which cross-reference
each other), then #192, then #189, then #190 last as the largest.

The ordinary queue is empty; all six open issues are roadmap-labelled.

- #189 SKILL.md hardening: smallest, and its own research note calls it the
  single highest-leverage change. Three of its four criteria still apply.
- #194 + #211 docs cluster: pitfalls tables, honest-limits, positioning,
  comparable projects. Medium, low risk, aimed at a skeptical adopter.
- #209 research bibliography: needs real external citations, verified. The
  one item where the failure mode is fabricating a source in a document
  whose entire purpose is evidentiary honesty.
- #190 `procoder learn`: largest by far, and the issue itself says it needs
  a spec before any implementation.

## #211 asks for a claim the issue record contradicts

**Decided: write it accurately.** Sources are named as sources; the
convergence argument is made only where it holds.

#211's acceptance criteria require a "framing paragraph [that] makes the
'independent convergence as evidence' argument explicit" about unlazy,
addyosmani/agent-skills and mattpocock/skills.

Checked against this repo's own issue record, that framing is false for
those three. #199 (leases), #200 (approval binding), #201 (never-execute),
#202 (dispatch waves) and #207 (depth scaling) each open with
"## Source — Leonxlnx/unlazy's ..." and were all filed on 2026-08-26 in one
research sweep. #189's anti-rationalization table cites addyosmani's repo
the same way. Procoder did not converge on these independently; it read
them and took them, deliberately and recently.

Verified against each project's own repo today: unlazy does ship the Depth
Tree, lease coordination, a Stop hook, and pre-execution PATH disclosure;
addyosmani/agent-skills does ship per-skill rationalization tables, a
docs/comparison.md and a docs/skill-anatomy.md.

A convergence claim is still available, but only for what procoder had
BEFORE the sweep — the gate, the quality controllers, evidence-gated
closes — which unlazy arrived at separately. That is a narrower and
checkable claim.

- write it accurately: name unlazy and agent-skills as SOURCES in
  influences.md (a fifth relationship: borrowed from, recently), and make
  the convergence argument only for the pre-sweep features where it holds.
- follow the criteria as written: make the broad convergence argument.
  Publishing a claim this repo's own issues contradict, in a document whose
  purpose is credibility.
- split: comparable-projects.md lists the projects factually with no
  convergence framing; the argument moves to #209's research page or is
  dropped.

## The gitleaks batching premise was wrong — batch, or run concurrently?

CORRECTION. The decision to "batch above a threshold" was taken on my
figure that one whole-tree gitleaks call costs about a second, from a CI
probe. Measured locally it costs 27.8s, and the CI step carried `|| true`,
so whether it scanned anything at all is unknown.

The real local numbers: per-file 0.05s × 787 = 39.4s, whole tree 27.8s. A
30% saving, not the ~290s I implied. And the whole-tree scan reads `.git`,
`dist` and ignored directories the per-file scan never looks at — it finds
115 leaks there, all outside the tracked set.

Which of the ~240s unaccounted for in CI is gitleaks remains unproven. I
attributed it to per-file startup; that was inference, not measurement.

- run the per-file scans concurrently: attacks process startup directly,
  scans exactly what it scans today, helps whether the leg is 41s or 240s,
  and is the pattern already used for the formatter pass.
- batch above a threshold as originally agreed: fewer processes, but 30%
  locally rather than the number the decision was made on, and it changes
  WHAT is scanned.
- measure gitleaks in CI properly first, then decide: one more probe cycle
  before any code changes.

## The tracked-tree gate is 787 gitleaks process startups — batch it?

`Secrets` calls `scanOne` once per path, and `scanOne` starts a gitleaks
process. Over 787 tracked files that is 787 startups. A probe scanned the
whole tree with ONE invocation in about a second, which accounts for the
~290s of the 341s CI step that four other explanations did not.

`SastChanged` in the same file already solves this shape: scan the tree
once, then filter the FINDINGS to the paths asked about, rather than naming
targets. Its comment says why — naming targets made semgrep scan files its
own default selection skips.

- batch above a threshold: one scan when the path set is large, per-file
  when it is small. Keeps a three-file commit from scanning a monorepo.
- always scan the tree and filter, like SastChanged: one rule, no
  threshold, no heuristic to tune — and a large repository pays it on
  every commit.
- leave it: the local cost is 41s and only CI sees the full tree.

## PR #241 is a probe that must not merge

It adds timing steps to the gate job and exists only to answer where the
441s went. It has answered.

- revert the probe steps and close #241 unmerged.
- keep the runner-cores line, drop the rest: the cores line is a permanent
  diagnostic; the PROBE steps are not.

## Issue #107 is not reachable — close it, or ship the comment too?

Probing the real host inverts the issue. OpenCode and Kilo are Bun binaries;
Bun auto-detects module format and ignores `type`. A probe project with a
`type`-less `.opencode/package.json` loaded BOTH an `import`-using plugin and
one mixing `require()` with `export default` — which Node rejects under every
setting. The reported failure cannot occur in a host.

Worse, the discovery glob in both loaders is `{plugin,plugins}/*.{ts,js}`:
`.mjs` is NOT matched, so renaming would silently stop Kilo loading procoder.
The `.js` extension is load-bearing. And `.kilo/package.json` is Kilo-generated
and gitignored (`.kilo/.gitignore:2`), so the proposed fix cannot ship at all;
a root-level `"type"` works only until Kilo writes that file.

The only real casualty is procoder's own Node harness
(`TestEveryHostAdapterLoadsWithACallableDefault`), which leans on Node's
syntax-detection fallback for the Kilo entry alone.

- close #107 with the evidence, and add a comment to the plugin header saying
  why the extension is `.js` and must stay `.js` — the rename risk is the only
  live one, and nothing in the repo records it.
- close #107 with the evidence and change no code: a rename already fails
  loudly (`portability_test.go:307` t.Fatals, `adapter_test.go` names the
  missing path), so the comment is belt on braces.
- comment the findings on #107 but leave it open: keep it as the record until
  someone with a real Kilo install confirms the fork matches OpenCode here.

## Issue #60: who sends the awesome-ai-plugins listing PR, and how far do we go?

The blocking work is one README line in `hashgraph-online/awesome-ai-plugins`,
under `## Community Plugins` → `### Development & Workflow`, between `Praxis`
and `Project Autopilot`. Three hard gates: case-insensitive alphabetical order,
the entry regex, and a reachable public repo — the last already passes.

Everything else they describe is optional and declared so in their own
CONTRIBUTING.md: scanner CI in procoder's own workflows (absence costs 10% of a
trust score, blocks nothing), the local `plugin-scanner` preflight, the HOL
registry ownership claim (a read-only GitHub OAuth grant), and the trust/Guard
badges.

- I fork and open the listing PR now, listing only, no scanner CI and no
  registry claim — the smallest thing that satisfies what was already agreed
  on the issue.
- I prepare the branch and the exact diff, and you send it: the PR is outward
  facing under your name in someone else's repository.
- listing PR plus the pinned-SHA scanner action in procoder's CI: takes the
  full trust score, at the cost of a third-party action in the pipeline.

## How do the 34 command files reach pi?

`package.json` declares `pi.skills: ["./commands"]`. Measured, that yields one
skill named `commands` — pi falls back to the parent directory name when a
skill has no `name:` frontmatter, so all 34 files collide and it keeps the
first (`adr.md`) and warns about the rest. The other 33 are invisible.

They are also not skills: each is a user-typed command that expands `$ARGUMENTS`
into a shell line. pi has exactly that shape, as prompt templates. But 33 of the
34 invoke `"${CLAUDE_PLUGIN_ROOT}/hooks/launcher.sh"`, and pi sets no plugin-root
variable at all (grep for `PLUGIN_ROOT` in pi's dist: zero hits), so the line
expands to `/hooks/launcher.sh` and fails.

- Register them at load as extension commands, reading `commands/*.md` and
  substituting the launcher path the extension resolves from its own module
  URL: one source of truth, ~40 lines of glue, no second copy to drift.
- Emit a pi-specific `.pi/prompts/*.md` at release time and pin it with the
  portability drift guard, as the rule-file copies already are: 34 more files,
  and the drift guard grows to cover generated command text.
- Reword the canonical `commands/*.md` to name `procoder check` rather than the
  launcher path, and make each host adapter responsible for putting a correct
  `procoder` in front of it: cleanest text, but it changes what Claude Code runs.

## Where does the pi adapter get installed from?

Every rule-file host gets a committed copy under its own path; every plugin-tier
host gets a manifest and an install step. pi can take either shape, and the
choice decides whether a governed repository carries pi files at all.

- `pi install git:github.com/azrtydxb/procoder@vX` (user scope): one install per
  machine, works in every repository, nothing committed, and the version is
  pinned by hand rather than by the repo.
- `pi install -l` writing a committed `.pi/settings.json`: the repo declares its
  own procoder version, matching how `[release] files` pins versions; needs
  project trust, and every adopter runs the install after cloning.
- A committed `.pi/extensions/procoder.ts` copy, byte-identical to
  `pi-extension/index.mjs`, pinned by the drift guard like the other rule files:
  zero install step, and a copy to regenerate in every governed repository.

## Does the pi adapter match the Claude hook set, or use what pi offers?

pi can do two things Claude Code's hook set cannot. `tool_result` lets the
post-write findings land inside the write's own tool result instead of as a
side-channel `additionalContext`, and `agent_settled` fires per turn rather than
only at session end, so the handoff note and the unasked-decision block can run
every turn.

- Hook parity first: the four hooks, nothing more, so one comparison across
  hosts stays honest and the pi row in docs/portability.md means what the
  Claude row means.
- Go further now, and record in docs/portability.md that pi gets strictly more
  than Claude does — accepting that "supported on host X" stops being a
  comparable claim across the host table.

## `procoder format` prints content in one of four verdicts — fix the command, or the habit?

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

## Which of the pi integration's claims are backed by a measurement?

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

## The ask queue reports 13 open questions; four of them look answered already. Fix the queue or answer the list?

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

## The principles hook delivers 2KB of a 10KB document — what do we do about it?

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

## The 3.6.0 changelog is dated a day before the tag — correct it?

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

## The intent domain was approved before the map existed — build it or not?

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

## Which OpenTofu fix lands for #286: contributor PR #288 or our PR #294?

qinghuanandejiangshi opened #288 on 2026-09-15 ("Fixes #286"). #294 (branch
fix/infra-opentofu, ours, opened 2026-09-23) fixes the same thing. Neither
is merged. #288 is broader: it also detects `.terraform/providers/registry.opentofu.org/`,
prefers tofu when nothing points either way, and reports a missing tofu
instead of falling back to terraform. #294 only reads the lockfile. #295
(configurable binary) goes on top of whichever one lands.

- merge #288 (after review and rebase), close #294, and build #295 on #288
- merge #294, close #288 with thanks and an explanation
- merge #294 and port #288's extra detection into it, crediting the contributor

## Close #283 when #297 merges, or keep it open?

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

## #310: what the gate does when a SAST scan outgrows its 90s budget

PR #313 caps the gate's SAST leg at 90s (under the 120s PreToolUse hook).
A commit over 500 files, a slow runner, or a repo like NovaCRM (8-min
scans) now always ends "SAST was NOT run" — blocking.

- Hook-only cap: 90s when the PreToolUse hook runs the gate, the old 10m
  for a direct `procoder check` / CI.
- Keep 90s everywhere, blocking (as the PR stands).
- 90s everywhere, but an over-budget scan is a non-blocking "not checked".

## Merging today's PRs

- Merge #307, #308, #311, #312, #313 once CI is green.
- Merge #307, #308, #311, #312 now; hold #313 for the budget decision.
- Hold all for manual review.

## Contributor PR #304 (uv.lock scanning, AdamMagued)

- Approve its CI run and review it.
- Leave it for later.

## #317: how a person consents to self-upgrade from an agent session

`self-upgrade` needs a typed yes on a terminal; an agent's shell has none.
An agent must never be able to consent for itself.

- Checksum handshake: `self-upgrade` prints version, URL and SHA256;
  `self-upgrade --confirm <sha256>` installs only that verified artifact.
- Host consent: allow `--yes` only when the host signals a human approved
  the tool call (varies per host; Claude Code's permission prompt).
- Ask-file: write the pending upgrade to `.procoder/ask/`, install on the
  recorded answer.

## Orbit backend: what shape does the integration take?

procoder's backlog/sprint/todo is regex-parsed Markdown with no storage
interface; `[planning] method = "bmad"` is the only seam and it is read-only.

- backend mode: `[backlog] backend = "orbit"` — the backlog, sprint and todo
  commands read and write Orbit; close controllers keep their rigor and
  submit evidence there. Files are not written in this mode. (recommended)
- one-way sync: files stay the source of truth, `procoder backlog push`
  mirrors them into Orbit.
- read-only view, like bmad: status and board read Orbit, nothing writes.

## Orbit backend: what does a procoder close do in Orbit?

- submit evidence (a Submission with per-criterion results, repo and
  revision) and let a human approve the review in Orbit; procoder reports
  "submitted, awaiting review". (recommended — Orbit's model)
- transition the issue straight to done after procoder's own checks pass.

## Orbit backend: sprints and milestones, given Orbit #476?

Orbit refuses bearer tokens on sprints and milestones today (#476).

- phase it: issues, epics, stories, bugs, todos and close in v1; sprint and
  milestone commands refuse with a pointer to #476 until it lands.
  (recommended)
- wait: build nothing until #476 is fixed, then ship it all at once.
- v1 keeps sprints and milestones in files while issues live in Orbit.

## Orbit backend: which credential does procoder use?

- an Orbit agent credential (`orb_agt_…`) from an env var, never from
  config.toml: it can claim and submit evidence; it cannot comment (#477).
  (recommended)
- a person API token (`orb_pat_…`): acts as you, but Orbit refuses it on
  claims and submissions, so close could only transition.

## Orbit backend: how does a create reach Orbit without breaking "procoder never writes behind your back"?

Today `backlog story|epic|bug`, `todo add` and `backlog seed` only print the
file and the agent writes it. In Orbit mode something has to call the API.

- draft-then-push: the command prints the same Markdown template; the agent
  fills it in a draft file and `procoder backlog push <draft>` validates it
  and creates the issue, printing the key. One explicit write step, same
  templates, same validation as today. (recommended)
- direct: `procoder backlog story <title>` creates the issue in Orbit
  immediately and prints the key; the agent then edits it in Orbit.

## Orbit migration: how does the existing backlog reach Orbit in the same state?

Orbit's import pipeline (dry-run, reconciliation, cutover) only takes Jira or
CSV, and CSV cannot set status (filed Orbit #488). The plain API cannot
backdate, and cannot recreate a sprint that closed months ago.

- export package: procoder writes an Orbit export package and drives Orbit's
  import pipeline; status, dates, closed sprints and history survive, and
  Orbit's reconciliation proves it. Waits on #488 and #476. (recommended)
- API replay: create every item through the normal API and transition done
  ones to done; works once #476 lands, loses created/closed dates and
  history, and needs the `transition` grant.

## Orbit migration: which artifacts move beyond the backlog?

The backlog (milestones, epics, stories, bugs, sprints, todos) moves.
Orbit has no document store (filed Orbit #489).

- ADRs
- specs
- plans
- none: everything else stays in the repository

## Orbit migration: who removes the local files after migration?

- migrate prints the cleanup (the `git rm` list and the config change) only
  after reconciliation is clean, and you or the agent run it. (recommended)
- `procoder backlog migrate --cleanup` removes the files itself once
  reconciliation is clean.

## Orbit backend: use the published Go client now that #478 is closed?

Orbit now publishes `github.com/azrtydxb/kuvryn-orbit-go` (public,
Apache-2.0, stdlib only, generated from the contract), but it has no tag
yet; tags `v<SpecVersion>` come on the next spec-version bump.

- depend on `kuvryn-orbit-go`, pinned to its first tag; no hand-written
  client. (recommended)
- hand-write a small stdlib client for the ~25 operations, no new
  dependency.

## PR #349: run /procoder:merge now?

- run it now: watch CI and reviews, address findings, merge when green. (recommended)
- not now: leave #349 open for you to review first.

## Orbit backend: start building now, or wait for the client tag (Orbit #508)?

Orbit #489, #490 and #491 are closed (PRs #493 and #494). The only blocker
left is that `kuvryn-orbit-go` has never been published: its CI job skips
itself on every run (filed Orbit #508).

- start now: reconcile the specs with the shipped #493/#494 API, seed the
  backlog, and build against Orbit's `pkg/orbitclient` through a temporary
  `replace`. Swap to the tag before the PR merges. (recommended)
- wait: do nothing until #508 is fixed and the first tag exists.

## Orbit close: where do criterion results and evidence come from?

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

## Orbit sprints: where does the end date come from?

procoder sprints are scope-boxed: `sprint open <goal>` has no dates, and
close is decided by the committed stories. Orbit's `startSprint` requires
`startDate` and `endDate`.

- `sprint open <goal> --ends YYYY-MM-DD`, required in Orbit mode; no date
  is invented, the same rule as a milestone's Target:. (recommended)
- a default length (e.g. 14 days) unless `--ends` is given.
- file an Orbit issue for open-ended (scope-boxed) sprints, and refuse
  `sprint open` in Orbit mode until it lands.

## Does Orbit #512 still block merging the Orbit backend?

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

## Start building `procoder backlog migrate` now, or after the Orbit PRs land?

The migration spec (orbit-migration) is COMPLETE; building it waited on
Orbit #509, #510 and #511, which are now being implemented as PRs.

- Start now, against the Orbit branches through a temporary client, and
  move to the published tag before the procoder PR merges (the way the
  backend was built). (recommended)
- Wait until the three Orbit PRs are merged, deployed and a client tag is
  published, then build.

## 22 epics record a spec fingerprint that no longer matches — how does the migration treat them?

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

## An open file sprint has no end date — what does the migration do with it?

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

## Who approves agent work in Orbit when procoder's gates pass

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

## Who releases the sprint-scope verify fix

The fix (branch fix/migrate-sprint-scope-once) unblocks momo's Orbit cleanup;
another agent is also working on procoder.

Pascal (2026-12-07): this session releases it.

- This session merges the PR and cuts the release itself, then updates the
  plugin and finishes the momo cleanup. (recommended)
- This session stops at a merged PR; the other procoder agent ships it in its
  next release.

## How procoder follows Orbit's minor API versions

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

## How the Homebrew tap learns of a release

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

## What the release job authenticates to the Homebrew tap with

The fine-grained token behind HOMEBREW_TAP_TOKEN expires in a year at most
(the azrtydxb organization's limit), and the release breaks the day it
lapses.

- A private GitHub App (azrtydxb-tap-updater) installed on the tap alone
  with Actions: write; the release job mints a one-hour token from its
  key, which does not expire. (recommended)
- Lift the organization's token lifetime limit and create a token that
  never expires.
