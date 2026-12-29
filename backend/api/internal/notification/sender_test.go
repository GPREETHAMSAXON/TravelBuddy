package notification

import (
	"strings"
	"testing"
	"time"
)

func TestBuildMessage(t *testing.T) {
	msg, err := buildMessage("TravelBuddy <no-reply@travelbuddy.app>", "a@b.com",
		"Your TravelBuddy code", "Code: 123456\nExpires in 10 minutes.", time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	s := string(msg)
	for _, want := range []string{"To: a@b.com\r\n", "Content-Type: text/plain; charset=utf-8", "Code: 123456\r\nExpires"} {
		if !strings.Contains(s, want) {
			t.Errorf("message missing %q:\n%s", want, s)
		}
	}
}

func TestBuildMessageRejectsHeaderInjection(t *testing.T) {
	for _, to := range []string{"a@b.com\r\nBcc: x@evil.com", "a@b.com\nBcc: x@evil.com"} {
		if _, err := buildMessage("f@x.com", to, "s", "b", time.Now()); err == nil {
			t.Errorf("accepted %q", to)
		}
	}
	if _, err := buildMessage("f@x.com", "a@b.com", "hi\r\nBcc: x", "b", time.Now()); err == nil {
		t.Error("accepted subject with CRLF")
	}
}
