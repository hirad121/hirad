package env

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hirad121/hirad/internal/check"
)

// GH is the GitHub CLI's login state. Token values are never read or kept.
type GH struct {
	TokenEnvVars []string `json:"token_env_vars"` // names of token variables set in the environment
	Auth         GHAuth   `json:"auth"`
}

// GHAuth comes from `gh auth status`, which asks GitHub; it only runs with --online.
type GHAuth struct {
	Status         string   `json:"status"` // ok, not_logged_in, invalid, error, not_checked
	Detail         string   `json:"detail"`
	Host           string   `json:"host"`
	Login          string   `json:"login"`
	TokenSource    string   `json:"token_source"` // keyring, GH_TOKEN, ...
	Scopes         []string `json:"scopes"`
	PowerfulScopes []string `json:"powerful_scopes"`
}

// Variables gh reads a token from (its own documentation); only names are reported.
var ghTokenEnv = []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"}

var ghEnv = []string{"GH_PROMPT_DISABLED=1", "NO_COLOR=1", "GH_NO_UPDATE_NOTIFIER=1"}

func ghAuthCheck(path string) check.Check {
	return check.Check{
		ID: "gh-auth", Name: "gh auth status", Group: "gh",
		Program: path, Args: []string{"auth", "status"},
		Timeout: 15 * time.Second, Env: ghEnv, AcceptExit: []int{1},
		// Old gh prints to stderr, new gh to stdout; the exit code leads the value.
		ParseOutput: func(o check.Output) (string, error) {
			return fmt.Sprintf("%d\n%s\n%s", o.ExitCode, o.Stdout, o.Stderr), nil
		},
	}
}

var (
	ghLoggedIn = regexp.MustCompile(`(?i)logged in to (\S+) (?:account|as) (\S+?)(?: \(([^)]*)\))?$`)
	// "Failed to log in to github.com account NAME (src)" or, for a bad
	// environment token, "Failed to log in to github.com using token (GH_TOKEN)".
	ghFailed = regexp.MustCompile(`(?i)failed to log in to (\S+)(?: (?:account|as) (\S+)| using token \(([^)]*)\))`)
	ghActive = regexp.MustCompile(`(?i)^-?\s*active account:\s*(true|false)\s*$`)
	ghScopes = regexp.MustCompile(`(?i)^-?\s*token scopes:\s*(.*)$`)

	ghMarker = regexp.MustCompile(`^[\x{2713}\x{2717}*Xx-]\s+`)

	// Real scope names are short (the longest known is 25 characters) and never
	// start like a token; a value shaped like a token is dropped, never shown.
	tokenShaped = regexp.MustCompile(`(?i)^(gh[a-z]_|github_pat_)|^.{36,}$`)

	validHost   = regexp.MustCompile(`^[A-Za-z0-9.-]{1,253}$`)
	validLogin  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
	validSource = regexp.MustCompile(`^[A-Za-z0-9_ .-]{1,30}$`)
	validScope  = regexp.MustCompile(`^[A-Za-z0-9:_.-]{1,50}$`)
)

type ghAccount struct {
	host, login, source string
	active              *bool
	scopes              []string
	failed              bool
}

// parseGHAuth reads the exit code and text of `gh auth status` (old 2.32 and new
// 2.106 formats). Only host, login, source, active and scopes lines are read;
// the token line never is, and raw output is never copied into the result.
func parseGHAuth(code int, text string) GHAuth {
	a := GHAuth{Status: "error", Scopes: []string{}, PowerfulScopes: []string{}}
	var accounts []*ghAccount
	var cur *ghAccount
	for _, line := range strings.Split(text, "\n") {
		line = ghMarker.ReplaceAllString(strings.TrimSpace(line), "") // one leading check mark or bullet
		switch {
		case ghLoggedIn.MatchString(line):
			m := ghLoggedIn.FindStringSubmatch(line)
			cur = &ghAccount{host: m[1], login: m[2], source: m[3]}
			accounts = append(accounts, cur)
		case ghFailed.MatchString(line):
			m := ghFailed.FindStringSubmatch(line)
			cur = &ghAccount{host: m[1], login: m[2], source: m[3], failed: true}
			accounts = append(accounts, cur)
		case cur != nil && ghActive.MatchString(line):
			v := strings.EqualFold(ghActive.FindStringSubmatch(line)[1], "true")
			cur.active = &v
		case cur != nil && ghScopes.MatchString(line):
			cur.scopes = parseScopes(ghScopes.FindStringSubmatch(line)[1])
		}
	}

	var pick *ghAccount
	for _, acc := range accounts {
		if acc.active != nil && *acc.active {
			pick = acc
			break
		}
	}
	if pick == nil && len(accounts) > 0 {
		pick = accounts[0]
	}
	lower := strings.ToLower(text)
	switch {
	case pick != nil && !pick.failed:
		// gh exits 1 when ANY account has a problem (its own help says so), so
		// the exit code does not decide: the active account's own line does.
		a.Status = "ok"
		for _, acc := range accounts {
			if acc.failed {
				a.Detail = "another gh account has authentication problems"
			}
		}
	case pick != nil && pick.failed, strings.Contains(lower, "authentication failed"), strings.Contains(lower, "token") && strings.Contains(lower, "invalid"):
		a.Status, a.Detail = "invalid", "gh says the login is no longer valid"
	case strings.Contains(lower, "not logged into any"):
		a.Status, a.Detail = "not_logged_in", "gh is not logged in to any GitHub host"
	case code == 0:
		a.Detail = "unrecognized gh output"
	case containsAny(lower, "dial tcp", "no such host", "timeout", "connection refused", "error connecting", "network"):
		a.Detail = "could not reach GitHub"
	default:
		a.Detail = fmt.Sprintf("gh auth status failed (exit code %d)", code)
	}
	if pick != nil {
		if validHost.MatchString(pick.host) {
			a.Host = pick.host
		}
		if validLogin.MatchString(pick.login) {
			a.Login = pick.login
		}
		if validSource.MatchString(pick.source) {
			a.TokenSource = pick.source
		}
		a.Scopes = append(a.Scopes, pick.scopes...)
		for _, s := range pick.scopes {
			if powerfulScope(s) {
				a.PowerfulScopes = append(a.PowerfulScopes, s)
			}
		}
	}
	return a
}

// parseScopes splits "'gist', 'read:org'" or "gist, read:org"; "none" is empty.
// Anything that does not look like a scope name is dropped.
func parseScopes(v string) []string {
	out := []string{}
	if t := strings.ToLower(strings.TrimSpace(v)); t == "" || t == "none" || t == "(none)" {
		return out
	}
	for _, s := range strings.Split(v, ",") {
		s = strings.Trim(strings.TrimSpace(s), `'"`)
		if validScope.MatchString(s) && !tokenShaped.MatchString(s) {
			out = append(out, s)
		}
	}
	return out
}

// powerfulScope marks scopes that can destroy data or reach beyond a repo.
func powerfulScope(s string) bool {
	return s == "delete_repo" || s == "delete:packages" || strings.HasPrefix(s, "admin:")
}

func containsAny(s string, subs ...string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}
