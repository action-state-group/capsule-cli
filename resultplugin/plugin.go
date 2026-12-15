package resultplugin

import (
	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
	"github.com/spf13/cobra"
)

// Metadata is the plugin's handshake: it is mounted as `capsulectl result`.
func Metadata() cli.PluginMetadata {
	return cli.PluginMetadata{Name: "result", Vendor: "Action State Group", Subcommands: []string{"build"}, OwnCommandsOnly: true}
}

// Root is the plugin's command tree, as cmd/capsulectl-result runs it: the host
// passes everything after `capsulectl result` to the launcher, so the group's
// commands are its top level.
func Root() *cobra.Command {
	root := cli.NewPluginCommand(Metadata(), resultCommand().Commands()...)
	cli.DescribePlugin(root, "Seal an Evidence Result v0 as the root of a Result page")
	return root
}
