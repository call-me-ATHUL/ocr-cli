//go:build linux

package observe

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
)

type Stats struct {
	PID    int
	Policy string
	RSSKB  uint64
	RunNS  uint64
	WaitNS uint64
	Slices uint64
}

func Snapshot(pid int) (Stats, error) {
	if pid <= 0 {
		return Stats{}, fmt.Errorf("PID must be positive")
	}
	base := "/proc/" + strconv.Itoa(pid)
	if _, err := os.Stat(base); err != nil {
		return Stats{}, fmt.Errorf("process %d is unavailable: %w", pid, err)
	}
	stats := Stats{PID: pid}
	policy, _, errno := syscall.RawSyscall(syscall.SYS_SCHED_GETSCHEDULER, uintptr(pid), 0, 0)
	if errno != 0 {
		return Stats{}, fmt.Errorf("read scheduler policy: %w", errno)
	}
	stats.Policy = policyName(int(policy))

	status, err := os.ReadFile(base + "/status")
	if err != nil {
		return Stats{}, fmt.Errorf("read process status: %w", err)
	}
	for _, line := range strings.Split(string(status), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(strings.TrimPrefix(line, "VmRSS:"))
			if len(fields) > 0 {
				stats.RSSKB, _ = strconv.ParseUint(fields[0], 10, 64)
			}
			break
		}
	}
	sched, err := os.ReadFile(base + "/schedstat")
	if err != nil {
		return Stats{}, fmt.Errorf("read schedstat: %w", err)
	}
	fields := strings.Fields(string(sched))
	if len(fields) < 3 {
		return Stats{}, fmt.Errorf("process schedstat is malformed")
	}
	stats.RunNS, err = strconv.ParseUint(fields[0], 10, 64)
	if err != nil {
		return Stats{}, fmt.Errorf("parse schedstat runtime: %w", err)
	}
	stats.WaitNS, err = strconv.ParseUint(fields[1], 10, 64)
	if err != nil {
		return Stats{}, fmt.Errorf("parse schedstat wait time: %w", err)
	}
	stats.Slices, err = strconv.ParseUint(fields[2], 10, 64)
	if err != nil {
		return Stats{}, fmt.Errorf("parse schedstat slices: %w", err)
	}
	return stats, nil
}

func ObserveChild(pid int, stdout, stderr io.Writer) func() {
	if pid <= 0 {
		return func() {}
	}
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	stats, err := Snapshot(pid)
	if err != nil {
		fmt.Fprintf(stderr, "process observer: %v\n", err)
	} else {
		fmt.Fprintf(stdout, "process pid=%d policy=%s rss=%dKiB run=%dns wait=%dns slices=%d\n",
			stats.PID, stats.Policy, stats.RSSKB, stats.RunNS, stats.WaitNS, stats.Slices)
	}

	return DirectEBPF(pid, stderr)
}

func policyName(policy int) string {
	switch policy {
	case 0:
		return "SCHED_OTHER"
	case 1:
		return "SCHED_FIFO"
	case 2:
		return "SCHED_RR"
	case 3:
		return "SCHED_BATCH"
	case 5:
		return "SCHED_IDLE"
	default:
		return "SCHED_" + strconv.Itoa(policy)
	}
}
