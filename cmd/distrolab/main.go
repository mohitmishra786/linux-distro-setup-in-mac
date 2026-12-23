// Command distrolab builds and runs a program on several Linux distributions.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/mohitmishra786/distrolab/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	status := cli.Main(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(status)
}
