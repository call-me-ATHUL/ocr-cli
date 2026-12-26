package tokenizer

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func helper(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tokenizer-helper")
	if err := os.WriteFile(path, []byte("#!/usr/bin/env bash\nset -euo pipefail\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAnalyzeParsesChunkRangesAndPassesTextOnStdin(t *testing.T) {
	binary := helper(t, `
	[[ "$1" == "--max-tokens" && "$2" == "2" ]]
	[[ "$(cat)" == "hello 世界" ]]
	printf '%s\n' 'count=3' 'chunk=0:6:2' 'chunk=6:12:1'
`)
	got, err := Analyze(context.Background(), binary, "hello 世界", 2)
	if err != nil {
		t.Fatal(err)
	}
	want := Analysis{TokenCount: 3, Chunks: []Chunk{{Start: 0, End: 6, Tokens: 2}, {Start: 6, End: 12, Tokens: 1}}}
	if got.TokenCount != want.TokenCount || len(got.Chunks) != len(want.Chunks) {
		t.Fatalf("Analyze() = %#v, want %#v", got, want)
	}
	for i := range want.Chunks {
		if got.Chunks[i] != want.Chunks[i] {
			t.Fatalf("chunk %d = %#v, want %#v", i, got.Chunks[i], want.Chunks[i])
		}
	}
}

func TestAnalyzeRejectsRangesOutsideInput(t *testing.T) {
	binary := helper(t, `printf '%s\n' 'count=1' 'chunk=0:99:1'`)
	_, err := Analyze(context.Background(), binary, "short", 8)
	if err == nil {
		t.Fatal("expected an out-of-range chunk to be rejected")
	}
}

func TestAnalyzeRejectsTokenStartAtEndOfInput(t *testing.T) {
	binary := helper(t, `printf '%s\n' 'count=1' 'chunk=5:5:1'`)
	_, err := Analyze(context.Background(), binary, "short", 8)
	if err == nil {
		t.Fatal("expected a chunk starting at end-of-input to be rejected")
	}
}
