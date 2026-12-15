// Command capsulectl-result is the `result` plugin: install it beside capsulectl
// (capsulectl plugin install ./capsulectl-result).
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/action-state-group/capsule-cli/resultplugin"
	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	code := cli.Run(ctx, resultplugin.Root(), "capsulectl")
	cancel()
	os.Exit(code)
}
