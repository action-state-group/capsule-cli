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
# any package its tests depend on, changed; a test file or testdata is no other
# package's dependency, so it selects its own package only. cli's tests also build three
# commands, so a change reaching one of those selects cli. Some tests read files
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

changed="" # packages that changed: their dependents run too
also=""    # packages whose tests only read a changed file
full=false
reads() { # package directory...
  local d
  for d in "$@"; do also="$also $module/$d"; done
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
  # The changelog tool, which the fragment checks above the tests run.
  .github/changelog_fragments.py | .github/test_changelog_fragments.py) continue ;;
  esac
  case "$path" in
  skills/* | schemas/* | examples/*) reads cli cmd/skillgen ;;
  cli/testdata/presentation-manifests/*) reads presentationplugin ;;
  settlement/testdata/*) reads cli ;;
  esac
  dir=$(dirname "$path")
  # "/" too: a file name holding a newline splits into a piece that starts there.
  while [[ "$dir" != . && "$dir" != / ]] && ! grep -qxF "$module/$dir" <<<"$listed"; do
    dir=$(dirname "$dir")
  done
  if [[ "$dir" != . && "$dir" != / ]]; then
    case "$path" in
    *_test.go | */testdata/*) reads "$dir" ;;
    *) changed="$changed $module/$dir" ;;
    esac
    continue
  fi
  case "$path" in
  *.go) full=true ;; # a new or deleted package
  *.md | LICENSE | NOTICE) ;;
  *) reads cli ;; # cli's tests read the Makefile, action.yml, scripts and workflows
  esac
done <<<"$paths"

if $full; then
  printf '%s\n' "$listed" | sed "s|^$module/|./|" | LC_ALL=C sort
  exit 0
fi
[[ -n "$changed$also" ]] || exit 0

# Each package's own dependencies and its test binary's, in one go list.
graph=$(go list -test -f '{{.ImportPath}}|{{join .Deps " "}}' ./...)
awk -F'|' -v module="$module" -v listed="$(tr '\n' ' ' <<<"$listed")" -v changed="$changed" -v also="$also" '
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
  END {
    # The commands cli tests build (binary_words, presentation_plugin and
    # checkplugin tests).
    if (sel[module "/cmd/capsulectl"] || sel[module "/cmd/capsulectl-presentation"] || sel[module "/examples/check-allowlist"])
      sel[module "/cli"] = 1
    n = split(also, a, " "); for (i = 1; i <= n; i++) if (a[i] in known) sel[a[i]] = 1
    for (p in sel) if (sel[p]) print "./" substr(p, length(module) + 2)
  }
' <<<"$graph" | LC_ALL=C sort
