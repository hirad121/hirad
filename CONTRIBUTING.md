# Contributing

Hirad is early and small. Issues and suggestions are welcome; please open an issue before
starting a large change.

## Build and test

```
gofmt -l .          # must print nothing
go vet ./...
go test ./...
go build ./...
```

`bash scripts/check.sh` runs all of these (and vets every platform, tests with `-race` when a C compiler exists, and smoke-tests the built binary) in one go; run it before you push.

CI runs the same checks on Windows and Linux, plus `go test -race` and `govulncheck`.

## Rules

- Keep changes small, simple and tested. Follow the existing structure (`internal/check`
  runs checks, `internal/doctor` defines them, `internal/cli` handles the command line).
- `hirad doctor` stays read-only: no installing, updating, starting services, telemetry or
  uploads. Programs and arguments are fixed in code, never built from user input.
- No new dependency without discussing it first. The standard library is preferred.
- Output goes to stdout, errors to stderr, and the exit codes (0, 1, 2, 3) are stable.
  The `--json` schema is versioned: a change that renames or removes a key needs a new
  `schema_version` (the golden test in `internal/doctor/json_test.go` guards this).
- Never commit secrets, tokens or personal data.
