package matching

import (
	"strings"
	"testing"
	"time"
)

func ptr[T any](v T) *T { return &v }

var testLabels = labels{locale: "en", m: map[string]map[string]string{
	"language":   {"en": "English", "te": "Telugu", "hi": "Hindi"},
	"interest":   {"food": "Food & Cuisine", "beaches": "Beaches", "culture": "History & Culture"},
	"background": {"local_expert": "Local Expert"},
}}

func TestScore(t *testing.T) {
	b := &Buddy{Languages: []string{"te", "en"}, Interests: []string{"food", "beaches"}, Age: ptr(28),
		Background: ptr("local_expert"), covers: true}
	full := Preferences{Languages: []string{"en"}, Interests: []string{"street_food", "adventure"}, AgeMin: 21, AgeMax: 35, Background: "local_expert"}

	m := score(b, full, "Rushikonda Beach", testLabels)
	// 30 language + 25 interests (street_food->food, adventure->beaches) + 15 age + 10 background + 10 place + 5 neutral rating
	if m.Score != 95 {
		t.Fatalf("score = %d, want 95 (%v)", m.Score, m.Reasons)
	}
	joined := strings.Join(m.Reasons, " | ")
	for _, want := range []string{"Speaks English", "Into Food & Cuisine and Beaches", "Local Expert", "Knows Rushikonda Beach"} {
		if !strings.Contains(joined, want) {
			t.Errorf("reasons %q missing %q", joined, want)
		}
	}

	// No shared language costs the most; age outside the range decays.
	none := full
	none.Languages = []string{"hi"}
	if got := score(b, none, "Rushikonda Beach", testLabels).Score; got != 65 {
		t.Errorf("no shared language: %d, want 65", got)
	}
	older := *b
	older.Age = ptr(38) // 3 years over 35
	if got := score(&older, full, "Rushikonda Beach", testLabels).Score; got != 86 {
		t.Errorf("age outside range: %d, want 86", got)
	}
	// Nothing known about the traveller: neutral middle score.
	if got := score(b, Preferences{}, "", testLabels).Score; got != 15+12+8+5+5+5 {
		t.Errorf("neutral: %d", got)
	}
	// Half the interests covered: half the points.
	half := full
	half.Interests = []string{"food", "culture"}
	if got := score(b, half, "Rushikonda Beach", testLabels).Score; got != 30+12+15+10+10+5 {
		t.Errorf("half interests: %d", got)
	}
}

func TestAgeOn(t *testing.T) {
	dob := time.Date(1995, 6, 15, 0, 0, 0, 0, time.UTC)
	if a := *ageOn(&dob, time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC)); a != 30 {
		t.Errorf("day before birthday: %d", a)
	}
	if a := *ageOn(&dob, time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)); a != 31 {
		t.Errorf("on birthday: %d", a)
	}
	if ageOn(nil, time.Now()) != nil {
		t.Error("nil dob")
	}
}

func TestLabelsOf(t *testing.T) {
	if got := testLabels.of("language", []string{"en", "te", "xx"}); got != "English, Telugu and xx" {
		t.Errorf("got %q", got)
	}
}

func TestReasonsInTelugu(t *testing.T) {
	b := &Buddy{Languages: []string{"te", "en"}, Interests: []string{"food"}, covers: true}
	l := labels{locale: "te", m: map[string]map[string]string{"language": {"te": "తెలుగు"}, "interest": {"food": "ఆహారం & వంటకాలు"}}}
	m := score(b, Preferences{Languages: []string{"te"}, Interests: []string{"food"}}, "కైలాసగిరి", l)
	want := []string{"తెలుగు మాట్లాడతారు", "ఆహారం & వంటకాలుపై ఆసక్తి", "కైలాసగిరి గురించి తెలుసు"}
	for _, w := range want {
		found := false
		for _, r := range m.Reasons {
			found = found || r == w
		}
		if !found {
			t.Errorf("missing reason %q in %q", w, m.Reasons)
		}
	}
}
