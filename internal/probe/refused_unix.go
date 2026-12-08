//go:build !windows

package probe

import "syscall"

const connectionRefused = syscall.ECONNREFUSED
