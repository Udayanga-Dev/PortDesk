package inspect

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/netip"
	"syscall"

	"github.com/ebitengine/purego"
	psnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

const (
	procPIDListFDs    = 1
	procPIDFDSocket   = 3
	procFDTypeSocket  = 2
	socketKindIP      = 1
	socketKindTCP     = 2
	tcpStateListen    = 1
	fileDescriptorLen = 8

	// socket_fdinfo layout on Darwin amd64 and arm64, from <sys/proc_info.h>.
	socketTypeOffset = 176
	familyOffset     = 184
	socketKindOffset = 256
	remotePortOffset = 264
	localPortOffset  = 268
	localAddrOffset  = 312
	tcpStateOffset   = 344
)

func listeningSockets(ctx context.Context) ([]psnet.ConnectionStat, error) {
	lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return nil, fmt.Errorf("open libSystem: %w", err)
	}
	defer purego.Dlclose(lib)

	var listFDs func(pid, flavor int32, arg uint64, buffer []byte, size int32) int32
	var readFD func(pid, fd, flavor int32, buffer []byte, size int32) int32
	purego.RegisterLibFunc(&listFDs, lib, "proc_pidinfo")
	purego.RegisterLibFunc(&readFD, lib, "proc_pidfdinfo")

	pids, err := process.PidsWithContext(ctx)
	if err != nil {
		return nil, err
	}
	var sockets []psnet.ConnectionStat
	fds := make([]byte, 128*fileDescriptorLen)
	info := make([]byte, 1024)
	for _, pid := range pids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var count int
		for {
			count = int(listFDs(pid, procPIDListFDs, 0, fds, int32(len(fds))))
			if count < len(fds) {
				break
			}
			fds = make([]byte, 2*len(fds))
		}
		// The process may have exited or its descriptors may be inaccessible.
		for offset := 0; offset+fileDescriptorLen <= count; offset += fileDescriptorLen {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if binary.NativeEndian.Uint32(fds[offset+4:]) != procFDTypeSocket {
				continue
			}
			fd := int32(binary.NativeEndian.Uint32(fds[offset:]))
			size := int(readFD(pid, fd, procPIDFDSocket, info, int32(len(info))))
			if size >= tcpStateOffset+4 && size <= len(info) {
				if socket, ok := decodeDarwinSocket(pid, info[:size]); ok {
					sockets = append(sockets, socket)
				}
			}
		}
	}
	return sockets, ctx.Err()
}

func decodeDarwinSocket(pid int32, info []byte) (psnet.ConnectionStat, bool) {
	socketType := binary.NativeEndian.Uint32(info[socketTypeOffset:])
	kind := binary.NativeEndian.Uint32(info[socketKindOffset:])
	socket := psnet.ConnectionStat{Pid: pid, Type: socketType}
	switch {
	case kind == socketKindTCP && socketType == syscall.SOCK_STREAM:
		if binary.NativeEndian.Uint32(info[tcpStateOffset:]) != tcpStateListen {
			return psnet.ConnectionStat{}, false
		}
		socket.Status = "LISTEN"
	case kind == socketKindIP && socketType == syscall.SOCK_DGRAM:
		socket.Raddr.Port = uint32(binary.BigEndian.Uint16(info[remotePortOffset:]))
	default:
		return psnet.ConnectionStat{}, false
	}

	address := info[localAddrOffset : localAddrOffset+16]
	socket.Family = binary.NativeEndian.Uint32(info[familyOffset:])
	switch socket.Family {
	case syscall.AF_INET:
		socket.Laddr.IP = netip.AddrFrom4([4]byte(address[12:])).String()
	case syscall.AF_INET6:
		socket.Laddr.IP = netip.AddrFrom16([16]byte(address)).String()
	default:
		return psnet.ConnectionStat{}, false
	}
	socket.Laddr.Port = uint32(binary.BigEndian.Uint16(info[localPortOffset:]))
	return socket, true
}
