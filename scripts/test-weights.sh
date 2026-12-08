#!/usr/bin/env bash
# Regenerates the shard weights from a CI run: the seconds each top-level test
# took, which scripts/test.sh uses to cut the shards by time rather than by
# name. A run's race shards give scripts/test-weights, its plain shards
# scripts/test-weights-plain. Run it after a change that moves a lot of test
# time, or when one shard drifts well past the others:
#
#   scripts/test-weights.sh <run-id> [owner/repo]
#
# Pick a green run. A pull-request run has the plain shards only; a run on main
# or a manual run has both. Nothing is written unless every shard of every pass
# in the run succeeded and logged results. A name two packages share gets the
# sum of its times. A skipped or new test is not listed and gets the default
# weight of scripts/shard-tests.sh.
set -euo pipefail

cd "$(dirname "$0")/.."

run=${1:?usage: scripts/test-weights.sh <run-id> [owner/repo]}
repo=${2:-$(gh repo view --json nameWithOwner --jq .nameWithOwner)}

work=$(mktemp -d)
trap 'rm -rf "$work" scripts/test-weights*.new' EXIT

gh run view "$run" --repo "$repo" --json jobs --jq '.jobs[] | [.name, .conclusion] | @tsv' >"$work/jobs"
gh run view "$run" --repo "$repo" --log >"$work/log"

passes=()
for pass in race plain; do
  # The shards the matrix names, those that succeeded, and those whose log
  # holds a test result. Log lines read "<job>\t<step>\t<timestamp> <go test -v
  # output>"; a top-level result has no indentation after the timestamp, a
  # subtest's is indented.
  : >"$work/$pass"
  counts=$(awk -F'\t' -v prefix="test ($pass " -v out="$work/$pass" '
    index($1, prefix) != 1 { next }
    FNR == NR { split($1, a, "/"); want = a[2] + 0; if ($2 == "success") ok++; next }
    { line = $3; sub(/^[^ ]+ /, "", line) }
    line ~ /^--- (PASS|FAIL)/ {
      split(line, f, " "); t = f[4]; gsub(/[()s]/, "", t); sum[f[3]] += t
      if (!($1 in seen)) { seen[$1] = 1; logged++ }
    }
    END {
      for (n in sum) printf "%.2f %s\n", sum[n], n > out
      print want + 0, ok + 0, logged + 0
    }' "$work/jobs" "$work/log")
  read -r want ok logged <<<"$counts"
  ((want > 0)) || continue
  if ((ok != want || logged != want)); then
    printf 'Run %s: of %d %s shards %d succeeded and %d logged results; nothing written.\n' \
      "$run" "$want" "$pass" "$ok" "$logged" >&2
    exit 1
  fi
  passes+=("$pass")
done

if ((${#passes[@]} == 0)); then
  printf 'No test shards in run %s.\n' "$run" >&2
  exit 1
fi
for pass in "${passes[@]}"; do
  out=scripts/test-weights how='under -race'
  [[ "$pass" == race ]] || out=scripts/test-weights-plain how='without -race'
  # Moved into place whole: an interrupted run leaves the old weights.
  {
    printf '# Seconds per top-level test %s, from CI run %s; see scripts/test-weights.sh.\n' "$how" "$run"
    LC_ALL=C sort -k2,2 "$work/$pass"
  } >"$out.new"
  mv "$out.new" "$out"
  printf '%d tests, %.0fs in total, written to %s\n' "$(wc -l <"$work/$pass")" "$(awk '{ s += $1 } END { print s }' "$work/$pass")" "$out"
done
