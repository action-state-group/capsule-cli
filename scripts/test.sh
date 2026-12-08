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

# The page tests open their pages in Chrome (CAPSULECTL_CHROME), and the
# Go/Python agreement tests run the Python verifiers pinned in
# scripts/python-verifiers.txt (CAPSULECTL_TEST_PYTHON). Both belong to the
# complete suite: a run without them fails here, as one without Docker does,
# rather than skipping those tests. A plain `go test` without the variables
# still skips them.
if [[ -z "${CAPSULECTL_CHROME:-}" ]]; then
  # shellcheck source=scripts/lib/page-checks.sh
  source scripts/lib/page-checks.sh
  find_chrome || {
    printf '%s\n' 'Chrome or Chromium is required for the complete test suite (set CAPSULECTL_CHROME).' >&2
    exit 1
  }
  export CAPSULECTL_CHROME="$chrome"
fi
if [[ -z "${CAPSULECTL_TEST_PYTHON:-}" ]]; then
  CAPSULECTL_TEST_PYTHON=$(bash scripts/python-verifiers.sh)
  export CAPSULECTL_TEST_PYTHON
fi
printf 'Chrome: %s\nPython verifiers: %s\n' "$CAPSULECTL_CHROME" "$CAPSULECTL_TEST_PYTHON"

# CI supplies isolated MySQL and PostgreSQL services. Local runs create and
# clean up their own containers rather than silently skipping the integration
# tests.
containers=()
create=""
log=""
cleanup() {
  local status=$?
  # A second Ctrl-C must not cut the removal short.
  trap '' INT TERM HUP
  for container in ${containers[@]+"${containers[@]}"}; do
    # The daemon can register the container after a cancel, so a removal that
    # runs before `docker run` returns can find nothing and leave it behind.
    if [[ -n "$create" ]] && kill -0 "$create" 2>/dev/null; then
      printf 'Waiting for docker to start %s before removing it.\n' "$container" >&2
      wait "$create" || true
    fi
    # --volumes: the image's data directory is an anonymous volume.
    # A failed removal fails a passing run, and keeps any other exit status.
    docker rm --force --volumes "$container" >/dev/null || {
      printf 'Could not remove %s.\n' "$container" >&2
      ((status != 0)) || status=1
    }
  done
  # After the containers: nothing that can fail comes before its removal.
  [[ -z "$log" ]] || rm -f "$log" || true
  exit "$status"
}
trap cleanup EXIT
cancel_on_signals() {
  trap 'exit 130' INT
  trap 'exit 143' TERM
  trap 'exit 129' HUP
}
cancel_on_signals

# start_service PORT IMAGE HEALTHCMD ENV...: a disposable server, whose
# loopback port is left in $published.
published=""
start_service() {
  local port=$1 image=$2 health=$3 suffix container cancelled ready attempt
  shift 3
  local env=()
  while (($#)); do
    env+=(--env "$1")
    shift
  done
  command -v docker >/dev/null || {
    printf '%s\n' 'Docker is required for the complete test suite.' >&2
    exit 1
  }
  # Pulled here, in the foreground, so that a download can still be cancelled.
  docker image inspect "$image" >/dev/null 2>&1 || docker pull "$image" >&2
  # Until $! is recorded, a signal is only noted: cleanup needs that pid.
  cancelled=""
  trap 'cancelled=130' INT
  trap 'cancelled=143' TERM
  trap 'cancelled=129' HUP
  # Unique, because cleanup removes whatever container holds this name.
  # It is listed only once the whole name is known.
  suffix=$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')
  container="capsule-cli-test-$suffix"
  containers+=("$container")
  # set -m gives docker its own process group: a signal to this script's group
  # does not kill the client while the daemon is still creating the container.
  set -m
  docker run --detach --rm --name "$container" \
    --publish "127.0.0.1::$port" \
    "${env[@]}" \
    --health-cmd="$health" \
    --health-interval=2s --health-timeout=2s --health-retries=45 \
    "$image" </dev/null >/dev/null &
  create=$!
  set +m
  cancel_on_signals
  if [[ -n "$cancelled" ]]; then
    exit "$cancelled"
  fi
  wait "$create"
  ready=false
  for ((attempt = 0; attempt < 90; attempt++)); do
    if [[ "$(docker inspect --format '{{.State.Health.Status}}' "$container")" == healthy ]]; then
      ready=true
      break
    fi
    sleep 2
  done
  if [[ "$ready" != true ]]; then
    printf '%s did not become healthy.\n' "$image" >&2
    docker logs "$container" >&2
    exit 1
  fi
  published=$(docker inspect --format "{{(index (index .NetworkSettings.Ports \"$port/tcp\") 0).HostPort}}" "$container")
}

if [[ -z "${CAPSULE_CLI_TEST_MYSQL_PORT:-}" ]]; then
  start_service 3306 mysql:8.4 'mysqladmin ping --silent' \
    MYSQL_ALLOW_EMPTY_PASSWORD=yes MYSQL_DATABASE=capsule_cli_test
  export CAPSULE_CLI_TEST_MYSQL_PORT="$published"
fi
if [[ -z "${CAPSULE_CLI_TEST_POSTGRES_PORT:-}" ]]; then
  # Over TCP: the server the image runs while it initializes does not listen.
  start_service 5432 postgres:17 'pg_isready --host=127.0.0.1' \
    POSTGRES_HOST_AUTH_METHOD=trust POSTGRES_DB=capsule_cli_test
  export CAPSULE_CLI_TEST_POSTGRES_PORT="$published"
fi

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

printf 'Running the tests of %s (MySQL on loopback port %s, PostgreSQL on %s)\n' "${packages[*]}" "$CAPSULE_CLI_TEST_MYSQL_PORT" "$CAPSULE_CLI_TEST_POSTGRES_PORT"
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
