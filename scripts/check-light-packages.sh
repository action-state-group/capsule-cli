#!/usr/bin/env bash
# Checks the light pre-push check's choice of tests: scripts/light-packages.sh
# on changed paths, its refusal to guess when git or go fails, and that
# scripts/test.sh runs exactly the packages it is given in both passes, and
# every package when given none, and removes its MySQL container when a run is
# cancelled while docker is still creating it. CI runs it in the quality job.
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

# Every package for the module files.
expect go.mod "$all"
expect 'settlement/settlement_test.go go.sum' "$all"
# The deepest package directory holding each file, and nothing that only
# imports, builds or reads it.
expect settlement/settlement_test.go ./settlement
expect 'settlement/testdata/vectors/cases.json judge/testdata/x.json judge/x.go' './judge ./settlement'
expect presentationplugin/assets/builtin/x.json ./presentationplugin
expect cmd/skillgen/main_test.go ./cmd/skillgen
# A file in no package directory reaches none.
expect 'README.md Makefile scripts/test.sh docs/design/x.md /review.md -x.md' ''

# The walk test the light check always runs still has that name: `go test -run`
# passes when nothing matches.
grep -q '^func TestCoreNamesNoCompanyPlugin(' neutralnames/neutral_names_test.go ||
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
# A non-ASCII path, which git quotes unless asked not to, still finds its
# package.
mkdir -p "$work/repo/pkg/testdata"
printf 'module example.test/m\n\ngo 1.22\n' >"$work/repo/go.mod"
printf 'package pkg\n' >"$work/repo/pkg/pkg.go"
g add go.mod pkg scripts
g commit -q -m three
g branch base
: >"$work/repo/pkg/testdata/é.json"
got=$(bash "$work/repo/scripts/light-packages.sh" --since base | paste -sd ' ' -)
[[ "$got" == ./pkg ]] || fail "a non-ASCII path selected '$got', want './pkg'"
# A package at the module root, which this repository has none of.
printf 'package m\n' >"$work/repo/root_test.go"
got=$(bash "$work/repo/scripts/light-packages.sh" --since base | paste -sd ' ' -)
[[ "$got" == '. ./pkg' ]] || fail "a root package file selected '$got', want '. ./pkg'"
got=$(echo go.mod | bash "$work/repo/scripts/light-packages.sh" | paste -sd ' ' -)
[[ "$got" == '. ./pkg' ]] || fail "go.mod with a root package selected '$got', want '. ./pkg'"

mkdir "$work/broken" "$work/fake"
printf '#!/bin/sh\nexit 1\n' >"$work/broken/go"
chmod +x "$work/broken/go"
if echo settlement/x.go | PATH="$work/broken:$PATH" bash scripts/light-packages.sh >/dev/null 2>&1; then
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

# scripts/test.sh with a docker whose daemon, in a process group of its own,
# registers the container and its anonymous volume only once released, whether
# or not the client that asked is still alive.
mkdir "$work/docker"
cat >"$work/docker/docker" <<'STUB'
#!/usr/bin/env bash
case "$1" in
image) ;;
inspect)
  [[ "$3" == *Health* ]] && echo healthy || echo 1
  ;;
run)
  name=unnamed
  while (($#)); do
    [[ "$1" != --name ]] || name=$2
    shift
  done
  set -m
  (
    until [[ -e "$STATE/release" ]]; do
      [[ -d "$STATE" ]] || exit # the check gave up and removed its files
      sleep 0.05
    done
    echo "$name" >"$STATE/container"
    echo "$name" >"$STATE/volume"
    : >"$STATE/registered"
  ) </dev/null >/dev/null 2>&1 &
  set +m
  : >"$STATE/creating"
  # The client: a plain shell, which a signal to its process group ends.
  exec bash -c 'until [[ -e "$STATE/registered" || ! -d "$STATE" ]]; do sleep 0.05; done
    exit "${RUN_STATUS:-0}"'
  ;;
rm)
  : >"$STATE/removal"
  [[ -z "${RM_STATUS:-}" ]] || exit "$RM_STATUS"
  [[ " $* " != *" $(cat "$STATE/container" 2>/dev/null) "* ]] || {
    rm -f "$STATE/container"
    [[ " $* " != *" --volumes "* ]] || rm -f "$STATE/volume"
  }
  ;;
*) exit 1 ;;
esac
STUB
chmod +x "$work/docker/docker"

await() { # what command...
  local what=$1 i
  shift
  for ((i = 0; i < 200; i++)); do
    ! "$@" 2>/dev/null || return 0
    sleep 0.05
  done
  fail "timed out waiting for $what" "$(cat "$STATE/log")"
}
waiting_or_gone() { grep -q '^Waiting for docker' "$STATE/log" || ! kill -0 "$run"; }

start_test_sh() { # case-name run-status
  export STATE="$work/state-$1"
  mkdir "$STATE"
  set -m # its own process group, with SIGINT not ignored
  env -u CAPSULE_CLI_TEST_MYSQL_PORT PATH="$work/docker:$work/fake:$PATH" RUN_STATUS="$2" \
    CAPSULECTL_CHROME=none CAPSULECTL_TEST_PYTHON=none \
    bash "$repo/scripts/test.sh" >"$STATE/log" 2>&1 &
  run=$!
  set +m
  await "docker run" test -e "$STATE/creating"
}
finish_test_sh() { # case-name want-status
  local status=0
  : >"$STATE/release"
  wait "$run" || status=$?
  await "the registration" test -e "$STATE/registered"
  [[ "$status" == "$2" ]] || fail "$1: test.sh exited $status, want $2" "$(cat "$STATE/log")"
  [[ ! -e "$STATE/container" ]] || fail "$1: test.sh left its container"
  [[ ! -e "$STATE/volume" ]] || fail "$1: test.sh left its anonymous volume"
}

for case in INT:130 TERM:143 HUP:129 INT,INT:130; do
  signals=${case%:*}
  start_test_sh "$signals" 0
  kill -s "${signals%,*}" -- "-$run"
  # Release only after cleanup is waiting, or after a test.sh that does not
  # wait has exited: a one-shot removal then runs before the registration.
  await "the cancel" waiting_or_gone
  # A second signal does not cut the cleanup short.
  [[ "$signals" != *,* ]] || kill -s "${signals#*,}" -- "-$run"
  finish_test_sh "$signals" "${case#*:}"
done
# docker creates the container, then fails to start it.
start_test_sh failed-start 42
finish_test_sh failed-start 42
# A removal that fails is reported: it keeps a failing run's status, and fails
# a run that otherwise passed.
export RM_STATUS=1
start_test_sh failed-removal 42
: >"$STATE/release"
status=0
wait "$run" || status=$?
[[ "$status" == 42 ]] || fail "failed-removal: test.sh exited $status, want 42" "$(cat "$STATE/log")"
grep -q '^Could not remove capsule-cli-test-' "$STATE/log" || fail "failed-removal: not reported" "$(cat "$STATE/log")"
# A run that passes: a healthy container and a go that succeeds.
export STATE="$work/state-passing"
mkdir "$STATE"
: >"$STATE/release"
status=0
env -u CAPSULE_CLI_TEST_MYSQL_PORT PATH="$work/docker:$work/fake:$PATH" CAPSULECTL_CHROME=none \
  CAPSULECTL_TEST_PYTHON=none bash scripts/test.sh >"$STATE/log" 2>&1 || status=$?
[[ "$status" == 1 ]] || fail "passing run, failed removal: test.sh exited $status, want 1" "$(cat "$STATE/log")"
grep -q '^Could not remove capsule-cli-test-' "$STATE/log" || fail "passing run: not reported" "$(cat "$STATE/log")"
unset RM_STATUS
# A temporary log that cannot be removed does not keep the container.
export STATE="$work/state-stuck-log"
mkdir "$STATE" "$work/stuck-log"
: >"$STATE/release"
printf '#!/bin/sh\necho "$STATE/go-test.log"\n' >"$work/stuck-log/mktemp"
printf '#!/bin/sh\n[ "$*" != "-f $STATE/go-test.log" ] || exit 1\nexec /bin/rm "$@"\n' >"$work/stuck-log/rm"
chmod +x "$work/stuck-log/mktemp" "$work/stuck-log/rm"
env -u CAPSULE_CLI_TEST_MYSQL_PORT PATH="$work/stuck-log:$work/docker:$work/fake:$PATH" CAPSULECTL_CHROME=none \
  CAPSULECTL_TEST_PYTHON=none bash scripts/test.sh >"$STATE/out" 2>&1 ||
  fail "a stuck log failed test.sh" "$(cat "$STATE/out")"
[[ -e "$STATE/registered" && ! -e "$STATE/container" && ! -e "$STATE/volume" ]] ||
  fail "a stuck log: test.sh left its container" "$(cat "$STATE/out")"
# No random name, no removal: cleanup never acts on part of a name.
export STATE="$work/state-no-name"
mkdir "$STATE" "$work/no-od"
printf '#!/bin/sh\nexit 1\n' >"$work/no-od/od"
chmod +x "$work/no-od/od"
if env -u CAPSULE_CLI_TEST_MYSQL_PORT PATH="$work/no-od:$work/docker:$work/fake:$PATH" CAPSULECTL_CHROME=none \
  CAPSULECTL_TEST_PYTHON=none bash scripts/test.sh >"$STATE/log" 2>&1; then
  fail "a failing od must fail test.sh"
fi
[[ ! -e "$STATE/removal" && ! -e "$STATE/creating" ]] || fail "test.sh used docker without a name"

echo "light check test selection: ok"
