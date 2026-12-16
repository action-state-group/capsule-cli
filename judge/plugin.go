package judge

import (
	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
	"github.com/spf13/cobra"
)

// JudgeMetadata is the handshake of the `judge` plugin, mounted as
// `capsulectl judge`.
func JudgeMetadata() cli.PluginMetadata {
	return cli.PluginMetadata{Name: "judge", Vendor: "Action State Group", Subcommands: []string{"pin", "drift"}, OwnCommandsOnly: true, LedgerOffline: true}
}

// CalibrationMetadata is the handshake of the `calibration` plugin, mounted
// as `capsulectl calibration`.
func CalibrationMetadata() cli.PluginMetadata {
	return cli.PluginMetadata{Name: "calibration", Vendor: "Action State Group", Subcommands: []string{"summarize"}, OwnCommandsOnly: true, LedgerOffline: true}
}

// JudgeRoot is the judge plugin's tree: the host passes everything after
// `capsulectl judge` to the launcher, so `pin` and `drift` are its top level.
func JudgeRoot() *cobra.Command {
	root := cli.NewPluginCommand(JudgeMetadata(), judgeCommands().Commands()...)
	cli.DescribePlugin(root, "Deterministic judge-pin identity and drift comparison")
	return root
}

// CalibrationRoot is the calibration plugin's tree.
func CalibrationRoot() *cobra.Command {
	root := cli.NewPluginCommand(CalibrationMetadata(), calibrationCommands().Commands()...)
	cli.DescribePlugin(root, "Deterministic calibration statistics")
	return root
}
