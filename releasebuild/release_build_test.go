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
		t.Skipf("go.mod pins a pseudo-version %s: the build then reports the release version", core)
	}
	const release = "v9.9.9"
	dir := t.TempDir()
	cmd := exec.CommandContext(t.Context(), "bash", "scripts/release-build.sh", release, strings.Repeat("a", 40), dir)
	cmd.Dir = ".."
	cmd.Env = append(os.Environ(), "RELEASE_TARGETS="+runtime.GOOS+"/"+runtime.GOARCH)
	built, err := cmd.CombinedOutput()
	require.NoError(t, err, string(built))

	plugins := []string{"presentation", "judge", "calibration", "contract", "discover", "map", "result", "settlement"}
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
