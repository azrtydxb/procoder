package main

import (
	"context"
	"strings"

	"procoder/internal/adr"
	"procoder/internal/backlog"
	"procoder/internal/config"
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
	// Templates need no connection: they print a draft for the agent to
	// fill and push, and must work while Orbit is down.
	if code, ok := s.orbitTemplate(root, group, args); ok {
		return code, true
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
		return orbitcmd.Push(ctx, root, conn, args[1], s.out), true
	}
	s.out("`procoder " + group + " " + args[0] + "` is not available in Orbit mode yet")
	return 2, true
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
