package settlementplugin

import (
	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
	"github.com/spf13/cobra"
)

// Metadata is the plugin's handshake: it is mounted as `capsulectl settlement`.
func Metadata() cli.PluginMetadata {
	return cli.PluginMetadata{Name: "settlement", Vendor: "Action State Group", Subcommands: []string{"status"}, OwnCommandsOnly: true, LedgerOffline: true}
}

// Root is the plugin's command tree, as cmd/capsulectl-settlement runs it: the host
// passes everything after `capsulectl settlement` to the launcher, so the group's
// commands are its top level.
func Root() *cobra.Command {
	root := cli.NewPluginCommand(Metadata(), settlementCommands().Commands()...)
	cli.DescribePlugin(root, "Verify settlement leg records offline and derive their payment and delivery states")
	return root
}
