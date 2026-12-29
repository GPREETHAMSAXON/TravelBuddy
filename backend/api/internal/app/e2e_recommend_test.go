package app

import (
	"fmt"
	"strings"
	"testing"
)

// Recommendations: travellers who saved the same places teach the model;
// a new traveller is shown what is similar to what they saved, with the
// reason in their language. Signed-out callers get popularity only.
func TestRecommendations(t *testing.T) {
	e := setup(t)
	e.discoveryFixture()
	admin := e.admin("recs-admin@example.com")
	place := func(slug, name, cat string, lat float64) string {
		return e.createPlace(admin, map[string]any{"slug": slug, "name": name, "category": cat,
			"location": map[string]float64{"lat": lat, "lng": 80.0}, "isPublished": true})
	}
	beachA := place("recs-beach-a", "Beach A", "beach", 15.01)
	beachB := place("recs-beach-b", "Beach B", "beach", 15.02)
	fortC := place("recs-fort-c", "Fort C", "heritage", 15.03)
	fortD := place("recs-fort-d", "Fort D", "heritage", 15.04)
	hidden := place("recs-hidden", "Hidden", "food", 15.05)
	e.must(200, "PATCH", "/v1/admin/places/"+hidden, admin, map[string]any{"isPublished": false})

	save := func(tok string, ids ...string) {
		for _, id := range ids {
			e.must(204, "PUT", "/v1/wishlist/places/"+id, tok, nil)
		}
	}
	for i := 0; i < 3; i++ {
		save(e.signUp(fmt.Sprintf("recs-beach%d@example.com", i), "traveller"), beachA, beachB)
		save(e.signUp(fmt.Sprintf("recs-fort%d@example.com", i), "traveller"), fortC, fortD)
	}
	// Forts are the most popular overall.
	save(e.signUp("recs-fort-fan1@example.com", "traveller"), fortD, fortC)
	save(e.signUp("recs-fort-fan2@example.com", "traveller"), fortD, fortC)

	// Only admins retrain; the run is stored with its evaluation.
	trav := e.signUp("recs-new@example.com", "traveller")
	e.must(403, "POST", "/v1/admin/recommendations/retrain", trav, nil)
	save(trav, beachA)
	info := e.must(200, "POST", "/v1/admin/recommendations/retrain", admin, nil)
	if info["pairs"].(float64) < 2 || info["evaluation"].(map[string]any)["k"].(float64) != 10 {
		t.Fatalf("training = %v", info)
	}
	models := e.must(200, "GET", "/v1/admin/recommendations/models", admin, nil)["items"].([]any)
	if len(models) == 0 || models[0].(map[string]any)["id"] != info["id"] {
		t.Fatalf("models = %v", models)
	}

	ids := func(res map[string]any) []string {
		var out []string
		for _, it := range res["items"].([]any) {
			out = append(out, it.(map[string]any)["place"].(map[string]any)["id"].(string))
		}
		return out
	}

	// The traveller who saved Beach A gets Beach B first, because of A, and
	// never A itself or the unpublished place.
	res := e.mustH(200, "GET", "/v1/recommendations?city=testville", trav, nil, lang("te"))
	got := ids(res)
	first := res["items"].([]any)[0].(map[string]any)
	reason := first["reason"].(map[string]any)
	if res["basis"] != "personal" || got[0] != beachB || reason["code"] != "similar" ||
		reason["because"].(map[string]any)["id"] != beachA || !strings.Contains(reason["text"].(string), "Beach A") ||
		!strings.Contains(reason["text"].(string), "నచ్చింది") || res["modelTrainedAt"] == nil {
		t.Fatalf("recommendations = %v", res)
	}
	for _, id := range got {
		if id == beachA || id == hidden {
			t.Fatalf("recommended %s: already saved or unpublished (%v)", id, got)
		}
	}

	// A new save counts at once, without retraining: after saving Fort C,
	// Fort D is now explained by it.
	save(trav, fortC)
	res = e.must(200, "GET", "/v1/recommendations?city=testville&limit=5", trav, nil)
	for _, it := range res["items"].([]any) {
		m := it.(map[string]any)
		if m["place"].(map[string]any)["id"] == fortD && m["reason"].(map[string]any)["code"] != "similar" {
			t.Fatalf("Fort D reason = %v", m["reason"])
		}
	}

	// Signed out: popularity, then the editors' order; nothing personal.
	anon := e.must(200, "GET", "/v1/recommendations?city=testville", "", nil)
	if anon["basis"] != "popular" {
		t.Fatalf("signed-out basis = %v", anon["basis"])
	}
	for _, it := range anon["items"].([]any) {
		if it.(map[string]any)["reason"].(map[string]any)["code"] == "similar" {
			t.Fatal("signed-out caller got a personal reason")
		}
	}
	if top := ids(anon)[0]; top != fortC && top != fortD {
		t.Fatalf("signed-out top = %s, want a fort (most saved)", top)
	}
	e.must(422, "GET", "/v1/recommendations?city=testville&limit=0", "", nil)
	e.must(404, "GET", "/v1/recommendations?city=nowhere", "", nil)
}
