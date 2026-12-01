package app

import (
	"testing"
	"time"
)

func TestMcodePromptDateStableWithinThread(t *testing.T) {
	threadA := "test-prompt-date-thread-a"
	threadB := "test-prompt-date-thread-b"
	t.Cleanup(func() {
		mcodePromptDates.Delete(threadA)
		mcodePromptDates.Delete(threadB)
	})

	day1 := time.Date(2026, 12, 1, 23, 59, 0, 0, time.UTC)
	day2 := time.Date(2026, 12, 2, 0, 1, 0, 0, time.UTC)
	day3 := time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)

	if got := mcodePromptDate(threadA, day1); !got.Equal(day1) {
		t.Fatalf("first call for threadA = %v, want %v", got, day1)
	}
	if got := mcodePromptDate(threadA, day2); !got.Equal(day1) {
		t.Fatalf("second call for threadA = %v, want %v", got, day1)
	}

	if got := mcodePromptDate(threadB, day2); !got.Equal(day2) {
		t.Fatalf("first call for threadB = %v, want %v", got, day2)
	}
	if got := mcodePromptDate(threadA, day3); !got.Equal(day1) {
		t.Fatalf("threadA after threadB = %v, want %v", got, day1)
	}

	if got := mcodePromptDate("", day1); !got.Equal(day1) {
		t.Fatalf("empty threadID day1 = %v, want %v", got, day1)
	}
	if got := mcodePromptDate("", day2); !got.Equal(day2) {
		t.Fatalf("empty threadID day2 = %v, want %v", got, day2)
	}
}
