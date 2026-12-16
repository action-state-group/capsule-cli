// Command capsulectl-settlement is the `settlement` plugin: install it beside capsulectl
// (capsulectl plugin install ./capsulectl-settlement).
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/action-state-group/capsule-cli/settlementplugin"
	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	code := cli.Run(ctx, settlementplugin.Root(), "capsulectl")
	cancel()
	os.Exit(code)
}
