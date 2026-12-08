package main

import (
	"io"
	"os"

	"golang.org/x/sys/windows"
)

func terminalScreen(out io.Writer) (bool, func()) {
	file, ok := out.(*os.File)
	if !ok {
		return false, func() {}
	}
	handle := windows.Handle(file.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(handle, &mode); err != nil {
		return false, func() {}
	}
	if err := windows.SetConsoleMode(handle, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING); err != nil {
		return false, func() {}
	}
	return true, func() { _ = windows.SetConsoleMode(handle, mode) }
}
