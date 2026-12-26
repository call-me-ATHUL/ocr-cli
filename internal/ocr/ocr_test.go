package ocr

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func executable(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/usr/bin/env bash\nset -euo pipefail\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTextFileIsPassedThroughVerbatim(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "docs with spaces.md")
	want := "# Setup\n\nInstall package.\n"
	if err := os.WriteFile(input, []byte(want), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Extract(context.Background(), input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("Extract() = %q, want %q", got, want)
	}
}

func TestTextSymlinkToRegularFileIsReadable(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "source.md")
	if err := os.WriteFile(target, []byte("safe text"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "linked.md")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	got, err := Extract(context.Background(), link, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got != "safe text" {
		t.Fatalf("Extract() = %q", got)
	}
}

func TestImageIsOCRedByTesseract(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "scan with spaces.png")
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, imageBytes.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	tesseract := executable(t, dir, "tesseract", `
	[[ "$1" == *"scan with spaces.png" ]]
	[[ "$2" == "stdout" ]]
	[[ "$3" == "-l" && "$4" == "eng" ]]
	printf 'recognized image text\n'
`)
	got, err := Extract(context.Background(), input, Options{TesseractPath: tesseract})
	if err != nil {
		t.Fatal(err)
	}
	if got != "recognized image text\n" {
		t.Fatalf("Extract() = %q", got)
	}
}

func TestImageOCROperationRespectsWholeJobTimeout(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "scan.png")
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, imageBytes.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	tesseract := executable(t, dir, "tesseract", `exec sleep 5`)
	_, err := Extract(context.Background(), input, Options{TesseractPath: tesseract, Timeout: 20 * time.Millisecond})
	if err == nil || !bytes.Contains([]byte(err.Error()), []byte("deadline exceeded")) {
		t.Fatalf("expected timeout error, got %v", err)
	}
}

func TestImageOCRCanApplyBatchPolicyToItsChild(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "scan.png")
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, imageBytes.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	tesseract := executable(t, dir, "tesseract", `exec sleep 0.1`)
	policy := -1
	_, err := Extract(context.Background(), input, Options{
		TesseractPath: tesseract,
		Scheduler:     "batch",
		OnProcessStart: func(pid int) func() {
			got, _, errno := syscall.RawSyscall(syscall.SYS_SCHED_GETSCHEDULER, uintptr(pid), 0, 0)
			if errno == 0 {
				policy = int(got)
			}
			return func() {}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if policy != 3 {
		t.Fatalf("OCR child policy = %d, want SCHED_BATCH(3)", policy)
	}
}

func TestPDFPagesAreOCRedInNumericOrder(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "manual.pdf")
	if err := os.WriteFile(input, []byte("%PDF-1.7\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pdfinfo := executable(t, dir, "pdfinfo", `printf '%s\n' 'Pages: 2'`)
	pdftoppm := executable(t, dir, "pdftoppm", `
	prefix="${!#}"
	: > "${prefix}.jpg"
`)
	tesseract := executable(t, dir, "tesseract", `
	case "$1" in
	  *-0001.jpg) printf 'first page\n' ;;
	  *-0002.jpg) printf 'second page\n' ;;
	  *) exit 20 ;;
	esac
`)
	got, err := Extract(context.Background(), input, Options{
		PdfinfoPath:   pdfinfo,
		PdftoppmPath:  pdftoppm,
		TesseractPath: tesseract,
		TempDir:       dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != "first page\nsecond page\n" {
		t.Fatalf("Extract() = %q", got)
	}
}

func TestRejectsPDFPageLimitBeforeRasterizingPages(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "too-many.pdf")
	if err := os.WriteFile(input, []byte("%PDF-1.7\\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pdfinfo := executable(t, dir, "pdfinfo", `printf '%s\n' 'Pages: 3'`)
	rasterizedLog := filepath.Join(dir, "rasterized.log")
	pdftoppm := executable(t, dir, "pdftoppm", `printf called > "$RASTERIZED_LOG"`)
	t.Setenv("RASTERIZED_LOG", rasterizedLog)
	_, err := Extract(context.Background(), input, Options{PdfinfoPath: pdfinfo, PdftoppmPath: pdftoppm, MaxPages: 2, TempDir: dir})
	if err == nil || !bytes.Contains([]byte(err.Error()), []byte("exceeds 2-page limit")) {
		t.Fatalf("expected page cap error, got %v", err)
	}
	if _, err := os.Stat(rasterizedLog); !os.IsNotExist(err) {
		t.Fatalf("PDF was rasterized before page cap check; stat err=%v", err)
	}
}

func TestRejectsInputOverConfiguredByteLimit(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "large.txt")
	if err := os.WriteFile(input, []byte("four"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Extract(context.Background(), input, Options{MaxBytes: 3})
	if err == nil {
		t.Fatal("expected oversized input to be rejected")
	}
}

func TestRejectsUnsupportedFileContent(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "payload.bin")
	if err := os.WriteFile(input, []byte{0, 1, 2, 3}, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Extract(context.Background(), input, Options{})
	if err == nil {
		t.Fatal("expected unsupported content to be rejected")
	}
}
