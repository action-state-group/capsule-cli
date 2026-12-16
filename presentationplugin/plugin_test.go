package presentationplugin

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
	"github.com/action-state-group/capsule-viewer/go/pageruntime"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// BuildPage is the page `bundle --html` writes: the bundle, capsule-viewer's
// page runtime with its verifier, and the command that re-checks the file.
func TestBuildPageEmbedsTheRuntimeAndNamesTheRecheckCommand(t *testing.T) {
	raw, err := os.ReadFile(presentationBuildBundle)
	require.NoError(t, err)
	bundle, err := cli.DecodeBundleJSON(raw)
	require.NoError(t, err)
	page, err := BuildPage(bundle, "/tmp/it's here.html")
	require.NoError(t, err)
	assert.Contains(t, string(page), string(pageruntime.IIFE), "the verifier is in the page")
	assert.Contains(t, string(page), `capsulectl verify --bundle '/tmp/it'\\''s here.html'`, "the hint quotes the path as a shell word")
}

// The plugin's own help lists its two commands, not the core's: the embedded
// core commands still run, since `bundle --html` is one of them.
func TestRootHelpListsOnlyBuildAndList(t *testing.T) {
	pluginRoot(t)
	root := Root()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"--help"})
	require.NoError(t, root.ExecuteContext(t.Context()))
	help := out.String()
	for _, name := range []string{"build", "list"} {
		assert.Contains(t, help, "\n  "+name+" ", name)
	}
	for _, name := range []string{"emit", "publish", "verify", "bundle", "disclose", "profile"} {
		assert.False(t, strings.Contains(help, "\n  "+name+" "), "%s is the core's, not listed: %s", name, help)
	}
}
