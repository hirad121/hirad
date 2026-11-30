#!/usr/bin/env bash
# Run the checks every change must pass before it is pushed (the same gates as CI).
# Usage: bash scripts/check.sh [--quick] [--no-race]
#   --quick    skip vetting the other platforms
#   --no-race  run the tests without the race detector (it needs a C compiler)
# Works on Linux, macOS and Git Bash on Windows. Changes nothing in the repository.
set -u
cd "$(dirname "$0")/.."

quick=0 race=1
for arg in "$@"; do
  case "$arg" in
    --quick) quick=1 ;;
    --no-race) race=0 ;;
    -h | --help) sed -n '2,6p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "check.sh: unknown option '$arg'" >&2; exit 2 ;;
  esac
done

if ! git rev-parse --git-dir > /dev/null 2>&1; then
  echo "check.sh: run it inside the git checkout (the build and hygiene checks use git)" >&2
  exit 2
fi

failed=0
pass() { echo "ok    $1"; }
fail() { echo "FAIL  $1"; failed=1; }
# run NAME CMD...: run a command, show its output only when it fails.
run() {
  local name="$1" out
  shift
  if out="$("$@" 2>&1)"; then pass "$name"; else fail "$name"; printf '%s\n' "$out" | sed 's/^/      /'; fi
}

# 1. Formatting: any output from gofmt is a failure.
fmt="$(gofmt -l .)"
if [ -z "$fmt" ]; then pass "gofmt"; else fail "gofmt (run gofmt -w on these files)"; printf '%s\n' "$fmt" | sed 's/^/      /'; fi

# 2. Static checks, then every other target (build-tagged files are skipped by a host vet).
run "go vet" go vet ./...
if [ "$quick" -eq 0 ]; then
  for target in windows/amd64 windows/arm64 darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 freebsd/amd64; do
    run "go vet $target" env GOOS="${target%/*}" GOARCH="${target#*/}" CGO_ENABLED=0 go vet ./...
  done
fi

# 3. Tests; the race detector needs cgo and a C compiler.
test_args=(./...)
if [ "$race" -eq 1 ]; then
  if [ "$(go env CGO_ENABLED)" = "1" ] && { command -v gcc > /dev/null 2>&1 || command -v cc > /dev/null 2>&1; }; then
    test_args=(-race ./...)
  else
    echo "note  race detector skipped (no C compiler); CI runs it"
  fi
fi
run "go test ${test_args[*]}" go test -count=1 "${test_args[@]}"
run "go build" go build ./...

# 4. Repository hygiene on tracked files.
# Committed content only (`i/` = the index); a Windows checkout may add CRLF to the work tree.
# Not `grep $'\r'`: Git Bash's grep drops the CR from the pattern and matches every file.
crlf="$(git ls-files --eol '*.go' '*.sh' '*.yml' | grep -E 'i/(crlf|mixed)' | cut -f2)"
if [ -z "$crlf" ]; then pass "no CRLF in Go, shell and YAML files"; else fail "CRLF line endings"; printf '%s\n' "$crlf" | sed 's/^/      /'; fi
en="$(printf '\xe2\x80\x93')" em="$(printf '\xe2\x80\x94')"
dashes="$(git grep -nIF -e "$en" -e "$em" 2> /dev/null)"
if [ -z "$dashes" ]; then pass "no en or em dash in tracked files"; else fail "en or em dash (use a plain hyphen)"; printf '%s\n' "$dashes" | sed 's/^/      /'; fi

# 5. Build the real binary the way releases are built, then try it.
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
goos="$(go env GOOS)"
bin="$tmp/hirad$(go env GOEXE)"
if out="$(bash scripts/build.sh "$goos" "$(go env GOARCH)" 0.0.0-check "$bin" 2>&1)"; then
  pass "scripts/build.sh"
  run "hirad help and version" bash -c "'$bin' help > /dev/null && '$bin' version > /dev/null"
  run "hirad env (text and JSON, exit 0)" bash -c "'$bin' env > /dev/null && '$bin' env --json | grep -q '\"schema_version\": 1'"
  run "hirad env --markdown is one fenced block" bash -c "[ \$('$bin' env --markdown | grep -c '^\`\`\`') -eq 2 ]"
  run "hirad env --fail-on exits 0 or 1, a bad level 2" bash -c "'$bin' env --fail-on warn > /dev/null; [ \$? -le 1 ] && { '$bin' env --fail-on nope > /dev/null 2>&1; [ \$? -eq 2 ]; }"
  run "hirad rejects an unknown command with exit 2" bash -c "'$bin' bogus > /dev/null 2>&1; [ \$? -eq 2 ]"
  run "hirad doctor exits 0 or 1" bash -c "'$bin' doctor > /dev/null; [ \$? -le 1 ]"
  if [ "$goos" != "windows" ]; then
    run "hirad env with an empty environment" env -i "$bin" env
    longpath=""
    for i in $(seq 1 600); do longpath="$longpath/nope$i:"; done
    run "hirad env with a 600-entry PATH, a relative and an empty entry" env PATH="$longpath.::$PATH" "$bin" env --json
  fi
else
  fail "scripts/build.sh"
  printf '%s\n' "$out" | sed 's/^/      /'
fi

echo
if [ "$failed" -eq 0 ]; then echo "all checks passed"; else echo "some checks FAILED"; fi
exit "$failed"
