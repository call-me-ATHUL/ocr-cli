//go:build linux

package observe

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplySchedulerBatchSetsAndReadsBackOnlyChildPolicy(t *testing.T) {
	child := exec.Command("sleep", "30")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = child.Process.Kill()
		_ = child.Wait()
	}()
	policy, err := ApplyScheduler(child.Process.Pid, "batch")
	if err != nil {
		t.Fatal(err)
	}
	if policy != "SCHED_BATCH" {
		t.Fatalf("applied policy = %q, want SCHED_BATCH", policy)
	}
	stats, err := Snapshot(child.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Policy != "SCHED_BATCH" {
		t.Fatalf("scheduler readback = %q, want SCHED_BATCH", stats.Policy)
	}
}

func TestApplySchedulerRejectsRealtimePolicy(t *testing.T) {
	if _, err := ApplyScheduler(os.Getpid(), "fifo"); err == nil {
		t.Fatal("realtime FIFO policy must not be accepted")
	}
}

func TestSnapshotReadsSchedulerAndProcStats(t *testing.T) {
	got, err := Snapshot(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if got.PID != os.Getpid() || got.Policy == "" {
		t.Fatalf("Snapshot() = %#v", got)
	}
}

func TestObserverMissingDirectObjectDoesNotFail(t *testing.T) {
	t.Setenv("OCR_EBPF_OBJECT", filepath.Join(t.TempDir(), "missing.bpf.o"))
	var stderr bytes.Buffer
	stop := ObserveChild(os.Getpid(), io.Discard, &stderr)
	stop()
	if !strings.Contains(stderr.String(), "BPF") || !strings.Contains(stderr.String(), "OCR continues") {
		t.Fatalf("missing direct BPF object was not non-fatal: %q", stderr.String())
	}
}

func TestObserverDirectObjectIsNonFatalOnAttachmentFailure(t *testing.T) {
	t.Setenv("OCR_EBPF_OBJECT", filepath.Join(t.TempDir(), "forbidden.bpf.o"))
	var stderr bytes.Buffer
	stop := ObserveChild(os.Getpid(), io.Discard, &stderr)
	stop()
	if !strings.Contains(stderr.String(), "OCR continues") {
		t.Fatalf("attachment failure was not non-fatal: %q", stderr.String())
	}
}

func TestObserverDirectAttachmentRequiresValidPIDAndObject(t *testing.T) {
	var stderr bytes.Buffer
	stop := ObserveChild(0, io.Discard, &stderr)
	stop()
	if stderr.Len() != 0 {
		t.Fatalf("invalid PID should not start an attachment: %q", stderr.String())
	}
}
