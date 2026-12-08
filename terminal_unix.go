//go:build !windows

package main

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

func terminalScreen(out io.Writer) (bool, func()) {
	file, ok := out.(*os.File)
	if !ok || os.Getenv("TERM") == "dumb" {
		return false, func() {}
	}
	_, err := unix.IoctlGetWinsize(int(file.Fd()), unix.TIOCGWINSZ)
	return err == nil, func() {}
}
