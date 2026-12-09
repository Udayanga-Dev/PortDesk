package inspect

import (
	"context"
	"fmt"
	"net"
	"runtime"
	"strconv"

	"github.com/shirou/gopsutil/v4/process"
)

type SocketDetails struct {
	LocalAddress   string `json:"local_address"`
	RemoteAddress  string `json:"remote_address,omitempty"`
	PeerUnknown    bool   `json:"peer_unknown,omitempty"`
	ExecutablePath string `json:"executable_path,omitempty"`
	CommandLine    string `json:"command_line,omitempty"`
}

func Details(ctx context.Context, selected Port) (SocketDetails, error) {
	sockets, err := listeningSockets(ctx)
	if err != nil {
		return SocketDetails{}, fmt.Errorf("inspect sockets: %w", err)
	}
	for _, socket := range sockets {
		if err := ctx.Err(); err != nil {
			return SocketDetails{}, err
		}
		row, ok := socketPort(socket)
		if !ok || row.Number != selected.Number || row.Protocol != selected.Protocol ||
			row.Bind != selected.Bind || row.PID != selected.PID {
			continue
		}

		details := SocketDetails{
			LocalAddress: net.JoinHostPort(row.Bind, strconv.Itoa(int(row.Number))),
			PeerUnknown:  runtime.GOOS == "windows" && row.Protocol == "UDP",
		}
		if socket.Raddr.IP != "" && socket.Raddr.Port != 0 {
			details.RemoteAddress = net.JoinHostPort(socket.Raddr.IP, strconv.FormatUint(uint64(socket.Raddr.Port), 10))
		}
		if row.PID <= 0 || selected.StartedAt <= 0 {
			return details, nil
		}
		p, err := process.NewProcessWithContext(ctx, row.PID)
		if err != nil {
			return SocketDetails{}, ErrStale
		}
		if started, err := p.CreateTimeWithContext(ctx); err != nil || started != selected.StartedAt {
			return SocketDetails{}, ErrStale
		}
		details.ExecutablePath, _ = p.ExeWithContext(ctx)
		details.CommandLine, _ = p.CmdlineWithContext(ctx)
		// A fresh read guards against PID reuse while collecting process metadata.
		current := process.Process{Pid: row.PID}
		if started, err := current.CreateTimeWithContext(ctx); err != nil || started != selected.StartedAt {
			return SocketDetails{}, ErrStale
		}
		return details, ctx.Err()
	}
	return SocketDetails{}, ErrNoListener
}
