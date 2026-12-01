package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/gkzz/droidctl/internal/adb"
	"github.com/gkzz/droidctl/internal/cli"
	"github.com/gkzz/droidctl/internal/device"
	"github.com/gkzz/droidctl/internal/executor"
)

func main() {
	os.Exit(run())
}

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr,
		func(ctx context.Context, config cli.ADBConfig) ([]device.Device, string, error) {
			client := adb.Client{Run: executor.Run, Path: config.Path, Host: config.Host, Port: config.Port}
			return client.List(ctx)
		})
}
