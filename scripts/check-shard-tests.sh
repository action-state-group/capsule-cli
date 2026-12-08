#!/usr/bin/env bash
# Checks scripts/shard-tests.sh on small inputs: the shards are disjoint, cover
# every name, balance the listed times, and spread names with no time or no
# weights file. CI runs it in the quality job.
set -euo pipefail

cd "$(dirname "$0")/.."

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

check() { # label weights-file shard-count names-file
  local label=$1 weights=$2 n=$3 names=$4 i
  : >"$work/all"
  for ((i = 1; i <= n; i++)); do
    bash scripts/shard-tests.sh "$i" "$n" "$weights" <"$names" >"$work/s$i"
    if [[ ! -s "$work/s$i" ]]; then
      printf '%s: shard %d/%d is empty\n' "$label" "$i" "$n" >&2
      exit 1
    fi
    cat "$work/s$i" >>"$work/all"
  done
  if ! diff <(sort "$work/all") "$names" >/dev/null; then
    printf '%s: the shards do not run each name exactly once\n' "$label" >&2
    exit 1
  fi
}

printf 'TestA\nTestB\nTestC\nTestD\nTestE\nTestF\nTestG\n' >"$work/names"
printf '# comment\n30 TestA\n10 TestB\n10 TestC\n10 TestD\n0.00 TestE\n' >"$work/weights"

# Listed, partly listed, all-zero and absent weights.
check listed "$work/weights" 3 "$work/names"
check missing /dev/null 3 "$work/names"
printf '0.00 TestA\n0.00 TestB\n0.00 TestC\n0.00 TestD\n0.00 TestE\n0.00 TestF\n0.00 TestG\n' >"$work/zero"
check zero "$work/zero" 7 "$work/names"

# The exact split: the 30s test alone, the 10s spread, then the unlisted tests
# (2s each) and the zero-time one on the lightest shards. A split by name would
# put TestA, TestD and TestG together.
want=("TestA" "TestB TestD" "TestC TestF TestG TestE")
for i in 1 2 3; do
  got=$(bash scripts/shard-tests.sh "$i" 3 "$work/weights" <"$work/names" | paste -sd ' ' -)
  if [[ "$got" != "${want[i - 1]}" ]]; then
    printf 'shard %d/3 is "%s", want "%s"\n' "$i" "$got" "${want[i - 1]}" >&2
    exit 1
  fi
done

# scripts/test.sh gives the plain pass its own weights and every other pass
# scripts/test-weights. It runs here in a copy, with a stand-in go.
mkdir "$work/repo" "$work/repo/scripts" "$work/bin"
cp scripts/test.sh scripts/shard-tests.sh "$work/repo/scripts/"
printf '#!/bin/sh\nif [ "$2" = -list ]; then printf "TestA\\nTestB\\nTestC\\n"; else for a; do echo "ARG $a"; done; fi\n' >"$work/bin/go"
chmod +x "$work/bin/go"
printf '30 TestA\n1 TestB\n1 TestC\n' >"$work/repo/scripts/test-weights"
printf '1 TestA\n1 TestB\n30 TestC\n' >"$work/repo/scripts/test-weights-plain"

picks() { # pass want
  local got
  got=$(PATH="$work/bin:$PATH" CAPSULECTL_CHROME=x CAPSULECTL_TEST_PYTHON=x \
    CAPSULE_CLI_TEST_MYSQL_PORT=1 CAPSULE_CLI_TEST_POSTGRES_PORT=1 \
    CAPSULE_TEST_PASS="$1" CAPSULE_TEST_SHARD=1/2 bash "$work/repo/scripts/test.sh" |
    grep -F 'ARG ^(' | head -n 1)
  if [[ "$got" != "ARG ^($2)\$" ]]; then
    printf '%s pass shard 1/2 runs "%s", want %s\n' "$1" "$got" "$2" >&2
    exit 1
  fi
}
picks plain TestC
picks race TestA
rm "$work/repo/scripts/test-weights-plain"
picks plain TestA
printf 'shard-tests: ok\n'
