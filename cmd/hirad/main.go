// Command hirad is the Hirad umbrella command line tool.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/hirad121/hirad/internal/cli"
)

func main() {
	// Ctrl+C (or SIGTERM) cancels the context; running checks stop their tools.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
