package gitx

import (
	"errors"
	"strings"
)

var errInvalidRev = errors.New("not a commit in this repository")

// Remotes maps remote name to URL, as git reports them.
//
// One git call rather than `git remote` followed by a get-url each: this
// runs on the identity path, which the daemon will ask for on every repo
// it serves.
//
// A directory that is not a repository, or one with no remotes, returns an
// empty map and never an error. Absence is the answer at that rung of the
// identity ladder, not a fault — treating it as one would make a fresh
// `git init` look broken.
func Remotes(root string) map[string]string {
	out, err := git(root, "config", "--get-regexp", `^remote\..*\.url$`)
	if err != nil || out == "" {
		return map[string]string{}
	}

	remotes := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		key, url, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok || url == "" {
			continue
		}
		// remote.<name>.url, and <name> may itself contain dots — so the
		// name is everything between the FIRST and the LAST dot, never the
		// second field of a split.
		name := strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".url")
		if name == "" || name == key {
			continue
		}
		remotes[name] = url
	}
	return remotes
}

// ResolveCommit is the full hash of rev when it names a commit in root's
// repository, or an error. Evidence that cites a commit must cite one that
// exists, not a string that looks like a hash.
func ResolveCommit(root, rev string) (string, error) {
	if rev == "" || strings.HasPrefix(rev, "-") {
		return "", errInvalidRev
	}
	out, err := git(root, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil || out == "" {
		return "", errInvalidRev
	}
	return strings.TrimSpace(out), nil
}

// HTTPSRepo is a remote URL as the https address of the repository: an
// scp-like or ssh URL becomes https, userinfo and a trailing .git are
// dropped. "" when the remote is a local path or not a URL at all.
func HTTPSRepo(remote string) string {
	r := strings.TrimSpace(remote)
	switch {
	case strings.HasPrefix(r, "https://"):
		r = strings.TrimPrefix(r, "https://")
		if at := strings.Index(r, "@"); at >= 0 && at < strings.Index(r+"/", "/") {
			r = r[at+1:]
		}
	case strings.HasPrefix(r, "ssh://"):
		r = strings.TrimPrefix(r, "ssh://")
		if at := strings.Index(r, "@"); at >= 0 && at < strings.Index(r+"/", "/") {
			r = r[at+1:]
		}
		host, path, ok := strings.Cut(r, "/")
		if !ok {
			return ""
		}
		if h, _, ok := strings.Cut(host, ":"); ok {
			host = h // an ssh port is not the web port
		}
		r = host + "/" + path
	case strings.Contains(r, "@") && strings.Contains(r, ":") && !strings.Contains(r, "://"):
		r = r[strings.Index(r, "@")+1:]
		r = strings.Replace(r, ":", "/", 1)
	default:
		return ""
	}
	r = strings.TrimSuffix(strings.TrimSuffix(r, "/"), ".git")
	if !strings.Contains(r, "/") {
		return ""
	}
	return "https://" + r
}
