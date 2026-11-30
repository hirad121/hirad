# Changelog

All notable changes are listed here. Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/);
versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Changed
- `hirad doctor`: on macOS, `git`, `python3` and `pip` are not run when they are developer-tool shims and developer tools cannot be confirmed (they would open an install dialog). JSON output keeps `>`, `<` and `&` unescaped.

### Added
- `hirad env [--json | --markdown] [--online] [--redact] [--fail-on LEVEL]` (in development): read-only machine facts for people and AI agents. Only the
  OS, architecture (including emulation), shell, terminal, console encoding, elevation, WSL, container and tools on PATH so far, plus git identity and line endings, the folder kind and the GitHub CLI login with `--online` (every copy, its origin, the first one's version; a Store alias, the WSL launcher, a batch file or a macOS shim without developer tools is never run); the
  JSON schema is a draft until it ships in a release. `--redact` hides paths (file name only), the git name, the gh login, a non-github.com host and text printed by tools; `--markdown` prints a redacted block for pasting; `--fail-on info|review|warn` exits 1 when a finding reaches the level.

## [0.1.0] - 2026-11-29

First release.

### Added
- `hirad help` and `hirad version`.
- `hirad doctor [group] [--json]`: read-only checks for Git, winget (Windows only), Python
  and pip, with fix hints, per-check timeouts, Ctrl+C support and stable exit codes.
- `--json` output, `schema_version` 1.
- Windows (x64) zip and Linux (x64) tar.gz builds, with `SHA256SUMS`.

[Unreleased]: https://github.com/hirad121/hirad/compare/hirad-v0.1.0...HEAD
[0.1.0]: https://github.com/hirad121/hirad/releases/tag/hirad-v0.1.0
