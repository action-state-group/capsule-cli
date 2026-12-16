// Command capsulectl-map is the `map` plugin: install it beside capsulectl
// (capsulectl plugin install ./capsulectl-map).
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/action-state-group/capsule-cli/contractplugin"
	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	code := cli.Run(ctx, contractplugin.MapRoot(), "capsulectl")
	cancel()
	os.Exit(code)
}
