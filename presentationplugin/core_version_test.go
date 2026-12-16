package presentationplugin

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The plugin is built against the capsulectl core, so its handshake reports the
// core's own release as core_version: scripts/release-build.sh sets the core
// package's CLIVersion by ldflags, and this holds for any value it takes. The
// plugin's own release is PluginVersion, which the handshake's version shows.
func TestHandshakeCoreVersionIsTheCoreRelease(t *testing.T) {
	oldCore, oldPlugin := cli.CLIVersion, cli.PluginVersion
	t.Cleanup(func() { cli.CLIVersion, cli.PluginVersion = oldCore, oldPlugin })
	cli.CLIVersion, cli.PluginVersion = "v9.8.7", "v0.2.0"
	root := Root()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"cli-plugin-metadata"})
	require.NoError(t, root.ExecuteContext(t.Context()))
	var info map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &info), out.String())
	assert.Equal(t, "v9.8.7", info["core_version"])
	assert.Equal(t, "v0.2.0", info["version"])
	assert.Equal(t, "presentation", info["name"])
}
