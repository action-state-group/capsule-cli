#!/usr/bin/env bash
# release-build.sh VERSION COMMIT OUTDIR -- the one build command for release
# binaries, used by .github/workflows/release.yml and for local rebuilds.
#
# Reproducible: CGO off (SQLite is modernc.org/sqlite, pure Go), -trimpath,
# no VCS stamping, empty build id, and only VERSION/COMMIT injected. The same
# Go toolchain (go.mod's `go` line) and the same inputs give byte-identical
# binaries, so anyone can rebuild a tag and compare against SHA256SUMS.
set -euo pipefail

VERSION="${1:?version, e.g. v0.1.0}"
COMMIT="${2:?full commit sha}"
OUT="${3:?output directory}"
# Every binary here is built against the capsule-evidence capsulectl core
# (go.mod pins it; this repository has no core of its own). Every plugin
# reports that pinned core version as its handshake core_version, so the whole
# set installs beside the core a capsulectl release carries.
# That equals a capsulectl release only while go.mod pins a release tag:
# capsule-evidence's own release build sets the same bare version (v0.1.17) on
# the same variable. The plugin's own release and commit go in PluginVersion
# and PluginCommit; the core's commit is not known here, so CLICommit stays
# unset.
CORE_MOD=github.com/action-state-group/capsule-evidence/capsulectl
CORE_PKG=$CORE_MOD/cli
PKG=$CORE_PKG
CORE_VERSION=$(go list -m -f '{{.Version}}' "$CORE_MOD")
# While go.mod pins a capsule-evidence commit (a pseudo-version), no capsulectl
# release matches it, and the capsulectl built here carries VERSION: the
# plugins then carry VERSION too, so the release installs as one set (plugin
# install compares core_version with the core's own version, exactly).
if [[ "$CORE_VERSION" =~ [-.][0-9]{14}-[0-9a-f]{12}$ ]]; then
  CORE_VERSION=$VERSION
fi
# RELEASE_TARGETS (space-separated os/arch) narrows the build for a test; a release builds all three.
read -r -a TARGETS <<<"${RELEASE_TARGETS:-linux/amd64 linux/arm64 darwin/arm64}"
PLUGINS=(presentation judge calibration contract discover map result settlement)

mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
built=()  # the files this run writes: SHA256SUMS lists only these
ldflags="-s -w -buildid= -X $PKG.CLIVersion=$VERSION -X $PKG.CLICommit=$COMMIT"
for target in "${TARGETS[@]}"; do
  os=${target%/*} arch=${target#*/}
  GOOS=$os GOARCH=$arch CGO_ENABLED=0 go build -trimpath -buildvcs=false \
    -ldflags "$ldflags" -o "$OUT/capsulectl-$VERSION-$os-$arch" ./cmd/capsulectl
  built+=("capsulectl-$VERSION-$os-$arch")
  # The page renderer and the commands outside the base verbs are plugins
  # (cmd/capsulectl-<name>), each carrying the capsulectl core release it is
  # built against as core_version and its own release as version.
  pluginflags="-s -w -buildid= -X $CORE_PKG.CLIVersion=$CORE_VERSION -X $CORE_PKG.PluginVersion=$VERSION -X $CORE_PKG.PluginCommit=$COMMIT"
  for plugin in "${PLUGINS[@]}"; do
    GOOS=$os GOARCH=$arch CGO_ENABLED=0 go build -trimpath -buildvcs=false \
      -ldflags "$pluginflags" -o "$OUT/capsulectl-$plugin-$VERSION-$os-$arch" ./cmd/capsulectl-"$plugin"
    built+=("capsulectl-$plugin-$VERSION-$os-$arch")
  done
done

cd "$OUT"
if command -v sha256sum >/dev/null; then
  sha256sum "${built[@]}" > SHA256SUMS
else
  shasum -a 256 "${built[@]}" > SHA256SUMS
fi
cat SHA256SUMS
