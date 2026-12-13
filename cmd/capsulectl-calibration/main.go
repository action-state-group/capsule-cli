// Command capsulectl-calibration is the `calibration` plugin: install it beside capsulectl
// (capsulectl plugin install ./capsulectl-calibration).
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/action-state-group/capsule-cli/cli"
	"github.com/action-state-group/capsule-cli/judge"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	code := cli.Run(ctx, judge.CalibrationRoot(), "capsulectl")
	cancel()
	os.Exit(code)
}
