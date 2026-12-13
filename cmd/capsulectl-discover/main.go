// Command capsulectl-discover is the `discover` plugin: install it beside capsulectl
// (capsulectl plugin install ./capsulectl-discover).
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/action-state-group/capsule-cli/cli"
	"github.com/action-state-group/capsule-cli/contractplugin"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	code := cli.Run(ctx, contractplugin.DiscoverRoot(), "capsulectl")
	cancel()
	os.Exit(code)
}
