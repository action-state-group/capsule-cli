package contractplugin

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Each plugin built here declares in its handshake that it never reads or
// writes a profile's log, so it still runs on a ledger profile.
func TestHandshakeDeclaresLedgerOffline(t *testing.T) {
	for name, root := range map[string]func() *cobra.Command{"contract": ContractRoot, "discover": DiscoverRoot, "map": MapRoot} {
		cmd := root()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs([]string{"cli-plugin-metadata"})
		require.NoError(t, cmd.ExecuteContext(t.Context()), name)
		var info map[string]any
		require.NoError(t, json.Unmarshal(out.Bytes(), &info), name)
		assert.Equal(t, name, info["name"])
		assert.Equal(t, true, info["ledger_offline"], name)
	}
}
