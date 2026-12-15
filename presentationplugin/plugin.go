// Package presentationplugin is the page renderer behind capsulectl's
// `presentation` plugin: the code that needs capsule-viewer's page runtime,
// kept out of package cli so the core carries no viewer import (capsule-cli#719).
// cmd/capsulectl-presentation builds it with cli.NewPluginCommand.
package presentationplugin

import (
	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
	"github.com/action-state-group/capsule-viewer/go/emitter"
	"github.com/action-state-group/capsule-viewer/go/pageruntime"
	"github.com/spf13/cobra"
)

// Metadata is the plugin's handshake: it is mounted as `capsulectl presentation`.
func Metadata() cli.PluginMetadata {
	return cli.PluginMetadata{Name: "presentation", Vendor: "Action State Group", Subcommands: []string{"build", "list"}, OwnCommandsOnly: true}
}

// Commands are the plugin's top-level commands: the host passes everything
// after `capsulectl presentation` to the launcher, so `build` and `list` are
// the plugin's own top level.
func Commands() []*cobra.Command {
	group := presentationCommands()
	return group.Commands()
}

// Root is the plugin's command tree, as cmd/capsulectl-presentation runs it.
func Root() *cobra.Command {
	root := cli.NewPluginCommand(Metadata(), Commands()...)
	root.Short = "Build pages with presentation modules, and say which module a bundle resolves to"
	return root
}

// BuildPage is the page `bundle --html` and `disclose --html` write: the
// bundle embedded with capsule-viewer's page runtime and agent-action-capsule's
// verifier, which checks it with no network when the page is opened. The page
// names the command that re-checks this file offline (its "For checkers"
// section); the viewer core names none.
func BuildPage(bundle map[string]interface{}, htmlPath string) ([]byte, error) {
	page, err := emitter.BuildOfflineHTML(bundle, pageruntime.IIFE, emitter.OfflineOptions{
		Audience:     "*",
		VerifierHint: "capsulectl verify --bundle " + cli.ShellQuote(htmlPath),
	})
	if err != nil {
		return nil, err
	}
	return []byte(page), nil
}
