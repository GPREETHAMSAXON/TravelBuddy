package engage

import (
	"strings"
	"testing"
	"time"
)

func TestActiveSlot(t *testing.T) {
	s := Settings{Slots: map[string]string{"breakfast": "08:30", "lunch": "12:45", "snacks": "16:45", "dinner": "19:45"}}
	at := func(hm string) time.Time {
		p, _ := time.ParseInLocation("15:04", hm, IST)
		return time.Date(2026, 12, 29, p.Hour(), p.Minute(), 0, 0, IST)
	}
	cases := map[string]string{
		"08:29": "", "08:30": "breakfast", "08:59": "breakfast", "09:00": "",
		"12:50": "lunch", "16:45": "snacks", "20:14": "dinner", "20:15": "", "23:00": "",
	}
	for hm, want := range cases {
		if got := activeSlot(s, at(hm), 30*time.Minute); got != want {
			t.Errorf("%s: got %q, want %q", hm, got, want)
		}
	}
	if got := activeSlot(Settings{Slots: map[string]string{"lunch": "nonsense"}}, at("12:50"), 30*time.Minute); got != "" {
		t.Errorf("bad time accepted: %q", got)
	}
}

func TestComposeMeal(t *testing.T) {
	u := mealUser{ID: "u1", Name: "Saxon Preetham", Locale: "en"}
	offer := Offer{ID: "o1", Title: "Beach café breakfast", Body: "Free coffee.", Discount: "20% OFF", Code: "VIZAG20",
		Image: "https://media/x.jpg", Link: "tb://offers/o1"}

	m, id, ok := composeMeal("breakfast", u, []Offer{offer}, nil, "2026-12-29")
	if !ok || id == nil || *id != "o1" {
		t.Fatalf("offer not used: %+v %v", m, id)
	}
	if m.Title != "☕ 20% OFF · Beach café breakfast" || !strings.Contains(m.Body, "VIZAG20") || m.Image == "" || m.Channel != "offers" {
		t.Errorf("offer message: %+v", m)
	}
	if len(m.Actions) != 2 || m.Actions[0].Link != "tb://offers/o1" || m.Actions[1].ID != "later" {
		t.Errorf("offer buttons: %+v", m.Actions)
	}

	u.Wish = &Pick{ID: "p1", Name: "Kailasagiri", Link: "tb://places/p1"}
	m, id, ok = composeMeal("snacks", u, nil, []Pick{{ID: "d1", Name: "Araku", Link: "tb://destinations/d1"}}, "2026-12-29")
	if !ok || id != nil || !strings.Contains(m.Body, "Kailasagiri") || m.Link != "tb://places/p1" || !strings.Contains(m.Title, "Saxon") {
		t.Errorf("wishlist pick: %+v", m)
	}

	u.Wish, u.Locale = nil, "te"
	m, _, ok = composeMeal("dinner", u, nil, []Pick{{ID: "d1", Name: "Araku", Link: "tb://destinations/d1"}}, "2026-12-29")
	if !ok || !strings.Contains(m.Body, "Araku") || !strings.Contains(m.Title, "రాత్రి") || m.Actions[0].Title != "చూడండి" {
		t.Errorf("telugu destination: %+v", m)
	}

	m, _, ok = composeMeal("lunch", mealUser{ID: "u2", Name: "Asha", Locale: "xx"}, nil, nil, "2026-12-29")
	if !ok || m.Link != "tb://explore" || !strings.HasPrefix(m.Title, "🍛") {
		t.Errorf("generic: %+v", m)
	}
	if _, _, ok := composeMeal("midnight", u, nil, nil, "2026-12-29"); ok {
		t.Error("unknown slot composed")
	}
}

func TestSpreadIsStable(t *testing.T) {
	a, b := spread("u1", "2026-12-29", 5), spread("u1", "2026-12-29", 5)
	if a != b || a < 0 || a >= 5 {
		t.Fatalf("spread %d %d", a, b)
	}
}

func TestAudience(t *testing.T) {
	a, err := ParseAudience([]byte(`{"roles":["traveller"],"locales":["en","hi"],"interests":["Beaches","Food \"street\""],"hasWishlist":true,"noTripForDays":14}`))
	if err != nil {
		t.Fatal(err)
	}
	cond, args := a.where(4)
	for _, want := range []string{"u.roles && $4::text[]", "u.locale = ANY($5::text[])", "$6::text[]", "wishlist_items", "days => $7::int"} {
		if !strings.Contains(cond, want) {
			t.Errorf("condition lacks %q: %s", want, cond)
		}
	}
	if len(args) != 4 || args[2] != `{"Beaches","Food \"street\""}` {
		t.Errorf("args: %#v", args)
	}
	if cond, args := (Audience{}).where(1); cond != "true" || len(args) != 0 {
		t.Errorf("empty audience: %s %v", cond, args)
	}
	for _, bad := range []string{`{"roles":["admin"]}`, `{"locales":["fr"]}`, `{"noTripForDays":999}`, `{"interests":[""]}`, `[1]`} {
		if _, err := ParseAudience([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if a, err := ParseAudience(nil); err != nil || len(a.Roles) != 0 {
		t.Errorf("nil audience: %v %v", a, err)
	}
}

func TestQuietTimes(t *testing.T) {
	for _, s := range []string{"00:00", "08:05", "22:00", "23:59"} {
		if got := fromMinutes(toMinutes(s)); got != s {
			t.Errorf("%s -> %d -> %s", s, toMinutes(s), got)
		}
	}
	for _, bad := range []string{"24:00", "8:00", "08:60", "ab:cd"} {
		if hhmm.MatchString(bad) {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestReminderText(t *testing.T) {
	title, body := reminderText("hi", "trip24", "Ravi", "9:00 AM")
	if title == "" || !strings.Contains(body, "Ravi") || !strings.Contains(body, "9:00 AM") {
		t.Errorf("%q %q", title, body)
	}
	if _, body := reminderText("en", "trip1h", "Ravi", "9:00 AM"); body != "Ravi meets you at 9:00 AM. Share your live location when you head out." {
		t.Errorf("en: %q", body)
	}
}
