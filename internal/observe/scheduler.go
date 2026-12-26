//go:build linux

package observe

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

type schedParam struct {
	Priority int32
}

func ApplyScheduler(pid int, policy string) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("PID must be positive")
	}
	var scheduler uintptr
	switch policy {
	case "other":
		scheduler = 0
	case "batch":
		scheduler = 3
	default:
		return "", fmt.Errorf("unsupported scheduler %q; allowed: other, batch", policy)
	}
	param := schedParam{}
	_, _, errno := syscall.RawSyscall(syscall.SYS_SCHED_SETSCHEDULER, uintptr(pid), scheduler, uintptr(unsafe.Pointer(&param)))
	runtime.KeepAlive(&param)
	if errno != 0 {
		return "", fmt.Errorf("sched_setscheduler(%s): %w", policy, errno)
	}
	readback, _, errno := syscall.RawSyscall(syscall.SYS_SCHED_GETSCHEDULER, uintptr(pid), 0, 0)
	if errno != 0 {
		return "", fmt.Errorf("sched_getscheduler readback: %w", errno)
	}
	name := policyName(int(readback))
	if name != "SCHED_"+map[string]string{"other": "OTHER", "batch": "BATCH"}[policy] {
		return "", fmt.Errorf("scheduler readback mismatch: requested %s, got %s", policy, name)
	}
	return name, nil
}
