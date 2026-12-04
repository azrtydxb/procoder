package migrate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"procoder/internal/config"
)

func (o *orbitFixture) cleanup(r *repo) (int, string) {
	o.out = nil
	code := Cleanup(context.Background(), o.conn, r.root, o.print)
	return code, strings.Join(o.out, "\n")
}

// filesUnder is every file under the migrated directories, on disk.
func filesUnder(t *testing.T, r *repo) []string {
	t.Helper()
	var out []string
	for _, d := range dirs {
		_ = filepath.Walk(filepath.Join(r.root, d.Dir), func(p string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() {
				rel, _ := filepath.Rel(r.root, p)
				out = append(out, filepath.ToSlash(rel))
			}
			return nil
		})
	}
	sort.Strings(out)
	return out
}

func head(r *repo) string { return strings.TrimSpace(r.git("rev-parse", "HEAD")) }

// proved by: removing any guard (an untracked file, a file migrated by no
// run, a dirty tree, a failing verify) — each case then removes files — or
// committing, which the HEAD comparison catches.
func TestMigrateCleanupGuards(t *testing.T) {
	cases := map[string]func(r *repo, o *orbitFixture){
		"an untracked story file": func(r *repo, o *orbitFixture) {
			// It carries a Created: date, so --apply migrated it; git never saw it.
			r.write(".procoder/backlog/stories/st3.md", story("`TestThree`: later", "open", "Created: 2026-08-30\nEpic: e1\nSprint: -", "- [ ] one", ""))
			if code := o.apply(r, nil); code != 0 {
				t.Fatalf("apply: %v", o.out)
			}
			r.commitOnly("2026-08-30", "the map", MapFile)
		},
		"a committed but unmigrated story file": func(r *repo, o *orbitFixture) {
			r.write(".procoder/backlog/stories/st3.md", story("`TestThree`: later", "open", "Created: 2026-08-30\nEpic: e1\nSprint: -", "- [ ] one", ""))
			r.commit("2026-08-30", "a story after the apply")
		},
		"a dirty tree": func(r *repo, o *orbitFixture) {
			r.write("README.md", "uncommitted\n")
		},
		"a failing verify": func(r *repo, o *orbitFixture) {
			o.issueOf("story/st1").Criteria[0].State = "open"
		},
		"a file edited after it was applied": func(r *repo, o *orbitFixture) {
			raw, _ := os.ReadFile(filepath.Join(r.root, ".procoder/backlog/stories/st1.md"))
			r.write(".procoder/backlog/stories/st1.md", strings.Replace(string(raw), "green", "greener", 1))
			r.commit("2026-08-30", "edit")
		},
	}
	// Each guard says which it is, so one guard cannot stand in for another.
	said := map[string]string{
		"an untracked story file":               "untracked files under the migrated directories",
		"a committed but unmigrated story file": "not migrated",
		"a dirty tree":                          "working tree is not clean",
		"a failing verify":                      "criterion 1 state",
		"a file edited after it was applied":    "changed since it was applied",
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			r := fixture(t)
			o := newOrbit(t)
			if name != "an untracked story file" {
				if code := o.apply(r, nil); code != 0 {
					t.Fatalf("apply: %v", o.out)
				}
				r.commit("2026-08-29", "the map")
			}
			setup(r, o)
			beforeFiles, beforeHead := filesUnder(t, r), head(r)
			code, out := o.cleanup(r)
			if code != 1 {
				t.Fatalf("exit %d, want 1:\n%s", code, out)
			}
			if !strings.Contains(out, said[name]) {
				t.Errorf("the refusal does not name its guard (%q):\n%s", said[name], out)
			}
			if !strings.Contains(out, "nothing was removed") && !strings.Contains(out, "Nothing was removed") {
				t.Errorf("the refusal does not say nothing was removed:\n%s", out)
			}
			if after := filesUnder(t, r); strings.Join(after, ",") != strings.Join(beforeFiles, ",") {
				t.Fatalf("files changed under a failed guard:\nbefore %v\nafter  %v", beforeFiles, after)
			}
			if head(r) != beforeHead {
				t.Fatal("a commit was made")
			}
			if staged := strings.TrimSpace(r.git("diff", "--cached", "--name-only")); staged != "" {
				t.Fatalf("something was staged under a failed guard: %s", staged)
			}
			if got := config.Load(r.root).BacklogBackend; got == "orbit" {
				t.Fatal("the config was switched under a failed guard")
			}
		})
	}

	t.Run("all clean", func(t *testing.T) {
		r, o := applied(t)
		migrated := filesUnder(t, r)
		beforeHead := head(r)
		code, out := o.cleanup(r)
		if code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		if head(r) != beforeHead {
			t.Fatal("cleanup committed")
		}
		if left := filesUnder(t, r); len(left) != 0 {
			t.Errorf("files left on disk: %v", left)
		}
		// Staged: the removal of exactly the migrated files, and the config.
		var deleted, other []string
		for _, l := range strings.Split(strings.TrimSpace(r.git("diff", "--cached", "--name-status")), "\n") {
			f := strings.Fields(l)
			if f[0] == "D" {
				deleted = append(deleted, f[1])
			} else {
				other = append(other, l)
			}
		}
		sort.Strings(deleted)
		if strings.Join(deleted, ",") != strings.Join(migrated, ",") {
			t.Errorf("staged deletions %v, want exactly %v", deleted, migrated)
		}
		if len(other) != 1 || !strings.HasSuffix(other[0], ConfigFile) {
			t.Errorf("staged besides the deletions: %v, want only %s", other, ConfigFile)
		}
		cfg := config.Load(r.root)
		if cfg.BacklogBackend != "orbit" || cfg.OrbitProject != "PROC" || cfg.OrbitOrg != "org-1" || cfg.OrbitURL != o.srv.URL || len(cfg.Problems) > 0 {
			t.Errorf("config after cleanup: %+v", cfg)
		}
		if _, err := os.Stat(filepath.Join(r.root, MapFile)); err != nil {
			t.Error("the map must stay")
		}
		if !strings.Contains(out, "git commit") || strings.Contains(out, "Co-Authored") {
			t.Errorf("the output must print the commit command:\n%s", out)
		}
		// The files are recoverable from HEAD.
		r.git("checkout", "HEAD", "--", ".procoder/todo/t1.md")
		if _, err := os.Stat(filepath.Join(r.root, ".procoder/todo/t1.md")); err != nil {
			t.Error("a removed file is not recoverable from HEAD")
		}
	})
}

// proved by: git rm failing on a later chunk without saying what was already
// removed, or without the restore command.
func TestMigrateCleanupGitRmFailsPartway(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the failing git is a POSIX shell script, which Windows does not run as a command")
	}
	r, o := applied(t)
	// An edit staged for one migrated file makes `git rm` refuse it. (The
	// tree is clean for the guards, so stage after they would pass: make the
	// file differ from both index and HEAD by chmod, which git status calls clean.)
	bin := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in *' rm '*) echo 'fatal: simulated failure' >&2; exit 1;; esac\nexec " + gitPath(t) + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	code, out := o.cleanup(r)
	if code != 1 || !strings.Contains(out, "git rm failed") || !strings.Contains(out, "simulated failure") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if left := filesUnder(t, r); len(left) == 0 {
		t.Fatal("files were removed although git rm failed")
	}
}

func gitPath(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not on PATH")
	}
	return p
}

// proved by: appending a second [backlog] table when the header carries a
// comment, or writing orbit_board = "" when no board is set.
func TestSetBacklogConfigCommentAndMissingBoard(t *testing.T) {
	kv := map[string]string{"backend": "orbit", "orbit_url": "https://o.example", "orbit_org": "o", "orbit_project": "P"}
	got := SetBacklogConfig("[backlog] # where the backlog lives\nbackend = \"files\"\n", kv)
	if strings.Count(got, "[backlog]") != 1 || strings.Contains(got, "orbit_board") || !strings.Contains(got, `backend = "orbit"`) {
		t.Fatalf("got:\n%s", got)
	}
	if got := SetBacklogConfig("", kv); strings.Contains(got, "orbit_board") {
		t.Fatalf("an empty board was written:\n%s", got)
	}
}

func TestSetBacklogConfig(t *testing.T) {
	kv := map[string]string{"backend": "orbit", "orbit_url": "https://o.example", "orbit_org": "o", "orbit_project": "P", "orbit_board": "b"}
	for name, c := range map[string]struct{ in, want string }{
		"no file":             {"", "[backlog]\nbackend = \"orbit\"\norbit_url = \"https://o.example\"\norbit_org = \"o\"\norbit_project = \"P\"\norbit_board = \"b\"\n"},
		"other sections kept": {"[test]\npolicy = \"block\"\n", "[test]\npolicy = \"block\"\n\n[backlog]\nbackend = \"orbit\"\norbit_url = \"https://o.example\"\norbit_org = \"o\"\norbit_project = \"P\"\norbit_board = \"b\"\n"},
		"an existing backlog section is edited in place": {"[backlog]\nbackend = \"files\"\n\n[test]\npolicy = \"block\"\n",
			"[backlog]\nbackend = \"orbit\"\norbit_url = \"https://o.example\"\norbit_org = \"o\"\norbit_project = \"P\"\norbit_board = \"b\"\n\n[test]\npolicy = \"block\"\n"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := SetBacklogConfig(c.in, kv); got != c.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, c.want)
			}
		})
	}
}
