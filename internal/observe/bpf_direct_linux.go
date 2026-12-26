//go:build linux

package observe

/*
#cgo CFLAGS: -I/usr/include
#cgo LDFLAGS: -lbpf -lelf -lz
#include <bpf/libbpf.h>
#include <bpf/bpf.h>
#include <errno.h>
#include <stdlib.h>
#include <string.h>

extern int ocr_bpf_enter(void *ctx);

static int ocr_bpf_log(enum libbpf_print_level level, const char *format, va_list args) {
	(void)level; (void)format; (void)args;
	return 0;
}

static struct bpf_object *ocr_bpf_open_and_load(const char *file, char *err, size_t err_size) {
	libbpf_set_strict_mode(LIBBPF_STRICT_ALL);
	libbpf_set_print(ocr_bpf_log);
	struct bpf_object *obj = bpf_object__open_file(file, NULL);
	if (libbpf_get_error(obj)) {
		const char *e = strerror(errno);
		snprintf(err, err_size, "open BPF object: %s", e);
		return NULL;
	}
	if (bpf_object__load(obj)) {
		const char *e = strerror(errno);
		snprintf(err, err_size, "load BPF object: %s", e);
		bpf_object__close(obj);
		return NULL;
	}
	return obj;
}

static struct bpf_link *ocr_bpf_attach(struct bpf_object *obj, const char *name, int *map_fd, char *err, size_t err_size) {
	struct bpf_program *prog = bpf_object__find_program_by_name(obj, name);
	if (!prog) {
		snprintf(err, err_size, "find BPF program %s", name);
		return NULL;
	}
	struct bpf_map *map = bpf_object__find_map_by_name(obj, "syscount");
	if (!map) {
		snprintf(err, err_size, "find syscall count map");
		return NULL;
	}
	*map_fd = bpf_map__fd(map);
	struct bpf_link *link = bpf_program__attach(prog);
	if (libbpf_get_error(link)) {
		snprintf(err, err_size, "attach BPF program: %s", strerror(errno));
		return NULL;
	}
	return link;
}

static void ocr_bpf_close(struct bpf_link *link, struct bpf_object *obj) {
	if (link) bpf_link__destroy(link);
	if (obj) bpf_object__close(obj);
}

static int ocr_bpf_map_get(int fd, unsigned int pid, unsigned int *count) {
	unsigned int key = pid;
	return bpf_map_lookup_elem(fd, &key, count);
}
*/
import "C"

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"unsafe"
)

// DirectEBPF attempts a libbpf attachment. The BPF program is read-only and
// emits only per-PID syscall counts. Attach failure is reported, never fatal.
func DirectEBPF(pid int, stderr io.Writer) func() {
	if pid <= 0 {
		return func() {}
	}
	object := os.Getenv("OCR_EBPF_OBJECT")
	if object == "" {
		object = filepath.Join(filepath.Dir(os.Args[0]), "ocr-observe.bpf.o")
		if _, err := os.Stat(object); err != nil {
			fmt.Fprintln(stderr, "eBPF observer unavailable: BPF object not found; OCR continues without syscall counts")
			return func() {}
		}
	}
	if _, err := os.Stat(object); err != nil {
		fmt.Fprintf(stderr, "eBPF observer unavailable: %v; OCR continues without syscall counts\n", err)
		return func() {}
	}

	cObject := C.CString(object)
	defer C.free(unsafe.Pointer(cObject))
	var errBuf [512]byte
	cErr := (*C.char)(unsafe.Pointer(&errBuf[0]))
	obj := C.ocr_bpf_open_and_load(cObject, cErr, C.size_t(len(errBuf)))
	if obj == nil {
		fmt.Fprintf(stderr, "eBPF observer unavailable: %s; OCR continues\n", C.GoString(cErr))
		return func() {}
	}

	var mapFD C.int
	cName := C.CString("trace_sys_enter")
	defer C.free(unsafe.Pointer(cName))
	link := C.ocr_bpf_attach(obj, cName, &mapFD, cErr, C.size_t(len(errBuf)))
	if link == nil {
		C.ocr_bpf_close(nil, obj)
		fmt.Fprintf(stderr, "eBPF observer unavailable: %s; OCR continues\n", C.GoString(cErr))
		return func() {}
	}

	var count C.uint
	if C.ocr_bpf_map_get(mapFD, C.uint(pid), &count) == 0 {
		fmt.Fprintf(stderr, "eBPF direct observer attached for pid=%d; initial syscalls=%d\n", pid, uint(count))
	} else {
		fmt.Fprintf(stderr, "eBPF direct observer attached for pid=%d\n", pid)
	}

	stopped := false
	return func() {
		if stopped {
			return
		}
		stopped = true
		var finalCount C.uint
		if C.ocr_bpf_map_get(mapFD, C.uint(pid), &finalCount) == 0 {
			fmt.Fprintf(stderr, "eBPF direct observer stopped pid=%d syscalls=%d\n", pid, uint(finalCount))
		} else {
			fmt.Fprintf(stderr, "eBPF direct observer stopped pid=%d\n", pid)
		}
		C.ocr_bpf_close(link, obj)
		runtime.KeepAlive(mapFD)
	}
}

// Ensure direct BPF tooling is available at build time through the regular Go toolchain.
func directEBPFToolAvailable() bool {
	_, err := exec.LookPath("clang")
	return err == nil
}
