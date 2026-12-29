package safety

import (
	"strings"
	"testing"
	"time"
)

func TestNormalizePhone(t *testing.T) {
	for in, want := range map[string]string{
		"9876543210": "+919876543210", "09876543210": "+919876543210", "+91 98765-43210": "+919876543210",
		"+447911123456": "+447911123456", "+915876543210": "", "12345": "", "": "", "+91987654321": "",
	} {
		if got := normalizePhone(in); got != want {
			t.Errorf("normalizePhone(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBackoffIsQuickAtFirst(t *testing.T) {
	var total time.Duration
	for i := 1; i <= 3; i++ {
		total += backoff(i)
	}
	if total > 6*time.Second {
		t.Fatalf("first three retries take %s; an SOS must land within 10 s", total)
	}
	if backoff(MaxAttempts) < time.Minute {
		t.Fatal("late retries should back off")
	}
}

func TestMessageText(t *testing.T) {
	m := Message{Kind: "sos", Name: "Asha Rao", Link: "https://api.travelbuddy.app/t/AbCdEfGhIjKlMnOpQrStUv"}
	if s := m.Text(); !strings.Contains(s, "Asha Rao needs help") || !strings.Contains(s, m.Link) || !strings.Contains(s, "112") || len(s) > 160 {
		t.Fatalf("alert text (%d chars) = %q", len(s), s)
	}
	m.Kind = "all_clear"
	if s := m.Text(); !strings.Contains(s, "safe") || strings.Contains(s, "/t/") {
		t.Fatalf("all-clear text = %q", s)
	}
}
