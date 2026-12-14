package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/gkzz/droidctl/internal/cli"
)

func main() {
	// Let stdout writes return EPIPE so the CLI can report exit code 3.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Run(ctx, os.Args[1:], nil, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
