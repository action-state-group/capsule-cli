#!/usr/bin/env bash
# Prints the Go packages the light pre-push check tests (`make check-light`),
# one per line (./cli form). Empty output means no Go test runs.
#
#   light-packages.sh --since <ref>   the files changed since HEAD left <ref>,
#                                     uncommitted and untracked ones included
#   light-packages.sh < changed-paths the paths on stdin (repository-root
#                                     relative, as `git diff --name-only` prints)
#
# A changed path inside a package directory belongs to the deepest one holding
# it, testdata and embedded files included. A package is selected when it, or
# any package its tests depend on, changed. Some tests also read or build files
# outside their package; those are listed below. Pull requests run every case
# of every package without the race detector, and pushes to main and the nightly
# run every case under it, so this list only has to name what is worth finding
# before the push. Runs on bash 3.2 (macOS).
set -euo pipefail

cd "$(dirname "$0")/.."

if [[ "${1:-}" == --since ]] && (($# == 2)); then
  # Each git call in its own assignment, so a failure stops the script instead
  # of reading as "nothing changed".
  base=$(git merge-base "$2" HEAD)
  tracked=$(git diff --no-renames --name-only "$base")
  untracked=$(git ls-files --others --exclude-standard)
  paths=$(printf '%s\n%s\n' "$tracked" "$untracked")
elif (($# == 0)); then
  paths=$(cat)
else
  echo "usage: scripts/light-packages.sh [--since <ref>] (without it, paths on stdin)" >&2
  exit 2
fi

module=$(go list -m)
listed=$(go list -f '{{.ImportPath}}' ./...)
if [[ -z "$listed" ]]; then
  echo "go list found no packages" >&2
  exit 1
fi

changed=""
full=false
mark() { # package directory...
  local d
  for d in "$@"; do changed="$changed $module/$d"; done
}

while IFS= read -r path; do
  [[ -n "$path" ]] || continue
  case "$path" in
  # How every test is built or run.
  go.mod | go.sum | scripts/test.sh | scripts/check.sh | scripts/light-packages.sh | \
    scripts/shard-tests.sh | scripts/python-verifiers* | scripts/lib/*)
    full=true
    continue
    ;;
  # Prose. The one test that reads all of it, the repository walk, runs in
  # every light check.
  docs/* | changelog.d/*) continue ;;
  esac
  case "$path" in
  skills/* | schemas/* | examples/*) mark cli cmd/skillgen ;;
  cli/testdata/presentation-manifests/*) mark presentationplugin ;;
  settlement/testdata/*) mark cli ;;
  cmd/capsulectl/* | cmd/capsulectl-presentation/*) mark cli presentationplugin ;;
  esac
  dir=$(dirname "$path")
  while [[ "$dir" != . ]] && ! grep -qxF "$module/$dir" <<<"$listed"; do
    dir=$(dirname "$dir")
  done
  if [[ "$dir" != . ]]; then
    mark "$dir"
    continue
  fi
  case "$path" in
  *.go) full=true ;; # a new or deleted package
  *.md | LICENSE | NOTICE) ;;
  *) mark cli ;; # cli's tests read the Makefile, action.yml, scripts and workflows
  esac
done <<<"$paths"

if $full; then
  printf '%s\n' "$listed" | sed "s|^$module/|./|" | LC_ALL=C sort
  exit 0
fi
[[ -n "$changed" ]] || exit 0

# Each package's own dependencies and its test binary's, in one go list.
graph=$(go list -test -f '{{.ImportPath}}|{{join .Deps " "}}' ./...)
awk -F'|' -v module="$module" -v listed="$(tr '\n' ' ' <<<"$listed")" -v changed="$changed" '
  BEGIN {
    n = split(listed, l, " "); for (i = 1; i <= n; i++) known[l[i]] = 1
    n = split(changed, c, " "); for (i = 1; i <= n; i++) hit[c[i]] = 1
  }
  {
    name = $1; sub(/ .*/, "", name); sub(/\.test$/, "", name)
    if (!(name in known)) next
    if (name in hit) sel[name] = 1
    n = split($2, d, " "); for (i = 1; i <= n; i++) if (d[i] in hit) sel[name] = 1
  }
  END { for (p in sel) print "./" substr(p, length(module) + 2) }
' <<<"$graph" | LC_ALL=C sort
