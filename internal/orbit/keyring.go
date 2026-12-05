package orbit

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"procoder/internal/config"
)

// KeyringService is the service name every stored Orbit credential is kept
// under in the operating system's keychain. The account is the binding
// (Account), so one machine holds one credential per Orbit project.
const KeyringService = "procoder-orbit"

// keyringTimeout bounds a keychain read: a locked keychain may wait on a
// person, and a command must not hang on it.
const keyringTimeout = 5 * time.Second

// Keyring reads the credential stored for an account. It answers "" with a
// nil error when nothing is stored, or when this platform has no keychain
// procoder reads. Tests replace it; nothing else should.
var Keyring = osKeyring

// Account is the keychain account a repository's credential is stored
// under: the normalised orbit_url, the organization and the project key.
// It comes from the same orbit_url the token is sent to, so a credential is
// only ever read for the Orbit it was stored for — an edit to orbit_url
// finds nothing stored rather than another host's token.
func Account(cfg config.Config) (string, error) {
	origin, err := config.OrbitOrigin(cfg.OrbitURL)
	if err != nil {
		return "", fmt.Errorf("[backlog] orbit_url: %v", err)
	}
	for key, v := range map[string]string{"orbit_org": cfg.OrbitOrg, "orbit_project": cfg.OrbitProject} {
		if v == "" {
			return "", fmt.Errorf("[backlog] %s must be set", key)
		}
		// The account's last two segments are the org and the project, and
		// everything before them is the origin. A '/' in either would let two
		// bindings share one account — one repository reading another's
		// credential — so neither may hold one, nor anything unprintable.
		if strings.ContainsFunc(v, func(r rune) bool { return r == '/' || r <= ' ' || r == 0x7f }) {
			return "", fmt.Errorf("[backlog] %s %q may not hold '/', a space or a control character", key, v)
		}
	}
	return origin + "/" + cfg.OrbitOrg + "/" + strings.ToUpper(cfg.OrbitProject), nil
}

// osKeyring reads the macOS keychain through security(1) and the Secret
// Service through secret-tool(1) on Linux. Both are invoked with fixed
// arguments; the account is an argument, never a shell string.
func osKeyring(account string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), keyringTimeout)
	defer cancel()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", KeyringService, "-a", account, "-w")
	case "linux":
		path, err := exec.LookPath("secret-tool")
		if err != nil {
			return "", nil
		}
		cmd = exec.CommandContext(ctx, path, "lookup", "service", KeyringService, "account", account)
	default:
		return "", nil
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second // a child holding the pipe can't outlast the timeout
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", errors.New("the keychain did not answer within 5s — is it locked?")
	}
	code := 0
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		code = exit.ExitCode()
	} else if err != nil {
		return "", fmt.Errorf("reading the keychain failed: %v", err)
	}
	return keyringAnswer(runtime.GOOS, code, string(out), stderr.Len() > 0)
}

// keyringAnswer reads a keychain tool's exit. security exits 44 for an item
// that isn't there. secret-tool exits 1 and prints nothing at all; when it
// says something on stderr (no session bus, a locked collection) that is a
// failure to report, not an empty keychain. stderr's text is never
// repeated: it is the tool's, and it is not needed to say what failed.
func keyringAnswer(goos string, code int, stdout string, stderred bool) (string, error) {
	switch {
	case code == 0:
		return strings.TrimSpace(stdout), nil
	case goos == "darwin" && code == 44:
		return "", nil
	case goos == "linux" && code == 1 && strings.TrimSpace(stdout) == "" && !stderred:
		return "", nil
	}
	return "", fmt.Errorf("reading the keychain failed (exit %d)", code)
}

// StoreCommand is the command a person runs to store this repository's
// credential, or "" where procoder reads no keychain. procoder prints it
// and never runs it: the token is typed at the prompt it opens, so it
// reaches neither procoder, the shell history nor the process list.
func StoreCommand(account string) string {
	switch runtime.GOOS {
	case "darwin":
		return "security add-generic-password -U -s " + KeyringService + " -a " + shellQuote(account) + " -w"
	case "linux":
		return "secret-tool store --label=" + shellQuote("procoder Orbit "+account) +
			" service " + KeyringService + " account " + shellQuote(account)
	}
	return ""
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
