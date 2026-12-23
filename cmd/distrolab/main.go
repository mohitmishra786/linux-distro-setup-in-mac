// Command distrolab builds and runs a program on several Linux distributions.
package main

import (
	"context"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/mohitmishra786/distrolab/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	if os.Getenv("DISTROLAB_STOP_WITH_STDIN") == "1" {
		// For programs that start DistroLab, such as the VS Code extension.
		// Windows has no signal that asks another process to stop, and the
		// input also closes when the caller crashes.
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			stop()
		}()
	}
	status := cli.Main(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(status)
}
