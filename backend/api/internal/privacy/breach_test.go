package privacy

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeMailer struct{ to []string }

func (f *fakeMailer) SendEmail(_ context.Context, to, subject, body string) error {
	if strings.Contains(body, "{name}") {
		return errors.New("name not filled")
	}
	if to == "bad@example.com" {
		return errors.New("rejected")
	}
	f.to = append(f.to, to)
	return nil
}

func TestBreachNotices(t *testing.T) {
	long := "Dear {name}, " + strings.Repeat("what happened, what it means, what we did, what to do. ", 5)
	if err := (BreachNotice{Subject: "x", Body: "too short"}).Validate(); err == nil {
		t.Fatal("short notice accepted")
	}
	if err := (BreachNotice{Subject: "a\nb", Body: long}).Validate(); err == nil {
		t.Fatal("two-line subject accepted")
	}
	m := &fakeMailer{}
	var rec bytes.Buffer
	rs := []Recipient{{"u1", "Ram", "ram@example.com"}, {"u2", "Sita", "bad@example.com"}}
	sent, failed, err := SendBreachNotices(context.Background(), m, rs, BreachNotice{Subject: "Security notice", Body: long}, 0, &rec)
	if err != nil || sent != 1 || failed != 1 {
		t.Fatalf("sent=%d failed=%d err=%v", sent, failed, err)
	}
	lines := strings.Split(strings.TrimSpace(rec.String()), "\n")
	if len(lines) != 3 || !strings.Contains(lines[1], "u1,ram@example.com") || !strings.Contains(lines[2], "failed: rejected") {
		t.Fatalf("record:\n%s", rec.String())
	}
	if quoteArray([]string{`a"b`}) != `"a\"b"` {
		t.Fatal("quoteArray")
	}
}
