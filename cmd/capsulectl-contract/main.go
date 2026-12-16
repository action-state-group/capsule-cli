// Command capsulectl-contract is the `contract` plugin: install it beside capsulectl
// (capsulectl plugin install ./capsulectl-contract).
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
	code := cli.Run(ctx, contractplugin.ContractRoot(), "capsulectl")
	cancel()
	os.Exit(code)
}
