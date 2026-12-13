package contractplugin

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A single-command plugin's argument refusal names the command and its usage
// ("map CONTRACT"), not the launcher root ("capsulectl-map").
func TestMapPluginRefusesAMissingArgumentByItsUsage(t *testing.T) {
	root := MapRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(nil)
	err := root.ExecuteContext(t.Context())
	require.Error(t, err)
	assert.Equal(t, "map takes exactly one positional argument (got 0): map CONTRACT", err.Error())
}

// The single-command roots take the contract as a positional argument, so a
// file named like a core command (`profile`, `help`) is still a file.
func TestMapPluginTakesAContractNamedLikeACommand(t *testing.T) {
	for _, name := range []string{"profile", "help", "plugin"} {
		root := MapRoot()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs([]string{name, "--schema", "/nonexistent-schema.json", "--discover", "/nonexistent.json"})
		err := root.ExecuteContext(t.Context())
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "input file not found: "+name, name) // taken as the contract, not as a command
	}
}
