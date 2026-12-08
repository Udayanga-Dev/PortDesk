package inspect

import (
	"errors"
	"net"
	"os"
	"testing"
)

func TestPortsFindsLocalTCPAndUDP(t *testing.T) {
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()

	for _, socket := range []struct {
		port     int
		protocol string
	}{
		{tcp.Addr().(*net.TCPAddr).Port, "TCP"},
		{udp.LocalAddr().(*net.UDPAddr).Port, "UDP"},
	} {
		t.Run(socket.protocol, func(t *testing.T) {
			rows, err := Ports(t.Context(), Filter{Port: uint16(socket.port)})
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				if row.Protocol != socket.protocol || row.PID != int32(os.Getpid()) {
					continue
				}
				if row.Bind != "127.0.0.1" || row.Exposed || row.Process == "" || row.StartedAt <= 0 {
					t.Fatalf("incorrect socket metadata: %+v", row)
				}
				return
			}
			t.Fatalf("missing %s socket for PID %d on port %d: %+v", socket.protocol, os.Getpid(), socket.port, rows)
		})
	}
}

func TestTerminateProtectsSystemAndSelf(t *testing.T) {
	for _, pid := range []int32{-1, 0, 1, 4, int32(os.Getpid())} {
		if err := Terminate(t.Context(), Target{PID: pid}); !errors.Is(err, ErrProtected) {
			t.Errorf("PID %d: got %v; want ErrProtected", pid, err)
		}
	}
}
