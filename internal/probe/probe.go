package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	DefaultPorts = "80,443"
	dialTimeout  = 1200 * time.Millisecond
	workers      = 32
)

type Result struct {
	Port      uint16  `json:"port"`
	Status    string  `json:"status"`
	LatencyMS float64 `json:"latency_ms"`
}

func ParsePorts(spec string) ([]uint16, error) {
	selected := make([]bool, 65536)
	for _, token := range strings.Split(spec, ",") {
		first, last, rangeEnd := strings.Cut(token, "-")
		start, err := parsePort(first)
		if err != nil {
			return nil, fmt.Errorf("invalid port or range %q", token)
		}
		end := start
		if rangeEnd {
			end, err = parsePort(last)
			if err != nil || end < start {
				return nil, fmt.Errorf("invalid port range %q", token)
			}
		}
		for port := start; port <= end; port++ {
			selected[port] = true
		}
	}
	var ports []uint16
	for port, include := range selected {
		if include {
			ports = append(ports, uint16(port))
		}
	}
	return ports, nil
}

func parsePort(value string) (int, error) {
	port, err := strconv.ParseUint(strings.TrimSpace(value), 10, 16)
	if err != nil || port == 0 {
		return 0, errors.New("expected a port from 1 through 65535")
	}
	return int(port), nil
}

func Scan(ctx context.Context, host, spec string) ([]Result, error) {
	ports, err := ParsePorts(spec)
	if err != nil {
		return nil, err
	}

	host = strings.TrimSpace(host)
	if host == "" {
		return nil, errors.New("enter a hostname or IP address")
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if _, err := netip.ParseAddr(host); err != nil && strings.ContainsAny(host, ":/[] \\?#@\t\r\n") {
		return nil, errors.New("enter a hostname or IP address")
	}
	resolveCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	addresses, err := net.DefaultResolver.LookupNetIP(resolveCtx, "ip", host)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("resolve %q: %w", host, err)
	}

	results := make([]Result, len(ports))
	jobs := make(chan int)
	var group sync.WaitGroup
	for range min(workers, len(ports)) {
		group.Go(func() {
			for index := range jobs {
				results[index] = connect(ctx, addresses, ports[index])
			}
		})
	}
	for index := range ports {
		select {
		case jobs <- index:
		case <-ctx.Done():
			close(jobs)
			group.Wait()
			return nil, ctx.Err()
		}
	}
	close(jobs)
	group.Wait()
	return results, ctx.Err()
}

func connect(ctx context.Context, addresses []netip.Addr, port uint16) Result {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	start := time.Now()
	result := Result{Port: port, Status: "UNREACHABLE"}
	dialer := net.Dialer{}
	for index, address := range addresses {
		deadline, _ := ctx.Deadline()
		remaining := time.Until(deadline)
		// Leave time to try other addresses when the first address drops packets.
		if left := len(addresses) - index; left > 1 {
			remaining /= time.Duration(left)
		}
		dialer.Timeout = remaining
		dialStart := time.Now()
		conn, err := dialer.DialContext(ctx, "tcp", netip.AddrPortFrom(address, port).String())
		if err == nil {
			result.Status = "OPEN"
			result.LatencyMS = millisecondsSince(dialStart)
			conn.Close()
			return result
		}
		var netErr net.Error
		switch {
		case errors.Is(err, syscall.ECONNREFUSED):
			result.Status = "REFUSED"
		case result.Status == "UNREACHABLE" && errors.As(err, &netErr) && netErr.Timeout():
			result.Status = "TIMEOUT"
		}
		if ctx.Err() != nil {
			break
		}
	}
	result.LatencyMS = millisecondsSince(start)
	return result
}

func millisecondsSince(start time.Time) float64 {
	return float64(time.Since(start)) / float64(time.Millisecond)
}
