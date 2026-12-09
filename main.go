package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"
)

var (
	version = "dev"
	commit  = ""
)

func main() {
	os.Exit(exitCode())
}

func exitCode() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	if err != nil && !errors.Is(err, flag.ErrHelp) && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "portdesk:", err)
		if runtime.GOOS == "windows" && len(os.Args) == 1 && ctx.Err() == nil {
			stop()
			fmt.Fprintln(os.Stderr, "Press Enter to exit.")
			_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		}
		return 1
	}
	return 0
}

func printVersion(out io.Writer) {
	revision := commit
	if revision == "" {
		revision = "unknown"
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, setting := range info.Settings {
				if setting.Key == "vcs.revision" {
					revision = setting.Value
					break
				}
			}
		}
	}
	fmt.Fprintf(out, "Port Desk %s\nCommit: %s\nTarget: %s/%s\nLicense: MIT\n", version, revision, runtime.GOOS, runtime.GOARCH)
}
