package inspect

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/shirou/gopsutil/v4/process"
)

var (
	ErrProtected  = errors.New("protected process")
	ErrStale      = errors.New("process identity changed")
	ErrNoListener = errors.New("no listening socket")
)

type Target struct {
	PID       int32
	StartedAt int64
	Name      string
	Path      string
}

func FindPort(ctx context.Context, port uint16) (Target, error) {
	rows, err := Ports(ctx, Filter{Port: port})
	if err != nil {
		return Target{}, err
	}
	if len(rows) == 0 {
		return Target{}, fmt.Errorf("port %d: %w", port, ErrNoListener)
	}

	owner := rows[0]
	if owner.PID <= 0 {
		return Target{}, fmt.Errorf("port %d has a socket whose PID is unavailable", port)
	}
	for _, row := range rows[1:] {
		if row.PID != owner.PID {
			return Target{}, fmt.Errorf("port %d has multiple socket owners; use kill --pid <pid>", port)
		}
	}
	target, err := FindPID(ctx, owner.PID)
	if err == nil && (owner.StartedAt == 0 || target.StartedAt != owner.StartedAt) {
		return Target{}, ErrStale
	}
	return target, err
}

func FindPID(ctx context.Context, pid int32) (Target, error) {
	p, err := openProcess(ctx, pid)
	if err != nil {
		return Target{}, err
	}
	started, err := p.CreateTimeWithContext(ctx)
	if err != nil || started <= 0 {
		return Target{}, fmt.Errorf("cannot identify PID %d: %w", pid, errors.Join(ErrStale, err))
	}
	name, _ := p.NameWithContext(ctx)
	path, _ := p.ExeWithContext(ctx)
	if name == "" && path != "" {
		name = filepath.Base(path)
	}
	return Target{PID: pid, StartedAt: started, Name: name, Path: path}, nil
}

func Terminate(ctx context.Context, target Target) error {
	p, err := openProcess(ctx, target.PID)
	if err != nil {
		return err
	}
	started, err := p.CreateTimeWithContext(ctx)
	if err != nil || started <= 0 || started != target.StartedAt {
		return fmt.Errorf("PID %d: %w", target.PID, errors.Join(ErrStale, err))
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.TerminateWithContext(ctx); err != nil {
		return fmt.Errorf("terminate PID %d: %w", target.PID, err)
	}
	return nil
}

func openProcess(ctx context.Context, pid int32) (*process.Process, error) {
	if pid <= 4 || int(pid) == os.Getpid() {
		return nil, fmt.Errorf("PID %d: %w", pid, ErrProtected)
	}
	p, err := process.NewProcessWithContext(ctx, pid)
	if err != nil {
		return nil, fmt.Errorf("open PID %d: %w", pid, err)
	}
	return p, nil
}
