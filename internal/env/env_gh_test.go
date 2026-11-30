package env

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// Owner formats (see the private notes): gh 2.106 and gh 2.32.
const ghNew = `github.com
  ` + "✓" + ` Logged in to github.com account hirad121 (keyring)
  - Active account: true
  - Git operations protocol: https
  - Token: gho_************************************
  - Token scopes: 'gist', 'read:org', 'repo', 'workflow', 'write:packages'
`

const ghOld = `github.com
  ` + "✓" + ` Logged in to github.com as hirad121 (keyring)
  ` + "✓" + ` Git operations for github.com configured to use https protocol.
  ` + "✓" + ` Token: *******************
  ` + "✓" + ` Token scopes: delete_repo, gist, read:org, repo, workflow, write:packages
`

const ghMulti = `github.com
  ` + "✓" + ` Logged in to github.com account work-acct (keyring)
  - Active account: false
  - Token scopes: 'repo'

  ` + "✓" + ` Logged in to github.com account hirad121 (keyring)
  - Active account: true
  - Token scopes: 'admin:org', 'delete_repo', 'repo'
`

// UNVERIFIED format (written from memory of gh, not captured from a real run).
const ghInvalid = `github.com
  X Failed to log in to github.com account hirad121 (keyring)
  - Active account: true
  - The token in keyring is invalid.
  - To re-authenticate, run: gh auth login -h github.com
`

// CAPTURED from a real gh 2.89 run with an invalid GH_TOKEN (token line removed).
const ghRealInvalid = `github.com
  X Failed to log in to github.com using token (GH_TOKEN)
  - Active account: true
  - The token in GH_TOKEN is invalid.
`

// CAPTURED on the owner's PC, gh 2.106.0 on Windows, with an invalid GH_TOKEN:
// the same lines as gh 2.89 plus one Error line carrying the API response.
const ghReal2106Invalid = "github.com\r\n" +
	"  X Failed to log in to github.com using token (GH_TOKEN)\r\n" +
	"  - Active account: true\r\n" +
	"  - The token in GH_TOKEN is invalid.\r\n" +
	"  - Error: non-200 OK status code: 401 Unauthorized body: \"{\\r\\n  \\\"message\\\": \\\"Bad credentials\\\",\\r\\n  \\\"status\\\": \\\"401\\\"\\r\\n}\"\r\n"

func TestParseGHAuthRealWindowsFailure(t *testing.T) {
	a := parseGHAuth(1, ghReal2106Invalid)
	if a.Status != "invalid" || a.Host != "github.com" || a.TokenSource != "GH_TOKEN" || a.Login != "" {
		t.Errorf("%+v", a)
	}
	if b, _ := json.Marshal(a); strings.Contains(string(b), "Bad credentials") || strings.Contains(string(b), "401") {
		t.Errorf("the API response must not be copied: %s", b)
	}
}

func TestParseGHAuth(t *testing.T) {
	for _, c := range []struct {
		name         string
		code         int
		text         string
		status       string
		login, src   string
		scopes, powe string
	}{
		{"new format", 0, ghNew, "ok", "hirad121", "keyring", "gist,read:org,repo,workflow,write:packages", ""},
		{"old format", 0, ghOld, "ok", "hirad121", "keyring", "delete_repo,gist,read:org,repo,workflow,write:packages", "delete_repo"},
		{"two accounts: the active one", 0, ghMulti, "ok", "hirad121", "keyring", "admin:org,delete_repo,repo", "admin:org,delete_repo"},
		{"logged out", 1, "You are not logged into any GitHub hosts. To log in, run: gh auth login\n", "not_logged_in", "", "", "", ""},
		{"invalid token (unverified format)", 1, ghInvalid, "invalid", "hirad121", "", "", ""},
		{"invalid env token (real gh 2.89 output)", 1, ghRealInvalid, "invalid", "", "GH_TOKEN", "", ""},
		{"network", 1, "error connecting to api.github.com\n", "error", "", "", "", ""},
		{"unknown failure", 4, "something odd\n", "error", "", "", "", ""},
		{"success but unrecognized", 0, "hello\n", "error", "", "", "", ""},
		{"env token", 0, "github.com\n  " + "✓" + " Logged in to github.com account bot (GH_TOKEN)\n  - Token scopes: none\n", "ok", "bot", "GH_TOKEN", "", ""},
	} {
		a := parseGHAuth(c.code, c.text)
		if a.Status != c.status || a.Login != c.login || a.TokenSource != c.src {
			t.Errorf("%s: %+v", c.name, a)
		}
		if got := strings.Join(a.Scopes, ","); got != c.scopes {
			t.Errorf("%s: scopes %q want %q", c.name, got, c.scopes)
		}
		if got := strings.Join(a.PowerfulScopes, ","); got != c.powe {
			t.Errorf("%s: powerful %q want %q", c.name, got, c.powe)
		}
		if a.Scopes == nil || a.PowerfulScopes == nil {
			t.Errorf("%s: scopes must be [] not null", c.name)
		}
	}
}

func TestParseGHAuthNeverCopiesRawOutput(t *testing.T) {
	text := "github.com\n  " + "✓" + " Logged in to github.com account hirad121 (keyring)\n  - Token: gho_SENTINELSECRETVALUE0123456789\n" +
		"  - Token scopes: 'repo', 'not a scope!', '" + strings.Repeat("a", 80) + "', 'gho_SENTINELSECRETVALUE0123456789'\n"
	a := parseGHAuth(0, text)
	b, _ := json.Marshal(a)
	if strings.Contains(string(b), "SENTINEL") {
		t.Errorf("a token line leaked: %s", b)
	}
	if strings.Join(a.Scopes, ",") != "repo" {
		t.Errorf("a token-shaped value, a long value and a non-scope are all dropped: %v", a.Scopes)
	}
	for _, scope := range []string{"manage_billing:enterprise", "manage_runners:enterprise", "admin:ssh_signing_key", "codespace:secrets"} {
		if got := parseScopes("'" + scope + "'"); len(got) != 1 {
			t.Errorf("real scope %q must be kept: %v", scope, got)
		}
	}
	// Error details are fixed text, never the output.
	for _, a := range []GHAuth{parseGHAuth(1, "boom gho_SENTINELSECRET timeout"), parseGHAuth(9, "gho_SENTINELSECRET"), parseGHAuth(0, "gho_SENTINELSECRET")} {
		if strings.Contains(a.Detail, "SENTINEL") {
			t.Errorf("detail copied the output: %q", a.Detail)
		}
	}
	// Hostile values in the account line are rejected by the strict patterns.
	bad := parseGHAuth(0, "  "+"✓"+" Logged in to github.com account <script> (a very long source name that is not a source)\n")
	if bad.Login != "" || bad.TokenSource != "" {
		t.Errorf("hostile values must be dropped: %+v", bad)
	}
}

func ghSys(online bool) fakeSystem {
	s := unixSys("linux", "/usr/bin", "/usr/bin/gh")
	s.outs["/usr/bin/gh|--version"] = "gh version 2.106.0 (2026-11-20)\n"
	s.res = map[string]fakeResult{}
	return s
}

func TestGHOfflineNamesOnlyAndNotChecked(t *testing.T) {
	s := ghSys(false)
	s.env["GH_TOKEN"], s.env["GITHUB_TOKEN"] = "ghp_SENTINELTOKEN1", "ghp_SENTINELTOKEN2"
	r := collect(s)
	if got := strings.Join(r.GH.TokenEnvVars, ","); got != "GH_TOKEN,GITHUB_TOKEN" {
		t.Errorf("names: %q", got)
	}
	if r.GH.Auth.Status != "not_checked" || !strings.Contains(r.GH.Auth.Detail, "--online") || r.Online {
		t.Errorf("offline: %+v online=%v", r.GH.Auth, r.Online)
	}
	if !hasFinding(r, "gh_token_from_env") || sev(r, "gh_token_from_env") != SeverityInfo {
		t.Errorf("findings: %v", findingRules(r))
	}
	var text, js bytes.Buffer
	_ = RenderText(&text, r)
	_ = RenderJSON(&js, r)
	if strings.Contains(text.String()+js.String(), "SENTINEL") {
		t.Error("token values must never appear")
	}
	// No gh installed: no finding about a token it would use.
	s = fakeSystem{goos: "linux", goarch: "amd64", env: map[string]string{"GH_TOKEN": "x"}}
	if hasFinding(collect(s), "gh_token_from_env") {
		t.Error("no gh, no finding")
	}
}

func TestGHOnlineRunsAuthStatusAndReportsFindings(t *testing.T) {
	s := ghSys(true)
	s.res["/usr/bin/gh|auth status"] = fakeResult{stdout: ghMulti}
	r := collectOnline(s)
	if !r.Online || r.GH.Auth.Status != "ok" || r.GH.Auth.Login != "hirad121" || r.GH.Auth.Host != "github.com" {
		t.Fatalf("auth: %+v", r.GH.Auth)
	}
	if !hasFinding(r, "powerful_gh_scope") || !strings.Contains(findingMessage(r, "powerful_gh_scope"), "admin:org, delete_repo") {
		t.Errorf("findings: %v", findingRules(r))
	}

	// Old gh prints to stderr and exits 1 when logged out; that is an answer, not a crash.
	s = ghSys(true)
	s.res["/usr/bin/gh|auth status"] = fakeResult{stderr: "You are not logged into any GitHub hosts. To log in, run: gh auth login\n", code: 1}
	r = collectOnline(s)
	if r.GH.Auth.Status != "not_logged_in" || !hasFinding(r, "gh_not_logged_in") {
		t.Errorf("logged out: %+v %v", r.GH.Auth, findingRules(r))
	}
	s.res["/usr/bin/gh|auth status"] = fakeResult{stdout: ghInvalid, code: 1}
	if r = collectOnline(s); r.GH.Auth.Status != "invalid" || !hasFinding(r, "gh_login_invalid") {
		t.Errorf("invalid: %+v", r.GH.Auth)
	}
	s.res["/usr/bin/gh|auth status"] = fakeResult{stdout: ghNew}
	if r = collectOnline(s); hasFinding(r, "powerful_gh_scope") || hasFinding(r, "gh_not_logged_in") {
		t.Errorf("a normal login is quiet: %v", findingRules(r))
	}
}

func TestGHOnlineWhenGHIsMissingOrBroken(t *testing.T) {
	r := collectOnline(fakeSystem{goos: "linux", goarch: "amd64"})
	if r.GH.Auth.Status != "not_checked" || !strings.Contains(r.GH.Auth.Detail, "gh is not available") {
		t.Errorf("no gh: %+v", r.GH.Auth)
	}
	s := ghSys(true)
	s.res["/usr/bin/gh|auth status"] = fakeResult{stderr: "panic", code: 2} // not an accepted exit code
	r = collectOnline(s)
	if r.GH.Auth.Status != "not_checked" || !strings.Contains(r.GH.Auth.Detail, "did not run") {
		t.Errorf("broken gh: %+v", r.GH.Auth)
	}
}

func TestGHAuthRunsWithPromptsAndColorOff(t *testing.T) {
	log := &envLog{}
	s := ghSys(true)
	s.res["/usr/bin/gh|auth status"] = fakeResult{stdout: ghNew}
	s.envSeen = log
	collectOnline(s)
	joined := "\n" + strings.Join(log.all(), "\n") + "\n"
	for _, want := range []string{"GH_PROMPT_DISABLED=1", "NO_COLOR=1", "GH_NO_UPDATE_NOTIFIER=1"} {
		if !strings.Contains(joined, "\n"+want+"\n") {
			t.Errorf("gh must run with %s", want)
		}
	}
	// And only with --online: offline never runs it.
	s = ghSys(false)
	s.res["/usr/bin/gh|auth status"] = fakeResult{stdout: ghNew}
	log = &envLog{}
	s.envSeen = log
	collect(s)
	for _, e := range log.all() {
		if strings.HasPrefix(e, "GH_PROMPT_DISABLED") {
			t.Error("gh auth status must not run offline")
		}
	}
}

// Everything private that is planted must stay out of every output.
func TestSentinelNothingPrivateIsPrinted(t *testing.T) {
	s := ghSys(true)
	s.outs[gitBin+"|--version"] = "git version 2.43.0\n"
	s = s.withFiles(gitBin)
	s.env["PATH"] = "/usr/bin"
	s.cwd, s.home = "/home/secretuser/work", "/home/secretuser"
	s.env["GH_TOKEN"], s.env["GITHUB_TOKEN"] = "ghp_SENTINELTOKENA", "ghp_SENTINELTOKENB"
	s.env["GIT_AUTHOR_EMAIL"], s.env["GIT_COMMITTER_EMAIL"] = "sentinel-author@example.invalid", "sentinel-committer@example.invalid"
	s.env["GIT_AUTHOR_NAME"] = "SENTINELENVNAME"
	s.env["http_proxy"] = "http://user:SENTINELPROXYPASS@proxy.example.invalid:3128"
	s.res = map[string]fakeResult{
		"/usr/bin/gh|auth status":                                      {stdout: "github.com\n  - Logged in to github.com account hirad121 (keyring)\n  - Active account: true\n  - Token: gho_SENTINELGHTOKEN\n  - Token scopes: 'repo'\n"},
		gitBin + "|-C /home/secretuser/work rev-parse --show-toplevel": {stdout: "/home/secretuser/work\n"},
		gitBin + "|-C /home/secretuser/work config --show-scope --show-origin -z --get-regexp " + gitConfigKeys: {
			stdout: rec("global", "file:/home/secretuser/.gitconfig", "user.name", "Allowed Name") +
				rec("global", "file:/home/secretuser/.gitconfig", "user.email", "sentinel-config@example.invalid")},
	}
	r := collectOnline(s)
	var text, js bytes.Buffer
	_ = RenderText(&text, r)
	_ = RenderJSON(&js, r)
	all := text.String() + js.String()
	for _, secret := range []string{"SENTINEL", "sentinel-", "secretuser", "example.invalid"} {
		if strings.Contains(all, secret) {
			t.Errorf("%q leaked into the output:\n%s", secret, all)
		}
	}
	if !strings.Contains(all, "Allowed Name") {
		t.Error("the git name is shown by default (owner decision)")
	}
}

// gh's own help: "If an account on any host ... has authentication issues, the
// command will exit with 1". The active account's line decides, not the code.
const ghMixed = `github.com
  ` + "\u2713" + ` Logged in to github.com account hirad121 (keyring)
  - Active account: true
  - Token scopes: 'repo'

  X Failed to log in to github.com account old-acct (keyring)
  - Active account: false
  - The token in keyring is invalid.
`

func TestGHExitOneFromAnotherAccountDoesNotMakeTheActiveOneInvalid(t *testing.T) {
	a := parseGHAuth(1, ghMixed)
	if a.Status != "ok" || a.Login != "hirad121" || strings.Join(a.Scopes, ",") != "repo" {
		t.Fatalf("active account is fine: %+v", a)
	}
	if !strings.Contains(a.Detail, "another gh account") {
		t.Errorf("say that another account has problems: %q", a.Detail)
	}
	// The mirror image: the active account is the broken one.
	broken := strings.Replace(strings.Replace(ghMixed, "Active account: true", "Active account: TMP", 1), "Active account: false", "Active account: true", 1)
	if a := parseGHAuth(1, broken); a.Status != "invalid" || a.Login != "old-acct" {
		t.Errorf("a broken active account is invalid: %+v", a)
	}
	// Through the whole pipeline: exit code 1 with an ok active account is not an error.
	s := ghSys(true)
	s.res["/usr/bin/gh|auth status"] = fakeResult{stderr: ghMixed, code: 1}
	r := collectOnline(s)
	if r.GH.Auth.Status != "ok" || hasFinding(r, "gh_login_invalid") {
		t.Errorf("auth %+v findings %v", r.GH.Auth, findingRules(r))
	}
}
