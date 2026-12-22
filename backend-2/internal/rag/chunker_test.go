package rag

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormalizeText(t *testing.T) {
	in := "  Hello   world \r\n\r\n\r\nSecond\tline  \n\nThird  "
	got := NormalizeText(in)
	want := "Hello world\n\nSecond line\n\nThird"
	if got != want {
		t.Fatalf("NormalizeText() = %q, want %q", got, want)
	}
}

func TestChunkTextShortInput(t *testing.T) {
	chunks := ChunkText("  Just one short paragraph.  ", 1000, 150)
	if len(chunks) != 1 || chunks[0] != "Just one short paragraph." {
		t.Fatalf("unexpected chunks: %#v", chunks)
	}
	if ChunkText("   \n\n ", 1000, 150) != nil {
		t.Fatal("empty input should produce no chunks")
	}
}

func TestChunkTextLongInputRespectsBoundsAndOverlap(t *testing.T) {
	sentence := "This is a ticket booking knowledge base sentence used for chunking tests. "
	text := strings.Repeat(sentence, 80)
	chunks := ChunkText(text, 600, 90)
	if len(chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %d", len(chunks))
	}
	for i, ch := range chunks {
		if ch == "" {
			t.Fatalf("chunk %d is empty", i)
		}
		if n := utf8.RuneCountInString(ch); n > 600 {
			t.Fatalf("chunk %d has %d runes, exceeds size 600", i, n)
		}
	}
	// Consecutive chunks should share some text because of overlap.
	if len(chunks) > 1 {
		tail := []rune(chunks[0])
		head := []rune(chunks[1])
		if len(tail) < 20 || len(head) < 20 {
			t.Fatal("chunks unexpectedly short")
		}
		// The overlap starts somewhere inside the tail of the previous chunk.
		overlapFound := false
		window := string(tail[len(tail)-20:])
		if strings.Contains(chunks[1], window) {
			overlapFound = true
		}
		if !overlapFound {
			t.Fatalf("expected overlap between chunk 0 and 1")
		}
	}
}

func TestChunkTextUnicodeBangla(t *testing.T) {
	text := strings.Repeat("টিকিট বুকিং করার নিয়ম এবং রিফান্ড নীতি এখানে বর্ণনা করা হয়েছে। ", 40)
	chunks := ChunkText(text, 300, 50)
	if len(chunks) < 2 {
		t.Fatalf("expected multiple Bangla chunks, got %d", len(chunks))
	}
	for i, ch := range chunks {
		if !utf8.ValidString(ch) {
			t.Fatalf("chunk %d is not valid UTF-8", i)
		}
		if n := utf8.RuneCountInString(ch); n > 300 {
			t.Fatalf("chunk %d has %d runes, exceeds 300", i, n)
		}
	}
}

func TestChunkTextAlwaysProgresses(t *testing.T) {
	// No whitespace/sentence boundaries at all; fallback hard cut must still progress.
	text := strings.Repeat("অ", 2500)
	chunks := ChunkText(text, 500, 100)
	if len(chunks) == 0 {
		t.Fatal("expected chunks")
	}
	if len(chunks) > 20 {
		t.Fatalf("too many chunks, possible lack of progress: %d", len(chunks))
	}
}

func TestEstimateTokensAndHash(t *testing.T) {
	if EstimateTokens("") != 0 {
		t.Fatal("empty token count should be 0")
	}
	if EstimateTokens("hello") != 1 {
		t.Fatal("short text should be at least 1 token")
	}
	if hashText("abc") == hashText("abd") || len(hashText("abc")) != 64 {
		t.Fatal("hashText should produce distinct sha256 hex strings")
	}
}
