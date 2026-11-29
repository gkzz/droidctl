package main

import (
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/gkzz/droidctl/internal/cli"
)

func main() {
	// Let the CLI report broken stdout pipes as write failures.
	signal.Ignore(syscall.SIGPIPE)

	version := "devel"
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		version = info.Main.Version
	}
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr, version))
}
