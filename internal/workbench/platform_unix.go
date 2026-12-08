//go:build !windows

package workbench

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"syscall"
)

func addressBusy(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE)
}

func openBrowser(ctx context.Context, url string) error {
	command := "xdg-open"
	if runtime.GOOS == "darwin" {
		command = "open"
	}
	return exec.CommandContext(ctx, command, url).Run()
}
