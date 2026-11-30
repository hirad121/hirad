package env

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hirad121/hirad/internal/check"
)

func findTool(tools []Tool, name string) Tool {
	for _, t := range tools {
		if t.Name == name {
			return t
		}
	}
	return Tool{}
}

// firstPath is the real path of the first hit (the one that runs).
func firstPath(t Tool) string {
	if len(t.Hits) == 0 {
		return ""
	}
	return t.Hits[0].raw
}

func notCheckedGit(sys System, detail string) Git {
	g := Git{Status: string(check.StatusNotChecked), Detail: detail, IdentityEnv: []string{}}
	for _, k := range gitIdentityEnv {
		if sys.Getenv(k) != "" {
			g.IdentityEnv = append(g.IdentityEnv, k)
		}
	}
	return g
}

// collectRepoFacts runs the git and gh probes in one batch, from the exact
// files the tools list shows. Everything it runs is a fixed read-only command.
func collectRepoFacts(ctx context.Context, sys System, opts check.Options, online bool, tools []Tool) (Cwd, Git, GH) {
	cwd, _ := sys.Getwd()
	c := Cwd{Class: cwdClass(sys.GOOS(), cwd, sys.Getenv)}

	gh := GH{TokenEnvVars: []string{}, Auth: GHAuth{
		Status: string(check.StatusNotChecked), Scopes: []string{}, PowerfulScopes: []string{},
	}}
	for _, k := range ghTokenEnv {
		if sys.Getenv(k) != "" {
			gh.TokenEnvVars = append(gh.TokenEnvVars, k)
		}
	}

	var checks []check.Check
	gitTool, ghTool := findTool(tools, "git"), findTool(tools, "gh")
	gitIdx, ghIdx := -1, -1

	var git Git
	switch {
	case gitTool.Status != string(check.StatusOK) || firstPath(gitTool) == "":
		git = notCheckedGit(sys, "git is not available ("+orUnknown(gitTool.Status)+")")
	case cwd == "" || !isAbs(sys.GOOS(), cwd):
		git = notCheckedGit(sys, "the current folder is unknown")
	default:
		gitIdx = len(checks)
		checks = append(checks, gitRevParseCheck(firstPath(gitTool), cwd), gitConfigCheck(firstPath(gitTool), cwd, true))
	}

	switch {
	case !online:
		gh.Auth.Detail = "needs --online (asks GitHub to check the login)"
	case ghTool.Status != string(check.StatusOK) || firstPath(ghTool) == "":
		gh.Auth.Detail = "gh is not available (" + orUnknown(ghTool.Status) + ")"
	default:
		ghIdx = len(checks)
		checks = append(checks, ghAuthCheck(firstPath(ghTool)))
	}

	results := check.Run(ctx, checks, opts)

	if gitIdx >= 0 {
		rev, cfg := results[gitIdx], results[gitIdx+1]
		scoped := true
		if cfg.Status == check.StatusOK && cfg.Version == unsupportedFlag {
			// git before 2.26 has no --show-scope: ask again and classify by origin.
			scoped = false
			cfg = check.Run(ctx, []check.Check{gitConfigCheck(firstPath(gitTool), cwd, false)}, opts)[0]
		}
		if cfg.Status != check.StatusOK {
			git = notCheckedGit(sys, "")
			git.Status, git.Detail = string(cfg.Status), displayText(sys, cfg.Detail)
			git.fromTool = cfg.Detail != ""
		} else {
			revValue := ""
			if rev.Status == check.StatusOK {
				revValue = rev.Version
			}
			git = buildGit(sys, revValue, parseGitConfig(cfg.Version, scoped, sys.HomeDir()))
		}
	}
	if ghIdx >= 0 {
		r := results[ghIdx]
		if r.Status == check.StatusOK {
			code, text, _ := strings.Cut(r.Version, "\n")
			n, _ := strconv.Atoi(code)
			gh.Auth = parseGHAuth(n, text)
		} else {
			gh.Auth.Status = string(check.StatusNotChecked)
			if r.Status == check.StatusTimedOut {
				gh.Auth.Status, gh.Auth.Detail = "error", "gh auth status timed out"
			} else {
				gh.Auth.Detail = fmt.Sprintf("gh auth status did not run (%s)", r.Status)
			}
		}
	}
	return c, git, gh
}
