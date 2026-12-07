// procoder — a harness that gives AI coders the tools and skills to work like
// a senior developer. This binary is the whole engine; hooks and skills are
// thin callers into it. See the design contract for what each command owes:
// the agent always stays in control, tools compute results and hand them over,
// and a file that could not be checked is never reported as clean.
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"procoder/internal/actions"
	"procoder/internal/adr"
	"procoder/internal/analysis"
	"procoder/internal/api"
	"procoder/internal/ask"
	"procoder/internal/audit"
	"procoder/internal/backlog"
	"procoder/internal/bench"
	"procoder/internal/ciops"
	"procoder/internal/claims"
	"procoder/internal/codeindex"
	"procoder/internal/config"
	"procoder/internal/copilot"
	"procoder/internal/debt"
	"procoder/internal/deps"
	"procoder/internal/dispatch"
	"procoder/internal/docs"
	"procoder/internal/doctor"
	"procoder/internal/envsync"
	"procoder/internal/evidence"
	"procoder/internal/format"
	"procoder/internal/gate"
	"procoder/internal/gitcmd"
	"procoder/internal/gitx"
	"procoder/internal/glossary"
	"procoder/internal/hook"
	"procoder/internal/host"
	"procoder/internal/infra"
	"procoder/internal/initcmd"
	"procoder/internal/learn"
	"procoder/internal/lessons"
	"procoder/internal/lint"
	"procoder/internal/maintain"
	"procoder/internal/plan"
	"procoder/internal/plugincache"
	"procoder/internal/portability"
	"procoder/internal/principles"
	"procoder/internal/release"
	"procoder/internal/releases"
	"procoder/internal/review"
	"procoder/internal/runcmd"
	"procoder/internal/security"
	"procoder/internal/spec"
	"procoder/internal/stall"
	"procoder/internal/status"
	"procoder/internal/surgical"
	"procoder/internal/testrun"
	"procoder/internal/todo"
	"procoder/internal/tools"
	"procoder/internal/wizard"
)

func init() {
	// actionlint is required when the repo carries workflow files; gh when it
	// pushes to GitHub. Wired here to keep doctor free of import cycles.
	doctor.ExtraTools = func(root string) []*tools.Tool {
		var out []*tools.Tool
		if entries, err := os.ReadDir(root + "/.github/workflows"); err == nil && len(entries) > 0 {
			out = append(out, actions.Actionlint)
		}
		// asked of git itself, so worktrees (where .git is a file) answer too
		if raw, err := exec.Command("git", "-C", root, "config", "--get", "remote.origin.url").Output(); err == nil && strings.Contains(string(raw), "github.com") {
			out = append(out, actions.Gh)
		}
		if md := docs.MarkdownFiles(root); len(md) > 0 {
			out = append(out, docs.Lychee)
			for _, f := range md {
				if raw, err := os.ReadFile(f); err == nil && strings.Contains(string(raw), "```mermaid") {
					out = append(out, docs.Mmdc)
					break
				}
			}
		}
		if _, err := os.Stat(root + "/mkdocs.yml"); err == nil {
			out = append(out, docs.Mkdocs)
		}
		// domain 2: the canonical linters, by ecosystem presence; eslint only
		// where the project carries a config (procoder imposes no rules)
		exts := doctor.ExtensionsIn(root)
		if _, err := os.Stat(root + "/go.mod"); err == nil {
			// gopls rides along: it computes the `index rename` diffs for Go
			out = append(out, lint.GolangciLint, codeindex.Gopls)
		}
		// the --types checkers, where the canonical linter does not compile:
		// tsc under a project tsconfig, pyright where Python is a project
		if _, err := os.Stat(root + "/tsconfig.json"); err == nil {
			out = append(out, lint.Tsc)
		}
		for _, m := range []string{"/pyproject.toml", "/requirements.txt"} {
			if _, err := os.Stat(root + m); err == nil {
				out = append(out, lint.Pyright)
				break
			}
		}
		if exts[".sh"] {
			out = append(out, lint.Shellcheck)
		}
		if lint.HasEslintConfig(root) {
			out = append(out, lint.Eslint)
		}
		// TypeScript is linted against procoder's baseline when the project
		// configured nothing, and that baseline needs the parser eslint core
		// does not carry. Required wherever TypeScript is, so the refusal
		// this produces when it is absent has a remedy init can run.
		if exts[".ts"] || exts[".tsx"] || exts[".mts"] || exts[".cts"] {
			// TypeScript past typescript-eslint's peer range gets procoder's
			// own copy of the parser, installed outside the project (#324).
			out = append(out, lint.Eslint, lint.TypescriptEslintFor(root))
		}
		// C and C++ were formatted and linted by nothing at all.
		if exts[".c"] || exts[".h"] || exts[".cpp"] || exts[".cc"] || exts[".cxx"] || exts[".hpp"] {
			out = append(out, lint.ClangTidy)
		}
		// the wider language matrix: each linter only where its files exist
		// (the FORMATTERS for these languages ride doctor's extension
		// survey automatically via the formatter registry)
		if exts[".kt"] || exts[".kts"] {
			out = append(out, lint.Ktlint)
		}
		if exts[".swift"] {
			out = append(out, lint.Swiftlint)
		}
		if exts[".rb"] || exts[".rake"] {
			out = append(out, lint.RubocopLint)
		}
		if _, err := os.Stat(root + "/Cargo.toml"); err == nil {
			out = append(out, lint.Cargo)
		}
		if exts[".java"] {
			out = append(out, lint.Checkstyle)
		}
		// PHP names the linters the PROJECT configured, and php itself as
		// the floor. Listing phpstan on a repository that chose phpcs would
		// tell a reader to install a tool procoder is never going to run
		// there — doctor's job is what this repository needs, not what PHP
		// has available.
		// phpstan is procoder's default PHP linter, so it is required
		// wherever PHP is — not only where the project already configured
		// it. Listing it conditionally was the bug: a repository with no
		// PHP tooling at all was told nothing was missing, `procoder init`
		// installed nothing, and the lint domain fell back to a syntax
		// check forever. phpcs stays conditional because it is the
		// project's choice, not procoder's default.
		if exts[".php"] {
			out = append(out, lint.PHP, lint.Phpstan)
			if lint.HasPhpcsConfig(root) {
				out = append(out, lint.Phpcs)
			}
		}
		// domain 1: gitleaks guards every repo; SAST and dependency scans
		// where there is code and manifests to scan
		out = append(out, security.Gitleaks)
		out = append(out, security.Semgrep)
		// one shared list with Deps(), so doctor requires the scanner for
		// exactly the repos the scan would cover
		for _, m := range security.DepManifests {
			if _, err := os.Stat(root + "/" + m); err == nil {
				out = append(out, security.OsvScanner)
				break
			}
		}
		// domain 8: each infra tool only where its files exist
		inv := infra.Detect(root)
		if len(inv.Dockerfiles) > 0 {
			out = append(out, infra.Hadolint)
		}
		if len(inv.TfDirs) > 0 {
			for _, dir := range inv.TfDirs {
				if tool, err := infra.TerraformTool(root, dir); err == nil {
					out = append(out, tool)
				} else {
					// No install command can repair unreadable project metadata.
					// Keep the unresolved requirement visible instead of saying
					// every required tool is installed.
					out = append(out, &tools.Tool{
						Name:     "infra toolchain: " + dir,
						Install:  "repair toolchain evidence: " + err.Error(),
						Resolved: func(string) string { return "" },
					})
				}
			}
			out = append(out, infra.Tflint)
		}
		if len(inv.K8sFiles) > 0 {
			out = append(out, infra.Kubeconform)
		}
		if len(inv.ChartDirs) > 0 {
			out = append(out, infra.Helm)
		}
		// the index: universal-ctags always (any code repo), the SCIP tools
		// where the repository's language has an indexer
		out = append(out, codeindex.Ctags)
		if _, err := os.Stat(root + "/go.mod"); err == nil {
			out = append(out, codeindex.ScipGo, codeindex.ScipCLI)
		}
		if _, err := os.Stat(root + "/tsconfig.json"); err == nil {
			out = append(out, codeindex.ScipTypescript, codeindex.ScipCLI)
		}
		if _, err := os.Stat(root + "/pyproject.toml"); err == nil {
			out = append(out, codeindex.ScipPython, codeindex.ScipCLI)
		}
		if _, err := os.Stat(root + "/Cargo.toml"); err == nil {
			out = append(out, codeindex.RustAnalyzer, codeindex.ScipCLI)
		}
		for _, m := range []string{"/pom.xml", "/build.gradle", "/build.gradle.kts"} {
			if _, err := os.Stat(root + m); err == nil {
				out = append(out, codeindex.ScipJava, codeindex.ScipCLI)
				break
			}
		}
		return out
	}
}

// version is stamped by the release build via -ldflags.
var version = "dev"

const usage = `usage: procoder <command> [args]

  ask [--file <path>]  the questions no domain can answer for itself —
                       unresolved spec questions, documentation gaps,
                       flagged secrets, lint findings that need judgement.
                       Asks a person when there is one, writes them to
                       .procoder/ask/QA.md when there is not. --file
                       records the answers a human wrote back
  agents [--host <name> ... | --all]
                       print selected and existing host rule files;
                       unknown caller context asks for an explicit host
                       derived from AGENTS.md (Cursor, Windsurf, Cline,
                       Kilo Code, Roo, Kiro, Antigravity, Qoder, Copilot,
                       Codex) — prints content for anything missing or
                       drifted; the gate blocks on drift
  analyze <sub>        the question before the spec, under .procoder/analysis/:
                       brief <name> | list | where | check [name|all] — what
                       is known, what is not, the options and a
                       recommendation; "where" right-sizes a piece of work
                       to the stage it actually needs
  audit                every domain's checks over the WHOLE tracked tree —
                       the onboarding sweep for a repository procoder has
                       not governed before; exit 1 if it would fail the gate
  backlog <sub>        the project layer: milestones, epics, and user
                       stories under .procoder/backlog/ —
                       milestone <title> | epic <title> [--milestone <id>] |
                       story <title> --epic <id> | seed <spec> [--milestone
                       <id>] | list | board | close story <id>... (several
                       share one gate and suite run) | close epic|milestone
                       <id>; stories carry todo-task rigor, closes REFUSE
                       until the controller is satisfied (todo itself stays
                       the standalone list for non-spec work); migrate
                       [--apply | --verify | --cleanup] [--org O --project P
                       --board B] [--sprint-ends ID=YYYY-MM-DD] moves the
                       file backlog into Kuvryn Orbit: a dry run, then the
                       replay with its history, then the proof, then the
                       staged removal of the files
  adr <sub>            architecture decision records under .procoder/adr/:
                       new <title> | list | check — durable decisions with
                       their date and context; check refuses hollow records,
                       bad statuses, and dangling supersede references
  bench [--save]       run the repository's Go benchmarks and compare against
                       the saved baseline (.procoder/bench/baseline.txt);
                       regressions beyond [bench] threshold (default 10%) are
                       marked and exit 1; --save records a new baseline
  check [paths...]     the commit gate: changed files (or the given paths) must
                       be formatted; unchecked counts as failing, skipped file
                       types are counted out loud. --paths-from <file|-> reads
                       the list instead, so a whole tree is ONE invocation
  ci [--runs]          workflow hygiene: pinned actions, job timeouts,
                       concurrency cancellation, tests exist; --runs asks gh
                       for this branch's newest run per workflow instead, and
                       says when the newest run predates your latest push
  config               every effective setting, its value, and where it came
                       from — a config.toml line or procoder's default —
                       with any policy relaxed below the default marked
  debt                 harvest deliberate-simplification markers (comment
                       marker from [debt] in config.toml, default "debt:")
                       into a ledger; markers with no revisit trigger are
                       flagged
  deps                 the freshness report: outdated dependencies per
                       ecosystem via each one's native tool, licenses where a
                       tool exists — report-only, judgment stays yours
  env [--sync]         what changed in the project's environment since you
                       last synced: lockfile digests, migrations added, new
                       .env keys (names only, never values); --sync records
                       the current tree as the baseline
  docs [--external | --ack <reason>]
                       the documentation report: broken references, diagrams,
                       drift, API doc comments, required docs, badges, README
                       structure; --external adds link checking and Pages health
  doctor               which formatters this repository needs, which are
                       installed, and how to install the missing ones
  format <files...>    print each file's formatted result to stdout, so the
                       agent can review and write it
  git                  the pre-finish status: branch vs default, hygiene
                       findings (conflict markers, junk, oversized), message
                       checks, workflow lint, template state
  hook <sub>           the host hooks: post-tool-use reads a PostToolUse
                       payload and hands back the formatted result plus lint
                       and secret findings (the file is never modified);
                       pre-tool-use intercepts a git commit and stops it
                       when the gate has blocking findings ([git]
                       commit_gate = block|report|off, default block);
                       install-git prints a .git/hooks/pre-commit script so
                       the gate also holds outside any agent
  index <sub> [arg]    the code index (built from universal-ctags + SCIP):
                       build | find <symbol> | search <text> | refs <symbol> |
                       outline <file> | impact | callers <symbol> | unused |
                       entrypoints | graph | stats |
                       impls <symbol> — what implements an interface or its
                       methods (precise tier only) |
                       rename <symbol> <new> [--at path:line] — the rename
                       as a reviewable diff (Go via gopls); nothing is written
  infra                DevOps hygiene where the files exist: Dockerfiles
                       (hadolint), Terraform/OpenTofu (fmt/validate/tflint),
                       Kubernetes manifests (kubeconform), Helm charts
  init [--host <name> ... | --all] [--yes]
                       print tool installs and selected host integration;
                       update selected host ignores; --yes runs tool installs
  copilot-leak [--since <dur>] [--quiet] [--from-copilot]
                       what Copilot's auto-review found that our gates did
                       not: sanitised of every trace of your code, then —
                       only if you say yes — filed as issues and recorded in
                       .procoder/github/COPILOT-LEAKS.md as unlearned; asks
                       nothing when there is no terminal to ask.
                       --from-copilot reads that ledger back instead, and
                       exits 1 while any finding is still unclassified
  learn <sub>          what procoder's own governance costs HERE —
                       measure | propose | verify. Recording is off until
                       [learn] record = true; a proposal is printed, never
                       applied, and says which of its numbers are measured
  lessons              the self-learning ledger (.procoder/github/LESSONS.md):
                       findings that escaped our gates, each with the
                       adaptation that closes its class; unlearned lessons
                       (no adaptation) exit 1
  lint [--types] [paths...]
                       the canonical linter per ecosystem over the changed
                       files (or the given paths); report by default,
                       blocking when [lint] policy = "block"; --types adds
                       the type-checker where the linter does not compile
                       (tsc --noEmit for TypeScript, pyright for Python)
  maintain             the maintainability report: dead-code candidates from
                       the index, complexity and function length — judgment
                       calls, never blocking
  orbit login          the command that stores this repository's Orbit
                       credential in the OS keychain, keyed to its orbit_url,
                       org and project — printed, never run
  plan <sub> [arg]     implementation plans under .procoder/plans/, the
                       spec → plan → todo middle link:
                       template <name> | list | check [name|all] — check
                       blocks on placeholders and on tasks without files
                       or steps
  principles [--hook]  print the engineering principles the session starts
                       with — .procoder/PRINCIPLES.md wins over the default;
                       --hook answers in the running host's SessionStart
                       JSON shape (claude/codex/copilot/qoder)
  review [--lens <name>[,<name>]] [--perspectives] [paths...]
                       the judgment half of the gate: prints the review
                       lenses and the scope for the agent to judge against,
                       and writes nothing. --perspectives reads the change
                       as analyst, architect, implementer and reviewer in
                       turn; a lens that could not be loaded is a refusal,
                       never a review that silently happened
  dispatch <sub>       whether a fan-out was actually parallel —
                       open <wave> | start <wave> --task <id> | seal <wave> |
                       return <wave> --task <id> | status [wave]. A return
                       before the seal is the signature of serial work.
                       Advisory: it makes the claim checkable, not true
  claims <sub>         who is working on what, while several agents work at
                       once — add <glob>... --by <agent> | release --by
                       <agent> | list. Advisory: an overlap is reported,
                       never prevented; procoder does not own the editor
  evidence record <cmd>
                       run a command and print a fingerprint of what it
                       produced — sha256, byte count, exit code — for
                       pasting under the Evidence heading. The output
                       itself is never printed: evidence gets committed
  context <sub>        the project's shared vocabulary in .procoder/context.md —
                       add <term> <definition> | list | check. What the team
                       calls things, which is not always what the code calls
                       them; reported, never blocking
  release [<version>] [--credits]
                       the pre-tag controller: version-sync across [release]
                       files, the changelog entry, a clean tree, the gate, and
                       the suite under [test] policy — every failure listed,
                       and on success the tag command printed, never run.
                       --credits runs only the contributor checks, which is
                       what CI enforces on every commit
  run [--exec]         how to run this project: the launch command(s) it
                       declares, with the file that declared each; --exec runs
                       a single non-server candidate for you
  scrub <file|->       check text (a commit message, a drafted PR body) for
                       AI-attribution lines; exits 1 when any are found
  security [--deep]    secrets over the changed files (gitleaks — blocking);
                       --deep adds SAST (semgrep) and dependency vulns
                       (osv-scanner) over the whole repository
  sprint <sub>         scope-boxed sprints over the backlog: open <goal>
                       (Orbit: --ends YYYY-MM-DD [story-id...], the stories
                       committed at start) | pull <story-id>... |
                       carry <story-id> <reason> |
                       status | close — one active sprint at a time, close
                       refuses while a committed story is neither done nor
                       explicitly carried back with a reason
  serve [--socket <path>] [--exec] [--idle <duration>]
                       run the local daemon: every command answers over a
                       unix socket at ~/.procoder/run/procoder.sock (mode
                       0600 — the permission bits are the whole
                       authentication, there is no port and no token).
                       --exec opens the second socket, which serves the
                       four commands that run what a repository declared
                       and which the hooks are never told about. --idle sets
                       how long a repository stays warm (default 30m); a
                       daemon holding nothing exits. The CLI is unaffected:
                       every command still runs in-process with no daemon,
                       in CI and on a fresh clone
  status               the state of play, computed fresh: branch, dirty
                       files, the active sprint and its open stories, open
                       tasks, unlearned lessons, index freshness
  spec <sub> [arg]     spec-first design under .procoder/specs/:
                       template <name> | list | check [name|all] — check
                       blocks while sections are missing, questions
                       remain, or acceptance criteria are untestable
  templates            print the default content for any missing template
                       under .procoder/github/ — the agent reviews and writes it
  test [--coverage] [--name <pattern>] [paths...]
                       run the repository's actual test suite: every detected
                       ecosystem's canonical runner (go test, cargo test, the
                       package.json test script, pytest, gradle/maven), each
                       reported honestly — NOT run is never the same as green;
                       --coverage reports the percentage where the runner
                       measures it natively; with [test] policy = "block" the
                       todo and story closes refuse while the suite is red
  todo <sub> [arg]     the quality-gated task list under .procoder/todo/:
                       add <title> | list | show <id> | close <id> — close
                       REFUSES until every acceptance criterion is checked,
                       evidence is recorded, and the gate is clean
  wizard <sub>         walk a human through a procedure procoder cannot do
                       for them — list | new <name> | show <name> |
                       run <name>. It executes nothing: the steps are
                       accounts, dashboards and tokens, not commands. A
                       captured value is shape-checked and never echoed
  version [--check]    print the version; --check asks GitHub what the
                       newest release is and offers to install it when this
                       build is behind. Silenced by [version] check = "off"
  self-upgrade [--force] [--confirm <sha256>]
                       install the newest release over this binary, after
                       an explicit yes. Refuses to move backwards, and
                       steps aside from a package manager's install unless
                       --force says the file is really yours. With no
                       terminal it installs nothing: it prints the sha256,
                       and --confirm <sha256> installs exactly that file.
                       In a governed repo it also raises the upgrade in
                       .procoder/ask/decisions.md and installs on a
                       recorded "install"
  prune [--apply]      the cached plugin versions that can go. Reports and
                       removes nothing; --apply removes them. Keeps the
                       active version and one previous, protects the
                       version in use twice, and refuses rather than
                       guesses when the install record cannot be read
`

func main() {
	// The principles hook reports what is newer than this build; the version
	// is stamped here at link time, so this is the only place that knows it.
	principles.Version = version
	config.Version = version
	releases.Running = version

	s := processSession()
	// A machine is either the CLI or the server. Where it is the server,
	// viaDaemon owns the command outright — served or failed — and this
	// process runs nothing.
	if code, handled := viaDaemon(os.Args[1:], s); handled {
		os.Exit(code)
	}
	os.Exit(run(os.Args[1:], s))
}

// session is everything a command needs to know about its caller: where
// its streams go, which directory it was called in, and what environment
// it was called with.
//
// Every one of those used to be a process global — fmt.Println, os.Getwd,
// os.Getenv — which was correct while procoder was a short-lived process
// that served exactly one caller. A daemon serving several sessions in
// several checkouts cannot answer from any of them: its own directory and
// environment belong to whichever session started it, and every request
// after the first would be answered for the wrong one.
type session struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	// stdoutFile is the CLI's stdout when it is a real file, and nil
	// otherwise. Only collidingOutput wants it: `procoder format f > f`
	// is a question about file identity that a buffer cannot be asked.
	stdoutFile *os.File
	// stdinFile is the same question asked of the other end: the asking
	// commands test for a character device to find out whether there is a
	// person there, and only a real handle can answer. Over a socket it is
	// nil, which is the truthful answer — there is nobody.
	stdinFile *os.File
	cwd       string
	// col is nil for the CLI. Nothing a command does may depend on it —
	// see collect.go.
	col *collector
	// confirm is what a person would have typed, carried from the caller.
	// nil is "there was no person", which is the non-interactive path a
	// command takes today when nothing is attached to its stdin — it is
	// not a no.
	confirm *string
	env     host.Env
}

// out is the reporting sink for a command that writes to stdout — the
// domains all take an `out func(string)`, and this is the one every caller
// here was spelling out inline.
func (s session) out(line string) { fmt.Fprintln(s.stdout, line) }

// root is the repository the caller is in. It is doctor.Root's body with
// the working directory supplied rather than asked of the process.
func (s session) root() string { return tools.RepoRoot(s.cwd) }

// processSession is what the CLI is: this process's streams, directory and
// environment. It is the only place in the command layer that reads any of
// the three.
func processSession() session {
	wd, err := os.Getwd()
	if err != nil {
		wd = "."
	}
	return session{
		stdin:      os.Stdin,
		stdout:     os.Stdout,
		stderr:     os.Stderr,
		stdoutFile: os.Stdout,
		stdinFile:  os.Stdin,
		cwd:        wd,
		env:        host.ProcessEnv(),
	}
}

// printFindings renders a findings list the way every reporting command
// renders one — the mark, the location relative to the repository, the
// message, then the count line — and answers the exit code: blocking
// findings fail, information does not. Four commands each had their own
// copy of this loop, which is how three of them drift while the fourth
// gets fixed.
func (s session) printFindings(root, label string, findings []gitx.Finding, out func(string)) int {
	s.col.add(label, findings)
	blocking := 0
	for _, f := range findings {
		mark := "  info "
		if f.Blocking {
			mark = "  BLOCK"
			blocking++
		}
		loc := f.File
		// a path outside the repository is printed as given: relativising it
		// produces ../../.. noise that helps nobody locate anything
		if rel, err := filepath.Rel(root, loc); err == nil && !strings.HasPrefix(rel, "..") {
			loc = rel
		}
		if f.Line > 0 {
			loc = fmt.Sprintf("%s:%d", loc, f.Line)
		}
		if loc != "" {
			loc += "  "
		}
		out(fmt.Sprintf("%s %s%s", mark, loc, f.Message))
	}
	out(fmt.Sprintf("procoder %s: %d finding(s) (%d blocking)", label, len(findings), blocking))
	if blocking > 0 {
		return 1
	}
	return 0
}

// run dispatches one command.
//
// The daemon, where a machine asked for one, is tried by tryDaemon before
// this is reached — never inside it, so that every path below is the same
// path a CLI caller takes and the two doors cannot drift.
func run(args []string, s session) int {
	if len(args) == 0 {
		fmt.Fprint(s.stderr, usage)
		return 2
	}
	currentCmd = args[0]
	// A flag the command does not implement is a usage error (exit 2 per
	// ADR 0003), never a path and never silence.
	args, ok := checkFlags(args, s.stderr)
	if !ok {
		return 2
	}
	switch args[0] {
	case "hook":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		switch args[1] {
		case "post-tool-use":
			return hook.Run(s.stdin, s.stdout)
		case "pre-tool-use":
			return hook.PreToolUse(s.stdin, s.stdout, s.env)
		case "install-git":
			return hook.InstallGit(s.root(), s.out)
		case "stop":
			return hook.Stop(s.stdin, s.root(), s.env.Read)
		default:
			return usageErr(s.stderr)
		}
	case "format":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		return s.formatCmd(args[1:])
	case "review":
		return s.reviewCmd(args[1:])
	case "analyze":
		return s.analyzeCmd(args[1:])
	case "audit":
		return audit.Run(s.root(), s.out)
	case "serve":
		return s.serveCmd(args[1:])
	case "status":
		root := s.root()
		data, lines := status.ReportDataEnv(root, s.env.Read)
		s.col.setStatus(&api.Status{Branch: data.Branch, Default: data.Default, Dirty: data.Dirty})
		s.out(status.Header)
		for _, line := range lines {
			s.out(line)
		}
		return 0
	case "env":
		sync := len(args) > 1 && args[1] == "--sync"
		if len(args) > 1 && !sync {
			return usageErr(s.stderr)
		}
		return envsync.Run(s.root(), sync, s.out)
	case "run":
		exec := len(args) > 1 && args[1] == "--exec"
		if len(args) > 1 && !exec {
			return usageErr(s.stderr)
		}
		return runcmd.Run(s.root(), exec, s.out)
	case "orbit":
		if len(args) != 2 || args[1] != "login" {
			return usageErr(s.stderr)
		}
		return s.orbitLogin()
	case "adr":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		if code, ok := s.orbitRoute("adr", args[1:]); ok {
			return code
		}
		return s.adrCmd(args[1:])
	case "bench":
		root := s.root()
		save := len(args) > 1 && args[1] == "--save"
		if len(args) > 1 && !save {
			return usageErr(s.stderr)
		}
		return bench.Run(root, save, config.Load(root).BenchThreshold, s.out)
	case "deps":
		return deps.Run(s.root(), s.out)
	case "release":
		root := s.root()
		version := ""
		creditsOnly := false
		for _, a := range args[1:] {
			if a == "--credits" {
				creditsOnly = true
				continue
			}
			version = a
		}
		if creditsOnly {
			// The credit checks alone, so CI can enforce them. The rest of
			// the controller asks about the working tree, the tag and the
			// version files — all of which are meaningless on a pull
			// request and would fail for reasons that have nothing to do
			// with whether somebody is credited.
			return release.Credits(root, version, s.out)
		}
		return release.Run(root, version, func() bool {
			return gate.Run(nil, root, io.Discard) == 0
		}, s.suiteCheck(root), s.out)
	case "backlog":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		if args[1] == "migrate" {
			return s.migrateCmd(args[2:])
		}
		if code, ok := s.orbitRoute("backlog", args[1:]); ok {
			return code
		}
		return s.backlogCmd(args[1:])
	case "sprint":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		if code, ok := s.orbitRoute("sprint", args[1:]); ok {
			return code
		}
		return s.sprintCmd(args[1:])
	case "check":
		// --paths-from reads the file list from a file or stdin, so a
		// whole-tree run is ONE invocation. `git ls-files | xargs procoder
		// check` looks equivalent and is not: xargs splits a long list
		// into batches, and each batch pays a full semgrep and
		// osv-scanner pass while reporting as though it were the only
		// one. It fits in one batch today at 787 files, silently, which
		// is the kind of thing that stops being true without telling you.
		paths, handled, code := pathsFrom(args[1:], s.stdin, s.out)
		if handled {
			return code
		}
		if paths == nil {
			paths = args[1:]
		}
		return gate.RunCollecting(paths, s.root(), "", s.stdout, s.col.add)
	case "config":
		root := s.root()
		if s.col != nil {
			cfg := config.Load(root)
			settings := make([]api.Setting, 0, len(cfg.Settings))
			for _, set := range cfg.Settings {
				settings = append(settings, api.Setting{
					Key: set.Key, Value: set.Value, Source: set.Source,
					Relaxed: set.Relaxed, Default: set.Default,
				})
			}
			s.col.setSettings(settings)
		}
		return config.Report(root, s.stdout)
	case "doctor":
		return doctor.Run(s.root(), s.stdout)
	case "init":
		hosts, execute, err := host.Setup(args[1:], s.env, true)
		if err != nil {
			s.out(err.Error())
			return 2
		}
		root := s.root()
		agentCode := portability.Agents(root, s.out, hosts...)
		if agentCode == 2 {
			return agentCode
		}
		if err := initcmd.IgnoreHosts(root, s.stdout, hosts); err != nil {
			s.out("cannot update .gitignore: " + err.Error())
			return 1
		}
		code := initcmd.Run(root, execute, s.stdout)
		if agentCode > code {
			code = agentCode
		}
		// Asked after the formatters, because that is what somebody ran
		// init for. Nobody to ask writes nothing: a repository must never
		// acquire a daemon because a script ran init.
		if answer := s.askServerMode(); answer != nil {
			if err := initcmd.AskAboutTheServer(root, answer, s.stdout); err != nil {
				fmt.Fprintln(s.stderr, err.Error())
			}
		}
		return code
	case "git":
		return gitcmd.Status(s.root(), s.stdout)
	case "ci":
		root := s.root()
		if len(args) > 1 && args[1] == "--runs" {
			return ciops.Runs(root, s.out)
		}
		return s.printFindings(root, "ci", ciops.Check(root, config.Load(root).PinActions), s.out)
	case "infra":
		root := s.root()
		if infra.Detect(root).Empty() {
			s.out("procoder infra: no infrastructure files in this repository")
			return 0
		}
		return s.printFindings(root, "infra", infra.Check(root), s.out)
	case "maintain":
		return maintain.Run(s.root(), s.out)
	case "security":
		root := s.root()
		deep := len(args) > 1 && args[1] == "--deep"
		// Positional paths were read as nothing at all: `procoder security
		// scripts/` scanned the change set and answered about that, so a
		// person who named a directory was told "0 finding(s)" about files
		// nobody had looked at. Worse, the empty-change-set message added
		// earlier in this campaign ends "(pass paths to check them anyway)"
		// — advice this command did not take. `lint` and `check` have
		// always honoured their paths; this is the same.
		// A directory is expanded to its files, exactly as lintCmd does:
		// SecretsChangedFiles drops anything that is not a regular file, so
		// an unexpanded directory scans nothing and reports clean.
		paths := expandDirs(root, positional(args[1:]))
		changed := paths
		if len(changed) == 0 {
			var err error
			changed, err = gitx.ChangedFiles(root)
			if err != nil {
				// "I could not find out what changed" is not "nothing
				// changed". Swallowing this reported a clean-looking
				// verdict outside a git repository, or whenever git could
				// not run — the exact silent green this domain polices.
				fmt.Printf("procoder security: NOT checked — the changed files could not be listed (%v); pass paths to scan them explicitly\n", err)
				return 1
			}
			if len(changed) == 0 && !deep {
				s.out(nothingChanged("security"))
				return 0
			}
		}
		findings := security.SecretsChangedFiles(root, changed)
		if deep {
			findings = append(findings, security.Sast(root)...)
			findings = append(findings, security.Deps(root)...)
		} else {
			// The gate runs the SAST leg over the changed files as well as
			// the secret scanner, and this command has to answer the same
			// question or it is not a preview of the gate — it is a weaker
			// check wearing the same name. A hardcoded AWS key that blocks
			// at commit was reported here as zero findings, because
			// gitleaks does not fire on it and semgrep, which does, was
			// never asked.
			findings = append(findings, security.SastChanged(root, changed)...)
		}
		return s.printFindings(root, "security", findings, s.out)
	case "learn":
		root := s.root()
		cfg := config.Load(root)
		sub := ""
		if len(args) > 1 {
			sub = args[1]
		}
		switch sub {
		case "", "measure":
			return learn.Measure(root, cfg.LearnRecord, s.out)
		case "propose":
			return learn.Propose(root, cfg.LearnRecord, cfg.LearnMinSamples, s.out)
		case "verify":
			return learn.Verify(root, s.out)
		}
		return usageErr(s.stderr)
	case "lint":
		return s.lintCmd(args[1:])
	case "docs":
		root := s.root()
		// --ack prints the line that clears the documentation obligation;
		// the agent places it in the commit message, where a reviewer sees
		// the decision instead of a silent skip
		if len(args) > 1 && args[1] == "--ack" {
			if len(args) < 3 || strings.TrimSpace(strings.Join(args[2:], " ")) == "" {
				return usageErr(s.stderr)
			}
			s.out(docs.AckLine(strings.Join(args[2:], " ")))
			return 0
		}
		external := len(args) > 1 && args[1] == "--external"
		changed, _ := gitx.ChangedFiles(root)
		return docs.RunFor(root, changed, "", external, config.Load(root).DocsBlock, s.stdout)
	case "index":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		return s.indexCmd(args[1:])
	case "todo":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		if code, ok := s.orbitRoute("todo", args[1:]); ok {
			return code
		}
		return s.todoCmd(args[1:])
	case "spec":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		if code, ok := s.orbitRoute("spec", args[1:]); ok {
			return code
		}
		return s.specCmd(args[1:])
	case "plan":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		if code, ok := s.orbitRoute("plan", args[1:]); ok {
			return code
		}
		return s.planCmd(args[1:])
	case "debt":
		return debt.Run(s.root(), s.out)
	case "lessons":
		return lessons.Run(s.root(), s.out)
	case "copilot-leak":
		return s.copilotLeakCmd(args[1:])
	case "ask":
		return s.askCmd(args[1:])
	case "agents":
		hosts, _, err := host.Setup(args[1:], s.env, false)
		if err != nil {
			s.out(err.Error())
			return 2
		}
		return portability.Agents(s.root(), s.out, hosts...)
	case "principles":
		if len(args) > 1 && args[1] == "--hook" {
			return principles.RunHook(s.root(), s.env, s.stdin, s.out)
		}
		return principles.Run(s.root(), s.out)
	case "templates":
		return gitcmd.Templates(s.root(), s.stdout)
	case "test":
		return s.testCmd(args[1:])
	case "scrub":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		return gitcmd.Scrub(args[1], s.stdin, s.stdout)
	case "version":
		// An unrecognised flag is refused rather than ignored: `version
		// --chekc` printing the version and exiting 0 tells the user their
		// check ran when nothing checked anything.
		if len(args) > 2 {
			s.out("version takes at most --check")
			return 2
		}
		if len(args) == 2 {
			if args[1] != "--check" {
				s.out("version: unknown argument " + args[1])
				return 2
			}
			return s.versionCheckCmd()
		}
		// N-05: bare `version` stays one line and asks nobody anything.
		// Latest stays empty for the same reason: nobody asked GitHub, and
		// reporting the running version as the newest would be an answer
		// this command did not compute.
		s.col.setVersion(&api.Version{Running: version})
		s.out(version)
		return 0
	case "self-upgrade":
		force, confirmed := false, ""
		for i := 1; i < len(args); i++ {
			switch {
			case args[i] == "--force":
				force = true
			case args[i] == "--confirm" && i+1 < len(args):
				// Shape-checked here, before GitHub is asked anything: a
				// confirmation that cannot be a digest confirms nothing.
				if !releases.IsSHA256(args[i+1]) {
					s.out("self-upgrade: --confirm wants the 64-character sha256 `procoder self-upgrade` printed — got " + args[i+1])
					return 2
				}
				confirmed, i = strings.ToLower(args[i+1]), i+1
			case args[i] == "--confirm":
				s.out("self-upgrade: --confirm wants the sha256 `procoder self-upgrade` printed — none was given")
				return 2
			default:
				s.out("self-upgrade: unknown argument " + args[i])
				return 2
			}
		}
		return releases.Upgrade(version, force, s.selfUpgradeConsent(force, confirmed), s.out)
	case "evidence":
		if len(args) < 3 || args[1] != "record" {
			s.out("evidence record <command> — runs it and prints a fingerprint, never its output")
			return 2
		}
		return evidence.Record(s.root(), args[2:], s.out)
	case "context":
		root := s.root()
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		switch args[1] {
		case "list":
			return glossary.List(root, s.out)
		case "check":
			return glossary.Check(root, s.out)
		case "add":
			if len(args) < 4 {
				s.out("context add <term> <definition>")
				return 2
			}
			return glossary.Add(root, args[2], strings.Join(args[3:], " "), s.out)
		}
		return usageErr(s.stderr)
	case "wizard":
		root := s.root()
		if len(args) < 2 {
			return wizard.List(root, s.out)
		}
		switch args[1] {
		case "list":
			return wizard.List(root, s.out)
		case "new":
			if len(args) < 3 {
				s.out("wizard new <name> — prints a wizard to write")
				return 2
			}
			return wizard.Scaffold(args[2], s.out)
		case "show":
			if len(args) < 3 {
				s.out("wizard show <name> — prints every step, runs nothing")
				return 2
			}
			return wizard.Show(root, args[2], s.out)
		case "run":
			if len(args) < 3 {
				s.out("wizard run <name> — walks the steps one at a time")
				return 2
			}
			return wizard.Run(root, args[2], s.stdin, s.out)
		}
		return usageErr(s.stderr)
	case "dispatch":
		if len(args) < 2 {
			s.out("dispatch open|start|seal|return|status <wave-id> [--task <id>]")
			return 2
		}
		id := ""
		if len(args) > 2 && !strings.HasPrefix(args[2], "--") {
			id = args[2]
		}
		return dispatch.Run(s.root(), args[1], id, flagValue(args[2:], "--task"), time.Now(), s.out)
	case "claims":
		// Subcommands rather than top-level verbs: `release` is already
		// the release controller, and one word cannot mean two things.
		root := s.root()
		if len(args) < 2 {
			return claims.List(root, s.out)
		}
		switch args[1] {
		case "list":
			return claims.List(root, s.out)
		case "release":
			by := flagValue(args[2:], "--by")
			if by == "" {
				s.out("claims release --by <agent> — whose claims to drop")
				return 2
			}
			return claims.Release(root, by, s.out)
		case "add":
			by := flagValue(args[2:], "--by")
			var globs []string
			for i := 2; i < len(args); i++ {
				if args[i] == "--by" {
					i++
					continue
				}
				if strings.HasPrefix(args[i], "--by=") {
					continue
				}
				globs = append(globs, args[i])
			}
			return claims.Add(root, by, globs, time.Now(), s.out)
		}
		return usageErr(s.stderr)
	case "prune":
		apply := false
		for _, a := range args[1:] {
			if a != "--apply" {
				s.out("prune: unknown argument " + a)
				return 2
			}
			apply = true
		}
		return pruneCmd(apply, s.out)
	default:
		return usageErr(s.stderr)
	}
}

// pruneCmd reports which cached plugin versions could go, and removes them
// only when asked twice — once by typing the command, once by --apply.
//
// Somebody typing `procoder prune` to find out what it does must not lose
// a gigabyte discovering the answer. Deletion is the one thing here that
// cannot be undone, so it is the one thing that is not the default (#181).
func pruneCmd(apply bool, out func(string)) int {
	home, err := os.UserHomeDir()
	if err != nil {
		out("prune: your home directory could not be determined (" + err.Error() + ") — refusing to guess where the plugin cache is")
		return 2
	}
	// The running binary's own directory: the second, independent
	// protection on the version in use. An error here is not fatal — it
	// makes this check contribute nothing, and the registry check still
	// stands — so it is deliberately not a refusal.
	running := ""
	if exe, err := os.Executable(); err == nil {
		running = filepath.Dir(exe)
	}

	plan, err := plugincache.Compute(home, running)
	if err != nil {
		out("prune: " + err.Error())
		return 2
	}
	for _, n := range plan.Notes {
		out("  note  " + n)
	}
	if len(plan.Removable) == 0 {
		out("prune: nothing to remove — " + strconv.Itoa(len(plan.Kept)) + " cached version(s), all of them kept")
		return 0
	}
	if !apply {
		for _, v := range plan.Removable {
			out("  would remove  " + v)
		}
		out("prune: " + strconv.Itoa(len(plan.Removable)) + " version(s) can go, reclaiming " + plugincache.Human(plan.Bytes))
		out("  keeping " + strings.Join(plan.Kept, ", ") + " (" + plan.Active + " is active)")
		out("  run `procoder prune --apply` to remove them")
		return 0
	}

	removed, reclaimed, failures := plugincache.Apply(home, plan)
	for _, v := range removed {
		out("  removed  " + v)
	}
	for _, f := range failures {
		out("  " + f)
	}
	// The reclaimed figure is summed from what actually went, never from
	// the plan: a sweep that removed nothing must not report a number.
	out("prune: removed " + strconv.Itoa(len(removed)) + " version(s), reclaimed " + plugincache.Human(reclaimed))
	out("  keeping " + strings.Join(plan.Kept, ", ") + " (" + plan.Active + " is active)")
	if len(failures) > 0 {
		return 1
	}
	return 0
}

// indexCmd dispatches the index subcommands; every query prints through one
// line-writer so output stays uniform.
func (s session) adrCmd(args []string) int {
	root := s.root()
	switch args[0] {
	case "new":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		return adr.New(root, strings.Join(args[1:], " "), s.out)
	case "list":
		return adr.List(root, s.out)
	case "check":
		return adr.Run(root, s.out)
	default:
		return usageErr(s.stderr)
	}
}

// nothingChanged is what a change-scoped command says when the change set
// is empty. Printing "0 finding(s)" there is indistinguishable from
// printing it over a clean diff, so a person on an untouched tree was told
// their repository linted clean by a linter that never opened a file.
// `procoder check` has always said "no changed files"; this is the same
// sentence for the commands that forgot it.
// expandDirs replaces each directory argument with the repository files
// under it, and returns every path rooted. Two silences depended on this:
// a check that works file by file gets nothing from an unexpanded
// directory, and SecretsChangedFiles resolves what it is handed against
// the PROCESS's directory while gitx.ChangedFiles hands it absolute paths
// — so a relative path scanned nothing whenever procoder was run from a
// subdirectory, and said "0 finding(s)" about it.
func expandDirs(root string, paths []string) []string {
	var out []string
	for _, p := range paths {
		abs := p
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(root, p)
		}
		info, err := os.Stat(abs)
		if err != nil {
			// Not resolvable from the root either; hand it on unchanged so
			// the check that receives it can say so about the name the
			// person actually typed.
			out = append(out, p)
			continue
		}
		if !info.IsDir() {
			out = append(out, abs)
			continue
		}
		for _, f := range gitx.FilesUnder(root, p) {
			if filepath.IsAbs(f) {
				out = append(out, f)
				continue
			}
			out = append(out, filepath.Join(root, f))
		}
	}
	return out
}

// positional drops the flags a command has already read, leaving the paths.
// Flag parsing happens at the front (see checkFlags), so anything that is
// not a leading dash is a path.
func positional(args []string) []string {
	var out []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		out = append(out, a)
	}
	return out
}

func nothingChanged(cmd string) string {
	return "procoder " + cmd + ": no changed files — nothing was checked (pass paths to check them anyway)"
}

func (s session) lintCmd(args []string) int {
	root := s.root()
	types := false
	var paths []string
	for _, a := range args {
		if a == "--types" {
			types = true
			continue
		}
		paths = append(paths, a)
	}
	if len(paths) == 0 {
		changed, err := gitx.ChangedFiles(root)
		if err != nil {
			s.out(fmt.Sprint(err))
			return 1
		}
		if len(changed) == 0 {
			s.out(nothingChanged("lint"))
			return 0
		}
		paths = changed
	} else {
		// a directory argument means its files — lint switches on file
		// extension, so an unexpanded directory would silently lint nothing
		var expanded []string
		for _, p := range paths {
			abs := p
			if !filepath.IsAbs(abs) {
				abs = filepath.Join(root, abs)
			}
			if info, err := os.Stat(abs); err == nil && info.IsDir() {
				expanded = append(expanded, gitx.FilesUnder(root, p)...)
			} else {
				expanded = append(expanded, p)
			}
		}
		paths = expanded
	}
	cfg := config.Load(root)
	findings := lint.Files(root, paths, cfg.LintBlock)
	if types {
		findings = append(findings, lint.Types(root, paths, cfg.LintBlock)...)
	}
	return s.printFindings(root, "lint", findings, s.out)
}

func (s session) testCmd(args []string) int {
	coverage := false
	name := ""
	var paths []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--coverage":
			coverage = true
		case args[i] == "--name" && i+1 < len(args):
			name = args[i+1]
			i++
		default:
			paths = append(paths, args[i])
		}
	}
	return testrun.Report(testrun.Run(s.root(), paths, coverage, name), s.out)
}

// askCmd is `procoder ask`: the questions no domain can answer for itself,
// put to a person. --file is the way an answer gets back in when there was
// no terminal to ask on — the coder relays the questions, writes what the
// human said, and hands the file over.
func (s session) askCmd(args []string) int {
	root := s.root()
	if len(args) > 0 {
		switch {
		case args[0] == "--file" && len(args) > 1:
			return ask.FromFile(root, args[1], s.out, s.orbitSpecQuestions(root))
		case args[0] == "--file":
			s.out("ask: --file wants the path of the file holding the answers")
		default:
			s.out("ask: unknown argument " + args[0])
		}
		return 2
	}
	return ask.Run(root, s.stdinFile, s.out, s.orbitSpecQuestions(root))
}

// versionCheckCmd is `procoder version --check`: the version, then what
// GitHub says is newest, then the offer. It performs exactly one query and
// makes exactly one decision, both inside releases.Upgrade — asking here and
// deciding there meant two round trips, so a release published between them
// installed a version the user was never shown, and a package-manager
// refusal arrived only after they had already said yes.
func (s session) versionCheckCmd() int {
	s.out(version)
	if config.Load(s.root()).VersionCheckOff {
		s.out("version check is off in .procoder/config.toml ([version] check)")
		return 0
	}
	return releases.Upgrade(version, false, s.announceThenAsk, s.out)
}

// announceThenAsk is the consent function `--check` hands to the upgrade: it
// says what is newer before asking, because a bare prompt does not tell the
// reader what they are agreeing to.
//
// It never offers the handshake or writes a decision: `version --check` is
// what a session start runs, unattended, and a check that left a decision
// behind on every session would be noise nobody asked for. It points at
// `self-upgrade`, which is a command a person runs on purpose.
func (s session) announceThenAsk(p releases.Pending) releases.Consent {
	s.out(releases.WarningLine(version, p.Latest))
	if !copilot.CanAskWith(s.stdinFile, s.confirm) {
		s.out("no terminal to ask on — an upgrade needs an explicit yes, so nothing was installed")
		s.out("`procoder self-upgrade` prints the checksum to confirm it with when there is no terminal")
		return releases.Consent{}
	}
	return releases.Consent{Install: s.askUpgrade(p.Latest)}
}

// askUpgrade is the question on a terminal (N-08).
func (s session) askUpgrade(latest string) bool {
	s.out("Upgrade procoder " + version + " → " + latest + "? [y/N]")
	return copilot.ReadYesFrom(s.stdinFile, s.confirm)
}

// selfUpgradeConsent is the consent `procoder self-upgrade` hands to the
// upgrade. There are three ways to a yes, and every one of them is an
// explicit `self-upgrade` invocation — no hook and no session start reaches
// this function (#317):
//
//   - --confirm <sha256>: the digest a person read from an earlier run. It is
//     a pin, not a switch: the install refuses unless SHA256SUMS and the
//     downloaded bytes both equal it.
//   - a terminal: the [y/N] question.
//   - no terminal: the handshake is printed, and in a governed repository the
//     upgrade is raised as a decision; an "install" answer recorded against
//     it consents, pinned to the digest the decision names.
//
// No terminal and no answer is still not a yes: it is a question nobody was
// asked (N-08), and the handshake is how it gets asked.
//
// debt: neither path can prove a PERSON supplied the yes — an agent can read
// the printed digest and pass it back, or write "install" into answers.md.
// The ceiling is the host's own permission prompt on the `self-upgrade`
// call, plus a pin that holds the install to the one file the release
// vouches for; what this rules out is installing a different binary, not
// an agent consenting on the person's behalf. Revisit when a host exposes a
// signal that a human approved the tool call (#317's first option).
func (s session) selfUpgradeConsent(force bool, confirmed string) func(releases.Pending) releases.Consent {
	return func(p releases.Pending) releases.Consent {
		if confirmed != "" {
			s.out("installing " + p.Asset + " " + p.Latest + " only if its sha256 is " + confirmed)
			return releases.Consent{Install: true, Pinned: confirmed}
		}
		if copilot.CanAskWith(s.stdinFile, s.confirm) {
			return releases.Consent{Install: s.askUpgrade(p.Latest)}
		}
		return s.upgradeWithoutTerminal(p, force)
	}
}

// upgradeDecisionPrefix is what identifies the upgrade's decision across
// runs: the two versions, and not the digest. Keyed on the versions, a
// re-run finds the decision it already raised instead of raising another;
// a release re-published under the same tag finds the old decision too, and
// its digest then refuses the install rather than a second heading asking
// about the same version.
func upgradeDecisionPrefix(current, latest string) string {
	return "Upgrade procoder " + current + " → " + latest + " "
}

// digestInHeading reads the sha256 back out of an upgrade decision's
// heading — the digest the person was shown when they answered.
func digestInHeading(heading string) string {
	_, rest, ok := strings.Cut(heading, "(sha256 ")
	if !ok {
		return ""
	}
	digest, _, _ := strings.Cut(rest, ")")
	return strings.ToLower(strings.TrimSpace(digest))
}

// upgradeWithoutTerminal is the session-with-no-terminal path: install on a
// recorded "install", or else show the handshake and raise the decision.
func (s session) upgradeWithoutTerminal(p releases.Pending, force bool) releases.Consent {
	s.out("no terminal to ask on — an upgrade needs an explicit yes, so nothing is installed without one")
	sum, err := p.PublishedSum()
	if err != nil {
		s.out("the sha256 " + releases.ChecksumsName + " publishes for " + p.Asset + " is NOT known — " + err.Error())
		return releases.Consent{}
	}
	root := s.root()
	_, statErr := os.Stat(filepath.Join(root, ".procoder"))
	governed := statErr == nil
	prefix := upgradeDecisionPrefix(p.Current, p.Latest)
	var decision ask.Decision
	raised := false
	if governed {
		decision, raised, err = ask.FindDecision(root, prefix)
		if err != nil {
			// Unread is not unanswered: acting as if no decision exists
			// would raise a second one beside the one that could not be read.
			s.out("the recorded upgrade decision was NOT read — " + err.Error())
			governed = false
		}
	}
	if raised && decision.Answered && strings.EqualFold(strings.TrimSpace(decision.Answer), "install") {
		pinned := digestInHeading(decision.Heading)
		if !releases.IsSHA256(pinned) {
			s.out("the decision “" + decision.Heading + "” names no sha256 to verify against — nothing is installed on it")
			return releases.Consent{}
		}
		s.out("installing on the answer recorded for “" + decision.Heading + "” — verified against the sha256 it names")
		return releases.Consent{Install: true, Pinned: pinned}
	}

	s.out("pending upgrade: procoder " + p.Current + " → " + p.Latest)
	s.out("  asset:  " + p.URL)
	s.out("  sha256: " + sum + " (from the release's " + releases.ChecksumsName + ")")
	confirm := "procoder self-upgrade --confirm " + sum
	if force {
		confirm = "procoder self-upgrade --force --confirm " + sum
	}
	s.out("to install exactly that file, a person who has read the sha256 above runs:")
	s.out("  " + confirm)
	if !governed {
		return releases.Consent{}
	}
	switch {
	case !raised:
		s.raiseUpgradeDecision(root, prefix, p, sum)
	case !decision.Answered:
		s.out("already waiting in " + upgradeDecisions + ": “" + decision.Heading + "” — answer it with `procoder ask`")
	default:
		s.out("the recorded answer to “" + decision.Heading + "” is \"" + decision.Answer + "\", not install — nothing is installed on it")
	}
	return releases.Consent{}
}

// upgradeDecisions is the file the upgrade's decision is raised in.
const upgradeDecisions = ask.Dir + "/" + ask.DecisionsFile

// raiseUpgradeDecision writes the pending upgrade into the decisions file,
// with the digest in its heading: the answer is about that file, and the
// install it allows is pinned to it.
func (s session) raiseUpgradeDecision(root, prefix string, p releases.Pending, sum string) {
	heading := prefix + "(sha256 " + sum + ")?"
	body := "`procoder self-upgrade` found a newer release and had no terminal to ask on.\n" +
		"Asset: " + p.URL + "\n\n" +
		"- install: the next `procoder self-upgrade` installs " + p.Asset + " " + p.Latest + ", only if its sha256 is the one in this heading\n" +
		"- skip: stay on " + p.Current + "; nothing is installed"
	added, err := ask.RaiseDecision(root, prefix, heading, body)
	switch {
	case err != nil:
		s.out("the upgrade was NOT recorded as a decision — " + err.Error())
	case !added:
		// Another run raised it between the read and the lock.
		s.out("already waiting in " + upgradeDecisions + " — answer it with `procoder ask`")
	default:
		s.out("recorded as a decision in " + upgradeDecisions + " — answer it \"install\" or \"skip\" with `procoder ask`; the next `procoder self-upgrade` acts on the answer")
	}
}

// copilotLeakCmd is the capture path: find, sanitise, ask, record. The exit
// codes follow the spec's own Exit 2 line — declining, or having nobody to
// ask, is a reporting exit rather than an error, and so is a check that could
// not run. Only a real answer exits 0.
func (s session) copilotLeakCmd(args []string) int {
	since := 24 * time.Hour
	quiet, report := false, false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--quiet":
			quiet = true
		case args[i] == "--from-copilot":
			report = true
		case args[i] == "--since" && i+1 < len(args):
			d, ok := parseWindow(args[i+1])
			if !ok {
				s.out("copilot-leak: --since wants a duration like 6h, 90m, or 2d — got " + args[i+1])
				return 2
			}
			since, i = d, i+1
		case args[i] == "--since":
			s.out("copilot-leak: --since wants a duration like 6h, 90m, or 2d — none was given")
			return 2
		default:
			s.out("copilot-leak: unknown argument " + args[i])
			return 2
		}
	}
	root := s.root()
	if report {
		// The ledger half of the loop: what was captured, and what nobody has
		// turned into an adaptation yet. It reaches no network and asks
		// nothing — reading back what the capture wrote is a different job
		// from going to look for more.
		return lessons.RunCopilotLeaks(root, s.out)
	}
	finds, ok := copilot.Find(root, since, s.out)
	if !ok {
		return 2 // Find has already said what it could not check
	}
	if len(finds) == 0 {
		s.out("copilot-leak: no findings since " + since.String())
		return 0
	}
	// Sanitising before the count is printed, not after the answer: nothing
	// the user is shown has been through anything less than the filter that
	// protects the code itself.
	var safe []copilot.Sanitised
	for _, f := range finds {
		safe = append(safe, copilot.Sanitise(f, root))
	}
	if quiet {
		s.out(fmt.Sprintf("copilot-leak: %d finding(s) since %s — run without --quiet to capture them", len(safe), since))
		return 0
	}
	if !copilot.PromptWith(s.stdinFile, s.confirm, s.out, len(safe), since) {
		if copilot.CanAskWith(s.stdinFile, s.confirm) {
			s.out("copilot-leak: skipped — nothing was published and nothing was recorded")
		} else {
			s.out(fmt.Sprintf("copilot-leak: %d finding(s) since %s, and no terminal to ask on — publishing needs an explicit yes, so nothing was captured", len(safe), since))
		}
		return 2
	}
	issues, entries, notes := copilot.Capture(safe, root)
	for _, n := range notes {
		s.out(n)
	}
	s.out(fmt.Sprintf("copilot-leak: %d issue(s) created, %d entry(ies) recorded in %s — each unlearned until you write its adaptation",
		issues, entries, lessons.CopilotLeaksPath))
	return 0
}

// parseWindow accepts what time.ParseDuration accepts, plus the plain day
// suffix the interface advertises — Go rejects "2d" and a user who typed it
// deserves the window they asked for rather than a lecture.
func parseWindow(v string) (time.Duration, bool) {
	if days, ok := strings.CutSuffix(v, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil && n > 0 {
			return time.Duration(n) * 24 * time.Hour, true
		}
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, false
	}
	return d, true
}

func (s session) indexCmd(args []string) int {
	root := s.root()
	out := s.out
	switch args[0] {
	case "build":
		if err := codeindex.Build(root, out); err != nil {
			s.out(fmt.Sprint(err))
			return 1
		}
		return 0
	case "callers":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		return codeindex.Callers(root, args[1], out)
	case "unused":
		return codeindex.Unused(root, out)
	case "entrypoints":
		return codeindex.Entrypoints(root, out)
	case "graph":
		return codeindex.Graph(root, out)
	case "find", "search", "refs", "outline", "impls":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		switch args[0] {
		case "find":
			s.collectSymbols(codeindex.FindTags(root, args[1]))
			return codeindex.Find(root, args[1], out)
		case "search":
			s.collectSymbols(codeindex.SearchTags(root, args[1]))
			return codeindex.Search(root, args[1], out)
		case "refs":
			return codeindex.Refs(root, args[1], out)
		case "impls":
			return codeindex.Impls(root, args[1], out)
		default:
			return codeindex.Outline(root, args[1], out)
		}
	case "rename":
		// rename <symbol> <new> [--at path:line] — --at picks one
		// definition when the name is defined more than once
		at := ""
		var pos []string
		for i := 1; i < len(args); i++ {
			if args[i] == "--at" && i+1 < len(args) {
				at = args[i+1]
				i++
				continue
			}
			pos = append(pos, args[i])
		}
		if len(pos) != 2 {
			return usageErr(s.stderr)
		}
		return codeindex.Rename(root, pos[0], pos[1], at, out)
	case "impact":
		changed, err := gitx.ChangedFiles(root)
		if err != nil {
			s.out(fmt.Sprint(err))
			return 1
		}
		return codeindex.Impact(root, changed, out)
	case "stats":
		return codeindex.Stats(root, out)
	default:
		return usageErr(s.stderr)
	}
}

// backlogCmd dispatches the project layer. Creation subcommands parse
// their flag in the loop style of `index rename --at`; closes route to
// the refusing controllers.
func (s session) backlogCmd(args []string) int {
	root := s.root()
	out := s.out
	// positional args with one optional flag, per subcommand
	flagVal := func(name string, rest []string) (string, []string) {
		val := ""
		var pos []string
		for i := 0; i < len(rest); i++ {
			if rest[i] == name && i+1 < len(rest) {
				val = rest[i+1]
				i++
				continue
			}
			pos = append(pos, rest[i])
		}
		return val, pos
	}
	switch args[0] {
	case "milestone":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		return backlog.Milestone(root, strings.Join(args[1:], " "), out)
	case "epic":
		ms, pos := flagVal("--milestone", args[1:])
		if len(pos) == 0 {
			return usageErr(s.stderr)
		}
		return backlog.Epic(root, strings.Join(pos, " "), ms, out)
	case "story":
		epic, pos := flagVal("--epic", args[1:])
		if len(pos) == 0 {
			return usageErr(s.stderr)
		}
		return backlog.Story(root, strings.Join(pos, " "), epic, out)
	case "bug":
		epic, pos := flagVal("--epic", args[1:])
		severity, pos := flagVal("--severity", pos)
		if len(pos) == 0 {
			return usageErr(s.stderr)
		}
		return backlog.Bug(root, strings.Join(pos, " "), epic, severity, out)
	case "seed":
		ms, pos := flagVal("--milestone", args[1:])
		if len(pos) != 1 {
			return usageErr(s.stderr)
		}
		return backlog.Seed(root, pos[0], ms, out)
	case "list":
		return backlog.List(root, out)
	case "board":
		return backlog.Board(root, out)
	case "scope":
		// Did the change stay where the plans said it would? Report only.
		changed, cerr := gitx.ChangedFiles(root)
		if cerr != nil {
			out("scope NOT checked — the changed files could not be listed (" + cerr.Error() + ")")
			return 0
		}
		return surgical.Check(root, changed, plan.Files(root), out)
	case "stalled":
		// Which carried-over items are carried AND untouched. See
		// internal/stall: the file changing is not the work moving.
		return stall.Check(root, backlog.ItemFiles(root), 3, out)
	case "close":
		if len(args) < 3 {
			return usageErr(s.stderr)
		}
		switch args[1] {
		case "story":
			// several ids share one verification: the gate and the suite
			// judge the tree, not a story
			return backlog.CloseStories(root, args[2:], func() bool {
				return gate.Run(nil, root, io.Discard) == 0
			}, s.suiteCheck(root), out)
		case "epic":
			if len(args) != 3 {
				return usageErr(s.stderr)
			}
			return backlog.CloseEpic(root, args[2], out)
		case "milestone":
			if len(args) != 3 {
				return usageErr(s.stderr)
			}
			return backlog.CloseMilestone(root, args[2], out)
		}
		return usageErr(s.stderr)
	default:
		return usageErr(s.stderr)
	}
}

// sprintCmd dispatches the sprint lifecycle over the backlog.
func (s session) sprintCmd(args []string) int {
	root := s.root()
	out := s.out
	switch args[0] {
	case "open":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		return backlog.SprintOpen(root, strings.Join(args[1:], " "), out)
	case "pull":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		return backlog.SprintPull(root, args[1:], out)
	case "carry":
		if len(args) < 3 {
			return usageErr(s.stderr)
		}
		return backlog.SprintCarry(root, args[1], strings.Join(args[2:], " "), out)
	case "serve":
		return s.serveCmd(args[1:])
	case "status":
		return backlog.SprintStatus(root, out)
	case "close":
		return backlog.SprintClose(root, out)
	default:
		return usageErr(s.stderr)
	}
}

// suiteCheck returns the test-suite verdict closure when the repo opted
// into `[test] policy = "block"`, nil otherwise — closes then behave
// exactly as before the policy existed.
func (s session) suiteCheck(root string) func() (bool, string) {
	if !config.Load(root).TestBlock {
		return nil
	}
	return testrun.Suite(root)
}

// todoCmd dispatches the quality-gated task list. close runs the real gate
// as its final criterion — a task is not done while the tree fails checks.
func (s session) todoCmd(args []string) int {
	root := s.root()
	out := s.out
	switch args[0] {
	case "list":
		tasks, err := todo.List(root)
		if err != nil {
			out(err.Error())
			return 1
		}
		if len(tasks) == 0 {
			s.col.setTasks([]api.Task{})
			out("no tasks — `procoder todo add <title>` starts one")
			return 0
		}
		listed := make([]api.Task, 0, len(tasks))
		for _, t := range tasks {
			out(fmt.Sprintf("  [%s]  %s  %s", t.Status, t.ID, t.Title))
			listed = append(listed, api.Task{ID: t.ID, Title: t.Title, State: t.Status})
		}
		s.col.setTasks(listed)
		return 0
	case "add":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		return todo.Add(root, strings.Join(args[1:], " "), out)
	case "show":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		path, err := todo.File(root, args[1])
		if err != nil {
			out(err.Error())
			return 2
		}
		raw, err := todo.Read(root, path)
		if err != nil {
			out("no task " + args[1] + " — `procoder todo list` shows what exists")
			return 2
		}
		if _, err := s.stdout.Write(raw); err != nil {
			s.out("todo show: the task was not written — " + err.Error())
			return 2
		}
		return 0
	case "close":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		return todo.CloseWith(root, args[1], func() bool {
			return gate.Run(nil, root, io.Discard) == 0
		}, s.suiteCheck(root), out)
	default:
		return usageErr(s.stderr)
	}
}

// planCmd dispatches the plan quality controller.
func (s session) planCmd(args []string) int {
	root := s.root()
	out := s.out
	switch args[0] {
	case "list":
		return plan.List(root, out)
	case "template":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		return plan.PrintTemplate(args[1], out)
	case "check":
		name := ""
		if len(args) > 1 {
			name = args[1]
		}
		return plan.Check(root, name, out)
	default:
		return usageErr(s.stderr)
	}
}

// specCmd dispatches the spec quality controller.
func (s session) specCmd(args []string) int {
	root := s.root()
	out := s.out
	switch args[0] {
	case "list":
		return spec.List(root, out)
	case "template":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		return spec.PrintTemplate(args[1], out)
	case "check":
		name := ""
		if len(args) > 1 {
			name = args[1]
		}
		if s.col == nil {
			return spec.Check(root, name, out)
		}
		// One pass that prints and collects, so the lines and the
		// verdicts cannot disagree and the controller does not run twice.
		code, verdicts := spec.CheckVerdict(root, name, out)
		got := make([]api.SpecVerdict, 0, len(verdicts))
		for _, v := range verdicts {
			got = append(got, api.SpecVerdict{Name: v.Name, Verdict: v.Verdict, Gaps: v.Gaps})
		}
		s.col.setSpecs(got)
		return code
	default:
		return usageErr(s.stderr)
	}
}

// formatCmd prints each file's formatted result — it writes nothing, per
// P-CONTROL. Multiple files are separated by headers so the agent can tell
// which output belongs to which file.
func (s session) formatCmd(files []string) int {
	if clash := collidingOutput(files, s.stdoutFile); clash != "" {
		// Say it and stop. The truncation has already happened — the shell
		// empties the target before the command is exec'd — so nothing can be
		// read and there is no verdict to print. The only thing left worth doing
		// is naming the recovery, instead of printing a plausible banner into the
		// hole and exiting green, which is what the old success path did.
		fmt.Fprintf(s.stderr,
			"procoder format: stdout IS %s, which the shell truncated before this command ran.\n"+
				"Nothing was read and nothing was written. Restore the file (git checkout -- %s, or\n"+
				"your editor's undo), then capture somewhere else and write it yourself:\n"+
				"    procoder format %s > %s.formatted\n",
			clash, clash, clash, clash)
		return 1
	}
	return formatFiles(files, s.stdout, s.stderr)
}

// collidingOutput names the input file stdout points at, if any.
//
// This is the half of the loss an output contract cannot reach: with
// `procoder format f > f` the shell has cut f to zero bytes before the process
// exists, so the command reads an empty file whatever it then prints.
// Detecting it is the value — silent data loss becomes a message that names the
// file and the way back. A pipe, a terminal and /dev/null are never a
// collision; only a regular file can be the same file as an argument.
func collidingOutput(files []string, out *os.File) string {
	if out == nil {
		return ""
	}
	stat, err := out.Stat()
	if err != nil || !stat.Mode().IsRegular() {
		return ""
	}
	for _, f := range files {
		if info, err := os.Stat(f); err == nil && os.SameFile(info, stat) {
			return f
		}
	}
	return ""
}

// formatFiles decides what a caller sees, and the rule took a repository's
// documentation to learn: stdout is the bytes that belong in the file, in
// EVERY verdict.
//
// Capturing this command's output was documented as `procoder format f > f`,
// and there were two distinct ways to lose the file with it. The first is the
// one this function owns: for as long as the three verdicts with no formatted
// text printed a header and nothing after it, a caller that captured the output
// to a temporary path and wrote it back — the correct pattern, and the only one
// that can work — got a banner where a file used to be. It emptied a
// 551-line documentation page in this repository (#120) and three more files
// during the pi integration, twice of them uncommitted and rewritten from
// memory. #120's fix was downstream: an emptied Markdown file became a blocking
// finding, which catches one file type after the fact and leaves the trap set
// for every other one.
//
// So the verdict line moves to stderr, where it belongs — it is for whoever is
// reading a transcript, not for a pipe, and a banner that cannot be redirected
// over a file cannot empty one. What lands on stdout is the tool's output for
// Unformatted and the file's own bytes for the other three, which makes writing
// a captured result back a no-op rather than a deletion.
//
// The second way to lose the file is the redirect itself, and it is refused in
// formatCmd rather than papered over here: pointed at the file being read,
// stdout is not the problem, the empty file is.
//
// More than one file keeps its headers, and keeps them on stdout, because five
// files cannot share one stream without them. A multi-file run is read, never
// redirected, and the header says so on the first line rather than assuming the
// caller remembered which shape is safe.
func formatFiles(files []string, out, notes io.Writer) int {
	code := 0
	labelled := len(files) > 1
	for _, f := range files {
		res := format.Check(f)
		switch res.Verdict {
		case format.Clean:
			fmt.Fprintf(notes, "== %s — already formatted\n", f)
		case format.OutOfScope:
			fmt.Fprintf(notes, "== %s — out of scope: %s\n", f, res.Reason)
		case format.Unchecked:
			fmt.Fprintf(notes, "== %s — NOT checked: %s\n", f, res.Reason)
			code = 1
		case format.Unformatted:
			fmt.Fprintf(notes, "== %s — formatted result (%s), review and write it:\n", f, res.Tool)
		}

		content := res.Formatted
		if res.Verdict != format.Unformatted {
			raw, err := os.ReadFile(f)
			if err != nil {
				// Nothing on stdout for a file that cannot be read. The verdict
				// line above says why, and there is nothing here to destroy: a
				// file that cannot be read cannot be redirected over either.
				continue
			}
			content = raw
		}
		if labelled {
			// The header is what makes a multi-file run readable, and what makes
			// it unsafe to redirect onto any one of these files. Say which.
			fmt.Fprintf(out, "== %s — these bytes belong in this file; do not redirect a multi-file run over one of them\n", f)
		}
		// A non-empty file must never produce an empty payload. Every
		// verdict puts SOMETHING that belongs in the file on stdout — the
		// formatter's output when it is unformatted, the file's own bytes
		// otherwise — so this cannot happen by design, which is exactly
		// why it is worth asserting: the failure this command has
		// actually had is printing nothing over a file somebody was
		// redirecting into (#120, #278), while exiting 0. A backstop that
		// costs one comparison is cheaper than finding out a third time.
		if len(content) == 0 {
			if info, serr := os.Stat(f); serr == nil && info.Size() > 0 {
				fmt.Fprintf(notes,
					"== %s — REFUSING to print nothing for a %d-byte file. This is a bug in procoder;\n"+
						"   the file is untouched. Please report it with this line.\n", f, info.Size())
				code = 1
				continue
			}
		}
		if _, err := out.Write(content); err != nil {
			// A closed stdout (`| head`) is the ordinary case. Say which file did
			// not make it out and leave a non-zero exit behind, because a format
			// run that printed nothing is exactly the shape this command had when it
			// was emptying files, and it must not read as success twice over.
			fmt.Fprintf(notes, "== %s — could not be written out: %v\n", f, err)
			code = 1
			return code
		}
	}
	return code
}

// reviewCmd is the judgment half of the gate: it prints the lenses and the
// scope, and the agent judges. The binary writes nothing, which is what
// makes it safe to run on anything.
//
// Exit codes follow ADR 0003: 0 when every selected lens resolved, 1 when
// one could not — a lens that failed to load is a refusal, and a review
// that did not happen must not exit 0 — and 2 for a name that is not a
// lens, which is a usage error rather than a finding about the code.
func (s session) reviewCmd(args []string) int {
	root := s.root()

	var want []string
	var paths []string
	perspectives := false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--lens" && i+1 < len(args):
			i++
			want = append(want, strings.Split(args[i], ",")...)
		case strings.HasPrefix(args[i], "--lens="):
			want = append(want, strings.Split(strings.TrimPrefix(args[i], "--lens="), ",")...)
		case args[i] == "--perspectives":
			perspectives = true
		case strings.HasPrefix(args[i], "-"):
			fmt.Fprintf(s.stderr, "procoder review: unknown flag %q\n", args[i])
			return 2
		default:
			paths = append(paths, args[i])
		}
	}

	// Perspectives are who is reading; lenses are how. A spec or a plan
	// wants the first — the architectural question is cheapest to answer
	// before there is a diff to answer it against.
	resolve := review.Resolve
	if perspectives {
		resolve = review.ResolvePerspectives
	}
	lenses, problems := resolve(root)
	// The refusal comes before anything is printed. A lens that could not
	// be read must not be discovered halfway down a review the reader has
	// already started acting on.
	if len(problems) > 0 {
		s.printFindings(root, "review", problems, s.out)
		return 1
	}

	if len(want) > 0 {
		selected, unknown := review.Select(lenses, want)
		if len(unknown) > 0 {
			// Named for the mode the caller asked for: under
			// --perspectives these are perspectives, and an error saying
			// "no such lens" contradicts the flag they just passed while
			// listing names that are not lenses either.
			kind := "lens"
			if perspectives {
				kind = "perspective"
			}
			fmt.Fprintf(s.stderr, "procoder review: no such %s: %s — procoder has %s\n",
				kind, strings.Join(unknown, ", "), strings.Join(review.Names(lenses), ", "))
			return 2
		}
		lenses = selected
	}

	if len(paths) == 0 {
		changed, err := gitx.ChangedFiles(root)
		if err != nil {
			fmt.Fprintf(s.stderr, "procoder review: cannot list changed files (%v) — pass paths explicitly\n", err)
			return 2
		}
		paths = changed
	}

	if perspectives {
		review.PrintPerspectives(s.stdout, paths, lenses)
	} else {
		review.Print(s.stdout, paths, lenses)
	}
	return 0
}

// analyzeCmd is the phase before the spec: it prints a document for the
// agent to write, lists what exists, and refuses one nobody filled in.
// The binary writes nothing here either.
func (s session) analyzeCmd(args []string) int {
	root := s.root()
	if len(args) == 0 {
		fmt.Fprintln(s.stderr, "usage: procoder analyze brief <name> | where | list | check [name|all]")
		return 2
	}
	switch args[0] {
	case "brief":
		if len(args) < 2 {
			fmt.Fprintln(s.stderr, "usage: procoder analyze brief <name>")
			return 2
		}
		name := args[1]
		if name != filepath.Base(name) || strings.Contains(name, "..") {
			fmt.Fprintf(s.stderr, "invalid analysis name %q — names are plain file names\n", name)
			return 2
		}
		fmt.Printf("== write this to %s/%s.md and fill it through the interview:\n",
			analysis.Dir, name)
		fmt.Printf(analysis.Template, name, time.Now().UTC().Format("2006-01-02"))
		return 0
	case "list":
		files := analysis.Files(root)
		if len(files) == 0 {
			s.out("no analysis yet — `procoder analyze brief <name>` starts one")
			return 0
		}
		for _, f := range files {
			s.out(strings.TrimSuffix(filepath.Base(f), ".md"))
		}
		return 0
	case "where":
		return analysis.Where(root, s.out)
	case "check":
		name := ""
		if len(args) > 1 {
			name = args[1]
		}
		return analysis.Check(root, name, s.out)
	default:
		fmt.Fprintln(s.stderr, "usage: procoder analyze brief <name> | where | list | check [name|all]")
		return 2
	}
}
