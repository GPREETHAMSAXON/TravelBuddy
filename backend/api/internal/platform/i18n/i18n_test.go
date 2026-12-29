package i18n

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNegotiate(t *testing.T) {
	for _, c := range []struct{ query, header, want string }{
		{"", "", "en"},
		{"", "te-IN,te;q=0.9,en;q=0.8", "te"},
		{"", "fr-FR, hi;q=0.7, en;q=0.5", "hi"},
		{"", "en;q=0.4, hi;q=0.8", "hi"},
		{"", "fr, de", "en"},
		{"hi", "te", "hi"},
		{"xx", "te", "te"},
		{"", "te;q=0", "en"},
	} {
		r := httptest.NewRequest("GET", "/v1/places?lang="+c.query, nil)
		if c.header != "" {
			r.Header.Set("Accept-Language", c.header)
		}
		if got := Negotiate(r); got != c.want {
			t.Errorf("lang=%q Accept-Language=%q: got %q, want %q", c.query, c.header, got, c.want)
		}
	}
}

func TestLocalize(t *testing.T) {
	raw := `{"hi":{"name":"आरके बीच","tagline":""},"te":{"name":"ఆర్‌కే బీచ్"}}`
	name, tagline := "RK Beach", "The city's favourite promenade"
	Localize(With(context.Background(), "hi"), raw, map[string]*string{"name": &name, "tagline": &tagline})
	if name != "आरके बीच" || tagline != "The city's favourite promenade" {
		t.Fatalf("hi: %q / %q (empty translations must fall back)", name, tagline)
	}
	name = "RK Beach"
	Localize(context.Background(), raw, map[string]*string{"name": &name})
	if name != "RK Beach" {
		t.Fatalf("default locale changed the text: %q", name)
	}
	Localize(With(context.Background(), "te"), "not json", map[string]*string{"name": &name})
	if name != "RK Beach" {
		t.Fatal("bad JSON must leave English")
	}
}

func TestValidate(t *testing.T) {
	ok := Texts{"hi": {"name": "x"}, "te": {"tagline": "y"}}
	if _, _, valid := Validate(ok, []string{"name", "tagline"}, 10); !valid {
		t.Fatal("valid input refused")
	}
	for _, bad := range []Texts{{"en": {"name": "x"}}, {"fr": {"name": "x"}}, {"hi": {"price": "x"}}, {"hi": {"name": "much too long"}}} {
		if _, _, valid := Validate(bad, []string{"name", "tagline"}, 10); valid {
			t.Errorf("accepted %v", bad)
		}
	}
}

// Every message has all three languages, and each translation takes the same
// arguments as the English (no %!(EXTRA) or %!s(MISSING) at runtime).
func TestMessagesComplete(t *testing.T) {
	for key, m := range messages {
		for _, l := range Supported {
			if m[l] == "" {
				t.Errorf("%s has no %s text", key, l)
			}
		}
		args := []any{"A", "B"}
		if key == "notify.review.body" {
			args = []any{5, "B"}
		}
		n := strings.Count(m["en"], "%")
		for _, l := range Supported {
			got := T(l, key, args[:min(n, len(args))]...)
			if strings.Contains(got, "%!") {
				t.Errorf("%s in %s: %q", key, l, got)
			}
		}
	}
	if got := T("hi", "notify.refund.body", "₹500", "TB-ABC123"); !strings.Contains(got, "TB-ABC123 के ₹500") {
		t.Errorf("argument order not kept: %q", got)
	}
}
