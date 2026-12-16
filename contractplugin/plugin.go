// Package contractplugin is the pack-authoring and adoption tooling behind
// capsulectl's `contract`, `discover` and `map` plugins, kept out of package
// cli so the base verbs carry none of it (capsule-cli#837). Each is its own
// plugin because the host mounts one top-level name per plugin.
package contractplugin

import (
	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
	"github.com/spf13/cobra"
)

// ContractMetadata is the handshake of the `contract` plugin.
func ContractMetadata() cli.PluginMetadata {
	return cli.PluginMetadata{Name: "contract", Vendor: "Action State Group", Subcommands: []string{"validate", "diff"}, OwnCommandsOnly: true, LedgerOffline: true}
}

// DiscoverMetadata is the handshake of the `discover` plugin.
func DiscoverMetadata() cli.PluginMetadata {
	return cli.PluginMetadata{Name: "discover", Vendor: "Action State Group", OwnCommandsOnly: true, LedgerOffline: true}
}

// MapMetadata is the handshake of the `map` plugin.
func MapMetadata() cli.PluginMetadata {
	return cli.PluginMetadata{Name: "map", Vendor: "Action State Group", OwnCommandsOnly: true, LedgerOffline: true}
}

// ContractRoot is the contract plugin's tree: `validate` and `diff` are its
// top level.
func ContractRoot() *cobra.Command {
	root := cli.NewPluginCommand(ContractMetadata(), contractCommands().Commands()...)
	cli.DescribePlugin(root, "Validate documents against a JSON Schema the caller supplies, and diff two Evidence Contract versions")
	return root
}

// DiscoverRoot is the discover plugin's tree: the command runs at its root.
func DiscoverRoot() *cobra.Command {
	return cli.NewPluginCommandFor(DiscoverMetadata(), discoverCommand())
}

// MapRoot is the map plugin's tree: the command runs at its root.
func MapRoot() *cobra.Command { return cli.NewPluginCommandFor(MapMetadata(), mapCommand()) }
