package panel

import (
	"encoding/json"
	"strings"
	"testing"
)

func body(t *testing.T, s string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestDestinationSchema(t *testing.T) {
	ok, err := destinationsTable.schema.check(body(t, `{"name":" RK Beach ","description":"Sea","state":"AP",
		"city":"Visakhapatnam","country":"India","latitude":17.71,"longitude":83.32,"category":"Beaches",
		"adult_price":499,"subtitle":"","image_paths":["a1.png"]}`), false)
	if err != nil {
		t.Fatalf("valid destination refused: %v", err)
	}
	if ok["name"] != "RK Beach" || ok["subtitle"] != nil || ok["adult_price"] != int64(499) {
		t.Fatalf("normalised = %#v", ok)
	}

	_, err = destinationsTable.schema.check(body(t, `{"name":"X"}`), false)
	e, isAPI := err.(*apiError)
	if !isAPI || e.Status != 422 || e.Fields["city"] == "" {
		t.Fatalf("missing fields: %#v", err)
	}

	for _, bad := range []string{
		`{"latitude": 91}`, `{"adult_price": 1.5}`, `{"adult_price": -1}`, `{"image_paths": ["../x.png"]}`,
		`{"unknown": 1}`, `{"is_active": "yes"}`,
	} {
		if _, err := destinationsTable.schema.check(body(t, bad), true); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	if _, err := destinationsTable.schema.check(body(t, `{}`), true); err == nil {
		t.Error("an empty PATCH was accepted")
	}
}

func TestTagAndReelRules(t *testing.T) {
	if _, err := tagsTable.schema.check(body(t, `{"name":"Hotels"}`), false); err == nil {
		t.Error("a tag named Hotels was accepted")
	}
	_, err := reelsTable.schema.check(body(t, `{"title":"T","location":"L","description":"D","image_path":"c.jpg",
		"video_path":"v.mp4","facts":[{"icon":"clock","label":"Time","value":"2 h"}],"starts_at":"2026-12-01T10:00:00+05:30"}`), false)
	if err != nil {
		t.Fatalf("valid reel refused: %v", err)
	}
	if checkSchedule(map[string]any{"starts_at": "2026-12-02T00:00:00Z", "ends_at": "2026-12-01T00:00:00Z"}) == nil {
		t.Error("an end before the start was accepted")
	}
}

func TestHomeItemRules(t *testing.T) {
	if checkItem(map[string]any{"placement": "category", "title": "Explore", "icon": "explore"}) == nil {
		t.Error("a category without a link was accepted")
	}
	if checkItem(map[string]any{"placement": "hero_banner", "title": "Hi"}) == nil {
		t.Error("a banner without an image was accepted")
	}
	if err := checkItem(map[string]any{"placement": "hero_banner", "title": "Hi", "storage_path": "h.png"}); err != nil {
		t.Errorf("valid banner refused: %v", err)
	}
}

func TestSniffImage(t *testing.T) {
	cases := map[string]string{
		"\xff\xd8\xff\xe0rest":             "jpg",
		"\x89PNG\r\n\x1a\nrest":            "png",
		"RIFF\x00\x00\x00\x00WEBPVP8 rest": "webp",
	}
	for in, want := range cases {
		if ext, _, ok := sniffImage([]byte(in)); !ok || ext != want {
			t.Errorf("sniff(%q) = %q, %v", in, ext, ok)
		}
	}
	if _, _, ok := sniffImage([]byte("GIF89a")); ok {
		t.Error("a GIF was accepted")
	}
}

func TestLikePattern(t *testing.T) {
	if got := likePattern(`50%_a\b`); got != `%50\%\_a\\b%` {
		t.Errorf("likePattern = %q", got)
	}
}

func TestVerificationMessages(t *testing.T) {
	if got := noDocument("Ram", ""); !strings.Contains(got, "hasn't sent an ID document") {
		t.Errorf("no case: %q", got)
	}
	if got := noDocument("Ram", "resubmission_required"); !strings.Contains(got, "turned down") {
		t.Errorf("resubmission: %q", got)
	}
	if got := noDocument("Ram", "processing"); !strings.Contains(got, "(processing)") {
		t.Errorf("processing: %q", got)
	}
	if got := sentence("only cases in manual review can be decided"); got != "Only cases in manual review can be decided." {
		t.Errorf("sentence: %q", got)
	}
}

func TestPeopleActionHelpers(t *testing.T) {
	if got := pgTextArray([]string{"Telugu", `a "b"`, `c\d`}); got != `{"Telugu","a \"b\"","c\\d"}` {
		t.Fatalf("pgTextArray = %s", got)
	}
	if _, msg := birthDate("2015-01-01"); msg == "" {
		t.Fatal("a child's birth date was accepted")
	}
	if d, msg := birthDate("1998-04-21"); msg != "" || d != "1998-04-21" {
		t.Fatalf("birthDate = %v %q", d, msg)
	}
	if d, msg := birthDate(""); msg != "" || d != nil {
		t.Fatal("empty birth date should clear it")
	}
	if itoa(7) != "7" || itoa(12) != "12" {
		t.Fatal("itoa")
	}
}
