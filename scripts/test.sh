#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

# Which pass and shard to run (see below), checked before any server starts.
pass="${CAPSULE_TEST_PASS:-all}"
shard="${CAPSULE_TEST_SHARD:-1/1}"
budget="${CAPSULE_TEST_BUDGET:-420}"
case "$pass" in all | race | plain) ;; *)
  printf 'CAPSULE_TEST_PASS must be race, plain or all, not %s\n' "$pass" >&2
  exit 1
  ;;
esac
if [[ ! "$shard" =~ ^([0-9]+)/([0-9]+)$ ]] || ((BASH_REMATCH[1] < 1 || BASH_REMATCH[1] > BASH_REMATCH[2])); then
  printf 'CAPSULE_TEST_SHARD must be i/n with 1 <= i <= n, not %s\n' "$shard" >&2
  exit 1
fi
shard_index=${BASH_REMATCH[1]}
shard_count=${BASH_REMATCH[2]}

# `--packages ./a ./b`, last on the command line, runs only those packages
# (the light check, scripts/check.sh --light). An argument, not a variable, so
# nothing inherited narrows the complete suite.
packages=(./...)
if [[ "${1:-}" == --packages ]]; then
  shift
  if (($# == 0 || shard_count > 1)); then
    printf '%s\n' '--packages needs at least one package, and no shard.' >&2
    exit 1
  fi
  packages=("$@")
  set --
fi

# The page tests open their pages in Chrome (CAPSULECTL_CHROME). It belongs to
# the complete suite: a run without it fails here rather than skipping those
# tests. A plain `go test` without the variable still skips them.
if [[ -z "${CAPSULECTL_CHROME:-}" ]]; then
  # shellcheck source=scripts/lib/page-checks.sh
  source scripts/lib/page-checks.sh
  find_chrome || {
    printf '%s\n' 'Chrome or Chromium is required for the complete test suite (set CAPSULECTL_CHROME).' >&2
    exit 1
  }
  export CAPSULECTL_CHROME="$chrome"
fi
printf 'Chrome: %s\n' "$CAPSULECTL_CHROME"

log=""
cleanup() {
  local status=$?
  # A second Ctrl-C must not cut the removal short.
  trap '' INT TERM HUP
  [[ -z "$log" ]] || rm -f "$log" || true
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

# Other arguments are passed to go test. Two passes: every case under the race
# detector, then every case without it.
#
# CI runs the passes as separate jobs and splits the race pass across several:
#   CAPSULE_TEST_PASS=race|plain   one pass only (default: both)
#   CAPSULE_TEST_SHARD=i/n         only the top-level tests in shard i of n
# The shards are cut by time: each test, heaviest first, goes to the shard with
# the least time so far (scripts/shard-tests.sh), using the seconds in
# scripts/test-weights-plain for the plain pass and scripts/test-weights
# otherwise; scripts/test-weights.sh refreshes both from CI runs.
# New tests spread over the shards until the next refresh. Every shard computes
# the same split from the sorted `go test -list` output, so the n shards
# together run every test; a name two packages share runs in each.
# Each pass ends with its per-package times and slowest tests, and warns when
# a package takes longer than CAPSULE_TEST_BUDGET seconds (default 420).
# One module: the repository root. The first-party plugins test in their own
# repositories (capsule-cli#326).
modules=(.)
run=()
if ((shard_count > 1)); then
  listed=$(for m in "${modules[@]}"; do (cd "$m" && go test -list '.*' ./...); done)
  # Plain times differ too much from race times to share a split.
  weights=scripts/test-weights
  [[ "$pass" != plain || ! -f "$weights-plain" ]] || weights="$weights-plain"
  [[ -f "$weights" ]] || weights=/dev/null
  names=$(printf '%s\n' "$listed" | grep -E '^(Test|Example|Fuzz)' | sort -u |
    bash scripts/shard-tests.sh "$shard_index" "$shard_count" "$weights")
  if [[ -z "$names" ]]; then
    printf 'Shard %s has no tests.\n' "$shard" >&2
    exit 1
  fi
  printf 'Shard %s: %d top-level tests\n' "$shard" "$(printf '%s\n' "$names" | wc -l)"
  run=(-run "^($(printf '%s\n' "$names" | paste -sd '|' -))\$")
fi

log=$(mktemp)

# go test with -v, teed to $log; then the pass's per-package times and its
# slowest top-level tests, from that log.
timed() {
  local label=$1 status=0
  shift
  go test -v "$@" 2>&1 | tee "$log" || status=$?
  printf '\n== %s: per-package time (budget %ss) ==\n' "$label" "$budget"
  awk -v budget="$budget" '$1 ~ /^(ok|FAIL)$/ && $2 ~ /\// && $3 ~ /s$/ {
    t = $3; sub(/s$/, "", t); printf "%9.1fs  %s  %s\n", t, $1, $2
    if (t + 0 > budget + 0) printf "::warning::%s took %.0fs, over the %ss budget\n", $2, t, budget
  }' "$log"
  printf '== %s: slowest tests ==\n' "$label"
  awk '/^--- (PASS|FAIL)/ { t = $4; gsub(/[()s]/, "", t); printf "%9.2fs  %s  %s\n", t, $2, $3 }' "$log" |
    sort -rn | awk 'NR <= 15'
  return "$status"
}

printf 'Running the tests of %s\n' "${packages[*]}"
status=0
for m in "${modules[@]}"; do
  if [[ "$pass" != plain ]]; then
    (cd "$m" && timed "race $shard ($m)" ${@+"$@"} ${run[@]+"${run[@]}"} -race -count=1 -timeout=15m "${packages[@]}") || status=$?
  fi
  if [[ "$pass" != race ]]; then
    (cd "$m" && timed "plain $shard ($m)" ${@+"$@"} ${run[@]+"${run[@]}"} -count=1 -timeout=10m "${packages[@]}") || status=$?
  fi
done
exit "$status"
