#!/usr/bin/env bash
# Checks the light pre-push check's choice of tests: scripts/light-packages.sh
# on changed paths, its refusal to guess when git or go fails, and that
# scripts/test.sh runs exactly the packages it is given in both passes, and
# every package when given none. CI runs it in the quality job.
set -euo pipefail

cd "$(dirname "$0")/.."
repo=$PWD

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fail() {
  printf '%s\n' "$@" >&2
  exit 1
}

all=$(go list -f '{{.ImportPath}}' ./... | sed "s|^$(go list -m)/|./|" | LC_ALL=C sort | paste -sd ' ' -)

expect() { # changed-paths(space separated) want(space separated)
  local got
  # shellcheck disable=SC2086 # one path per word
  got=$(printf '%s\n' $1 | bash scripts/light-packages.sh | paste -sd ' ' -)
  [[ "$got" == "$2" ]] || fail "$1: selected '$got', want '$2'"
}

# Every package: how tests are built or run, and a package that is gone.
expect go.mod "$all"
expect scripts/test.sh "$all"
expect gone/gone.go "$all"
# A package and everything whose tests depend on it.
expect cmd/skillgen/main_test.go ./cmd/skillgen
expect presentationplugin/assets/builtin/x.json './cmd/capsulectl-presentation ./presentationplugin'
cli_users='./cli ./cmd/capsulectl ./cmd/capsulectl-presentation ./presentationplugin'
expect cli/testdata/countersign-v1.json "$cli_users"
expect settlement/testdata/vectors/cases.json "$cli_users ./settlement"
# Files tests read or build from outside their package.
with_skillgen='./cli ./cmd/capsulectl ./cmd/capsulectl-presentation ./cmd/skillgen ./presentationplugin'
expect schemas/skill-spec-v0.json "$with_skillgen"
expect skills/capsulectl/SKILL.md "$with_skillgen"
expect Makefile "$cli_users"
expect .github/workflows/release.yml "$cli_users"
# Prose reaches no package.
expect 'README.md CONTRIBUTING.md docs/design/x.md changelog.d/x.md' ''

# The walk test the light check always runs still has that name: `go test -run`
# passes when nothing matches.
grep -q '^func TestCoreNamesNoCompanyPlugin(' cli/neutral_names_test.go ||
  fail "TestCoreNamesNoCompanyPlugin is gone: update scripts/check.sh --light"

# A git or go failure is a failure, not an empty selection.
git init -q "$work/repo"
mkdir "$work/repo/scripts"
cp scripts/light-packages.sh "$work/repo/scripts/"
g() { git -C "$work/repo" -c user.name=t -c user.email=t@example.test -c commit.gpgsign=false -c core.hooksPath=/dev/null "$@"; }
g commit -q --allow-empty -m one
g branch other
g checkout -q --orphan unrelated
g commit -q --allow-empty -m two
if bash "$work/repo/scripts/light-packages.sh" --since other >/dev/null 2>&1; then
  fail "no common ancestor must fail"
fi
mkdir "$work/broken" "$work/fake"
printf '#!/bin/sh\nexit 1\n' >"$work/broken/go"
chmod +x "$work/broken/go"
if echo cli/cli.go | PATH="$work/broken:$PATH" bash scripts/light-packages.sh >/dev/null 2>&1; then
  fail "a failing go list must fail"
fi

# scripts/test.sh with a go that only records its arguments.
printf '#!/bin/sh\necho "$@" >>"%s"\n' "$work/go.log" >"$work/fake/go"
chmod +x "$work/fake/go"
run_test_sh() {
  : >"$work/go.log"
  PATH="$work/fake:$PATH" CAPSULECTL_CHROME=none CAPSULECTL_TEST_PYTHON=none CAPSULE_CLI_TEST_MYSQL_PORT=1 \
    CAPSULE_TEST_PASS=all CAPSULE_TEST_SHARD="$1" bash "$repo/scripts/test.sh" "${@:2}" >/dev/null 2>&1
}
run_test_sh 1/1 --packages ./settlement ./cmd/skillgen
[[ "$(cat "$work/go.log")" == "test -v -race -count=1 -timeout=15m ./settlement ./cmd/skillgen
test -v -count=1 -timeout=10m ./settlement ./cmd/skillgen" ]] || fail "test.sh --packages ran:" "$(cat "$work/go.log")"
run_test_sh 1/1
[[ "$(cat "$work/go.log")" == "test -v -race -count=1 -timeout=15m ./...
test -v -count=1 -timeout=10m ./..." ]] || fail "test.sh ran:" "$(cat "$work/go.log")"
if run_test_sh 1/2 --packages ./settlement; then
  fail "test.sh must refuse --packages with a shard"
fi

echo "light check test selection: ok"
