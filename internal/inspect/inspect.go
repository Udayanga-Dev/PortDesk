package inspect

import (
	"cmp"
	"context"
	"fmt"
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"syscall"

	psnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

type Port struct {
	Number         uint16 `json:"port"`
	Protocol       string `json:"protocol"`
	Bind           string `json:"bind"`
	Exposed        bool   `json:"exposed"`
	PID            int32  `json:"pid"`
	Process        string `json:"process"`
	MemoryBytes    uint64 `json:"memory_bytes"`
	StartedAt      int64  `json:"started_at,omitempty"`
	ExecutablePath string `json:"executable_path,omitempty"`
}

type Filter struct {
	Port              uint16
	Name              string
	IncludeExecutable bool
}

func Ports(ctx context.Context, filter Filter) ([]Port, error) {
	sockets, err := listeningSockets(ctx)
	if err != nil {
		return nil, fmt.Errorf("inspect sockets: %w", err)
	}

	rows := make([]Port, 0)
	seen := make(map[Port]struct{})
	owners := make(map[int32]Port)
	var windowsNames map[int32]string
	name := strings.ToLower(filter.Name)
	for _, socket := range sockets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		port, ok := socketPort(socket)
		if !ok || (filter.Port != 0 && filter.Port != port.Number) {
			continue
		}
		owner, cached := owners[port.PID]
		if !cached {
			owner = processDetails(ctx, port.PID, filter.IncludeExecutable)
			if runtime.GOOS == "windows" && port.PID > 0 && owner.Process == "" {
				if windowsNames == nil {
					windowsNames = snapshotNames(ctx)
				}
				owner.Process = windowsNames[port.PID]
			}
			owners[port.PID] = owner
		}
		port.Process, port.MemoryBytes, port.StartedAt = owner.Process, owner.MemoryBytes, owner.StartedAt
		port.ExecutablePath = owner.ExecutablePath
		if !strings.Contains(strings.ToLower(port.Process), name) {
			continue
		}
		if _, duplicate := seen[port]; !duplicate {
			seen[port] = struct{}{}
			rows = append(rows, port)
		}
	}
	slices.SortFunc(rows, func(a, b Port) int {
		return cmp.Or(cmp.Compare(a.Number, b.Number), cmp.Compare(a.Protocol, b.Protocol),
			cmp.Compare(a.Bind, b.Bind), cmp.Compare(a.PID, b.PID))
	})
	return rows, ctx.Err()
}

func snapshotNames(ctx context.Context) map[int32]string {
	names := make(map[int32]string)
	processes, _ := process.ProcessesWithContext(ctx)
	for _, p := range processes {
		if ctx.Err() != nil {
			break
		}
		names[p.Pid], _ = p.NameWithContext(ctx)
	}
	return names
}

func socketPort(socket psnet.ConnectionStat) (Port, bool) {
	if socket.Laddr.Port == 0 || socket.Laddr.Port > 65535 {
		return Port{}, false
	}
	var protocol string
	switch {
	case socket.Type == syscall.SOCK_STREAM && socket.Status == "LISTEN":
		protocol = "TCP"
	case socket.Type == syscall.SOCK_DGRAM && socket.Raddr.Port == 0:
		protocol = "UDP"
	default:
		return Port{}, false
	}
	address, err := netip.ParseAddr(socket.Laddr.IP)
	if err != nil {
		return Port{}, false
	}

	return Port{
		Number: uint16(socket.Laddr.Port), Protocol: protocol, Bind: address.String(),
		Exposed: !address.Unmap().IsLoopback(), PID: socket.Pid,
	}, true
}

func processDetails(ctx context.Context, pid int32, includeExecutable bool) Port {
	if pid <= 0 {
		return Port{}
	}
	p, err := process.NewProcessWithContext(ctx, pid)
	if err != nil {
		return Port{}
	}
	name, _ := p.NameWithContext(ctx)
	started, _ := p.CreateTimeWithContext(ctx)
	var path string
	if includeExecutable {
		path, _ = p.ExeWithContext(ctx)
	}
	var memory uint64
	if usage, err := p.MemoryInfoWithContext(ctx); err == nil && usage != nil {
		memory = usage.RSS
	}
	return Port{Process: name, MemoryBytes: memory, StartedAt: started, ExecutablePath: path}
}
