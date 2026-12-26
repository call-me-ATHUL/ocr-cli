# Standalone OCR Bridge Spec

## Goal

Provide a separate local OCR utility, independent of `pencode` and PentestCode, that can optionally send OCR-extracted text to one OpenCode CLI run after user confirmation.

## Behavior

- Accept one local UTF-8 `.txt`/`.md`, PNG/JPEG, or PDF input.
- Use Go for input validation, OCR orchestration, process control, and CLI prompts; use a dependency-free Rust helper for portable Unicode lexical token counts and chunk byte ranges.
- Use installed Tesseract for images and Poppler `pdfinfo`/`pdftoppm` for PDFs.
- Label counts approximate and model-independent; do not claim provider-specific token counts.
- Print extracted text by default. With `--to-opencode`, show a bounded preview, request a task instruction, and require a yes/no confirmation before one `opencode run --file` process.
- Treat attached OCR content as untrusted source data. Never use `--auto`, run OCR text as a command, or feed a model response into another CLI invocation.
- `--sched other|batch` optionally controls only OCR subprocess scheduling; default is unchanged. Read back the applied policy and report wall-clock duration. Do not expose realtime FIFO/RR, change CPU affinity, or change scheduling of the OpenCode process.
- `--observe` is optional and observation-only: read scheduler/proc stats and, when current privileges permit, count eBPF syscall IDs for OCR subprocesses. Do not record syscall arguments or elevate privileges.

## Limits

- Input size: 50 MiB.
- Extracted text: 10 MiB.
- PDF pages: 40; inspect before rasterization and render one page at a time.
- PNG/JPEG image area: 40 million pixels.
- OCR process timeout: 300 seconds.
- Handoff text file: private 0600 file under `~/opencode/tmp/opencode`, removed after the single run.

## Acceptance

- Go and Rust unit/CLI tests pass; no third-party Go modules or Rust crates are added.
- Real image and PDF OCR and Markdown pass-through succeed locally.
- Declining handoff starts no OpenCode process; accepting invokes exactly one run without `--auto`.
- Lack of eBPF permission does not fail OCR and does not trigger privilege escalation.
