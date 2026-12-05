package main

import (
	"context"
	"strconv"
	"strings"

	"procoder/internal/config"
	"procoder/internal/migrate"
	"procoder/internal/orbit"
	"procoder/internal/store"
)

// migrateFlags is every flag `backlog migrate` takes. The first three pick
// the mode (none is the dry run); the rest name the Orbit target where the
// repository's config does not yet.
var migrateFlags = []string{"--apply", "--verify", "--cleanup", "--org", "--project", "--board", "--sprint-ends"}

// migrateCmd is `procoder backlog migrate` (spec orbit-migration): it moves
// a file backlog into Orbit. The credential comes only from
// PROCODER_ORBIT_TOKEN and goes only to PROCODER_ORBIT_URL; nothing here
// runs from a hook, and --cleanup never commits.
func (s session) migrateCmd(args []string) int {
	mode := ""
	target := map[string]string{}
	sprintEnds := map[string]string{}
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--apply", "--verify", "--cleanup":
			if mode != "" {
				s.out("procoder backlog migrate: " + mode + " and " + a + " are different modes — pass one")
				return 2
			}
			mode = a
		case "--sprint-ends":
			id, date, ok := "", "", i+1 < len(args)
			if ok {
				id, date, ok = strings.Cut(args[i+1], "=")
			}
			if !ok || id == "" {
				s.out("procoder backlog migrate: --sprint-ends takes <sprint-id>=YYYY-MM-DD")
				return 2
			}
			sprintEnds[id] = date
			i++
		case "--org", "--project", "--board":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				s.out("procoder backlog migrate: " + a + " needs a value")
				return 2
			}
			target[strings.TrimPrefix(a, "--")] = args[i+1]
			i++
		default:
			s.out("procoder backlog migrate: " + a + " is not a flag of this command — it takes " + strings.Join(migrateFlags, ", "))
			return 2
		}
	}
	root := s.root()
	cfg := config.Load(root)
	if cfg.BacklogBackend == "orbit" {
		s.out("this repository's backlog is already in Orbit ([backlog] backend = \"orbit\") — migrate moves a file backlog")
		return 1
	}
	// A repository with no orbit_url yet is bound by the environment alone;
	// one that has it must agree (orbit.Bind checks).
	if cfg.OrbitURL == "" {
		cfg.OrbitURL = strings.TrimSpace(s.env.Read(orbit.EnvURL))
	}
	for flag, dst := range map[string]*string{"org": &cfg.OrbitOrg, "project": &cfg.OrbitProject, "board": &cfg.OrbitBoard} {
		if v := target[flag]; v != "" {
			*dst = v
		}
	}
	if mode == "" {
		return s.migrateDryRun(root, cfg, sprintEnds)
	}
	var missing []string
	for _, k := range []struct{ flag, val string }{{"--org", cfg.OrbitOrg}, {"--project", cfg.OrbitProject}, {"--board", cfg.OrbitBoard}} {
		if k.val == "" {
			missing = append(missing, k.flag)
		}
	}
	if len(missing) > 0 {
		s.out("procoder backlog migrate " + mode + " needs the Orbit target: pass " + strings.Join(missing, ", ") + " (or set [backlog] orbit_org, orbit_project, orbit_board)")
		return 2
	}
	conn, ctx, code := s.orbitOpen(cfg)
	if conn == nil {
		return code
	}
	switch mode {
	case "--apply":
		return migrate.Apply(ctx, conn, root, migrate.Options{Repo: store.IdentityFor(root, cfg.ServiceRepo).Key, SprintEnds: sprintEnds}, s.out)
	case "--verify":
		return migrate.Verify(ctx, conn, root, s.out)
	}
	return migrate.Cleanup(ctx, conn, root, s.out)
}

// migrateDryRun prints what --apply would do, and reads the target when it
// can. It sends no write request, and exits 1 on anything that would stop an
// apply, a project holding issues that are not the migration's included.
func (s session) migrateDryRun(root string, cfg config.Config, sprintEnds map[string]string) int {
	inv := migrate.Read(root)
	inv.SprintEnds(sprintEnds)
	if m, err := migrate.LoadMap(root); err == nil {
		inv.Against(m)
	}
	line, bad := s.migrateTarget(root, cfg)
	return migrate.DryRun(inv, line, bad, s.out)
}

// migrateTarget is the Orbit line of the dry run and whether it is a reason
// an apply would refuse.
func (s session) migrateTarget(root string, cfg config.Config) (string, bool) {
	if cfg.OrbitOrg == "" || cfg.OrbitProject == "" || cfg.OrbitBoard == "" {
		return "Orbit: not checked (pass --org, --project and --board to check the target)", false
	}
	conn, err := orbit.Open(context.Background(), cfg, s.env.Read, version, s.out)
	if err != nil {
		return "Orbit: not checked (" + orbit.Redact(err.Error()) + ")", false
	}
	if err := migrate.CheckAPI(conn); err != nil {
		return "Orbit: " + err.Error() + " — --apply refuses", true
	}
	foreign, err := migrate.Foreign(context.Background(), conn, root)
	if err != nil {
		return orbit.Describe(err), false
	}
	if foreign > 0 {
		return "Orbit: " + conn.URL + " project " + conn.ProjectKey + " holds " + strconv.Itoa(foreign) +
			" issue(s) this migration did not create — --apply refuses until the project is empty or its own", true
	}
	return "Orbit: " + conn.URL + " project " + conn.ProjectKey + " reachable; no issue there that this migration did not create", false
}
