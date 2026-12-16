#!/usr/bin/env bash
# check.sh -- the local checks (`make check`, `make check-light`).
#
# `scripts/check.sh --light` is the check before every push (.asg-local-check):
#
#   - the quality job's checks and the changelog-fragments workflow;
#   - the repository walk test (it reads nearly every file);
#   - plain and race passes of the Go packages holding a file changed since it
#     left origin/main (scripts/light-packages.sh), through scripts/test.sh.
#
# The rest of the suite is CI's: pull requests run every case without the race
# detector and the report-page job; pushes to main and the nightly add every
# case under it, and a red one opens the ci-red issue.
#
# Without --light it runs every pull request job locally:
#
#   - the quality job's checks;
#   - scripts/test.sh with both passes, unsharded: the race pass (which CI runs
#     on push to main and the nightly), then every case without the race
#     detector (CI's plain shards);
#   - the report page in headless Chrome (CI's report-page job), on the
#     capsulectl this check built;
#   - the changelog-fragments workflow.
#
# seal-pr-capsule is the one pull request job not run here: it seals CI's result
# with the repository's signing keys and tests nothing. Needs Go, python3 and
# network access to github.com (scripts/check-contract-source.sh); to run tests
# also Docker (scripts/test.sh starts a disposable MySQL 8.4 and
# PostgreSQL 17 unless CAPSULE_CLI_TEST_MYSQL_PORT and
# CAPSULE_CLI_TEST_POSTGRES_PORT name them), Chrome or Chromium (the page tests
# and scripts/check-html-render.sh), python3 with venv and, on the first run,
# PyPI (scripts/python-verifiers.sh). Changes no tracked file; exits non-zero
# on the first failing step.
set -euo pipefail
cd "$(dirname "$0")/.."

light=false
case "$#:${1:-}" in
0:) ;;
1:--light) light=true ;;
*)
  echo "usage: scripts/check.sh [--light]" >&2
  exit 2
  ;;
esac

step() { printf '\n== check: %s ==\n' "$*"; }

step no committed env files
bash scripts/check-env-files.sh
step formatting and module files
unformatted=$(gofmt -l .)
if [[ -n "$unformatted" ]]; then
  printf 'gofmt would change:\n%s\n' "$unformatted" >&2
  exit 1
fi
go mod tidy -diff
step the core depends only on neutral modules
bash scripts/check-neutral-deps.sh
step nothing points into the trees that moved out
bash scripts/check-moved-paths.sh --fail
step the test sharding script splits every test once
bash scripts/check-shard-tests.sh
step the light check selects the right tests
bash scripts/check-light-packages.sh
step "the contract case library's pins name the engine's files"
bash scripts/check-contract-source.sh
step no shared module is behind or off the release set
bash scripts/check-release-set.sh
step vet
go vet ./...
step rendered skill files match spec.yaml
go run ./cmd/skillgen --check
go run ./cmd/skillgen --check --spec skills/capsulectl-discover/spec.yaml --skill-md skills/capsulectl-discover/SKILL.md --agents-md skills/capsulectl-discover/AGENTS.md
step build
make build

step changelog fragments
python3 -B .github/changelog_fragments.py check
(cd .github && python3 -B -m unittest test_changelog_fragments)

if $light; then
  step the repository walk test
  go test -count=1 -run '^TestCoreNamesNoCompanyPlugin$' ./neutralnames
  step the packages this change touches
  selected=$(bash scripts/light-packages.sh --since origin/main)
  if [[ -z "$selected" ]]; then
    echo "none: no Go test to run"
  else
    printf '%s\n' "$selected"
    step "tests: race pass, then plain pass, of those packages"
    # shellcheck disable=SC2086 # one package per word
    CAPSULE_TEST_PASS=all CAPSULE_TEST_SHARD=1/1 bash scripts/test.sh --packages $selected
  fi
  step passed
  exit 0
fi

step "tests: race pass, then plain pass"
CAPSULE_TEST_PASS=all CAPSULE_TEST_SHARD=1/1 bash scripts/test.sh

step report page renders and checks itself
# The binary make build just made, never one CAPSULECTL names from elsewhere.
CAPSULECTL="$PWD/capsulectl" bash scripts/check-html-render.sh

step passed
