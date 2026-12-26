GO ?= $(HOME)/opencode/tmp/opencode/go/bin/go
CARGO ?= cargo
BIN_DIR := bin

.PHONY: build test clean

build:
	mkdir -p $(BIN_DIR)
	clang -O2 -g -target bpf -D__TARGET_ARCH_x86 -I/usr/include -I/usr/include/bpf -c internal/observe/ocr_observe.bpf.c -o $(BIN_DIR)/ocr-observe.bpf.o
	$(CARGO) build --release --manifest-path tokenizer/Cargo.toml
	$(GO) build -o $(BIN_DIR)/ocr-cli .
	cp tokenizer/target/release/ocr-tokenize $(BIN_DIR)/ocr-tokenize

test:
	$(CARGO) test --manifest-path tokenizer/Cargo.toml
	$(CARGO) clippy --manifest-path tokenizer/Cargo.toml -- -D warnings
	$(GO) test ./...
	$(GO) vet ./...

clean:
	rm -rf $(BIN_DIR) tokenizer/target
