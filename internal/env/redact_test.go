package env

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"
)

func collectWith(s fakeSystem, cfg Settings) Report {
	return Collect(context.Background(), s, "v", hermetic(s), cfg)
}

// sentinelSys plants a marker (SENTINEL, any case) in every field redaction
// has to hide: a path, tool output text, the git name, the gh login and host.
func sentinelSys() fakeSystem {
	s := gitSys()
	s.env["PATH"] = "/usr/bin:/opt/sentinelDIR/bin"
	s = s.withFiles("/opt/sentinelDIR/bin/node", "/usr/bin/gh")
	s.outs["/opt/sentinelDIR/bin/node|--version"] = "oops /home/bob/sentinelWORK user=SENTINELuser ``` fence\n"
	s.outs["/usr/bin/gh|--version"] = "gh version 2.106.0 (2026-11-20)\n"
	s = withConfig(inRepo(s, true),
		rec("global", "file:/home/me/.gitconfig", "user.name", "SENTINEL Name ``` x"),
		rec("global", "file:/home/me/.gitconfig", "user.email", "me@users.noreply.github.com"))
	s.res["/usr/bin/gh|auth status"] = fakeResult{stdout: "ghe.sentinel.example\n  - Logged in to ghe.sentinel.example account SENTINELlogin (keyring)\n  - Active account: true\n  - Token scopes: 'repo'\n"}
	return s
}

func renderAll(t *testing.T, r Report) (text, js, md string) {
	t.Helper()
	var a, b, c bytes.Buffer
	if err := RenderText(&a, r); err != nil {
		t.Fatal(err)
	}
	if err := RenderJSON(&b, r); err != nil {
		t.Fatal(err)
	}
	if err := RenderMarkdown(&c, r); err != nil {
		t.Fatal(err)
	}
	return a.String(), b.String(), c.String()
}

func TestRedactHidesEveryPersonalField(t *testing.T) {
	// Not redacted: the planted values ARE there, so the test below proves something.
	plain := collectWith(sentinelSys(), Settings{Online: true})
	text, js, _ := renderAll(t, plain)
	for _, want := range []string{"sentinelDIR", "SENTINELuser", "SENTINEL Name", "SENTINELlogin", "ghe.sentinel.example"} {
		if !strings.Contains(text+js, want) {
			t.Fatalf("fixture does not plant %q:\n%s", want, text)
		}
	}

	r := collectWith(sentinelSys(), Settings{Online: true, Redact: true})
	if !r.Redacted {
		t.Fatal("redacted flag")
	}
	text, js, md := renderAll(t, r)
	for name, out := range map[string]string{"text": text, "json": js, "markdown": md} {
		if strings.Contains(strings.ToLower(out), "sentinel") || strings.Contains(out, "/home/bob") {
			t.Errorf("%s leaks a planted value:\n%s", name, out)
		}
	}
	node := tool(r, "node")
	if node.Hits[0].Path != "node" || node.Hits[0].Class != ClassOther || node.Detail != hiddenDetail || node.Status != "broken" {
		t.Errorf("tool: %+v", node)
	}
	if r.Git.Identity.Name != hidden || r.GH.Auth.Login != hidden || r.GH.Auth.Host != hidden {
		t.Errorf("names: %+v %+v", r.Git.Identity, r.GH.Auth)
	}
	if !strings.Contains(text, "Redacted") || !strings.Contains(js, `"redacted": true`) {
		t.Error("the output says it is redacted")
	}
}

func TestRedactKeepsWhatIsNotPersonal(t *testing.T) {
	plain := collectWith(sentinelSys(), Settings{Online: true})
	r := collectWith(sentinelSys(), Settings{Online: true, Redact: true})
	if !reflect.DeepEqual(r.OS, plain.OS) || !reflect.DeepEqual(r.Shell, plain.Shell) || r.Path != plain.Path {
		t.Error("OS, shell and PATH counts are not personal")
	}
	g, p := tool(r, "gh"), tool(plain, "gh")
	if g.Version != p.Version || g.Hits[0].Class != p.Hits[0].Class || g.Hits[0].Path != "gh" {
		t.Errorf("gh: %+v", g)
	}
	if r.Git.Identity.EmailClass != plain.Git.Identity.EmailClass || r.Git.Identity.NameScope != "global" || r.GH.Auth.TokenSource != "keyring" {
		t.Errorf("classes and scopes stay: %+v %+v", r.Git.Identity, r.GH.Auth)
	}
	// github.com is public, not personal.
	s := sentinelSys()
	s.res["/usr/bin/gh|auth status"] = fakeResult{stdout: "github.com\n  - Logged in to github.com account me (keyring)\n  - Active account: true\n  - Token scopes: 'repo'\n"}
	if h := collectWith(s, Settings{Online: true, Redact: true}).GH.Auth.Host; h != "github.com" {
		t.Errorf("host: %q", h)
	}
}

// Hiding a value must not change which rules fire: presence survives.
func TestRedactDoesNotChangeTheFindings(t *testing.T) {
	unset := withConfig(inRepo(gitSys(), true))
	windows := ownerWindows()
	windows.env["PATH"] = `C:\Program Files\Git\cmd;.`
	for name, s := range map[string]fakeSystem{"sentinel": sentinelSys(), "identity unset": unset, "windows": windows, "relative path": unixSys("linux", ".:/usr/bin")} {
		a := strings.Join(findingRules(collectWith(s, Settings{Online: true})), ",")
		b := strings.Join(findingRules(collectWith(s, Settings{Online: true, Redact: true})), ",")
		if a != b {
			t.Errorf("%s: findings changed by redaction:\n%s\n%s", name, a, b)
		}
	}
	if !hasRule(collectWith(unset, Settings{Redact: true}), "git_identity_unset") {
		t.Error("an unset name must still be reported (unset is not hidden)")
	}
}

func TestRedactedGitBashHintNamesNoPath(t *testing.T) {
	s := ownerWindows()
	s.env["PATH"] = `C:\Program Files\Git\cmd`
	s.native.ParentProcess = "pwsh.exe"
	r := collectWith(s, Settings{Redact: true})
	f := findingFor(r, "git_bash_not_on_path")
	if f.Rule == "" || !strings.Contains(f.Hint, "hidden by --redact") || strings.Contains(f.Hint, "Program Files") || strings.Contains(f.Hint, "& '") {
		t.Errorf("hint: %+v", f)
	}
	if r.Path.GitBash != hidden {
		t.Errorf("git_bash: %q", r.Path.GitBash)
	}
	// Not redacted: the real path is still in the hint.
	if h := findingFor(collectWith(s, Settings{}), "git_bash_not_on_path").Hint; !strings.Contains(h, `C:\Program Files\Git\bin\bash.exe`) {
		t.Errorf("plain hint: %q", h)
	}
}

func findingFor(r Report, rule string) Finding {
	for _, f := range r.Findings {
		if f.Rule == rule {
			return f
		}
	}
	return Finding{}
}

func TestGitDetailFromGitIsHidden(t *testing.T) {
	s := gitSys()
	s.res[revKey] = fakeResult{stdout: "/work/proj\n"}
	s.res[cfgKey] = fakeResult{stderr: "fatal: sentinel /home/bob/x", code: 2}
	plain := collectWith(s, Settings{})
	if !strings.Contains(strings.ToLower(plain.Git.Detail), "sentinel") {
		t.Fatalf("fixture: git detail %q", plain.Git.Detail)
	}
	r := collectWith(s, Settings{Redact: true})
	if r.Git.Detail != hiddenDetail || r.Git.Status == "ok" {
		t.Errorf("git: %+v", r.Git)
	}
	// A fixed reason (not text from a tool) stays readable.
	s = unixSys("linux", "/usr/bin")
	if d := collectWith(s, Settings{Redact: true}).Git.Detail; d == hiddenDetail || d == "" {
		t.Errorf("fixed reason must stay: %q", d)
	}
}

func TestFixedToolReasonsStayWhenRedacted(t *testing.T) {
	s := ownerWindows()
	r := collectWith(s, Settings{Redact: true})
	if p := tool(r, "git").Hits[0].Path; p != "git.exe" {
		t.Errorf("a Windows path shrinks to its file name: %q", p)
	}
	for _, name := range []string{"bash", "python3"} {
		if d := tool(r, name).Detail; d == hiddenDetail || d == "" {
			t.Errorf("%s: a fixed reason (WSL launcher, Store alias) stays readable, got %q", name, d)
		}
	}
}

func TestSeverityRankAndCountAtLeast(t *testing.T) {
	r := Report{Findings: []Finding{{Severity: SeverityInfo}, {Severity: SeverityReview}, {Severity: SeverityReview}, {Severity: SeverityWarn}}}
	for level, want := range map[string]int{"info": 4, "review": 3, "warn": 1, "": 0, "fail": 0, "WARN": 0} {
		if got := r.CountAtLeast(level); got != want {
			t.Errorf("CountAtLeast(%q) = %d, want %d", level, got, want)
		}
	}
	for _, ok := range []string{"info", "review", "warn"} {
		if !ValidSeverity(ok) {
			t.Errorf("%q must be valid", ok)
		}
	}
	for _, bad := range []string{"", "fail", "Warn", "error", "none"} {
		if ValidSeverity(bad) {
			t.Errorf("%q must be invalid", bad)
		}
	}
}

func TestFailOnSetsOK(t *testing.T) {
	s := unixSys("linux", ".:/usr/bin") // relative PATH entry: a warn finding
	if r := collectWith(s, Settings{}); !r.OK || r.FailOn != "" || !hasRule(r, "relative_path_entry") {
		t.Fatalf("no flag: ok stays true: ok=%v fail_on=%q %v", r.OK, r.FailOn, findingRules(r))
	}
	for level, wantOK := range map[string]bool{"info": false, "review": false, "warn": false} {
		if r := collectWith(s, Settings{FailOn: level}); r.OK != wantOK || r.FailOn != level {
			t.Errorf("%s: ok=%v fail_on=%q", level, r.OK, r.FailOn)
		}
	}
	// A system whose worst finding is info passes warn and review but not info.
	info := fakeSystem{goos: "windows", goarch: "amd64", env: map[string]string{"PATH": ""}, native: Native{ParentProcess: "powershell.exe"}}
	r := collectWith(info, Settings{})
	if !hasRule(r, "powershell_5_1") || sev(r, "powershell_5_1") != SeverityInfo || r.CountAtLeast(SeverityReview) != 0 {
		t.Fatalf("fixture must have only info findings: %v", findingRules(r))
	}
	for level, wantOK := range map[string]bool{"info": false, "review": true, "warn": true} {
		if got := collectWith(info, Settings{FailOn: level}).OK; got != wantOK {
			t.Errorf("info-only system with --fail-on %s: ok=%v", level, got)
		}
	}
}

// The fence is the only structure; no value can close it.
func TestMarkdownIsOneFencedBlockNoValueCanBreak(t *testing.T) {
	// NOT redacted on purpose: the renderer alone must be safe.
	r := collectWith(sentinelSys(), Settings{Online: true})
	var buf bytes.Buffer
	if err := RenderMarkdown(&buf, r); err != nil {
		t.Fatal(err)
	}
	md := buf.String()
	lines := strings.Split(strings.TrimSuffix(md, "\n"), "\n")
	if lines[0] != "### hirad env (hirad v)" || lines[1] != "" || lines[2] != "```text" || lines[len(lines)-1] != "```" {
		t.Fatalf("shape:\n%s", md)
	}
	body := strings.Join(lines[3:len(lines)-1], "\n")
	if strings.Contains(body, "`") {
		t.Errorf("a backtick reached the block:\n%s", body)
	}
	if strings.Contains(body, "hirad env\n\n") && strings.HasPrefix(body, "hirad env") {
		t.Error("title repeated inside the block")
	}
	for _, c := range md {
		if c > 126 || (c < 32 && c != '\n') {
			t.Fatalf("non-ASCII or control character %q in markdown", c)
		}
	}
}

func TestMarkdownHeadingVersionIsCleaned(t *testing.T) {
	r := collectWith(unixSys("linux", "/usr/bin"), Settings{})
	r.ToolVersion = "1.0`\x1b[31m\u00e9"
	var buf bytes.Buffer
	_ = RenderMarkdown(&buf, r)
	head := strings.SplitN(buf.String(), "\n", 2)[0]
	if strings.ContainsAny(head, "`\x1b") || strings.Contains(head, "\u00e9") {
		t.Errorf("heading: %q", head)
	}
}
