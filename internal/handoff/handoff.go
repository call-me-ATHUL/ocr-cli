package handoff

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func Run(ctx context.Context, binary, tempRoot, text, instruction string, stdout, stderr io.Writer) error {
	if strings.TrimSpace(instruction) == "" {
		return fmt.Errorf("instruction must not be empty")
	}
	if tempRoot == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("find home directory: %w", err)
		}
		tempRoot = filepath.Join(home, "opencode", "tmp", "opencode")
	}
	if err := os.MkdirAll(tempRoot, 0o700); err != nil {
		return fmt.Errorf("create private temp directory: %w", err)
	}
	dir, err := os.MkdirTemp(tempRoot, "ocr-cli-handoff-")
	if err != nil {
		return fmt.Errorf("create handoff directory: %w", err)
	}
	defer os.RemoveAll(dir)

	textPath := filepath.Join(dir, "ocr.txt")
	file, err := os.OpenFile(textPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create OCR attachment: %w", err)
	}
	if _, err := io.WriteString(file, text); err != nil {
		file.Close()
		return fmt.Errorf("write OCR attachment: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close OCR attachment: %w", err)
	}

	command := exec.CommandContext(ctx, binary, "run", "--file", textPath, instruction)
	command.Stdout = stdout
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("OpenCode run failed: %w", err)
	}
	return nil
}
