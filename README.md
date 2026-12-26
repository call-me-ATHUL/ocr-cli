# ocr-cli

A standalone local OCR utility. It is not part of `pencode` or PentestCode.
Go handles file validation, OCR tools, and CLI flow; a small Rust helper produces
portable Unicode word/punctuation counts and byte ranges. Inputs are UTF-8
`.txt`/`.md`, PNG/JPEG, or PDF.

## Build

This host's Go 1.22 toolchain is under `~/opencode/tmp/opencode/go/bin`;
`make` uses it by default. Rust/Cargo are found on `PATH`.

```sh
cd ~/Projects/ocr-cli
make build
make test
```

The build has no Go modules or Rust crates. Runtime OCR uses installed
Tesseract, Poppler `pdfinfo`, and `pdftoppm`.

## Use

```sh
# OCR a local image, PDF, or pass through UTF-8 text/Markdown
bin/ocr-cli ~/Pictures/scan.png
bin/ocr-cli docs/configuration.md
# For a filename beginning with '-', terminate flags first:
bin/ocr-cli -- -scan.md

# Preview and ask before one OpenCode CLI run
bin/ocr-cli --to-opencode ~/Documents/manual.pdf

# Optionally set only OCR subprocesses to SCHED_BATCH and report timing
bin/ocr-cli --sched batch ~/Documents/manual.pdf

# Optional scheduler/proc and syscall observation
bin/ocr-cli --observe ~/Pictures/scan.png
```

When `--to-opencode` is set, the program shows a bounded preview, asks for a
task instruction, then asks for explicit confirmation. A confirmed handoff runs
exactly one `opencode run --file ...` command. It never uses `--auto`, repeats
the model response, launches PentestCode, or executes OCR text as a command.
Declining leaves OpenCode unlaunched. Run without `--to-opencode` to print the
full extracted text to stdout.

OCR is bounded to 50 MiB input, 40 PDF pages, 40 million image pixels, and 10
MiB extracted text. PDFs are inspected before rasterization and rendered one
page at a time in a private temporary directory. Temporary handoff text is
mode 0600 under `~/opencode/tmp/opencode` and removed when the CLI run ends.

## Tokenization and limits

The Rust helper treats Unicode letter/number runs (including common combining
marks) as tokens, skips whitespace, and counts punctuation/symbols separately.
Chunks are reported as UTF-8 byte ranges. These are portable lexical counts,
not exact Gemini, OpenAI, or other provider token counts; chunk ranges are for
inspection and do not alter the attached source text.

The installed Tesseract data currently includes `eng` and `osd`. Use
`--lang eng` to select the OCR language explicitly.

## Scheduler control and observation

By default, OCR children keep their existing `SCHED_OTHER` behavior. Use
`--sched batch` or `--sched other` to set and read back only the `pdfinfo`,
`pdftoppm`, or Tesseract child policy. Each child reports its elapsed time and
`/proc` runtime/wait/slice stats. If the requested policy cannot be applied, the
operation reports an error instead of silently running under another policy.
No realtime FIFO/RR priorities or CPU affinity changes are supported.

`--observe` reads the OCR subprocess scheduler policy, RSS, and `/proc` scheduler
statistics. If `bpftrace` is present and the current process already has the
needed BPF privileges, it also counts `raw_syscalls:sys_enter` syscall IDs for
the OCR child. It records no syscall arguments, never elevates itself, never
changes scheduler policy or CPU affinity, and continues OCR if eBPF attachment
is unavailable. It sends an interrupt when the OCR child exits and force-stops
an unresponsive observer after one second. BPF attach timing is best-effort,
especially for very short image OCR jobs.
