# Standalone OCR Bridge Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: use test-driven-development; keep this OCR CLI independent of PentestCode/pencode and execute each task with focused tests.

**Goal:** Build a standalone utility that OCRs or reads a local file, produces portable Unicode token/chunk metadata, and—only after explicit confirmation—hands the text to one OpenCode CLI run.

**Architecture:** A Go CLI validates input, invokes installed Tesseract/Poppler tools with argument arrays, previews extracted text, and owns the one-shot OpenCode handoff. A dependency-free Rust helper tokenizes UTF-8 text into portable lexical tokens and reports chunk byte ranges. Optional, read-only observation is separate from task execution: proc scheduler readback and eBPF syscall-ID counts are enabled only by a flag; the utility never elevates itself.

**Tech Stack:** Go 1.22.6, Rust 1.100, installed Tesseract 5.5.5 (`eng`, `osd`), Poppler `pdfinfo`/`pdftoppm`, optional `bpftrace` 0.27.1, OpenCode `run --file`.

**Spec:** `docs/superpowers/specs/2026-12-12-ocr-bridge-spec.md`

## Global Constraints

- Project root: `~/Projects/ocr-cli`; do not modify `~/Projects/pencode`, `~/pentestcode`, or OpenCode configuration.
- Supported inputs: local UTF-8 text/Markdown, PNG/JPEG images, and PDFs inspected by `pdfinfo` then rasterized one page at a time with `pdftoppm`.
- Tokenization is model-independent Unicode word/number/punctuation tokenization; counts are not advertised as provider-exact token counts.
- OpenCode handoff is one `opencode run --file <temp-text> <instruction>` invocation after preview and explicit yes/no confirmation; never add `--auto`, never re-launch from model output.
- Temporary extracted text is mode 0600, held under `~/opencode/tmp/opencode`, and removed after the single run or cancellation.
- No new Go modules or Rust crates in the first version. External tools are invoked without a shell and with bounded inputs/timeouts.
- `--sched other|batch` changes only OCR child processes when explicitly requested; default leaves scheduling unchanged. Read back the applied policy and report wall-clock duration. Do not expose realtime FIFO/RR, change CPU affinity, or change scheduling of the OpenCode process.
- eBPF is opt-in observation only and counts syscall IDs (no syscall payloads). The utility never elevates itself; if the current process lacks BPF permission it reports that observation is unavailable and continues OCR.

## Review Focus

- Image or PDF is oversized or has too many pages: reject with a clear limit error before exhausting memory/disk; test byte and page caps.
- OCR text includes prompt-injection instructions: pass it only as attached, untrusted document content and do not interpret it as tool authorization; test that handoff prompt identifies it as source material.
- Paths include spaces, leading dashes, symlinks, or missing files: validate the chosen regular file and use argument arrays; test exact argv and failure behavior.
- Rust tokenizer receives invalid UTF-8 or Unicode punctuation/combining marks: return a controlled error or preserve valid boundaries; test multibyte and malformed input.
- User declines handoff or observer privilege: emit the OCR result, do not invoke OpenCode / bpftrace, and return cleanly; test both declines with executable stubs.

---

### Task 1: Rust portable tokenizer

**Files:**
- Create: `tokenizer/Cargo.toml`
- Create: `tokenizer/src/main.rs`
- Test: `tokenizer/tests/cli.rs` (black-box CLI protocol tests)

**Interfaces:**
- CLI: `ocr-tokenize --max-tokens N`, UTF-8 text on stdin.
- Stdout protocol: `count=<integer>` followed by `chunk=<start-byte>:<end-byte>:<token-count>` lines; byte ranges are half-open UTF-8 offsets into the original input. Whitespace is excluded from counts; letter/number runs are tokens and each non-whitespace punctuation/symbol is a token.
- No third-party crates; Rust exits nonzero on invalid UTF-8 or invalid limits.

- [ ] Write failing tests for Unicode token boundaries, punctuation, whitespace, byte ranges, empty input, and chunk limits.
- [ ] Run `cargo test` in `tokenizer/` and confirm the new behavior tests fail for missing implementation.
- [ ] Implement the tokenizer and the documented line protocol.
- [ ] Run `cargo test` and verify token count/ranges against the asserted fixtures.

### Task 2: Go OCR and file validation

**Files:**
- Create: `go.mod`
- Create: `main.go`
- Create: `internal/ocr/ocr.go`
- Test: `internal/ocr/ocr_test.go`

**Interfaces:**
- `ocr.Extract(ctx context.Context, input string, opts Options) (string, error)` supports `.txt`/`.md`, image files accepted by installed Tesseract, and PDF.
- `Options` contains OCR language (default `eng`), max input bytes (50 MiB), max PDF pages (40), DPI (200), and whole-job timeout (default 300 seconds).
- Use `exec.CommandContext` with separate argv; validate regular/readable input and recognize text by extension, PDFs by `%PDF-` magic, and PNG/JPEG by content sniffing plus a 40-million-pixel ceiling. Read page count from `pdfinfo` and reject over-limit PDFs before rasterizing. Rasterize one PDF page at a time to a 1400-pixel JPEG in a private temporary directory, OCR it, then remove it; cap extracted text at 10 MiB.

- [ ] Write failing tests using stub Tesseract and `pdftoppm` executables for plain-text pass-through, image OCR argv, ordered PDF pages, missing inputs, cap enforcement, timeout, and paths with spaces.
- [ ] Run `go test ./...` and verify the tests fail for the absent extractor.
- [ ] Implement input validation and OCR subprocess orchestration without shell interpolation.
- [ ] Run `go test ./...`; add one smoke test using an actual tiny local fixture if a safe fixture can be generated without extra dependencies.

### Task 3: One-shot OpenCode handoff and optional observer

**Files:**
- Modify: `main.go`
- Create: `internal/tokenizer/tokenizer.go`
- Create: `internal/tokenizer/tokenizer_test.go`
- Create: `internal/observe/observe_linux.go`
- Create: `internal/observe/observe_linux_test.go`
- Create: `README.md`
- Create: `Makefile`

**Interfaces:**
- CLI: `ocr-cli <file> [--lang eng] [--max-tokens 800] [--sched other|batch] [--to-opencode] [--observe]`; no scheduler changes unless `--sched` is supplied.
- Default mode displays a bounded OCR preview, total portable token count, and chunk ranges, then exits without launching another CLI.
- With `--to-opencode`, prompt for the task instruction and display a final confirmation before exactly one `opencode run --file ... <instruction>` call. Use a private temp text file under `~/opencode/tmp/opencode`; delete it on every exit path.
- With `--observe` or explicit `--sched`, report `/proc` scheduler policy/schedstat and wall-clock duration for OCR subprocesses. `--sched` only accepts `other` or `batch`, applies and reads back the policy for the OCR child, and errors if the requested policy could not be applied. Optional eBPF attaches read-only `bpftrace -p <pid>` tracepoint counters, filters to the selected child, captures syscall IDs/counts only, and reports unavailable permission without failing OCR. It never elevates itself, changes CPU affinity, or changes the OpenCode process.
- The handoff instruction explicitly frames OCR text as untrusted document content and asks the selected OpenCode task to analyze it; the OCR content itself never becomes shell commands.

- [ ] Write failing Go tests for per-child scheduler application/readback, elapsed-time reporting, declining handoff, accepting exactly one OpenCode invocation, temp-file cleanup, paths with spaces, prompt/source separation, and observer unavailable behavior.
- [ ] Run `go test ./...` and confirm the tests fail for missing handoff/observer behavior.
- [ ] Implement tokenizer process adapter, preview, confirmation flow, one-shot OpenCode subprocess, and optional proc/eBPF diagnostics.
- [ ] Run `go test ./...`; run `cargo test --manifest-path tokenizer/Cargo.toml`; manually verify a text file and one image/PDF; verify declined handoff starts no OpenCode process and accepted handoff starts exactly one.
- [ ] Document build/run commands and limitations, including approximate token counts and best-effort eBPF observation. Never launch PentestCode/pencode or feed an OpenCode response into another invocation.
