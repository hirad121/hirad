package env

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hirad121/hirad/internal/check"
)

const (
	gitBin    = "/usr/bin/git"
	revKey    = gitBin + "|-C /work/proj rev-parse --show-toplevel"
	cfgKey    = gitBin + "|-C /work/proj config --show-scope --show-origin -z --get-regexp " + gitConfigKeys
	cfgKeyOld = gitBin + "|-C /work/proj config --show-origin -z --get-regexp " + gitConfigKeys
)

// rec builds one scoped `git config -z --show-scope --show-origin` record.
func rec(scope, origin, key, value string) string {
	return scope + "\x00" + origin + "\x00" + key + "\n" + value + "\x00"
}

// recOld builds a record without scope (git before 2.26).
func recOld(origin, key, value string) string {
	return origin + "\x00" + key + "\n" + value + "\x00"
}

// gitSys is a Linux box with git in /usr/bin, working in /work/proj.
func gitSys() fakeSystem {
	s := unixSys("linux", "/usr/bin", gitBin)
	s.cwd, s.home = "/work/proj", "/home/me"
	s.outs[gitBin+"|--version"] = "git version 2.43.0\n"
	s.res = map[string]fakeResult{}
	return s
}

func inRepo(s fakeSystem, withAttributes bool) fakeSystem {
	s.res[revKey] = fakeResult{stdout: "/work/proj\n"}
	if withAttributes {
		s = s.withFiles("/work/proj/.gitattributes")
	}
	return s
}

func withConfig(s fakeSystem, records ...string) fakeSystem {
	code := 0
	if len(records) == 0 {
		code = 1 // git config exits 1 when nothing matches
	}
	s.res[cfgKey] = fakeResult{stdout: strings.Join(records, ""), code: code}
	return s
}

func TestGitIdentityAndScopes(t *testing.T) {
	s := withConfig(inRepo(gitSys(), true),
		rec("global", "file:/home/me/.gitconfig", "user.name", "Global Name"),
		rec("global", "file:/home/me/.gitconfig", "user.email", "1234+me@users.noreply.github.com"),
		rec("global", "file:/home/me/.gitconfig", "core.autocrlf", "true"),
		rec("local", "file:.git/config", "user.name", "Local Name"),
		rec("system", "file:/etc/gitconfig", "core.eol", "lf"))
	g := collect(s).Git
	if g.Status != "ok" || g.InRepo == nil || !*g.InRepo || g.DubiousOwnership {
		t.Fatalf("git: %+v", g)
	}
	if g.Identity.Name != "Local Name" || g.Identity.NameScope != "local" {
		t.Errorf("the later (local) record wins: %+v", g.Identity)
	}
	if g.Identity.EmailClass != "github_noreply" || g.Identity.EmailScope != "global" {
		t.Errorf("email: %+v", g.Identity)
	}
	if g.Autocrlf != "true" || g.Eol != "lf" || g.Gitattributes == nil || !*g.Gitattributes {
		t.Errorf("line endings: %+v", g)
	}
	if len(collect(s).Findings) != 0 {
		t.Errorf("a healthy setup has no findings: %v", findingRules(collect(s)))
	}
}

func TestGitUnsetIdentityIsAFindingAndCoveredByEnv(t *testing.T) {
	r := collect(withConfig(inRepo(gitSys(), true)))
	if r.Git.Status != "ok" || r.Git.Identity.Name != "" || r.Git.Identity.EmailClass != "unset" || r.Git.Identity.NameScope != "" {
		t.Errorf("git: %+v", r.Git)
	}
	var f Finding
	for _, x := range r.Findings {
		if x.Rule == "git_identity_unset" {
			f = x
		}
	}
	if !strings.Contains(f.Message, "user name and email") || f.Severity != SeverityReview || !strings.Contains(f.Hint, "git config --global user.name") {
		t.Errorf("finding: %+v", f)
	}

	s := withConfig(inRepo(gitSys(), true), rec("global", "file:/home/me/.gitconfig", "user.name", "N"))
	if f := findingMessage(collect(s), "git_identity_unset"); !strings.Contains(f, "user email") || strings.Contains(f, "name") {
		t.Errorf("only the email is missing: %q", f)
	}

	// Identity from the environment covers a missing config (an agent sandbox).
	s = withConfig(inRepo(gitSys(), true))
	s.env["GIT_AUTHOR_NAME"], s.env["GIT_COMMITTER_NAME"] = "Bot", "Bot"
	s.env["GIT_AUTHOR_EMAIL"], s.env["GIT_COMMITTER_EMAIL"] = "bot@example.invalid", "bot@example.invalid"
	r = collect(s)
	if hasFinding(r, "git_identity_unset") || !hasFinding(r, "git_identity_from_env") {
		t.Errorf("findings: %v", findingRules(r))
	}
	if got := strings.Join(r.Git.IdentityEnv, ","); got != "GIT_AUTHOR_NAME,GIT_AUTHOR_EMAIL,GIT_COMMITTER_NAME,GIT_COMMITTER_EMAIL" {
		t.Errorf("names only, in a fixed order: %q", got)
	}
	// Only the author set: the committer is still unset.
	s = withConfig(inRepo(gitSys(), true))
	s.env["GIT_AUTHOR_NAME"], s.env["GIT_AUTHOR_EMAIL"] = "Bot", "bot@example.invalid"
	if !hasFinding(collect(s), "git_identity_unset") {
		t.Error("author-only env does not cover the committer")
	}
}

func findingMessage(r Report, rule string) string {
	for _, f := range r.Findings {
		if f.Rule == rule {
			return f.Message
		}
	}
	return ""
}

func TestEmailClasses(t *testing.T) {
	for in, want := range map[string]string{
		"": "unset", "  ": "unset",
		"1234+me@users.noreply.github.com": "github_noreply", "Me@Users.NoReply.GitHub.com": "github_noreply",
		"noreply@example.com": "noreply_other", "no-reply@corp.example": "noreply_other",
		"me@example.com": "other",
	} {
		if got := emailClass(in); got != want {
			t.Errorf("emailClass(%q) = %q, want %q", in, got, want)
		}
	}
	s := withConfig(inRepo(gitSys(), true),
		rec("global", "file:/home/me/.gitconfig", "user.name", "N"), rec("global", "file:/home/me/.gitconfig", "user.email", "me@example.com"))
	r := collect(s)
	if !hasFinding(r, "git_email_not_noreply") || sev(r, "git_email_not_noreply") != SeverityInfo {
		t.Errorf("a personal address is an info finding: %v", findingRules(r))
	}
	// It says where the address comes from, because the fix differs (per repo vs global).
	var f Finding
	for _, x := range r.Findings {
		if x.Rule == "git_email_not_noreply" {
			f = x
		}
	}
	if !strings.Contains(f.Message, "set in the global config") || !strings.Contains(f.Hint, "git config user.email <noreply address>") {
		t.Errorf("finding: %+v", f)
	}
}

func TestGitNotARepoAndDubiousOwnership(t *testing.T) {
	s := gitSys()
	s.res[revKey] = fakeResult{stderr: "fatal: not a git repository (or any of the parent directories): .git\n", code: 128}
	g := collect(withConfig(s, rec("global", "file:/home/me/.gitconfig", "user.name", "N"))).Git
	if g.Status != "ok" || g.InRepo == nil || *g.InRepo || g.Gitattributes != nil || g.DubiousOwnership {
		t.Errorf("not a repo: %+v", g)
	}

	s = gitSys()
	s.res[revKey] = fakeResult{stderr: "fatal: detected dubious ownership in repository at '/work/proj'\nTo add an exception...\n", code: 128}
	r := collect(withConfig(s, rec("global", "file:/home/me/.gitconfig", "user.name", "N")))
	if !r.Git.DubiousOwnership || r.Git.InRepo != nil {
		t.Errorf("dubious: %+v", r.Git)
	}
	if !hasFinding(r, "git_dubious_ownership") || sev(r, "git_dubious_ownership") != SeverityReview {
		t.Errorf("findings: %v", findingRules(r))
	}

	// Any other rev-parse failure leaves "in a repo" unknown but the config is still read.
	s = gitSys()
	s.res[revKey] = fakeResult{stderr: "boom", code: 2}
	g = collect(withConfig(s, rec("global", "file:/home/me/.gitconfig", "user.name", "N"))).Git
	if g.Status != "ok" || g.InRepo != nil || g.Identity.Name != "N" {
		t.Errorf("rev-parse failed: %+v", g)
	}
}

func TestOldGitWithoutShowScopeFallsBackToOrigins(t *testing.T) {
	s := inRepo(gitSys(), false)
	s.res[cfgKey] = fakeResult{stderr: "error: unknown option `show-scope'\nusage: git config [<options>]\n", code: 129}
	s.res[cfgKeyOld] = fakeResult{stdout: strings.Join([]string{
		recOld("file:/etc/gitconfig", "core.eol", "crlf"),
		recOld("file:/home/me/.gitconfig", "user.name", "Global"),
		recOld("file:/home/me/.config/git/config", "user.email", "me@users.noreply.github.com"),
		recOld("file:.git/config", "core.autocrlf", "input"),
		recOld("file:C:/repo/.git/worktrees/x/config.worktree", "user.name", "WT"),
	}, "")}
	g := collect(s).Git
	if g.Status != "ok" || g.Identity.Name != "WT" || g.Identity.NameScope != "worktree" {
		t.Errorf("git: %+v", g)
	}
	if g.Identity.EmailScope != "global" || g.Autocrlf != "input" || g.Eol != "crlf" {
		t.Errorf("git: %+v", g)
	}
	for in, want := range map[string]string{
		"file:/etc/gitconfig": "system", `file:C:\Program Files\Git\etc\gitconfig`: "system",
		"file:/home/me/.gitconfig": "global", `file:C:\Users\me\.gitconfig`: "other", // another home
		"file:.git/config": "local", `file:C:\r\.git\config`: "local", "file:config.worktree": "worktree",
		"command line:": "command", "file:/opt/other/inc": "other", "blob:abc": "other",
	} {
		if got := scopeFromOrigin(in, "/home/me"); got != want {
			t.Errorf("scopeFromOrigin(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGitConfigParsing(t *testing.T) {
	// A newline inside a value survives -z; control characters are removed from the name.
	s := withConfig(inRepo(gitSys(), false), rec("global", "file:/home/me/.gitconfig", "user.name", "A\nB\x1b[31mC"))
	if n := collect(s).Git.Identity.Name; n != "AB[31mC" || strings.ContainsAny(n, "\n\x1b") {
		t.Errorf("name: %q", n)
	}
	// The name is capped.
	s = withConfig(inRepo(gitSys(), false), rec("global", "file:/home/me/.gitconfig", "user.name", strings.Repeat("n", 400)))
	if n := collect(s).Git.Identity.Name; len(n) != 100 {
		t.Errorf("name length %d", len(n))
	}
	// Keys are case-insensitive, odd values are "other", a key without a value is empty, junk is ignored.
	cfg := parseGitConfig(rec("global", "f", "CORE.AutoCRLF", "Maybe")+rec("bogus", "f", "user.name", "X")+"junk"+"\x00"+"\x00", true, "")
	if cfg["core.autocrlf"].value != "Maybe" || cfg["user.name"].scope != "other" {
		t.Errorf("cfg: %+v", cfg)
	}
	g := buildGit(fakeSystem{}, repoYes+"", cfg)
	if g.Autocrlf != "other" || g.InRepo == nil || !*g.InRepo || g.Gitattributes != nil {
		t.Errorf("git: %+v", g)
	}
	if g := buildGit(fakeSystem{}, repoNo, parseGitConfig("", true, "")); g.Autocrlf != "" || g.Eol != "" {
		t.Errorf("empty config: %+v", g)
	}
	// A record cut off at the end is dropped; the complete one before it is kept.
	if got := parseGitConfig("file:/a\x00user.name\nX\x00file:/b", false, ""); len(got) != 1 || got["user.name"].value != "X" {
		t.Errorf("torn record: %+v", got)
	}
}

func TestAutocrlfFindingNeedsARepoWithoutGitattributes(t *testing.T) {
	crlf := rec("global", "file:/home/me/.gitconfig", "core.autocrlf", "true")
	name := rec("global", "file:/home/me/.gitconfig", "user.name", "N")
	mail := rec("global", "file:/home/me/.gitconfig", "user.email", "n@users.noreply.github.com")
	if r := collect(withConfig(inRepo(gitSys(), false), name, mail, crlf)); !hasFinding(r, "autocrlf_true") {
		t.Errorf("repo without .gitattributes: %v", findingRules(r))
	}
	if r := collect(withConfig(inRepo(gitSys(), true), name, mail, crlf)); hasFinding(r, "autocrlf_true") {
		t.Error(".gitattributes present: quiet")
	}
	s := gitSys()
	s.res[revKey] = fakeResult{stderr: "fatal: not a git repository", code: 128}
	if r := collect(withConfig(s, name, mail, crlf)); hasFinding(r, "autocrlf_true") {
		t.Error("outside a repo: quiet")
	}
	if r := collect(withConfig(inRepo(gitSys(), false), name, mail, rec("global", "f", "core.autocrlf", "input"))); hasFinding(r, "autocrlf_true") {
		t.Error("input is fine")
	}
}

func TestGitNotCheckedWhenGitOrCwdIsUnavailable(t *testing.T) {
	g := collect(fakeSystem{goos: "linux", goarch: "amd64"}).Git
	if g.Status != "not_checked" || !strings.Contains(g.Detail, "git is not available") || g.IdentityEnv == nil || g.Identity.EmailClass != "" {
		t.Errorf("no git: %+v", g)
	}
	s := gitSys()
	s.cwd = ""
	if g := collect(s).Git; g.Status != "not_checked" || !strings.Contains(g.Detail, "folder is unknown") {
		t.Errorf("no cwd: %+v", g)
	}
	s.cwd = "relative/dir"
	if g := collect(s).Git; g.Status != "not_checked" {
		t.Errorf("a relative cwd is never passed to git -C: %+v", g)
	}
	if hasFinding(collect(fakeSystem{goos: "linux", goarch: "amd64"}), "git_identity_unset") {
		t.Error("no findings about identity when git was not checked")
	}
}

func TestGitConfigFailureIsReportedNotInvented(t *testing.T) {
	s := inRepo(gitSys(), false)
	s.res[cfgKey] = fakeResult{stderr: "fatal: bad config", code: 3}
	g := collect(s).Git
	if g.Status != "broken" || !strings.Contains(g.Detail, "bad config") || g.Identity.Name != "" {
		t.Errorf("git: %+v", g)
	}
}

func TestGitProbesOnWindowsPaths(t *testing.T) {
	g := `C:\Program Files\Git\cmd\git.exe`
	s := fakeSystem{goos: "windows", goarch: "amd64", cwd: `C:\dev\proj`, home: `C:\Users\me`,
		env:  map[string]string{"PATH": `C:\Program Files\Git\cmd`},
		outs: map[string]string{g + "|--version": "git version 2.46.0.windows.1\n"},
		res: map[string]fakeResult{
			g + `|-C C:\dev\proj rev-parse --show-toplevel`: {stdout: "C:/dev/proj\n"},
			g + `|-C C:\dev\proj config --show-scope --show-origin -z --get-regexp ` + gitConfigKeys: {
				stdout: rec("local", "file:.git/config", "user.name", "Win Name") + rec("global", `file:C:/Users/me/.gitconfig`, "core.autocrlf", "true")},
		}}.withFiles(g, `C:/dev/proj\.gitattributes`)
	r := collect(s)
	if r.Git.Status != "ok" || r.Git.Identity.Name != "Win Name" || r.Git.Gitattributes == nil || !*r.Git.Gitattributes || r.Git.Autocrlf != "true" {
		t.Errorf("git: %+v", r.Git)
	}
}

func TestGitCommandsAreFixedAndSafe(t *testing.T) {
	log := &envLog{}
	s := inRepo(withConfig(gitSys(), rec("global", "f", "user.name", "N")), false)
	s.envSeen = log
	collect(s)
	joined := "\n" + strings.Join(log.all(), "\n") + "\n"
	for _, want := range []string{"GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C"} {
		if !strings.Contains(joined, "\n"+want+"\n") {
			t.Errorf("git must run with %s", want)
		}
	}
	// Only read-only commands: nothing but rev-parse and config reaches git.
	for _, c := range []check.Check{gitRevParseCheck(gitBin, "/work"), gitConfigCheck(gitBin, "/work", true), gitConfigCheck(gitBin, "/work", false)} {
		sub := c.Args[2]
		if sub != "rev-parse" && sub != "config" || c.Args[0] != "-C" {
			t.Errorf("unexpected git command: %v", c.Args)
		}
	}
}

func TestCwdClass(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	for _, c := range []struct {
		goos, cwd string
		getenv    func(string) string
		want      string
	}{
		{"windows", `C:\Users\me\OneDrive\Desktop\proj`, env("OneDrive", `C:\Users\me\OneDrive`), "onedrive"},
		{"windows", `c:\users\me\onedrive - corp\proj`, env("OneDriveCommercial", `C:\Users\me\OneDrive - Corp`), "onedrive"},
		{"windows", `C:\Users\me\OneDriveBackup\proj`, env("OneDrive", `C:\Users\me\OneDrive`), "normal"}, // a longer name is not the sync folder
		{"windows", `C:\Users\me\Dropbox\proj`, env(), "dropbox"},
		{"windows", `C:\Users\me\iCloudDrive\proj`, env(), "icloud"},
		{"windows", `G:\My Drive\proj`, env(), "googledrive"},
		{"windows", `\\server\share\proj`, env(), "network"},
		{"windows", `\\?\C:\dev\proj`, env(), "normal"},
		{"windows", `C:\dev\proj`, env("OneDrive", `C:\Users\me\OneDrive`), "normal"},
		{"darwin", "/Users/me/Library/Mobile Documents/com~apple~CloudDocs/proj", env(), "icloud"},
		{"darwin", "/Users/me/Library/CloudStorage/OneDrive-Corp/proj", env(), "onedrive"},
		{"darwin", "/Users/me/Library/CloudStorage/GoogleDrive-me@x/My Drive/proj", env(), "googledrive"},
		{"darwin", "/Users/me/Dropbox", env(), "dropbox"},
		{"linux", "/home/me/dev/proj", env(), "normal"},
		{"linux", "/home/me/Dropbox/proj", env(), "dropbox"},
		{"linux", "", env(), ""},
	} {
		if got := cwdClass(c.goos, c.cwd, c.getenv); got != c.want {
			t.Errorf("cwdClass(%s, %q) = %q, want %q", c.goos, c.cwd, got, c.want)
		}
	}
	s := gitSys()
	s.goos, s.cwd = "windows", `C:\Users\me\OneDrive\proj`
	s.env["OneDrive"] = `C:\Users\me\OneDrive`
	r := collect(s)
	if sev(r, "cwd_in_sync_folder") != SeverityReview || !strings.Contains(findingMessage(r, "cwd_in_sync_folder"), "onedrive") {
		t.Errorf("findings: %v", findingRules(r))
	}
	if hasFinding(collect(gitSys()), "cwd_in_sync_folder") {
		t.Error("a plain folder is quiet")
	}
}

// The real git on the real OS, in a throw-away repository.
func TestHostGitProbeInARealRepo(t *testing.T) {
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	if err := os.Mkdir(home, 0o755); err != nil {
		t.Fatal(err)
	}
	global := filepath.Join(home, "gitconfig")
	if err := os.WriteFile(global, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, k := range gitIdentityEnv {
		t.Setenv(k, "")
	}
	repo := filepath.Join(dir, "repo")
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command(gitPath, args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", repo)
	run("-C", repo, "config", "user.name", "Quartz Tester")
	run("-C", repo, "config", "user.email", "quartz@users.noreply.github.com")
	if err := os.WriteFile(filepath.Join(repo, ".gitattributes"), []byte("*.go text eol=lf\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)

	r := Collect(context.Background(), Host{}, "t", check.Options{}, Settings{})
	g := r.Git
	if g.Status != "ok" || g.InRepo == nil || !*g.InRepo {
		t.Fatalf("git: %+v (tools: %+v)", g, findTool(r.Tools, "git"))
	}
	if g.Identity.Name != "Quartz Tester" || g.Identity.NameScope != "local" || g.Identity.EmailClass != "github_noreply" {
		t.Errorf("identity: %+v", g.Identity)
	}
	if g.Gitattributes == nil || !*g.Gitattributes {
		t.Errorf(".gitattributes at the real toplevel: %+v", g)
	}
	// Outside any repo the real git exits 128 and that is a clean answer.
	t.Chdir(dir)
	g = Collect(context.Background(), Host{}, "t", check.Options{}, Settings{}).Git
	if g.Status != "ok" || g.InRepo == nil || *g.InRepo {
		t.Errorf("outside a repo: %+v", g)
	}
	var buf bytes.Buffer
	if err := RenderJSON(&buf, r); err != nil || strings.Contains(buf.String(), "quartz@") {
		t.Errorf("the email address must never be in the output (err %v)", err)
	}
}

func TestRenderTextShowsRepoAndGHSections(t *testing.T) {
	s := ghSys(true)
	s = s.withFiles(gitBin)
	s.outs[gitBin+"|--version"] = "git version 2.43.0\n"
	s.cwd, s.home = "/work/proj", "/home/me"
	s.env["GH_TOKEN"] = "ghp_SENTINEL"
	s.env["PATH"] = "/usr/bin"
	s.res = map[string]fakeResult{
		"/usr/bin/gh|auth status": {stdout: ghOld},
		revKey:                    {stdout: "/work/proj\n"},
		cfgKey: {stdout: rec("global", "file:/home/me/.gitconfig", "user.name", "Zoë") +
			rec("global", "file:/home/me/.gitconfig", "user.email", "me@example.com") +
			rec("global", "file:/home/me/.gitconfig", "core.autocrlf", "true")},
	}
	var buf bytes.Buffer
	if err := RenderText(&buf, collectOnline(s)); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"Folder, git and gh", "Folder     normal, inside a git repo", "Git name   Zo? (global)", "Git email  other (global)",
		"autocrlf true, .gitattributes no", "gh tokens   GH_TOKEN (variable names only)",
		"gh login   hirad121 on github.com (keyring)", "gh scopes  delete_repo, gist",
		"review  the gh token has powerful scopes: delete_repo", "info    commits carry a personal email",
	} {
		if !strings.Contains(out, strings.ReplaceAll(want, "gh tokens   ", "gh tokens  ")) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	for i := 0; i < len(out); i++ {
		if c := out[i]; c > 126 || (c < 32 && c != '\n') {
			t.Fatalf("non-ASCII byte in text output:\n%s", out)
		}
	}
	for _, line := range strings.Split(out, "\n") {
		if line != strings.TrimRight(line, " ") {
			t.Errorf("trailing spaces: %q", line)
		}
	}

	// Not checked and unknown states read plainly.
	buf.Reset()
	s2 := fakeSystem{goos: "linux", goarch: "amd64"}
	if err := RenderText(&buf, collect(s2)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Folder     unknown, git repo unknown", "Git        not checked: git is not available (missing)", "gh login   not checked: needs --online"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %q in:\n%s", want, buf.String())
		}
	}
}

func TestPartialIdentityEnvDoesNotCoverTheGap(t *testing.T) {
	// The email is fully covered (author and committer); the name only by the author.
	s := withConfig(inRepo(gitSys(), true))
	s.env["GIT_AUTHOR_EMAIL"], s.env["GIT_COMMITTER_EMAIL"], s.env["GIT_AUTHOR_NAME"] = "a@example.invalid", "c@example.invalid", "A"
	if msg := findingMessage(collect(s), "git_identity_unset"); !strings.Contains(msg, "user name") || strings.Contains(msg, "email") {
		t.Errorf("a name set only for the author leaves the committer without one: %q", msg)
	}
	// And the reverse: the name covered, the email only by the committer.
	s = withConfig(inRepo(gitSys(), true))
	s.env["GIT_AUTHOR_NAME"], s.env["GIT_COMMITTER_NAME"], s.env["GIT_COMMITTER_EMAIL"] = "A", "C", "c@example.invalid"
	if msg := findingMessage(collect(s), "git_identity_unset"); !strings.Contains(msg, "user email") || strings.Contains(msg, "name") {
		t.Errorf("an email set only for the committer: %q", msg)
	}
}

func TestSmallHelpersAndStates(t *testing.T) {
	if findTool(nil, "git").Name != "" || firstPath(Tool{}) != "" {
		t.Error("a missing tool is the zero value")
	}
	if scopeNote("") != "" || scopeNote("global") != " (global)" {
		t.Error("scopeNote")
	}
	for in, want := range map[string]string{"not_checked": "not checked", "timed_out": "timed out", "not_logged_in": "not logged in", "broken": "broken"} {
		if got := statusWordFor(in); got != want {
			t.Errorf("statusWordFor(%q) = %q", in, got)
		}
	}
	for in, want := range map[string]string{"broken": "broken", "timed_out": "timed out", "not_checked": "not run", "missing": "missing"} {
		if got := statusWord(Tool{Status: in}); got != want {
			t.Errorf("statusWord(%q) = %q", in, got)
		}
	}
	// A git that timed out reads plainly in the text.
	var buf bytes.Buffer
	r := Report{Git: Git{Status: "timed_out", Detail: "no answer within 5s"}, GH: GH{Auth: GHAuth{Status: "not_logged_in", Detail: "gh is not logged in to any GitHub host"}}}
	if err := RenderText(&buf, r); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Git        timed out: no answer within 5s", "gh login   not logged in: gh is not logged in to any GitHub host"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %q in:\n%s", want, buf.String())
		}
	}
}

func TestAutocrlfIsReadLikeGitReadsIt(t *testing.T) {
	// Verified with git 2.43: a key written without "=" is true, and yes/on/1 and
	// no/off/0 are booleans too; only "input" is special.
	cases := []struct {
		name string
		rec  string
		want string
	}{
		{"valueless means true", "global\x00file:/home/me/.gitconfig\x00core.autocrlf\x00", "true"},
		{"true", rec("global", "f", "core.autocrlf", "true"), "true"},
		{"yes", rec("global", "f", "core.autocrlf", "Yes"), "true"},
		{"on", rec("global", "f", "core.autocrlf", "on"), "true"},
		{"1", rec("global", "f", "core.autocrlf", "1"), "true"},
		{"false", rec("global", "f", "core.autocrlf", "false"), "false"},
		{"off", rec("global", "f", "core.autocrlf", "OFF"), "false"},
		{"0", rec("global", "f", "core.autocrlf", "0"), "false"},
		{"input", rec("global", "f", "core.autocrlf", "input"), "input"},
		{"nonsense", rec("global", "f", "core.autocrlf", "maybe"), "other"},
		{"empty value", rec("global", "f", "core.autocrlf", ""), ""},
		{"not set", "", ""},
	}
	for _, c := range cases {
		cfg := parseGitConfig(c.rec, true, "")
		if got := buildGit(fakeSystem{}, repoNo, cfg).Autocrlf; got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	// The finding follows the normalized value: "yes" in a repo without .gitattributes.
	s := withConfig(inRepo(gitSys(), false), rec("global", "file:/home/me/.gitconfig", "core.autocrlf", "yes"),
		rec("global", "file:/home/me/.gitconfig", "user.name", "N"), rec("global", "file:/home/me/.gitconfig", "user.email", "n@users.noreply.github.com"))
	if !hasFinding(collect(s), "autocrlf_true") {
		t.Error("autocrlf=yes is true")
	}
}

func TestEmailEnvVarCoversAMissingConfigEmailOnly(t *testing.T) {
	// No config email: git falls back to $EMAIL (verified), so there is no "unset" finding,
	// and the variable NAME is listed (never the value).
	s := withConfig(inRepo(gitSys(), true), rec("global", "file:/home/me/.gitconfig", "user.name", "N"))
	s.env["EMAIL"] = "secret-env-mail@example.invalid"
	r := collect(s)
	if hasFinding(r, "git_identity_unset") || strings.Join(r.Git.IdentityEnv, ",") != "EMAIL" || !hasFinding(r, "git_identity_from_env") {
		t.Errorf("findings %v env %v", findingRules(r), r.Git.IdentityEnv)
	}
	var js bytes.Buffer
	_ = RenderJSON(&js, r)
	if strings.Contains(js.String(), "secret-env-mail") {
		t.Error("the EMAIL value must never be printed")
	}
	// A config email wins over $EMAIL, so EMAIL is irrelevant and not listed.
	s = withConfig(inRepo(gitSys(), true), rec("global", "file:/home/me/.gitconfig", "user.name", "N"),
		rec("global", "file:/home/me/.gitconfig", "user.email", "n@users.noreply.github.com"))
	s.env["EMAIL"] = "other@example.invalid"
	if r := collect(s); len(r.Git.IdentityEnv) != 0 || hasFinding(r, "git_identity_from_env") {
		t.Errorf("EMAIL with a config email is quiet: %v %v", r.Git.IdentityEnv, findingRules(r))
	}
}

func TestDubiousFolderDoesNotClaimTheIdentityIsUnset(t *testing.T) {
	s := gitSys()
	s.res[revKey] = fakeResult{stderr: "fatal: detected dubious ownership in repository at '/work/proj'", code: 128}
	r := collect(withConfig(s)) // nothing readable: the repo config is ignored
	if !hasFinding(r, "git_dubious_ownership") || hasFinding(r, "git_identity_unset") {
		t.Errorf("findings: %v", findingRules(r))
	}
}
