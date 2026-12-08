package redact

import (
	"strings"
	"testing"
)

func BenchmarkRedactSecretsClean(b *testing.B) {
	line := strings.Repeat("2026-12-08 INFO processed 128 events without errors in worker loop; ", 8)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if out := Secrets(line); out == "" {
			b.Fatal("empty")
		}
	}
}

func BenchmarkRedactSecretsWithTokens(b *testing.B) {
	line := "Authorization: Bearer abcdef1234567890 token=mysecretvalue https://alice:pass123@example.com/api sk-test1234567890"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if out := Secrets(line); out == "" {
			b.Fatal("empty")
		}
	}
}
