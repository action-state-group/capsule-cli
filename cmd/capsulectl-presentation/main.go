// Command capsulectl-presentation is the page renderer: the plugin that
// writes `bundle --html` and `disclose --html` pages and runs
// `presentation build` and `presentation list`. The core carries no page
// runtime; install this plugin beside capsulectl (capsulectl plugin install).
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/action-state-group/capsule-cli/cli"
	"github.com/action-state-group/capsule-cli/presentationplugin"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	cli.ExtendBundle(cli.BundleExtension{Page: presentationplugin.BuildPage})
	code := cli.Run(ctx, presentationplugin.Root(), "capsulectl")
	cancel()
	os.Exit(code)
}
