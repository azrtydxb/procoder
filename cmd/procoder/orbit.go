package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"procoder/internal/ask"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"procoder/internal/adr"
	"procoder/internal/backlog"
	"procoder/internal/config"
	"procoder/internal/gate"
	"procoder/internal/migrate"
	"procoder/internal/orbit"
	"procoder/internal/orbitcmd"
	"procoder/internal/plan"
	"procoder/internal/spec"
	"procoder/internal/todo"
)

// orbitRoute answers a planning command in Orbit mode (spec orbit-backend)
// and reports whether it did. In file mode it does nothing and the caller
// runs the file-mode command unchanged — the two modes share a command
// line, never an implementation detail.
func (s session) orbitRoute(group string, args []string) (int, bool) {
	root := s.root()
	cfg := config.Load(root)
	if cfg.BacklogBackend != "orbit" {
		if group == "backlog" && len(args) > 0 && (args[0] == "push" || args[0] == "criterion") {
			s.out("`procoder backlog " + args[0] + "` is Orbit mode only — this repository's backlog is files ([backlog] backend)")
			return 2, true
		}
		return 0, false
	}
	if len(args) == 0 {
		return usageErr(s.stderr), true
	}
	if group == "sprint" && args[0] == "serve" {
		return 0, false // the sprint server is not the backlog
	}
	// Templates need no connection: they print a draft for the agent to
	// fill and push, and must work while Orbit is down.
	if code, ok := s.orbitTemplate(root, group, args); ok {
		return code, true
	}
	if group == "backlog" && args[0] == "stalled" {
		return orbitcmd.Stalled(s.out), true
	}
	args, ok := s.orbitOldIDs(root, group, args)
	if !ok {
		return 2, true
	}
	conn, ctx, code := s.orbitOpen(cfg)
	if conn == nil {
		return code, true
	}
	switch group + " " + args[0] {
	case "backlog push":
		if len(args) != 2 {
			return usageErr(s.stderr), true
		}
		return orbitcmd.Push(ctx, root, conn, resolveDraft(s.cwd, root, args[1]), s.out), true
	case "backlog list":
		return orbitcmd.List(ctx, conn, s.out), true
	case "backlog board":
		return orbitcmd.Board(ctx, conn, s.out), true
	case "backlog criterion":
		return s.orbitCriterion(ctx, root, conn, args[1:]), true
	case "backlog close", "todo close":
		return s.orbitClose(ctx, root, conn, group, args[1:]), true
	case "sprint open", "sprint pull", "sprint carry", "sprint status", "sprint close":
		sp := &orbitcmd.Sprints{Ctx: ctx, Conn: conn, Out: s.out, RetroOff: cfg.SprintRetroOff}
		return s.orbitSprint(sp, args), true
	case "backlog seed":
		// The spec is named by its Orbit title, which usually has spaces
		// ("Spec: Multi-Marketplace Strategy"): the words are the title, as
		// they are for every other Orbit-mode create.
		ms, pos := flagIn(args[1:], "--milestone")
		if pos == "" {
			return usageErr(s.stderr), true
		}
		return orbitcmd.Seed(ctx, conn, root, pos, ms, s.out), true
	case "spec list", "plan list":
		return orbitcmd.DocList(ctx, conn, group, s.out), true
	case "spec check", "plan check":
		name := ""
		if len(args) > 1 {
			name = args[1]
		}
		return orbitcmd.DocCheck(ctx, conn, root, group, name, s.out), true
	case "adr list":
		return orbitcmd.ADRList(ctx, conn, s.out), true
	case "adr check":
		return orbitcmd.ADRCheck(ctx, conn, s.out), true
	case "todo list":
		return orbitcmd.TodoList(ctx, conn, s.out), true
	case "todo show":
		if len(args) != 2 {
			return usageErr(s.stderr), true
		}
		return orbitcmd.Show(ctx, conn, args[1], s.out), true
	}
	s.out("`procoder " + group + " " + args[0] + "` is not available in Orbit mode yet")
	return 2, true
}

// orbitLogin prints the command that stores this repository's Orbit
// credential where Bind reads it when PROCODER_ORBIT_TOKEN is unset (#370).
// It never runs it, and never sees the token: the person types it at the
// keychain's own prompt.
func (s session) orbitLogin() int {
	cfg := config.Load(s.root())
	if cfg.BacklogBackend != "orbit" {
		s.out("this repository's backlog is files ([backlog] backend) — there is no Orbit credential to store")
		return 2
	}
	account, err := orbit.Account(cfg)
	if err != nil {
		s.out(err.Error())
		return 1
	}
	cmd := orbit.StoreCommand(account)
	if cmd == "" {
		s.out("procoder reads no keychain on this platform — set " + orbit.EnvToken + " and " + orbit.EnvURL + " instead")
		return 1
	}
	s.out("Store this repository's Orbit agent credential (" + account + ") — run it yourself and paste the token at its prompt:")
	s.out("  " + cmd)
	s.out("Commands here then read it whenever " + orbit.EnvToken + " is unset. The token goes only to " + cfg.OrbitURL + ".")
	return 0
}

// orbitOpen opens the bound, version-checked connection, or prints why it
// could not and returns nil with the exit code.
func (s session) orbitOpen(cfg config.Config) (*orbit.Conn, context.Context, int) {
	ctx := context.Background()
	conn, err := orbit.Open(ctx, cfg, s.env.Read, version, s.out)
	if err != nil {
		s.out(orbit.Redact(err.Error()))
		return nil, ctx, 1
	}
	return conn, ctx, 0
}

// orbitTemplate prints the Orbit-mode draft for a create command: the
// file-mode template with a Kind: header, told to go to a draft file and
// `backlog push` rather than into .procoder/.
func (s session) orbitTemplate(root, group string, args []string) (int, bool) {
	title := strings.Join(args[1:], " ")
	var kind string
	var print func(out func(string)) int
	switch group + " " + args[0] {
	case "backlog milestone":
		kind = orbitcmd.KindMilestone
		print = func(out func(string)) int { return backlog.Milestone(root, title, out) }
	case "backlog epic":
		kind = orbitcmd.KindEpic
		ms, t := flagIn(args[1:], "--milestone")
		print = func(out func(string)) int { return backlog.Epic(root, t, ms, out) }
	case "backlog story":
		kind = orbitcmd.KindStory
		epic, t := flagIn(args[1:], "--epic")
		print = func(out func(string)) int { return backlog.Story(root, t, epic, out) }
	case "backlog bug":
		kind = orbitcmd.KindBug
		epic, rest := flagIn(args[1:], "--epic")
		sev, t := flagIn(strings.Fields(rest), "--severity")
		print = func(out func(string)) int { return backlog.Bug(root, t, epic, sev, out) }
	case "todo add":
		kind = orbitcmd.KindTodo
		print = func(out func(string)) int { return todo.Add(root, title, out) }
	case "adr new":
		kind = orbitcmd.KindADR
		print = func(out func(string)) int {
			out(adr.OrbitTemplate(title))
			return 0
		}
	case "spec template":
		kind = orbitcmd.KindSpec
		print = func(out func(string)) int { return spec.PrintTemplate(title, out) }
	case "plan template":
		kind = orbitcmd.KindPlan
		print = func(out func(string)) int { return plan.PrintTemplate(title, out) }
	default:
		return 0, false
	}
	var lines []string
	code := print(func(l string) { lines = append(lines, l) })
	if code != 0 {
		for _, l := range lines {
			s.out(l)
		}
		return code, true
	}
	// The file-mode printers lead with "== write this to <path>:". In
	// Orbit mode there is no path under .procoder/ to write to.
	if len(lines) > 0 && strings.HasPrefix(lines[0], "== ") {
		lines = lines[1:]
	}
	body := orbitcmd.Template(kind, strings.Join(lines, "\n"))
	if kind == orbitcmd.KindMilestone {
		body = strings.Replace(body, "Kind: milestone\n", "Kind: milestone\nTarget:\n", 1)
	}
	s.out("== write this to a draft file (anywhere), fill it, then `procoder backlog push <file>`:")
	s.out(body)
	return 0, true
}

// flagIn is the value of name in fields and the fields without it.
func flagIn(fields []string, name string) (string, string) {
	val, rest := "", []string{}
	for i := 0; i < len(fields); i++ {
		if fields[i] == name && i+1 < len(fields) {
			val = fields[i+1]
			i++
			continue
		}
		rest = append(rest, fields[i])
	}
	return val, strings.Join(rest, " ")
}

// orbitCriterion parses `backlog criterion <KEY> [<n> <state> [--commit
// <sha>] [--url <url>] [--note <text>] ...]`.
func (s session) orbitCriterion(ctx context.Context, root string, conn *orbit.Conn, args []string) int {
	if len(args) == 0 {
		return usageErr(s.stderr)
	}
	key := args[0]
	if len(args) == 1 {
		return orbitcmd.Criterion(ctx, conn, root, key, 0, "", nil, s.out)
	}
	if len(args) < 3 {
		return usageErr(s.stderr)
	}
	n, err := strconv.Atoi(args[1])
	if err != nil || n < 1 {
		s.out("criterion number " + args[1] + " — a position from `procoder backlog criterion " + key + "`")
		return 2
	}
	var ev []orbitcmd.Evidence
	rest := args[3:]
	for i := 0; i < len(rest); i++ {
		kind := strings.TrimPrefix(rest[i], "--")
		if (kind != "commit" && kind != "url" && kind != "note") || !strings.HasPrefix(rest[i], "--") || i+1 >= len(rest) {
			s.out("unexpected " + rest[i] + " — evidence is --commit <sha>, --url <https url> or --note <text>")
			return 2
		}
		ev = append(ev, orbitcmd.Evidence{Kind: kind, Value: rest[i+1]})
		i++
	}
	return orbitcmd.Criterion(ctx, conn, root, key, n, args[2], ev, s.out)
}

// orbitClose is `backlog close story|epic|milestone <id>...` and `todo close
// <KEY>` in Orbit mode. Story and todo closes share one controller: in
// Orbit both are issues judged by their criteria and evidence.
func (s session) orbitClose(ctx context.Context, root string, conn *orbit.Conn, group string, args []string) int {
	closer := func(keys []string) int {
		cl := &orbitcmd.Closer{Ctx: ctx, Conn: conn, Root: root, Out: s.out,
			GateClean: func() bool { return gate.Run(nil, root, io.Discard) == 0 },
			Suite:     s.suiteCheck(root)}
		return cl.CloseStories(keys)
	}
	if group == "todo" {
		if len(args) != 1 {
			return usageErr(s.stderr)
		}
		return closer(args)
	}
	if len(args) < 2 {
		return usageErr(s.stderr)
	}
	switch args[0] {
	case "story":
		return closer(args[1:])
	case "epic":
		if len(args) != 2 {
			return usageErr(s.stderr)
		}
		return orbitcmd.CloseEpic(ctx, conn, args[1], s.out)
	case "milestone":
		if len(args) != 2 {
			return usageErr(s.stderr)
		}
		return orbitcmd.CloseMilestone(ctx, conn, args[1], s.out)
	}
	return usageErr(s.stderr)
}

func (s session) orbitSprint(sp *orbitcmd.Sprints, args []string) int {
	switch args[0] {
	case "open":
		// `open <goal words> --ends D [KEY...]`: what follows the date is
		// the stories the sprint commits to, so a goal word that happens to
		// look like a key stays in the goal.
		rest, keys := args[1:], []string(nil)
		for i := 0; i+1 < len(rest); i++ {
			if rest[i] == "--ends" {
				keys = rest[i+2:]
				rest = rest[:i+2]
				break
			}
		}
		for _, k := range keys {
			if !issueKey.MatchString(k) {
				fmt.Fprintf(s.stderr, "sprint open: %q after --ends is not an issue key — the goal goes before --ends, the stories after it\n", k)
				return 2
			}
		}
		ends, goal := flagIn(rest, "--ends")
		return sp.Open(goal, ends, keys...)
	case "pull":
		if len(args) < 2 {
			return usageErr(s.stderr)
		}
		return sp.Pull(args[1:])
	case "carry":
		if len(args) < 3 {
			return usageErr(s.stderr)
		}
		return sp.Carry(args[1], strings.Join(args[2:], " "))
	case "status":
		return sp.Status()
	}
	return sp.Close()
}

// orbitOldIDs rewrites the procoder IDs a command was given to what
// .procoder/orbit-map.json records for them (spec orbit-migration [S-7]):
// a story, todo or epic's file name becomes its Orbit key, and a spec or plan
// name its document ID. A name the map does not know is left alone — it may
// already be a key — and a pending item has no identity to resolve to. A name
// that is both a story and a todo is ambiguous and refused, naming both.
// It reports false when it refused.
func (s session) orbitOldIDs(root, group string, args []string) ([]string, bool) {
	kinds := map[int][]string{} // argument position → kinds to try
	rest := func(from int, kind string) {
		for i := from; i < len(args); i++ {
			kinds[i] = []string{kind}
		}
	}
	switch group + " " + args[0] {
	case "backlog close":
		if len(args) >= 3 {
			rest(2, args[1])
		}
	case "todo close", "todo show":
		rest(1, migrate.KTodo)
	case "backlog criterion":
		if len(args) >= 2 {
			kinds[1] = []string{migrate.KStory, migrate.KTodo}
		}
	case "sprint pull":
		rest(1, migrate.KStory)
	case "sprint carry":
		if len(args) >= 2 {
			kinds[1] = []string{migrate.KStory}
		}
	case "spec check", "backlog seed":
		if len(args) >= 2 {
			kinds[1] = []string{migrate.KSpec}
		}
	case "plan check":
		if len(args) >= 2 {
			kinds[1] = []string{migrate.KPlan}
		}
	default:
		return args, true
	}
	out := append([]string(nil), args...)
	for i, ks := range kinds {
		if i >= len(out) {
			continue
		}
		var hits []string
		var found string
		for _, k := range ks {
			if key, ok := migrate.Resolve(root, k, out[i]); ok {
				hits = append(hits, k+"/"+out[i]+" is "+key)
				found = key
			}
		}
		switch {
		case len(hits) > 1:
			s.out(out[i] + " is ambiguous in " + migrate.MapFile + ": " + strings.Join(hits, " and ") + " — pass the Orbit key")
			return args, false
		case len(hits) == 1:
			s.out(out[i] + " is " + found + " in Orbit (from " + migrate.MapFile + ")")
			out[i] = found
		}
	}
	return out, true
}

// resolveDraft is where `backlog push` reads a draft from. An absolute
// path is the author's choice. A relative one is the caller's first — the
// directory the command runs in, as any path a person types — and the
// repository's when nothing is there, so `backlog push .procoder/x.md`
// still finds the file from a subdirectory. A draft found in neither
// keeps the caller's reading, which is the path the refusal then names.
func resolveDraft(cwd, root, arg string) string {
	if filepath.IsAbs(arg) {
		return arg
	}
	here := filepath.Join(cwd, arg)
	if _, err := os.Stat(here); err == nil {
		return here
	}
	fromRoot := filepath.Join(root, arg)
	if _, err := os.Stat(fromRoot); err == nil {
		return fromRoot
	}
	return here
}

// issueKey is an Orbit issue reference as Orbit accepts one (its MCP
// schema's pattern): a key — project key, dash, number — or an issue ID.
var issueKey = regexp.MustCompile(`^([A-Z][A-Z0-9]{1,9}-[1-9][0-9]*|[0-9a-fA-F-]{36})$`)

// orbitSpecQuestions is the open questions of the spec documents an
// Orbit-mode repository keeps in Orbit, for `procoder ask`. Outside Orbit
// mode it is nothing. When Orbit cannot be read it says so and asks the
// rest: the other domains' questions do not wait on the network, and a
// silent gap would read as "nothing to decide".
func (s session) orbitSpecQuestions(root string) ask.Extra {
	cfg := config.Load(root)
	if cfg.BacklogBackend != "orbit" {
		return ask.Extra{}
	}
	const what = "the spec documents in Orbit"
	unread := ask.Extra{Unread: what, Keep: "[spec] "}
	conn, ctx, _ := s.orbitOpen(cfg)
	if conn == nil {
		s.out(what + " were NOT read — their open questions are not in this round")
		return unread
	}
	byName, err := orbitcmd.SpecQuestions(ctx, conn)
	if err != nil {
		s.out(what + " were NOT read (" + orbit.Describe(err) + ") — their open questions are not in this round")
		return unread
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	sort.Strings(names)
	var qs []ask.Question
	for _, name := range names {
		for _, t := range byName[name] {
			qs = append(qs, ask.Question{Source: "spec", Origin: name, Text: t})
		}
	}
	return ask.Extra{Questions: qs}
}
