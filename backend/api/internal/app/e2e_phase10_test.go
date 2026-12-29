package app

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"travelbuddy/api/internal/catalog"
)

func lang(l string) http.Header { return http.Header{"Accept-Language": {l}} }

// Hindi and Telugu: catalog, onboarding lists, search, matching reasons,
// the account language and notifications.
func TestLanguages(t *testing.T) {
	e := setup(t)
	e.discoveryFixture()
	admin := e.admin("lang-admin@example.com")
	place := e.createPlace(admin, map[string]any{"slug": "rk-test-beach", "name": "RK Test Beach", "category": "beach",
		"tagline": "The city's favourite promenade", "location": map[string]float64{"lat": 15.01, "lng": 80.01}, "isPublished": true,
		"translations": map[string]any{"hi": map[string]string{"name": "आरके टेस्ट बीच"}, "te": map[string]string{"name": "ఆర్‌కే టెస్ట్ బీచ్", "tagline": "నగరానికి ఇష్టమైన తీరం"}}})

	// Admins see the stored translations; unknown locales and fields are refused.
	if tr := e.must(200, "GET", "/v1/admin/places/"+place, admin, nil)["translations"].(map[string]any); tr["te"] == nil {
		t.Fatalf("admin translations = %v", tr)
	}
	e.must(422, "PATCH", "/v1/admin/places/"+place, admin, map[string]any{"translations": map[string]any{"fr": map[string]string{"name": "x"}}})
	e.must(422, "PATCH", "/v1/admin/places/"+place, admin, map[string]any{"translations": map[string]any{"hi": map[string]string{"slug": "x"}}})

	// The same place in three languages; untranslated fields fall back to English.
	en := e.must(200, "GET", "/v1/places/"+place, "", nil)
	te := e.mustH(200, "GET", "/v1/places/"+place, "", nil, lang("te-IN,te;q=0.9,en;q=0.5"))
	hi := e.must(200, "GET", "/v1/places/"+place+"?lang=hi", "", nil)
	if en["name"] != "RK Test Beach" || te["name"] != "ఆర్‌కే టెస్ట్ బీచ్" || te["tagline"] != "నగరానికి ఇష్టమైన తీరం" ||
		hi["name"] != "आरके टेस्ट बीच" || hi["tagline"] != "The city's favourite promenade" || en["translations"] != nil {
		t.Fatalf("en=%v\nte=%v\nhi=%v", en["name"], te, hi)
	}

	// Search finds it by its Telugu or Hindi name.
	for _, q := range []string{"ఆర్‌కే", "आरके टेस्ट"} {
		res := e.must(200, "GET", "/v1/search?city=testville&q="+url.QueryEscape(q), "", nil)
		if len(res["places"].([]any)) != 1 {
			t.Errorf("search %q = %v", q, res["places"])
		}
	}

	// Onboarding lists come translated.
	ref := e.mustH(200, "GET", "/v1/reference/onboarding", "", nil, lang("hi"))
	found := false
	for _, o := range ref["languages"].([]any) {
		m := o.(map[string]any)
		found = found || (m["code"] == "te" && m["label"] == "तेलुगु")
	}
	if !found {
		t.Fatal("Telugu is not labelled तेलुगु in Hindi")
	}

	// The account language: set at sign-up from Accept-Language, changed with PATCH /v1/me.
	out := e.mustH(201, "POST", "/v1/auth/register", "", map[string]any{
		"displayName": "Lakshmi", "email": "lakshmi@example.com", "password": "a good password", "role": "traveller",
		"consents": map[string]string{"termsVersion": "2026-12-01", "privacyVersion": "2026-12-01"},
	}, lang("te"))
	if out["user"].(map[string]any)["locale"] != "te" {
		t.Fatalf("locale at sign-up = %v", out["user"])
	}
	tok := out["accessToken"].(string)
	e.must(422, "PATCH", "/v1/me", tok, map[string]string{"locale": "fr"})
	if me := e.must(200, "PATCH", "/v1/me", tok, map[string]string{"locale": "hi"}); me["locale"] != "hi" || me["displayName"] != "Lakshmi" {
		t.Fatalf("me = %v", me)
	}
}

// A buddy who reads Telugu gets the booking request in Telugu, and the
// traveller searching in Telugu sees Telugu matching reasons.
func TestNotificationsInTheUsersLanguage(t *testing.T) {
	e, place, date, buddyTok, buddy, trav, _ := bookingWorld(t)
	e.must(200, "PATCH", "/v1/me", buddyTok, map[string]string{"locale": "te"})
	matches := e.mustH(200, "GET", "/v1/buddies?city=testville&date="+date+"&start=10:00&duration=half_day", trav, nil, lang("te"))
	reasons := strings.Join(func() []string {
		var r []string
		for _, x := range matches["items"].([]any)[0].(map[string]any)["match"].(map[string]any)["reasons"].([]any) {
			r = append(r, x.(string))
		}
		return r
	}(), " | ")
	if !strings.Contains(reasons, "ఖాళీ") {
		t.Errorf("reasons not in Telugu: %s", reasons)
	}

	e.request(trav, "lang-trip-key-01", map[string]any{"buddyId": buddy, "date": date, "start": "10:00",
		"tripDuration": "half_day", "partySize": 1, "placeId": place}, 201)
	deadline := time.Now().Add(10 * time.Second)
	for {
		items := e.must(200, "GET", "/v1/notifications", buddyTok, nil)["items"].([]any)
		if len(items) > 0 {
			n := items[0].(map[string]any)
			if n["title"] != "కొత్త ట్రిప్ అభ్యర్థన" || !strings.Contains(n["body"].(string), "12 గంటల్లో") {
				t.Fatalf("notification = %v", n)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no notification")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// A city goes from nothing to live with no code change.
func TestCitiesAsConfiguration(t *testing.T) {
	e := setup(t)
	admin := e.admin("cities-admin@example.com")
	trav := e.signUp("cities-trav@example.com", "traveller")
	drop := func() {
		for _, q := range []string{
			`DELETE FROM assistant.fare_rates WHERE city_id IN (SELECT id FROM catalog.cities WHERE slug = 'newtown')`,
			`DELETE FROM catalog.experiences WHERE city_id IN (SELECT id FROM catalog.cities WHERE slug = 'newtown')`,
			`DELETE FROM catalog.places WHERE city_id IN (SELECT id FROM catalog.cities WHERE slug = 'newtown')`,
			`DELETE FROM catalog.cities WHERE slug = 'newtown'`,
		} {
			if _, err := e.pool.Exec(q); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
	}
	drop()
	t.Cleanup(drop) // other tests count the cities
	// The pack below uses these categories; the catalog seed adds them, but it
	// runs after the tests.
	if _, err := e.pool.Exec(`INSERT INTO catalog.categories (slug, name, icon, sort_order) VALUES
		('heritage', 'Heritage', 'account_balance', 40), ('nature', 'Nature', 'eco', 60), ('hills', 'Hills', 'terrain', 20)
		ON CONFLICT (slug) DO NOTHING`); err != nil {
		t.Fatal(err)
	}

	e.must(403, "GET", "/v1/admin/cities", trav, nil)
	e.must(422, "POST", "/v1/admin/cities", admin, map[string]any{"slug": "newtown", "name": "Newtown", "state": "Test",
		"center": map[string]float64{"lat": 16, "lng": 80}, "timezone": "Mars/Olympus"})
	c := e.must(201, "POST", "/v1/admin/cities", admin, map[string]any{"slug": "newtown", "name": "Newtown", "state": "Test",
		"center": map[string]float64{"lat": 16, "lng": 80}, "policeControlRoom": "0866-100",
		"translations": map[string]any{"te": map[string]string{"name": "న్యూటౌన్"}}})
	if c["isActive"] != false || len(c["missing"].([]any)) != 2 {
		t.Fatalf("new city = %v", c)
	}
	if got := problem(e.must(409, "PATCH", "/v1/admin/cities/newtown", admin, map[string]any{"isActive": true})); got != "city-not-ready" {
		t.Fatalf("activation before ready: %s", got)
	}

	// Fill it from a pack, the same way `admin import-city` does.
	pack, err := catalog.ReadPack(strings.NewReader(`{
	  "city": {"slug": "newtown", "emergencyNumber": "112"},
	  "places": [
	    {"slug": "one", "name": "One Fort", "category": "heritage", "location": {"lat": 16.01, "lng": 80.01}, "priceFrom": null},
	    {"slug": "two", "name": "Two Lake", "category": "nature", "location": {"lat": 16.02, "lng": 80.02}},
	    {"slug": "three", "name": "Three Hill", "category": "hills", "location": {"lat": 16.03, "lng": 80.03},
	     "translations": {"hi": {"name": "थ्री हिल"}, "te": {"name": "త్రీ హిల్"}}}
	  ],
	  "experiences": [{"slug": "day", "title": "A Day in Newtown", "durationDays": 1,
	    "priceFrom": {"amountMinor": 99900, "currency": "INR"}, "stops": ["one", "three"]}],
	  "fareRates": [{"vehicle": "auto", "label": "Auto", "baseMinor": 3000, "baseKm": 1.5, "perKmMinor": 1500,
	    "minMinor": 3000, "nightPercent": 50, "seats": 3}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.ReadPack(strings.NewReader(`{"city": {"slug": "newtown"}, "places": [{"slug": "x", "nmae": "typo"}]}`)); err == nil {
		t.Fatal("a typo in a pack must fail")
	}
	svc := catalog.NewService(e.pool, nil, nil)
	if rep, err := svc.ImportPack(t.Context(), pack, true); err != nil || rep.PlacesCreated != 3 {
		t.Fatalf("dry run = %+v, %v", rep, err)
	}
	if n := len(e.must(200, "GET", "/v1/admin/places?city=newtown", admin, nil)["items"].([]any)); n != 0 {
		t.Fatalf("dry run saved %d places", n)
	}
	rep, err := svc.ImportPack(t.Context(), pack, false)
	if err != nil || rep.PlacesCreated != 3 || rep.ExpCreated != 1 || len(rep.StillMissing) != 0 || len(rep.NeedsTranslation) != 3 {
		t.Fatalf("import = %+v, %v", rep, err)
	}
	if rep, err = svc.ImportPack(t.Context(), pack, false); err != nil || rep.PlacesUpdated != 3 || rep.PlacesCreated != 0 {
		t.Fatalf("re-import = %+v, %v", rep, err)
	}

	// Not live yet: invisible to travellers.
	e.must(404, "GET", "/v1/cities/newtown/home", trav, nil)
	c = e.must(200, "PATCH", "/v1/admin/cities/newtown", admin, map[string]any{"isActive": true})
	if c["isActive"] != true || c["publishedPlaces"].(float64) != 3 {
		t.Fatalf("activated = %v", c)
	}
	cities := e.mustH(200, "GET", "/v1/cities", "", nil, lang("te"))["items"].([]any)
	var live map[string]any
	for _, x := range cities {
		if x.(map[string]any)["slug"] == "newtown" {
			live = x.(map[string]any)
		}
	}
	if live == nil || live["name"] != "న్యూటౌన్" || live["policeControlRoom"] != "0866-100" || live["emergencyNumber"] != "112" {
		t.Fatalf("GET /v1/cities = %v", cities)
	}
	exp := e.must(200, "GET", "/v1/experiences?city=newtown", "", nil)["items"].([]any)
	if len(exp) != 1 {
		t.Fatalf("experiences = %v", exp)
	}
	if got := problem(e.must(409, "PATCH", "/v1/admin/cities/visakhapatnam", admin, map[string]any{"isActive": false})); got != "default-city" {
		t.Fatalf("switching off the default city: %s", got)
	}
}
