package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"

	"portdesk/internal/inspect"
)

type socketKey struct {
	port      uint16
	protocol  string
	bind      string
	pid       int32
	startedAt int64
}

func keyFor(row inspect.Port) socketKey {
	return socketKey{row.Number, row.Protocol, row.Bind, row.PID, row.StartedAt}
}

func watch(ctx context.Context, args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("watch", flag.ContinueOnError)
	flags.SetOutput(errOut)
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("watch takes no arguments")
	}
	interactive, restore := terminalScreen(out)
	defer restore()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var previous []inspect.Port
	var lastError string
	for {
		rows, err := inspect.Ports(ctx, inspect.Filter{})
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			if message := err.Error(); message != lastError {
				fmt.Fprintf(errOut, "Watch refresh: %s\n", message)
				lastError = message
			}
		} else {
			changes := portChanges(previous, rows)
			if interactive || previous == nil || changes != "" || lastError != "" {
				if err := renderWatch(out, interactive, rows, changes); err != nil {
					return err
				}
			}
			previous, lastError = rows, ""
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func renderWatch(out io.Writer, interactive bool, rows []inspect.Port, changes string) error {
	var frame bytes.Buffer
	if interactive {
		frame.WriteString("\x1b[H\x1b[2J")
	}
	fmt.Fprintf(&frame, "Port Desk Watch  %s  %d sockets  ·  Ctrl+C to exit\n", time.Now().Format("15:04:05"), len(rows))
	if changes != "" {
		frame.WriteString(changes)
	}
	frame.WriteByte('\n')
	if err := writePorts(&frame, rows); err != nil {
		return err
	}
	_, err := frame.WriteTo(out)
	return err
}

func portChanges(previous, current []inspect.Port) string {
	if previous == nil {
		return ""
	}
	var changes bytes.Buffer
	writeChanges := func(before, after []inspect.Port, event string) {
		known := make(map[socketKey]struct{}, len(before))
		for _, row := range before {
			known[keyFor(row)] = struct{}{}
		}
		for _, row := range after {
			if _, ok := known[keyFor(row)]; !ok {
				endpoint := net.JoinHostPort(row.Bind, strconv.Itoa(int(row.Number)))
				fmt.Fprintf(&changes, "%s %s %s (PID %d)\n", event, row.Protocol, endpoint, row.PID)
			}
		}
	}
	writeChanges(previous, current, "Opened")
	writeChanges(current, previous, "Closed")
	return changes.String()
}
