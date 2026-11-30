# Hirad

Small developer tools, written in Go. Work in progress.

- `hirad` - umbrella command line tool: `hirad help`, `hirad version`, `hirad doctor` (read-only check of your developer tools; more checks are coming).
- HiradVC - a simple version control tool, **not** compatible with Git (planned).

Platforms: Windows and Linux. Output language: English.

## `hirad doctor`

```
hirad doctor            # every group
hirad doctor core       # one group
hirad doctor --json     # machine-readable output
```

Read-only: it never installs, updates or starts anything. Exit codes: `0` all required checks passed, `1` a required check did not pass (missing, broken, timed out or not checked), `2` usage error, `3` internal error.

### JSON output (`schema_version` 1)

`--json` prints exactly one JSON document on stdout; errors go to stderr. Top level: `schema_version`, `command`, `tool_version`, `ok` (true when the exit code is 0), `summary` (counts: `ok`, `missing`, `broken`, `timed_out`, `not_checked`, `slow`, `warnings`) and `checks`. Every check has the same keys: `id`, `name`, `group`, `required`, `status` (`ok`, `missing`, `broken`, `timed_out`, `not_checked`), `version`, `detail`, `hint` (`detail` and `hint` are empty when `status` is `ok`), `duration_ms`, `slow`. New keys may be added; existing keys never change meaning within a schema version.

## `hirad env` (in development)

```
hirad env               # short text report
hirad env --json        # machine-readable output (draft schema, not stable yet)
hirad env --markdown    # a redacted block to paste into an issue or an agent prompt
hirad env --redact      # hide paths, names and tool output, in text or JSON
hirad env --fail-on warn  # exit 1 when a finding is at or above the level (info, review, warn)
```

Read-only facts about the machine and shell for people and AI agents. Unreleased and still changing. Today it reports the operating system and version, the build and machine architecture (and whether hirad runs emulated, for example under Rosetta or Windows on ARM), the parent shell, terminal, console encoding, whether it runs as administrator/root, inside WSL or in a container, the tools on PATH (bash, git, gh, node, npm, python, python3, go, docker: every copy, where it comes from, and the version of the first one), plus findings with fix hints (WSL bash instead of Git Bash, duplicate installs, Microsoft Store aliases, relative PATH entries, missing macOS developer tools). It never runs a Store alias, the WSL launcher, a batch file or a macOS developer-tool shim without developer tools. Git and folder: `hirad env` also reports the git commit identity for the current folder (the name and where it comes from; for the email only its kind, never the address), line-ending settings, whether the folder is inside a cloud-sync folder (OneDrive, Dropbox, iCloud, Google Drive) and whether git refuses it (dubious ownership). `hirad env --online` also runs `gh auth status` to report the GitHub login (account, host, token scopes; never the token); without `--online` it only lists the names of token variables that are set. Paths of other user accounts are shown as `~other` and your own home as `~`. Sharing a report: `--redact` replaces each path with its file name (the class stays), the git name and the gh login with `(hidden)`, keeps only the `github.com` host, and drops text that a tool printed (it can contain paths and names); the findings are built after that, so they cannot carry a hidden value. `--markdown` always redacts and prints one heading and one fenced block (backticks are replaced, so no value can break out of it); it cannot be combined with `--json`. `--fail-on LEVEL` (`info`, `review` or `warn`) sets `ok` to false and exits 1 when a finding reaches that level, for scripts and CI; without it findings never change the exit code. Exit codes: `0` success, `1` a finding reached `--fail-on` or interrupted with Ctrl+C (the report is incomplete), `2` usage error.

## Install

Download the latest release from the [Releases page](https://github.com/hirad121/hirad/releases) and check the file against `SHA256SUMS` (on Windows: `Get-FileHash .\hirad-<version>-windows-amd64.zip -Algorithm SHA256`).

- Windows (x64): unzip `hirad-<version>-windows-amd64.zip` and put `hirad.exe` in a folder on your `PATH`.
- Linux (x64): `tar -xzf hirad-<version>-linux-amd64.tar.gz` and put `hirad` in a folder on your `PATH`.

Then run `hirad version` and `hirad doctor`.

## Limits

- Early software: only `hirad help`, `hirad version` and `hirad doctor` exist so far.
- HiradVC (planned) is **not** compatible with Git, GitHub or any Git hosting, and does
  not replace real Git.
- Platforms: Windows and Linux (x64). Output language: English.
- `hirad doctor` reports what is installed; it never installs or fixes anything.

## Build and test

```
go build -o hirad ./cmd/hirad
go test ./...

# with version info, like a release build (Linux/macOS, or Git Bash on Windows):
bash scripts/build.sh linux amd64 0.0.0-dev hirad
```

On Windows, `bash` in PowerShell may be WSL's bash, which has no Go. Use Git Bash instead:

```
& 'C:\Program Files\Git\bin\bash.exe' scripts/build.sh windows amd64 0.0.0-dev hirad.exe
```

Before pushing, run every check CI runs (formatting, vet for all platforms, tests, build, and a smoke test of the real binary):

```
bash scripts/check.sh              # add --quick to skip the other platforms, --no-race without a C compiler
```

## License

Apache-2.0, see [LICENSE](LICENSE). Copyright 2026 hirad121.

Security reports: see [SECURITY.md](SECURITY.md). Contributing: see [CONTRIBUTING.md](CONTRIBUTING.md).
