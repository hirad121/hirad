package env

import (
	"strings"
	"time"

	"github.com/hirad121/hirad/internal/check"
)

// Git is what git says about identity and line endings for the current folder.
// Values come from fixed read-only git commands; the email address is never kept.
type Git struct {
	Status           string   `json:"status"` // ok, not_checked, broken, timed_out
	Detail           string   `json:"detail"`
	InRepo           *bool    `json:"in_repo"`           // null when unknown (dubious ownership)
	DubiousOwnership bool     `json:"dubious_ownership"` // git refuses the folder; repo-level config is ignored
	Identity         Identity `json:"identity"`
	IdentityEnv      []string `json:"identity_env"` // names of GIT_AUTHOR_* / GIT_COMMITTER_* set in the environment
	Autocrlf         string   `json:"autocrlf"`     // true, false, input, other or ""
	Eol              string   `json:"eol"`          // lf, crlf, native, other or ""
	Gitattributes    *bool    `json:"gitattributes"`
	fromTool         bool     // Detail is text git printed (redaction hides it)
}

// Identity is who commits will be attributed to. Only the class of the email
// address is reported, never the address.
type Identity struct {
	Name       string `json:"name"`
	NameScope  string `json:"name_scope"`  // system, global, local, worktree, command, other or ""
	EmailClass string `json:"email_class"` // github_noreply, noreply_other, other, unset, or "" when git was not checked
	EmailScope string `json:"email_scope"`
}

const gitConfigKeys = `^(user\.(name|email)|core\.(autocrlf|eol))$`

var gitEnv = []string{"GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C"}

// Identity variables git reads at commit time; they override config.
var gitIdentityEnv = []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"}

// repoState values returned by the rev-parse parser.
const (
	repoYes     = "T:"
	repoNo      = "N:"
	repoDubious = "D:"
)

// cfgVal is the effective value of one git config key. valueless marks a key
// written without "=" (for a boolean, git reads that as true).
type cfgVal struct {
	value, scope string
	valueless    bool
}

func gitRevParseCheck(path, cwd string) check.Check {
	return check.Check{
		ID: "git-toplevel", Name: "git rev-parse", Group: "git",
		Program: path, Args: []string{"-C", cwd, "rev-parse", "--show-toplevel"},
		Timeout: 5 * time.Second, Env: gitEnv, AcceptExit: []int{128},
		ParseOutput: func(o check.Output) (string, error) {
			if o.ExitCode == 128 {
				if strings.Contains(o.Stderr, "dubious ownership") {
					return repoDubious, nil
				}
				return repoNo, nil
			}
			return repoYes + strings.TrimRight(o.Stdout, "\r\n"), nil
		},
	}
}

func gitConfigCheck(path, cwd string, scoped bool) check.Check {
	args := []string{"-C", cwd, "config"}
	if scoped {
		args = append(args, "--show-scope")
	}
	args = append(args, "--show-origin", "-z", "--get-regexp", gitConfigKeys)
	return check.Check{
		ID: "git-config", Name: "git config", Group: "git",
		Program: path, Args: args, Timeout: 5 * time.Second, Env: gitEnv,
		AcceptExit: []int{1, 129}, // 1: no key set; 129: this git has no --show-scope
		ParseOutput: func(o check.Output) (string, error) {
			if o.ExitCode == 129 {
				return unsupportedFlag, nil
			}
			return o.Stdout, nil
		},
	}
}

const unsupportedFlag = "UNSUPPORTED"

// parseGitConfig reads `git config --show-origin -z --get-regexp` output:
// records are `scope NUL origin NUL key NEWLINE value NUL` (scoped) or
// `origin NUL key NEWLINE value NUL`. Later records win, as in git itself.
func parseGitConfig(raw string, scoped bool, home string) map[string]cfgVal {
	fields := strings.Split(raw, "\x00")
	step := 2
	if scoped {
		step = 3
	}
	out := map[string]cfgVal{}
	for i := 0; i+step <= len(fields); i += step {
		var scope, origin, kv string
		if scoped {
			scope, origin, kv = fields[i], fields[i+1], fields[i+2]
		} else {
			origin, kv = fields[i], fields[i+1]
			scope = scopeFromOrigin(origin, home)
		}
		key, value, hasValue := strings.Cut(kv, "\n")
		key = strings.ToLower(key)
		if key == "" {
			continue
		}
		out[key] = cfgVal{value: value, scope: cleanScope(scope), valueless: !hasValue}
	}
	return out
}

func cleanScope(s string) string {
	switch s {
	case "system", "global", "local", "worktree", "command":
		return s
	}
	return "other"
}

// scopeFromOrigin classifies a config file for a git without --show-scope.
func scopeFromOrigin(origin, home string) string {
	if strings.HasPrefix(origin, "command line:") {
		return "command"
	}
	path, ok := strings.CutPrefix(origin, "file:")
	if !ok {
		return "other"
	}
	p := strings.ReplaceAll(path, `\`, "/")
	lp := strings.ToLower(p)
	switch {
	case strings.HasSuffix(lp, "/config.worktree") || lp == "config.worktree":
		return "worktree"
	case strings.HasSuffix(lp, ".git/config") || lp == "config":
		return "local"
	case strings.HasSuffix(lp, "/etc/gitconfig") || lp == "/etc/gitconfig":
		return "system"
	}
	if h := strings.ToLower(strings.ReplaceAll(home, `\`, "/")); h != "" && strings.HasPrefix(lp, h+"/") {
		return "global"
	}
	return "other"
}

func emailClass(email string) string {
	e := strings.ToLower(strings.TrimSpace(email))
	switch {
	case e == "":
		return "unset"
	case strings.HasSuffix(e, "@users.noreply.github.com"):
		return "github_noreply"
	case strings.Contains(e, "noreply") || strings.Contains(e, "no-reply"):
		return "noreply_other"
	}
	return "other"
}

// autocrlfValue normalizes core.autocrlf the way git reads it: any boolean
// spelling, "input", and a key with no value (true). Verified with git 2.43.
func autocrlfValue(v cfgVal) string {
	if v.valueless {
		return "true"
	}
	switch strings.ToLower(strings.TrimSpace(v.value)) {
	case "":
		return ""
	case "true", "yes", "on", "1":
		return "true"
	case "false", "no", "off", "0":
		return "false"
	case "input":
		return "input"
	}
	return "other"
}

func oneOf(v string, allowed ...string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return ""
	}
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	return "other"
}

// buildGit turns the two git answers into the report section. rev is the
// rev-parse parser's value, cfg the parsed config.
func buildGit(sys System, rev string, cfg map[string]cfgVal) Git {
	g := Git{Status: "ok"}
	switch {
	case strings.HasPrefix(rev, repoYes):
		g.InRepo = boolPtr(true)
		if top := strings.TrimPrefix(rev, repoYes); top != "" {
			st := sys.Stat(joinPath(sys.GOOS(), top, ".gitattributes"))
			g.Gitattributes = boolPtr(st.Exists && !st.Dir)
		}
	case rev == repoNo:
		g.InRepo = boolPtr(false)
	case rev == repoDubious:
		g.DubiousOwnership = true
	}
	name, email := cfg["user.name"], cfg["user.email"]
	g.Identity = Identity{
		Name:       stripControl(strings.TrimSpace(name.value), 100),
		EmailClass: emailClass(email.value),
	}
	if name.value != "" {
		g.Identity.NameScope = name.scope
	}
	if email.value != "" {
		g.Identity.EmailScope = email.scope
	}
	g.Autocrlf = autocrlfValue(cfg["core.autocrlf"])
	g.Eol = oneOf(cfg["core.eol"].value, "lf", "crlf", "native")
	g.IdentityEnv = []string{}
	for _, k := range gitIdentityEnv {
		if sys.Getenv(k) != "" {
			g.IdentityEnv = append(g.IdentityEnv, k)
		}
	}
	// EMAIL only matters when user.email is not set (config wins over it).
	if email.value == "" && sys.Getenv("EMAIL") != "" {
		g.IdentityEnv = append(g.IdentityEnv, "EMAIL")
	}
	return g
}
