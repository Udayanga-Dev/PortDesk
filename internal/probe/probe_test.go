package probe

import (
	"context"
	"errors"
	"net"
	"slices"
	"strconv"
	"testing"
)

func TestParsePorts(t *testing.T) {
	got, err := ParsePorts("443, 3000 - 3003, 80, 3001, 65535, 1")
	want := []uint16{1, 80, 443, 3000, 3001, 3002, 3003, 65535}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("ParsePorts returned %v, %v; want %v", got, err, want)
	}

	got, err = ParsePorts("1-65535")
	if err != nil || len(got) != 65535 || got[0] != 1 || got[len(got)-1] != 65535 {
		t.Fatalf("ParsePorts at range limits returned %d ports, %v", len(got), err)
	}

	for _, spec := range []string{"", "0", "65536", "-1", "90-80", "1-2-3", "80,", "1,,2", "abc"} {
		t.Run(spec, func(t *testing.T) {
			if _, err := ParsePorts(spec); err == nil {
				t.Fatalf("accepted invalid port list %q", spec)
			}
		})
	}
}

func TestScanLoopback(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	spec := strconv.Itoa(port)

	open, err := Scan(t.Context(), "localhost", spec)
	// A loopback dial can complete within a single clock tick.
	if err != nil || len(open) != 1 || open[0].Port != uint16(port) ||
		open[0].Status != "OPEN" || open[0].LatencyMS < 0 {
		t.Fatalf("probe of listening socket returned %+v, %v", open, err)
	}

	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	refused, err := Scan(t.Context(), "127.0.0.1", spec)
	if err != nil || len(refused) != 1 || refused[0].Status != "REFUSED" {
		t.Fatalf("probe of closed socket returned %+v, %v", refused, err)
	}
}

func TestScanCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Scan(ctx, "127.0.0.1", "1024-65535"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled scan returned %v; want context.Canceled", err)
	}
}
