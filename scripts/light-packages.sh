#!/usr/bin/env bash
# Prints the Go packages the light pre-push check tests (`make check-light`),
# one per line (./settlement form). Empty output means no Go test runs.
#
#   light-packages.sh --since <ref>   the files changed since HEAD left <ref>,
#                                     uncommitted and untracked ones included
#   light-packages.sh < changed-paths the paths on stdin (repository-root
#                                     relative, as `git diff --name-only` prints)
#
# The touched packages: the deepest package directory holding each changed file,
# testdata and embedded files included, and every package for go.mod or go.sum.
# Packages that only import, build or read what changed are CI's: pull requests
# run every case of every package without the race detector, and pushes to main
# and the nightly run every case under it. Runs on bash 3.2 (macOS).
set -euo pipefail

cd "$(dirname "$0")/.."

if [[ "${1:-}" == --since ]] && (($# == 2)); then
  # Each git call in its own assignment, so a failure stops the script instead
  # of reading as "nothing changed".
  base=$(git merge-base "$2" HEAD)
  # -z: git's plain output quotes a non-ASCII path, which then names no package.
  tracked=$(git diff --no-renames --name-only -z "$base" | tr '\0' '\n')
  untracked=$(git ls-files --others --exclude-standard -z | tr '\0' '\n')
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

selected=""
while IFS= read -r path; do
  case "$path" in
  go.mod | go.sum)
    selected=$(sed -e "s|^$module\$|.|" -e "s|^$module/|./|" <<<"$listed")
    break
    ;;
  esac
  [[ -n "$path" ]] || continue
  dir=$path
  found=""
  while [[ "$dir" == */* ]]; do
    dir=${dir%/*}
    if grep -qxF -- "$module/$dir" <<<"$listed"; then
      found=./$dir
      break
    fi
  done
  # The root package, when there is one, holds what no directory below does.
  if [[ -z "$found" ]] && grep -qxF -- "$module" <<<"$listed"; then
    found=.
  fi
  selected="$selected
$found"
done <<<"$paths"

LC_ALL=C sort -u <<<"$selected" | sed '/^$/d'
