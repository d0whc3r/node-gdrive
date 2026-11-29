// Command node-gdrive backs up, restores, encrypts, and prunes files and databases on Google Drive.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"

	"github.com/d0whc3r/node-gdrive/internal/cli"
	"github.com/d0whc3r/node-gdrive/internal/config"
)

// version is injected at build time via -ldflags "-X main.version=4.0.0".
var version = "dev"

func resolveVersion() string {
	if version != "" && version != "dev" {
		return strings.TrimPrefix(version, "v")
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "4.0.0-dev"
}

func main() {
	opts, err := cli.ParseArgs(os.Args[1:])
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, cli.FormatError(err.Error()))
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	runner := &cli.Runner{
		Version: resolveVersion(),
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
		Stdin:   os.Stdin,
		Env:     config.FromEnv(),
	}

	if err := runner.Run(ctx, opts); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, cli.FormatError(err.Error()))
		os.Exit(1)
	}
}
