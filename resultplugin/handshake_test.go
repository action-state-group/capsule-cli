package resultplugin

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The result plugin reads and writes a profile's log, so its handshake never
// carries ledger_offline and a ledger profile refuses it.
func TestHandshakeDoesNotDeclareLedgerOffline(t *testing.T) {
	cmd := Root()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"cli-plugin-metadata"})
	require.NoError(t, cmd.ExecuteContext(t.Context()))
	assert.Contains(t, out.String(), `"name":"result"`)
	assert.NotContains(t, out.String(), "ledger_offline")
}
