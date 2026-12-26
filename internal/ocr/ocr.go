package ocr

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"local/ocr-cli/internal/observe"
)

const (
	defaultMaxBytes = int64(50 << 20)
	defaultMaxPages = 40
	defaultDPI      = 200
	defaultTimeout  = 300 * time.Second
	maxOutputBytes  = 10 << 20
	maxImagePixels  = 40_000_000
)

type Options struct {
	Language       string
	MaxBytes       int64
	MaxPages       int
	DPI            int
	Timeout        time.Duration
	Scheduler      string
	TempDir        string
	TesseractPath  string
	PdfinfoPath    string
	PdftoppmPath   string
	OnProcessStart func(pid int) func()
}

func Extract(parent context.Context, input string, opts Options) (string, error) {
	input, err := filepath.Abs(input)
	if err != nil {
		return "", fmt.Errorf("resolve input path: %w", err)
	}
	file, err := os.Open(input)
	if err != nil {
		return "", fmt.Errorf("open input: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", fmt.Errorf("stat input: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("input must be a regular file")
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxBytes
	}
	if info.Size() > maxBytes {
		return "", fmt.Errorf("input exceeds %d-byte limit", maxBytes)
	}

	prefix := make([]byte, 512)
	n, readErr := io.ReadFull(file, prefix)
	if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
		return "", fmt.Errorf("read input header: %w", readErr)
	}
	prefix = prefix[:n]
	ext := strings.ToLower(filepath.Ext(input))
	if ext == ".txt" || ext == ".md" || ext == ".markdown" {
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return "", fmt.Errorf("rewind text input: %w", err)
		}
		content, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
		if err != nil {
			return "", fmt.Errorf("read text input: %w", err)
		}
		if int64(len(content)) > maxBytes {
			return "", fmt.Errorf("input exceeds %d-byte limit", maxBytes)
		}
		if !utf8.Valid(content) {
			return "", fmt.Errorf("text input must be UTF-8")
		}
		if len(content) > maxOutputBytes {
			return "", fmt.Errorf("text input exceeds %d-byte extraction limit", maxOutputBytes)
		}
		return string(content), nil
	}

	lang := opts.Language
	if lang == "" {
		lang = "eng"
	}
	if !validLanguage(lang) {
		return "", fmt.Errorf("invalid OCR language %q", lang)
	}
	tesseract := opts.TesseractPath
	if tesseract == "" {
		tesseract = "tesseract"
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	if bytes.HasPrefix(prefix, []byte("%PDF-")) {
		return extractPDF(ctx, input, lang, tesseract, opts)
	}
	if contentType := http.DetectContentType(prefix); contentType == "image/png" || contentType == "image/jpeg" {
		if err := validateImageSize(input); err != nil {
			return "", err
		}
		return runTesseract(ctx, tesseract, input, lang, opts.Scheduler, opts.OnProcessStart)
	}
	return "", fmt.Errorf("unsupported input: use UTF-8 .txt/.md, PNG/JPEG, or PDF")
}

func extractPDF(ctx context.Context, input, lang, tesseract string, opts Options) (string, error) {
	pdfinfo := opts.PdfinfoPath
	if pdfinfo == "" {
		pdfinfo = "pdfinfo"
	}
	pdftoppm := opts.PdftoppmPath
	if pdftoppm == "" {
		pdftoppm = "pdftoppm"
	}
	maxPages := opts.MaxPages
	if maxPages <= 0 {
		maxPages = defaultMaxPages
	}
	dpi := opts.DPI
	if dpi <= 0 {
		dpi = defaultDPI
	}
	infoCommand := exec.CommandContext(ctx, pdfinfo, input)
	infoOutput, err := runCommand(ctx, infoCommand, 64<<10, 4096, opts.Scheduler, opts.OnProcessStart)
	if err != nil {
		return "", fmt.Errorf("inspect PDF: %w: %s", err, concise(infoOutput.stderr))
	}
	pages, err := parsePDFPages(infoOutput.stdout)
	if err != nil {
		return "", err
	}
	if pages > maxPages {
		return "", fmt.Errorf("PDF exceeds %d-page limit", maxPages)
	}

	base := opts.TempDir
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find home directory: %w", err)
		}
		base = filepath.Join(home, "opencode", "tmp", "opencode")
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", fmt.Errorf("create private temp directory: %w", err)
	}
	dir, err := os.MkdirTemp(base, "ocr-cli-pdf-")
	if err != nil {
		return "", fmt.Errorf("create PDF workspace: %w", err)
	}
	defer os.RemoveAll(dir)

	var text strings.Builder
	for page := 1; page <= pages; page++ {
		prefix := filepath.Join(dir, fmt.Sprintf("page-%04d", page))
		command := exec.CommandContext(ctx, pdftoppm,
			"-f", strconv.Itoa(page), "-l", strconv.Itoa(page), "-singlefile",
			"-r", strconv.Itoa(dpi), "-scale-to", "1400", "-jpeg", "-jpegopt", "quality=75", input, prefix,
		)
		output, err := runCommand(ctx, command, 4096, 4096, opts.Scheduler, opts.OnProcessStart)
		if err != nil {
			return "", fmt.Errorf("rasterize PDF page %d: %w: %s", page, err, concise(output.stderr))
		}
		imagePath := prefix + ".jpg"
		pageText, err := runTesseract(ctx, tesseract, imagePath, lang, opts.Scheduler, opts.OnProcessStart)
		if err != nil {
			return "", fmt.Errorf("OCR PDF page %d: %w", page, err)
		}
		_ = os.Remove(imagePath)
		if text.Len()+len(pageText) > maxOutputBytes {
			return "", fmt.Errorf("OCR output exceeds %d-byte limit", maxOutputBytes)
		}
		text.WriteString(pageText)
	}
	return text.String(), nil
}

func parsePDFPages(output []byte) (int, error) {
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "Pages:" {
			pages, err := strconv.Atoi(fields[1])
			if err != nil || pages < 1 {
				return 0, fmt.Errorf("PDF page count is invalid")
			}
			return pages, nil
		}
	}
	return 0, fmt.Errorf("pdfinfo did not report a page count")
}

func runTesseract(ctx context.Context, binary, input, lang, scheduler string, onProcessStart func(int) func()) (string, error) {
	command := exec.CommandContext(ctx, binary, input, "stdout", "-l", lang)
	output, err := runCommand(ctx, command, maxOutputBytes, 4096, scheduler, onProcessStart)
	if err != nil {
		return "", fmt.Errorf("run Tesseract: %w: %s", err, concise(output.stderr))
	}
	if !utf8.Valid(output.stdout) {
		return "", fmt.Errorf("Tesseract returned invalid UTF-8")
	}
	return string(output.stdout), nil
}

type commandOutput struct {
	stdout []byte
	stderr []byte
}

type limitedBuffer struct {
	buffer bytes.Buffer
	limit  int
	over   bool
}

func (b *limitedBuffer) Write(value []byte) (int, error) {
	remaining := b.limit - b.buffer.Len()
	if remaining > 0 {
		if len(value) > remaining {
			_, _ = b.buffer.Write(value[:remaining])
			b.over = true
			return len(value), nil
		}
		_, _ = b.buffer.Write(value)
	}
	if len(value) > remaining {
		b.over = true
	}
	return len(value), nil
}

func runCommand(ctx context.Context, command *exec.Cmd, stdoutLimit, stderrLimit int, scheduler string, onProcessStart func(int) func()) (commandOutput, error) {
	stdout := &limitedBuffer{limit: stdoutLimit}
	stderr := &limitedBuffer{limit: stderrLimit}
	command.Stdout = stdout
	command.Stderr = stderr
	if err := command.Start(); err != nil {
		return commandOutput{stderr: stderr.buffer.Bytes()}, err
	}
	if scheduler != "" {
		if _, err := observe.ApplyScheduler(command.Process.Pid, scheduler); err != nil {
			_ = command.Process.Kill()
			_ = command.Wait()
			return commandOutput{stdout: stdout.buffer.Bytes(), stderr: stderr.buffer.Bytes()}, fmt.Errorf("apply scheduler policy %q: %w", scheduler, err)
		}
	}
	stopObserver := func() {}
	if onProcessStart != nil {
		if stop := onProcessStart(command.Process.Pid); stop != nil {
			stopObserver = stop
		}
	}
	err := command.Wait()
	stopObserver()
	result := commandOutput{stdout: stdout.buffer.Bytes(), stderr: stderr.buffer.Bytes()}
	if stdout.over || stderr.over {
		return result, fmt.Errorf("command output exceeded configured limit")
	}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	return result, err
}

func validateImageSize(input string) error {
	file, err := os.Open(input)
	if err != nil {
		return fmt.Errorf("open image: %w", err)
	}
	defer file.Close()
	config, _, err := image.DecodeConfig(file)
	if err != nil {
		return fmt.Errorf("decode image dimensions: %w", err)
	}
	if config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > maxImagePixels {
		return fmt.Errorf("image exceeds %d-pixel limit or has invalid dimensions", maxImagePixels)
	}
	return nil
}

func validLanguage(lang string) bool {
	for _, r := range lang {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '+' && r != '_' {
			return false
		}
	}
	return lang != ""
}

func concise(output []byte) string {
	text := strings.TrimSpace(string(output))
	if len(text) > 400 {
		return text[:400]
	}
	return text
}
