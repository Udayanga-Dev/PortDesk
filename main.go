package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
)

var (
	version = "dev"
	commit  = ""
)

func main() {
	printVersion(os.Stdout)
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
