package migrate

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"procoder/internal/config"
	"procoder/internal/orbit"
	"procoder/internal/store"
)

// ConfigFile is the file --cleanup writes the Orbit keys into.
const ConfigFile = ".procoder/config.toml"

// gitOut runs git in root and returns its combined output.
func gitOut(root string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"--literal-pathspecs", "-C", root}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Cleanup removes the migrated files and switches the repository to Orbit
// mode, staging all of it and committing none of it (spec orbit-migration
// [S-6]). Every guard runs before the first file is touched: a clean verify,
// a clean tree, every artifact file tracked. A file is removed only by
// `git rm`, so it is recoverable from HEAD until the user commits.
func Cleanup(ctx context.Context, conn *orbit.Conn, root string, out func(string)) int {
	var vlines []string
	if code := Verify(ctx, conn, root, func(l string) { vlines = append(vlines, l) }); code != 0 {
		out("--cleanup runs --verify first, and it is not clean — nothing was removed:")
		for _, l := range vlines {
			out(l)
		}
		return 1
	}
	inv := Read(root)
	args := []string{"ls-files", "--others", "--"}
	for _, d := range dirs {
		args = append(args, d.Dir)
	}
	if others, err := gitOut(root, args...); err != nil {
		out("cannot list untracked files: " + strings.TrimSpace(others) + " — nothing was removed")
		return 1
	} else if strings.TrimSpace(others) != "" {
		out("untracked files under the migrated directories — git rm cannot restore them, so they are never removed. Nothing was removed:")
		for _, l := range strings.Split(strings.TrimSpace(others), "\n") {
			out("  " + l)
		}
		return 1
	}
	if status, err := gitOut(root, "status", "--porcelain", "--untracked-files=all"); err != nil {
		out("cannot read the git status: " + strings.TrimSpace(status) + " — nothing was removed")
		return 1
	} else if strings.TrimSpace(status) != "" {
		out("the working tree is not clean — commit or stash it (including " + MapFile + ", which --apply wrote) and run --cleanup again. Nothing was removed:")
		for _, l := range strings.Split(strings.TrimSpace(status), "\n") {
			out("  " + l)
		}
		return 1
	}
	for _, f := range inv.Files {
		if _, err := gitOut(root, "ls-files", "--error-unmatch", "--", f); err != nil {
			out(f + " is not tracked by git — nothing was removed")
			return 1
		}
	}
	cfg := config.Load(root)
	problemsBefore := len(cfg.Problems)
	if cfg.BacklogBackend == "orbit" {
		out("[backlog] backend is already orbit — nothing to clean up")
		return 1
	}
	text, err := store.ReadFile(root, ConfigFile)
	if err != nil && !os.IsNotExist(err) {
		out("cannot read " + ConfigFile + ": " + err.Error() + " — nothing was removed")
		return 1
	}
	next := SetBacklogConfig(string(text), map[string]string{
		"backend": "orbit", "orbit_url": conn.URL, "orbit_org": conn.Org,
		"orbit_project": conn.ProjectKey, "orbit_board": conn.BoardID})

	removed := 0
	for i := 0; i < len(inv.Files); i += 100 {
		chunk := inv.Files[i:min(i+100, len(inv.Files))]
		if msg, err := gitOut(root, append([]string{"rm", "-q", "--"}, chunk...)...); err != nil {
			out(fmt.Sprintf("git rm failed after %d of %d files: %s", removed, len(inv.Files), strings.TrimSpace(msg)))
			if removed > 0 {
				out("restore what was removed with: git checkout HEAD -- " + strings.Join(dirPaths(), " "))
			}
			return 1
		}
		removed += len(chunk)
	}
	if err := store.WriteFile(root, ConfigFile, []byte(next), 0o644); err != nil {
		out("the files are removed but " + ConfigFile + " was not written: " + err.Error())
		out("restore them with: git checkout HEAD -- " + strings.Join(dirPaths(), " "))
		return 1
	}
	if msg, err := gitOut(root, "add", "--", ConfigFile); err != nil {
		out("could not stage " + ConfigFile + ": " + strings.TrimSpace(msg))
		return 1
	}
	if p := config.Load(root).Problems; len(p) > problemsBefore {
		out("the config written is not valid — " + p[0].String() + "; restore with: git checkout HEAD -- " + ConfigFile + " " + strings.Join(dirPaths(), " "))
		return 1
	}
	out(fmt.Sprintf("staged the removal of %d files and %s, and committed nothing. Review with `git status`, then:", removed, ConfigFile))
	out("  git commit -m \"chore(backlog): move the backlog to Orbit\"")
	out("undo before committing: git reset HEAD -- . && git checkout -- .")
	out(MapFile + " stays: an old procoder ID still resolves through it")
	return 0
}

func dirPaths() []string {
	var p []string
	for _, d := range dirs {
		p = append(p, d.Dir)
	}
	return p
}

// backlogHeader is the [backlog] table header, with or without a comment.
var backlogHeader = regexp.MustCompile(`^\[backlog\]\s*(#.*)?$`)

// SetBacklogConfig sets keys in the [backlog] section of a config file,
// replacing a key that is there and adding the section when it is not.
func SetBacklogConfig(text string, kv map[string]string) string {
	order := []string{"backend", "orbit_url", "orbit_org", "orbit_project", "orbit_board"}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if text == "" {
		lines = nil
	}
	start, end := -1, len(lines)
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if backlogHeader.MatchString(t) {
			start = i
			continue
		}
		if start >= 0 && i > start && strings.HasPrefix(t, "[") {
			end = i
			break
		}
	}
	line := func(k string) string { return fmt.Sprintf("%s = %q", k, kv[k]) }
	if start < 0 {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, "[backlog]")
		for _, k := range order {
			if kv[k] != "" {
				lines = append(lines, line(k))
			}
		}
		return strings.Join(lines, "\n") + "\n"
	}
	seen := map[string]bool{}
	for i := start + 1; i < end; i++ {
		k, _, ok := strings.Cut(strings.TrimSpace(lines[i]), "=")
		if k = strings.TrimSpace(k); ok && kv[k] != "" && !strings.HasPrefix(k, "#") {
			lines[i] = line(k)
			seen[k] = true
		}
	}
	var add []string
	for _, k := range order {
		if !seen[k] && kv[k] != "" {
			add = append(add, line(k))
		}
	}
	// New keys go after the section's last line, ahead of its trailing blanks.
	at := end
	for at > start+1 && strings.TrimSpace(lines[at-1]) == "" {
		at--
	}
	out := append(append(append([]string{}, lines[:at]...), add...), lines[at:]...)
	return strings.Join(out, "\n") + "\n"
}
