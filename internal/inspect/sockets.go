//go:build !darwin

package inspect

import (
	"context"

	psnet "github.com/shirou/gopsutil/v4/net"
)

func listeningSockets(ctx context.Context) ([]psnet.ConnectionStat, error) {
	return psnet.ConnectionsWithoutUidsWithContext(ctx, "inet")
}
