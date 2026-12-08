//go:build !darwin

package inspect

import (
	"context"
	"runtime"

	psnet "github.com/shirou/gopsutil/v4/net"
)

func listeningSockets(ctx context.Context) ([]psnet.ConnectionStat, error) {
	if runtime.GOOS == "windows" {
		return psnet.ConnectionsWithContext(ctx, "inet")
	}
	return psnet.ConnectionsWithoutUidsWithContext(ctx, "inet")
}
