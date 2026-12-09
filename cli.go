package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"portdesk/internal/inspect"
	"portdesk/internal/probe"
	"portdesk/internal/workbench"
)

const usage = `Port Desk

Usage:
  portdesk                         open the Web Workbench
  portdesk ls [--json] [--port <num>] [--filter <name>]
  portdesk kill [--port | --pid] <number> [--force | -f]
  portdesk probe <host> [--ports 80,443,3000-3010]
  portdesk watch
  portdesk version
  portdesk ui [--no-open]
`

func run(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) error {
	if len(args) == 0 {
		return serveUI(ctx, nil, out, errOut)
	}
	command, rest := args[0], args[1:]
	switch command {
	case "ls":
		return list(ctx, rest, out, errOut)
	case "kill":
		return kill(ctx, rest, in, out, errOut)
	case "probe":
		return probeHost(ctx, rest, out, errOut)
	case "watch":
		return watch(ctx, rest, out, errOut)
	case "ui":
		return serveUI(ctx, rest, out, errOut)
	case "version", "--version":
		if len(rest) != 0 {
			return errors.New("version takes no arguments")
		}
		printVersion(out)
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
	default:
		if strings.HasPrefix(command, "-") {
			return list(ctx, args, out, errOut)
		}
		return fmt.Errorf("unknown command %q (see portdesk --help)", command)
	}
	return nil
}

func serveUI(ctx context.Context, args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("ui", flag.ContinueOnError)
	flags.SetOutput(errOut)
	noOpen := flags.Bool("no-open", false, "serve without opening the default browser")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("ui takes no positional arguments")
	}
	return workbench.Serve(ctx, out, errOut, *noOpen)
}

func list(ctx context.Context, args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("ls", flag.ContinueOnError)
	flags.SetOutput(errOut)
	port := flags.Uint("port", 0, "show a single port")
	name := flags.String("filter", "", "match part of the process name")
	asJSON := flags.Bool("json", false, "write JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("ls takes no positional arguments")
	}
	if *port > 65535 || (*port == 0 && flagWasSet(flags, "port")) {
		return errors.New("--port must be between 1 and 65535")
	}
	rows, err := inspect.Ports(ctx, inspect.Filter{Port: uint16(*port), Name: *name})
	if err != nil {
		return err
	}
	if *asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(rows)
	}
	return writePorts(out, rows)
}

func flagWasSet(flags *flag.FlagSet, name string) bool {
	found := false
	flags.Visit(func(f *flag.Flag) {
		found = found || f.Name == name
	})
	return found
}

func kill(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("kill", flag.ContinueOnError)
	flags.SetOutput(errOut)
	byPID := flags.Bool("pid", false, "interpret the number as a PID")
	byPort := flags.Bool("port", false, "interpret the number as a port")
	var force bool
	flags.BoolVar(&force, "force", false, "skip confirmation")
	flags.BoolVar(&force, "f", false, "skip confirmation")
	if err := parseArgs(flags, args); err != nil {
		return err
	}
	if flags.NArg() != 1 || (*byPID && *byPort) {
		return errors.New("usage: portdesk kill [--port | --pid] <number> [--force | -f]")
	}
	value, err := strconv.ParseUint(flags.Arg(0), 10, 31)
	if err != nil || value == 0 || (*byPort && value > 65535) {
		return errors.New("expected a positive PID or a port from 1 through 65535")
	}
	var target inspect.Target
	if *byPID || value > 65535 {
		target, err = inspect.FindPID(ctx, int32(value))
	} else {
		target, err = inspect.FindPort(ctx, uint16(value))
		if !*byPort && errors.Is(err, inspect.ErrNoListener) {
			target, err = inspect.FindPID(ctx, int32(value))
		}
	}
	if err != nil {
		return err
	}

	fmt.Fprintf(out, "PID %d · %s\nPath: %s\n", target.PID, cell(target.Name), cell(target.Path))
	if !force {
		fmt.Fprint(out, "Terminate process? [y/N] ")
		line, readErr := bufio.NewReader(in).ReadString('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return readErr
		}
		if !strings.EqualFold(strings.TrimSpace(line), "y") {
			fmt.Fprintln(out, "Cancelled.")
			return nil
		}
	}

	if err := inspect.Terminate(ctx, target); err != nil {
		return err
	}
	fmt.Fprintf(out, "Termination requested for PID %d.\n", target.PID)
	return nil
}

func probeHost(ctx context.Context, args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("probe", flag.ContinueOnError)
	flags.SetOutput(errOut)
	ports := flags.String("ports", probe.DefaultPorts, "comma-separated ports and inclusive ranges")
	if err := parseArgs(flags, args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("usage: portdesk probe <host> [--ports 80,443,3000-3010]")
	}
	results, err := probe.Scan(ctx, flags.Arg(0), *ports)
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "PORT\tSTATUS\tLATENCY")
	for _, result := range results {
		fmt.Fprintf(table, "%d\t%s\t%.2f ms\n", result.Port, result.Status, result.LatencyMS)
	}
	return table.Flush()
}

// parseArgs lets commands accept flags on either side of a positional argument.
func parseArgs(flags *flag.FlagSet, args []string) error {
	var options, operands []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			operands = append(operands, args[i+1:]...)
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			operands = append(operands, arg)
			continue
		}

		options = append(options, arg)
		name, _, inline := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
		option := flags.Lookup(name)
		if option == nil || inline {
			continue
		}
		boolean, _ := option.Value.(interface{ IsBoolFlag() bool })
		if (boolean == nil || !boolean.IsBoolFlag()) && i+1 < len(args) {
			i++
			options = append(options, args[i])
		}
	}
	return flags.Parse(append(append(options, "--"), operands...))
}

func writePorts(out io.Writer, rows []inspect.Port) error {
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "PORT\tPROTO\tBIND\tPID\tPROCESS\tMEMORY")
	for _, row := range rows {
		bind := row.Bind
		if row.Exposed {
			bind += " [EXPOSED]"
		}
		pid := "—"
		if row.PID > 0 {
			pid = strconv.FormatInt(int64(row.PID), 10)
		}
		fmt.Fprintf(table, "%d\t%s\t%s\t%s\t%s\t%s\n", row.Number, row.Protocol, bind, pid, cell(row.Process), memory(row.MemoryBytes))
	}
	return table.Flush()
}

func cell(value string) string {
	if value == "" {
		return "—"
	}
	return strings.Map(func(r rune) rune {
		if r < ' ' || (r >= 0x7f && r <= 0x9f) {
			return ' '
		}
		return r
	}, value)
}

func memory(bytes uint64) string {
	if bytes == 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f MiB", float64(bytes)/(1<<20))
}
