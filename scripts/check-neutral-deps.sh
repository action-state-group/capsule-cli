#!/usr/bin/env bash
# check-neutral-deps.sh -- the donatable core depends only on neutral modules
# (capsule-cli#326). Every github.com/action-state-group module in the core
# module's build graph, tests included, must be on the list below. A
# company-OSS module (evidencebook, capsule-engine, ...) or any module not yet
# listed fails, so a new one is added here on purpose, after a boundary check.
set -euo pipefail
cd "$(dirname "$0")/.."

neutral=(
  github.com/action-state-group/agent-action-capsule/go
  github.com/action-state-group/capsule-cli
  github.com/action-state-group/capsule-evidence/go
  github.com/action-state-group/capsule-evidence/capsulectl
  github.com/action-state-group/capsule-viewer/go
  github.com/action-state-group/checkpointed-local-log/go
)

# Listed first, and on its own: a failed go list must fail the check, never
# leave it with nothing to compare.
if ! mods=$(go list -deps -test -f '{{with .Module}}{{.Path}}{{end}}' ./...); then
  echo "::error::go list failed; the core's build graph could not be read"
  exit 1
fi
bad=0
while read -r mod; do
  case " ${neutral[*]} " in
    *" $mod "*) ;;
    *) echo "::error::the core's build graph includes $mod, which is not on the neutral list in scripts/check-neutral-deps.sh"; bad=1 ;;
  esac
done < <(printf '%s\n' "$mods" | grep '^github.com/action-state-group/' | sort -u)
# go.mod itself names no company-OSS module, not even in a line the build graph
# above leaves out (a replace, an exclude or a comment).
if grep -n evidencebook go.mod; then
  echo "::error::the core go.mod requires evidencebook"
  bad=1
fi
# The core is the capsule-evidence capsulectl module (capsule-cli#859): this
# repository holds no core of its own. Its cli package (record, ask, verify,
# show and the plugin host) carries no page runtime: capsule-viewer is the
# presentation plugin's (capsule-cli#719), and every capsule-cli package (the
# plugins' judge, contractplugin, resultplugin, settlementplugin,
# presentationplugin, settlement and the deal pieces in dealcheck) builds on the
# core, never the other way round (capsule-cli#837, #838).
core=github.com/action-state-group/capsule-evidence/capsulectl/cli
if ! cli_deps=$(go list -deps "$core"); then
  echo "::error::go list failed; the core cli package's dependencies could not be read"
  exit 1
fi
if printf '%s\n' "$cli_deps" | grep -q '^github.com/action-state-group/capsule-viewer/'; then
  echo "::error::the core cli package depends on capsule-viewer: the page renderer belongs in presentationplugin"
  bad=1
fi
if printf '%s\n' "$cli_deps" | grep -E '^github.com/action-state-group/capsule-cli(/|$)' | grep -q .; then
  printf '%s\n' "$cli_deps" | grep -E '^github.com/action-state-group/capsule-cli(/|$)' | sed 's/^/::error::the core cli package depends on this repository: /'
  bad=1
fi
exit "$bad"
