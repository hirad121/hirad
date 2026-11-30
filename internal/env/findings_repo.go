package env

import (
	"fmt"
	"strings"
)

// repoFindings turns the git, folder and gh facts into advice. Each rule is
// quiet on a normal setup: a finding that fires everywhere would be noise.
func repoFindings(r Report) []Finding {
	var out []Finding
	add := func(rule, sev, msg, hint string) {
		out = append(out, Finding{Rule: rule, Severity: sev, Message: msg, Hint: hint})
	}
	g := r.Git

	if g.Status == "ok" {
		if g.DubiousOwnership {
			add("git_dubious_ownership", SeverityReview,
				"git refuses this folder (dubious ownership): repo-level settings are ignored and most commands fail",
				"Run the 'git config --global --add safe.directory ...' command that git prints in this folder, or fix who owns the folder.")
		}
		hasEnv := func(k string) bool {
			for _, e := range g.IdentityEnv {
				if e == k {
					return true
				}
			}
			return false
		}
		nameCovered := hasEnv("GIT_AUTHOR_NAME") && hasEnv("GIT_COMMITTER_NAME")
		emailCovered := hasEnv("GIT_AUTHOR_EMAIL") && hasEnv("GIT_COMMITTER_EMAIL") || hasEnv("EMAIL")
		missingName := g.Identity.Name == "" && !nameCovered
		missingEmail := g.Identity.EmailClass == "unset" && !emailCovered
		// In a dubious folder the repo's own config is ignored, so "unset" would be a
		// guess; git_dubious_ownership already explains it.
		if (missingName || missingEmail) && !g.DubiousOwnership {
			what := "user name"
			switch {
			case missingName && missingEmail:
				what = "user name and email"
			case missingEmail:
				what = "user email"
			}
			add("git_identity_unset", SeverityReview, "git has no "+what+": commits fail or get a guessed identity",
				`Set it: git config --global user.name "Your Name" and git config --global user.email "you@users.noreply.github.com"`)
		}
		if g.Identity.EmailClass == "other" {
			where := ""
			if g.Identity.EmailScope != "" {
				where = ", set in the " + g.Identity.EmailScope + " config"
			}
			add("git_email_not_noreply", SeverityInfo, "commits carry a personal email address (not a GitHub noreply address)"+where,
				"If you publish commits, use your GitHub noreply address (Settings > Emails shows it). For this repo only: git config user.email <noreply address>")
		}
		if len(g.IdentityEnv) > 0 {
			add("git_identity_from_env", SeverityInfo,
				"git takes the commit identity from environment variables ("+strings.Join(g.IdentityEnv, ", ")+"), not from config",
				"Unset them to use your git config identity.")
		}
		if g.Autocrlf == "true" && g.InRepo != nil && *g.InRepo && g.Gitattributes != nil && !*g.Gitattributes {
			add("autocrlf_true", SeverityInfo,
				"core.autocrlf=true and this repo has no .gitattributes: files are checked out with CRLF line endings",
				"Tools that need LF (gofmt, shell scripts, patches) can fail. Add a .gitattributes forcing LF for those files (for example '*.go text eol=lf') or set core.autocrlf=input.")
		}
	}

	switch r.Cwd.Class {
	case "onedrive", "dropbox", "icloud", "googledrive":
		dev := "~/dev"
		if r.OS.Name == "windows" {
			dev = `C:\dev`
		}
		add("cwd_in_sync_folder", SeverityReview,
			fmt.Sprintf("this folder is inside a cloud-sync folder (%s): sync can lock files and damage .git", r.Cwd.Class),
			"Keep repositories in a plain folder such as "+dev+".")
	}

	if len(r.GH.TokenEnvVars) > 0 && len(findTool(r.Tools, "gh").Hits) > 0 {
		add("gh_token_from_env", SeverityInfo,
			"gh uses the token in "+strings.Join(r.GH.TokenEnvVars, ", ")+", not the login from 'gh auth login'",
			"Unset it to use your login; keep it for automation.")
	}
	switch r.GH.Auth.Status {
	case "not_logged_in":
		add("gh_not_logged_in", SeverityReview, "gh is not logged in", "Run 'gh auth login' (hirad never logs in for you).")
	case "invalid":
		add("gh_login_invalid", SeverityReview, "the gh login is no longer valid", "Run 'gh auth login' again.")
	}
	if n := len(r.GH.Auth.PowerfulScopes); n > 0 {
		add("powerful_gh_scope", SeverityReview,
			"the gh token has powerful scopes: "+strings.Join(r.GH.Auth.PowerfulScopes, ", "),
			"Remove what you do not need, for example 'gh auth refresh --remove-scopes delete_repo' (needs a recent gh).")
	}
	return out
}
