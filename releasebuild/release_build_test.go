package releasebuild

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every plugin the release builds reports the go.mod core pin as core_version
// and its own release as version, so a release whose version differs from the
// core's installs beside that core without --allow-version-mismatch
// (a quickstart install of judge beside the release core failed). The release version here (v9.9.9) is deliberately not
// the pin: equal numbers would hide a plugin that reports its own version.
func TestEveryPluginReportsTheCorePinAsCoreVersion(t *testing.T) {
	if testing.Short() {
		t.Skip("builds every launcher")
	}
	out, err := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Version}}",
		"github.com/action-state-group/capsule-evidence/capsulectl").Output()
	require.NoError(t, err)
	core := strings.TrimSpace(string(out))
	require.NotEmpty(t, core)
	if len(core) > 26 && strings.Count(core, "-") >= 2 {
		t.Skipf("go.mod pins a pseudo-version %s: the build then refuses (TestReleaseBuildRefusesAPseudoVersionCorePin)", core)
	}
	const release = "v9.9.9"
	dir := t.TempDir()
	cmd := exec.CommandContext(t.Context(), "bash", "scripts/release-build.sh", release, strings.Repeat("a", 40), dir)
	cmd.Dir = ".."
	cmd.Env = append(os.Environ(), "RELEASE_TARGETS="+runtime.GOOS+"/"+runtime.GOARCH)
	built, err := cmd.CombinedOutput()
	require.NoError(t, err, string(built))

	plugins := []string{"presentation", "judge", "calibration", "contract", "discover", "map", "result", "settlement"}
	// The release is the plugins only: no capsulectl core under this repository's
	// version, which every plugin of the release would refuse (#885).
	var want []string
	for _, name := range plugins {
		want = append(want, "capsulectl-"+name+"-"+release+"-"+runtime.GOOS+"-"+runtime.GOARCH)
	}
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	assert.ElementsMatch(t, append(want, "SHA256SUMS"), got)
	sums, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	require.NoError(t, err)
	assert.Equal(t, len(want), strings.Count(string(sums), "\n"))
	assert.NotContains(t, string(sums), "capsulectl-"+release+"-")
	for _, name := range plugins {
		file := filepath.Join(dir, "capsulectl-"+name+"-"+release+"-"+runtime.GOOS+"-"+runtime.GOARCH)
		meta, err := exec.CommandContext(t.Context(), file, "cli-plugin-metadata").Output()
		require.NoError(t, err, name)
		var info map[string]any
		require.NoError(t, json.Unmarshal(meta, &info), name)
		assert.Equal(t, name, info["name"])
		assert.Equal(t, core, info["core_version"], name)
		assert.Equal(t, release, info["version"], name)
	}
}

// A go.mod pin on a capsule-evidence commit (a pseudo-version) is no capsulectl
// release, and this repository ships no core to stand in for it: the build
// refuses instead of publishing plugins no core installs beside.
func TestReleaseBuildRefusesAPseudoVersionCorePin(t *testing.T) {
	root := t.TempDir()
	stub := filepath.Join(root, "stub")
	require.NoError(t, os.MkdirAll(stub, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(stub, "go.mod"),
		[]byte("module github.com/action-state-group/capsule-evidence/capsulectl\n\ngo 1.22\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.test/m\n\ngo 1.22\n\n"+
		"require github.com/action-state-group/capsule-evidence/capsulectl v0.1.21-0.20261201000000-0123456789ab\n\n"+
		"replace github.com/action-state-group/capsule-evidence/capsulectl => ./stub\n"), 0o644))
	script, err := filepath.Abs("../scripts/release-build.sh")
	require.NoError(t, err)
	cmd := exec.CommandContext(t.Context(), "bash", script, "v9.9.9", strings.Repeat("a", 40), filepath.Join(root, "dist"))
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	require.Error(t, err, string(out))
	assert.Contains(t, string(out), "is no capsulectl release")
	assert.NoFileExists(t, filepath.Join(root, "dist", "SHA256SUMS"))
}
