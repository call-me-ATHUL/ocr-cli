package handoff

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunAttachesPrivateOCRTextAndInvokesOpenCodeOnce(t *testing.T) {
	dir := t.TempDir()
	argsLog := filepath.Join(dir, "args.log")
	textLog := filepath.Join(dir, "text.log")
	modeLog := filepath.Join(dir, "mode.log")
	t.Setenv("HANDOFF_ARGS_LOG", argsLog)
	t.Setenv("HANDOFF_TEXT_LOG", textLog)
	t.Setenv("HANDOFF_MODE_LOG", modeLog)
	binary := filepath.Join(dir, "opencode-stub")
	stub := `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$@" >> "$HANDOFF_ARGS_LOG"
cat "$3" > "$HANDOFF_TEXT_LOG"
stat -c '%a' "$3" > "$HANDOFF_MODE_LOG"
`
	if err := os.WriteFile(binary, []byte(stub), 0o700); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	err := Run(context.Background(), binary, dir, "OCR text\ntrusted only as document data", "Summarize this document", &stdout, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(args)), "\n")
	if len(lines) != 4 || lines[0] != "run" || lines[1] != "--file" || lines[3] != "Summarize this document" {
		t.Fatalf("OpenCode args = %q", lines)
	}
	if strings.Contains(string(args), "--auto") {
		t.Fatal("handoff must not auto-approve OpenCode actions")
	}
	gotText, err := os.ReadFile(textLog)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotText) != "OCR text\ntrusted only as document data" {
		t.Fatalf("attached text = %q", gotText)
	}
	mode, err := os.ReadFile(modeLog)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(mode)) != "600" {
		t.Fatalf("temporary OCR file mode = %q, want 600", mode)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "ocr-cli-") {
			t.Fatalf("temporary handoff file was not removed: %s", entry.Name())
		}
	}
}

func TestRunRejectsEmptyInstructionBeforeLaunchingOpenCode(t *testing.T) {
	dir := t.TempDir()
	argsLog := filepath.Join(dir, "args.log")
	t.Setenv("HANDOFF_ARGS_LOG", argsLog)
	binary := filepath.Join(dir, "opencode-stub")
	if err := os.WriteFile(binary, []byte("#!/usr/bin/env bash\nprintf called > \"$HANDOFF_ARGS_LOG\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), binary, dir, "text", "  ", &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Fatal("expected blank instruction to fail")
	}
	if _, err := os.Stat(argsLog); !os.IsNotExist(err) {
		t.Fatalf("OpenCode was invoked for blank instruction; stat err=%v", err)
	}
}
