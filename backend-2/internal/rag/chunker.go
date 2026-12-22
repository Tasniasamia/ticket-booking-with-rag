package rag

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode"
)

// NormalizeText collapses noisy whitespace while keeping paragraph breaks.
func NormalizeText(input string) string {
	input = strings.ReplaceAll(input, "\r\n", "\n")
	input = strings.ReplaceAll(input, "\r", "\n")

	rawParagraphs := strings.Split(input, "\n")
	paragraphs := make([]string, 0, len(rawParagraphs))
	var current []string
	flush := func() {
		if len(current) == 0 {
			return
		}
		paragraphs = append(paragraphs, strings.Join(current, " "))
		current = current[:0]
	}
	for _, line := range rawParagraphs {
		line = strings.TrimSpace(line)
		if line == "" {
			flush()
			continue
		}
		// Keep markdown headings/list items visually separate, but collapse
		// repeated spaces inside normal prose lines.
		line = strings.Join(strings.Fields(line), " ")
		current = append(current, line)
	}
	flush()
	return strings.Join(paragraphs, "\n\n")
}

// ChunkText splits text into overlapping rune windows. It prefers paragraph,
// sentence, then whitespace boundaries so chunks remain readable.
func ChunkText(input string, size, overlap int) []string {
	text := NormalizeText(input)
	if text == "" {
		return nil
	}
	if size < 200 {
		size = 200
	}
	if overlap < 0 {
		overlap = 0
	}
	if overlap >= size {
		overlap = size / 5
	}

	runes := []rune(text)
	if len(runes) <= size {
		return []string{text}
	}

	chunks := make([]string, 0, len(runes)/max(1, size-overlap)+1)
	start := 0
	for start < len(runes) {
		end := start + size
		if end >= len(runes) {
			if chunk := strings.TrimSpace(string(runes[start:])); chunk != "" {
				chunks = append(chunks, chunk)
			}
			break
		}

		minCut := start + size*7/10
		cut := end

		// 1) paragraph boundary
		for i := end; i > minCut; i-- {
			if runes[i-1] == '\n' {
				cut = i
				break
			}
		}
		// 2) sentence boundary (Latin + Bengali danda)
		if cut == end {
			for i := end; i > minCut; i-- {
				switch runes[i-1] {
				case '.', '!', '?', '।':
					cut = i
				}
				if cut != end {
					break
				}
			}
		}
		// 3) whitespace boundary
		if cut == end {
			for i := end; i > minCut; i-- {
				if unicode.IsSpace(runes[i-1]) {
					cut = i
					break
				}
			}
		}

		if cut <= start {
			cut = end
		}
		if chunk := strings.TrimSpace(string(runes[start:cut])); chunk != "" {
			chunks = append(chunks, chunk)
		}

		next := cut - overlap
		if next <= start {
			next = start + 1
		}
		start = next
		for start < len(runes) && start < cut && unicode.IsSpace(runes[start]) {
			start++
		}
	}
	return chunks
}

// EstimateTokens is a cheap provider-independent estimate (about 4 runes/token).
func EstimateTokens(text string) int {
	n := len([]rune(strings.TrimSpace(text)))
	if n == 0 {
		return 0
	}
	tokens := n / 4
	if tokens < 1 {
		tokens = 1
	}
	return tokens
}

func hashText(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	if maxRunes <= 1 {
		return string(r[:maxRunes])
	}
	return strings.TrimSpace(string(r[:maxRunes-1])) + "…"
}
