package tokenizer

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Chunk struct {
	Start  int
	End    int
	Tokens int
}

type Analysis struct {
	TokenCount int
	Chunks     []Chunk
}

func Analyze(ctx context.Context, binary, text string, maxTokens int) (Analysis, error) {
	if maxTokens <= 0 {
		return Analysis{}, fmt.Errorf("max tokens per chunk must be positive")
	}
	command := exec.CommandContext(ctx, binary, "--max-tokens", strconv.Itoa(maxTokens))
	command.Stdin = strings.NewReader(text)
	output, err := command.Output()
	if err != nil {
		return Analysis{}, fmt.Errorf("run tokenizer: %w", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(output), "\n"), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "count=") {
		return Analysis{}, fmt.Errorf("tokenizer returned malformed count")
	}
	count, err := strconv.Atoi(strings.TrimPrefix(lines[0], "count="))
	if err != nil || count < 0 {
		return Analysis{}, fmt.Errorf("tokenizer returned invalid count")
	}
	analysis := Analysis{TokenCount: count, Chunks: make([]Chunk, 0, len(lines)-1)}
	previousEnd := -1
	total := 0
	for _, line := range lines[1:] {
		if !strings.HasPrefix(line, "chunk=") {
			return Analysis{}, fmt.Errorf("tokenizer returned malformed chunk")
		}
		fields := strings.Split(strings.TrimPrefix(line, "chunk="), ":")
		if len(fields) != 3 {
			return Analysis{}, fmt.Errorf("tokenizer returned malformed chunk range")
		}
		start, errStart := strconv.Atoi(fields[0])
		end, errEnd := strconv.Atoi(fields[1])
		tokens, errTokens := strconv.Atoi(fields[2])
		if errStart != nil || errEnd != nil || errTokens != nil || start < 0 || end < start || end > len(text) || tokens <= 0 {
			return Analysis{}, fmt.Errorf("tokenizer returned invalid chunk range")
		}
		if start >= len(text) || !utf8.RuneStart(text[start]) || (end < len(text) && !utf8.RuneStart(text[end])) {
			return Analysis{}, fmt.Errorf("tokenizer returned a range inside a UTF-8 rune")
		}
		if previousEnd > start {
			return Analysis{}, fmt.Errorf("tokenizer returned overlapping or unordered chunks")
		}
		analysis.Chunks = append(analysis.Chunks, Chunk{Start: start, End: end, Tokens: tokens})
		previousEnd = end
		total += tokens
	}
	if total != count {
		return Analysis{}, fmt.Errorf("tokenizer count does not match chunk counts")
	}
	return analysis, nil
}
