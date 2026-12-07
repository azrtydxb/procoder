# Pre-PR review rubric

A fresh-context reviewer (a subagent, not the author) reads the full
branch diff against this list BEFORE the PR is opened. The author fixes
Critical/Important findings first; downstream reviewers are the fallback,
not the net. Findings name file:line, what breaks, and the fix.

Check every hunk for:

- User-supplied strings reaching a path, command, or query — validated as
  the plain value they claim to be (no separators, no dot-dot, quoted)?
- Error paths: any error swallowed, any unreadable input silently
  skipped, any failure reported as success? Honesty beats convenience.
  A failed Close/flush after a write IS a failed write.
- State computed twice that must agree (time.Now called twice across a
  boundary, a value re-derived instead of passed).
- Paths in OUTPUT (printed lines, error messages, test assertions on
  either) built with filepath.Join — output uses forward slashes on
  every platform (ToSlash); only real filesystem calls stay native.
- A file-discovery walk that keeps its own skip list instead of asking
  git what it ignores — gitignored trees (agent worktrees, vendored
  copies) are not this repository's content.
- A rule that can RAISE an obligation but not CLEAR it (or the reverse):
  exclusions must be symmetric, or the tool asks for something no action
  can satisfy.
- A benchmark that does not assert its work happened — an early return
  times at nanoseconds and reads as fast.
- A change to WHAT A CHECK JUDGES (a formatter comparison, a lint rule, a
  gate threshold) is run over the whole tracked tree before the PR —
  `git ls-files | procoder check --paths-from -` — not only over the
  branch's files. Files the branch never touched are exactly the ones the
  new rule newly fails, and CI's tracked-tree gate runs only after merge.
- A check whose question is about a CHANGE ("does a doc mention what you
  touched") reused over a whole-tree sweep, where it answers about
  everything and buries the real findings.
- A directory walk that swallows the ROOT's error: one unreadable
  subdirectory is skippable, an unreadable root is no survey at all, and
  "nothing there" must never read the same as "could not look".
- Loops doing per-iteration work that belongs outside (regex compilation,
  allocations, file opens).
- Temp files and permissions: CreateTemp over predictable names; modes no
  wider than needed.
- New surface wired everywhere it must appear: dispatch, usage text,
  canonical lists, docs, tests that pin them together. A function whose
  only callers are its own tests is not wired — green tests and real
  coverage make it read as live code; `procoder maintain` names these
  as "referenced only by tests".
- One concept, one owner: a path, format, or constant that two packages
  both declare will drift, and the drift is silent until one writes
  where the other no longer reads. The package that READS the file owns
  it, and a test carries a value across the seam.
- Parsers and scanners against hostile shapes: empty input, binary input,
  the terminator variants, the case the happy path skips.
- Test fixtures that trip our own scanners: assemble marker/secret-like
  content at runtime, never as a literal.
- THE FIXES MADE FOR AN EARLIER FINDING, read as new code. A pre-PR review
  runs once, on the diff as it was; whatever is written to satisfy its
  findings then ships unreviewed. An exception path added to satisfy a
  finding — a must-keep, a bypass, a special case — is the least-reviewed
  code in the change and sits on the path the finding said was important.
  Read those hunks last and hardest, or run the reviewer again over the fix
  diff.
- A BUDGET THAT EXCLUDES ITS OWN OVERHEAD. A size limit whose error
  message, notice, separator, or envelope is added after the limit is
  applied does not hold: the overflow lands in the very thing that was
  meant to explain it. Reserve the overhead inside the limit, and assert
  the assembled result against the constant with no slack — a tolerance in
  the test is how the overflow passes.
- CHECK-THEN-ACT on a shared file: a stat (or a read, or an exists test)
  followed by a remove, rename, or create, with nothing binding the two to
  the same file. Between them another process can replace what was
  examined, and the second operation then lands on somebody else's file.
  Bind them — `os.SameFile` against the `FileInfo` that was judged, or a
  lock that only one caller can hold — or say in a comment why the race is
  unreachable here.
- RESUMABLE MULTI-STEP WORK. A checkpoint that records an item's identity
  is not one that records its completion. When one item takes several
  writes (create, then criteria, then a transition), the checkpoint holds
  which steps are done; "every item is known" is not success, "every step
  is done" is. Record the intent and its idempotency key BEFORE the side
  effect, so a response lost after the server committed is reconciled on
  resume rather than mistaken for somebody else's object.
- A VERIFY OVER THE PROCESSED SET. Reconciliation that compares only what
  was processed to its target cannot see what was never processed: a
  source item added after the run, or skipped by a partial one. Compare
  the source inventory AS IT IS NOW against the record, then each item's
  content. Presence is not content: "evidence present" passes an edited
  evidence text, and a hash taken at apply time is what catches it. Before
  anything deletes the source, this is the guard that has to hold.
- POSIX ASSUMPTIONS in code and in tests, because CI's Windows leg is the
  only thing that catches them and it catches them late:
  - a create or open error tested with `os.IsExist` alone — Windows reports
    a file pending deletion as "access is denied", so contention reads as a
    hard failure;
  - a remove or rename of a file another handle may have open — Windows
    refuses it, POSIX does not;
  - `os.Chmod` on a DIRECTORY to make it unwritable — Windows toggles a
    file's read-only attribute and does not restrict a directory, so the
    test proves nothing there;
  - a path compared as a native string where the code deliberately emits
    slashes (or the reverse).
- COMMITTED FIXTURES compared byte for byte against generated output need
  `.gitattributes` to hold their line endings. A Windows checkout converts
  text files to CRLF, and every golden then fails on a difference nobody
  wrote.
- Prose and markdown: code spans unbroken, lists formatted, wording that
  says what the code actually does — names and paths in docs match the
  code exactly (every variant, full paths). Command examples include every
  required positional argument; check them against dispatch usage. A new
  deferral path must not waive existing checks or reflection obligations.
  Distinguish a source playbook's filenames from this repository's artifacts;
  verify claimed files exist and label optional overrides as optional.
- The product's story: does this diff change what the README or docs
  site must tell a reader? Pages updated in this diff, or the absence
  concretely justified — a feature that ships with only a reference
  mention is a docs escape.
- Docs voice: professional product documentation — no personal names,
  no project-history anecdotes, no first-person diary; history belongs
  in the changelog and lessons ledger, not the docs.
- A third-party tool's semantics come from its own help or docs, not from
  what the syntax looks like it should mean. `gh`'s `path#text` sets an
  asset's display LABEL; the name still comes from the file. One line of
  `--help` separates a working release job from a red one.
- Guards test the property they claim to test. `-s` is size, not
  content; a zero exit is "the command ran", not "the command found
  what you wanted"; a non-nil slice is not a non-empty one. A guard that
  passes on the input it exists to reject is worse than no guard,
  because the message beside it says the case is handled.
- Rendered output was LOOKED AT. A change to CSS, client-side JS, a
  diagram, a template, or Markdown that renders as a table or a figure
  is not reviewed until someone has seen it rendered — both colour
  schemes where the site has two. A passing build and a green assertion
  both report on what the code says, not on what the reader sees; when
  the two disagree, the screenshot is right.

End with a verdict line: findings counted by severity, or exactly
"Nothing found — open the PR."
