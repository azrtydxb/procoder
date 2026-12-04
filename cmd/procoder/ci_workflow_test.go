package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The release job built 3.10.1 with the runner's preinstalled Go after
// go.mod moved to 1.27, and GOTOOLCHAIN=local (rightly) refused to fetch
// another: the tag ran green everywhere except the one job that publishes.
// That job runs only on a tag, so no pull request could have shown it.
//
// proved by: deleting the setup-go step from the release job — this test
// names the job.
func TestEveryJobThatRunsGoInstallsTheGoModToolchain(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRootForTest(t), ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	jobs := splitJobs(string(raw))
	if len(jobs) == 0 {
		t.Fatal("no jobs found in ci.yml — this guard checks nothing")
	}
	runsGo := regexp.MustCompile(`\bgo (build|test|vet|run|install|generate)\b|build-dist\.sh`)
	checked := 0
	for name, body := range jobs {
		if !runsGo.MatchString(body) {
			continue
		}
		checked++
		if !strings.Contains(body, "actions/setup-go@") || !strings.Contains(body, "go-version-file: go.mod") {
			t.Errorf("job %q runs Go but does not install the toolchain go.mod names (actions/setup-go with go-version-file: go.mod)", name)
		}
	}
	if checked == 0 {
		t.Fatal("no job runs Go — the pattern is wrong, and this guard checks nothing")
	}
}

// splitJobs maps each job id under `jobs:` to its text.
func splitJobs(workflow string) map[string]string {
	out := map[string]string{}
	in, name := false, ""
	var b strings.Builder
	flush := func() {
		if name != "" {
			out[name] = b.String()
		}
		b.Reset()
	}
	jobID := regexp.MustCompile(`^  ([A-Za-z0-9_-]+):\s*$`)
	for _, line := range strings.Split(workflow, "\n") {
		if line == "jobs:" {
			in = true
			continue
		}
		if !in {
			continue
		}
		if m := jobID.FindStringSubmatch(line); m != nil {
			flush()
			name = m[1]
			continue
		}
		if line != "" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "#") {
			break
		}
		b.WriteString(line + "\n")
	}
	flush()
	return out
}
