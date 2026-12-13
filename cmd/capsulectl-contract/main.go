// Command capsulectl-contract is the `contract` plugin: install it beside capsulectl
// (capsulectl plugin install ./capsulectl-contract).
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
	code := cli.Run(ctx, contractplugin.ContractRoot(), "capsulectl")
	cancel()
	os.Exit(code)
}
