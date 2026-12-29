package app

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// discoveryFixture creates an isolated active city with categories, so the
// test does not depend on seed data.
func (e *env) discoveryFixture() {
	e.t.Helper()
	for _, q := range []string{
		`INSERT INTO catalog.categories (slug, name, icon, sort_order) VALUES
		   ('beach', 'Beaches', 'beach_access', 10), ('heritage', 'Heritage', 'account_balance', 40), ('food', 'Food', 'restaurant', 80)
		 ON CONFLICT (slug) DO NOTHING`,
		`INSERT INTO catalog.cities (slug, name, state, center, is_active)
		 VALUES ('testville', 'Testville', 'Test State', ST_SetSRID(ST_MakePoint(80.0, 15.0), 4326)::geography, true)
		 ON CONFLICT (slug) DO UPDATE SET is_active = true`,
		`DELETE FROM catalog.experiences WHERE city_id = (SELECT id FROM catalog.cities WHERE slug = 'testville')`,
		`DELETE FROM catalog.places WHERE city_id = (SELECT id FROM catalog.cities WHERE slug = 'testville')`,
	} {
		if _, err := e.pool.Exec(q); err != nil {
			e.t.Fatal(err)
		}
	}
	// Hide the test city again so it never shows up for other tests' users.
	e.t.Cleanup(func() { _, _ = e.pool.Exec(`UPDATE catalog.cities SET is_active = false WHERE slug = 'testville'`) })
}

func ids(list any) []string {
	var out []string
	for _, it := range list.([]any) {
		out = append(out, it.(map[string]any)["id"].(string))
	}
	return out
}

func (e *env) createPlace(admin string, body map[string]any) string {
	e.t.Helper()
	body["citySlug"] = "testville"
	return e.must(201, "POST", "/v1/admin/places", admin, body)["id"].(string)
}

func TestCatalog(t *testing.T) {
	e := setup(t)
	e.discoveryFixture()
	admin := e.admin("catalog-admin@example.com")
	trav := e.signUp("catalog-trav@example.com", "traveller")

	// Admin builds the catalog. New places start hidden.
	beach := e.createPlace(admin, map[string]any{"slug": "sunny-beach", "name": "Sunny Beach", "category": "beach",
		"location": map[string]float64{"lat": 15.01, "lng": 80.01}, "tagline": "Golden sand and surf",
		"description": "A long beach with lifeguards and evening food stalls.",
		"priceFrom":   map[string]any{"amountMinor": 49900, "currency": "INR"}, "priceNote": "Activity packages",
		"featuredTag": "ADVENTURE & WATER SPORTS", "isFeatured": true, "trendingScore": 50, "isPublished": true})
	fort := e.createPlace(admin, map[string]any{"slug": "old-lighthouse", "name": "Old Lighthouse", "category": "heritage",
		"location": map[string]float64{"lat": 15.10, "lng": 80.10}, "tagline": "Historic beacon by the ocean",
		"isFeatured": true, "trendingScore": 40, "isPublished": true})
	market := e.createPlace(admin, map[string]any{"slug": "night-market", "name": "Night Market", "category": "food",
		"location": map[string]float64{"lat": 15.30, "lng": 80.30}, "shortDescription": "Street food after dark",
		"trendingScore": 10, "isPublished": true})
	hidden := e.createPlace(admin, map[string]any{"slug": "secret-cove", "name": "Secret Cove", "category": "beach",
		"location": map[string]float64{"lat": 15.02, "lng": 80.02}})

	e.must(422, "POST", "/v1/admin/places", admin, map[string]any{"citySlug": "testville", "slug": "Bad Slug", "name": "X", "category": "beach", "location": map[string]float64{"lat": 15, "lng": 80}})
	e.must(422, "POST", "/v1/admin/places", admin, map[string]any{"citySlug": "testville", "slug": "x-place", "name": "X place", "category": "zoo", "location": map[string]float64{"lat": 15, "lng": 80}})
	if got := problem(e.must(409, "POST", "/v1/admin/places", admin, map[string]any{"citySlug": "testville", "slug": "sunny-beach", "name": "Again", "category": "beach", "location": map[string]float64{"lat": 15, "lng": 80}})); got != "slug-taken" {
		t.Fatalf("got %s", got)
	}
	e.must(403, "POST", "/v1/admin/places", trav, map[string]any{})

	// A photo for the market; null clears a price.
	img := e.uploadFor("catalog_image", admin, photo(1200, 800), "image/jpeg", true)
	p := e.must(200, "PATCH", "/v1/admin/places/"+market, admin, map[string]any{"imageUploadId": img, "priceFrom": nil})
	image := p["image"].(map[string]any)
	if image["url"] == nil || image["thumbUrl"] == nil || p["priceFrom"] != nil {
		t.Fatalf("patched place = %v", p)
	}
	if status, _ := fetch(t, image["thumbUrl"].(string)); status != 200 {
		t.Fatalf("thumbnail fetch: %d", status)
	}

	exp := e.must(201, "POST", "/v1/admin/experiences", admin, map[string]any{
		"citySlug": "testville", "slug": "coast-weekend", "title": "Coast Weekend", "summary": "Beaches and heritage",
		"durationDays": 2, "tags": []string{"beach", "heritage"}, "priceFrom": map[string]any{"amountMinor": 499900, "currency": "INR"},
		"isFeatured": true, "isPublished": true, "stopPlaceIds": []string{fort, beach},
	})
	expID := exp["id"].(string)
	if stops := ids(exp["stops"]); len(stops) != 2 || stops[0] != fort {
		t.Fatalf("stops = %v", stops)
	}
	var other string
	_ = e.pool.QueryRow(`SELECT id::text FROM catalog.places WHERE city_id <> (SELECT id FROM catalog.cities WHERE slug = 'testville') LIMIT 1`).Scan(&other)
	if other != "" {
		e.must(422, "PATCH", "/v1/admin/experiences/"+expID, admin, map[string]any{"stopPlaceIds": []string{other}})
	}

	// Public reads.
	cities := e.must(200, "GET", "/v1/cities", "", nil)["items"].([]any)
	found := false
	for _, c := range cities {
		found = found || c.(map[string]any)["slug"] == "testville"
	}
	if !found {
		t.Fatal("testville not listed")
	}
	home := e.must(200, "GET", "/v1/cities/testville/home?near=15.0,80.0", "", nil)
	featured := home["featured"].([]any)
	if len(featured) != 2 || featured[0].(map[string]any)["id"] != beach {
		t.Fatalf("featured = %v", ids(featured))
	}
	first := featured[0].(map[string]any)
	if first["featuredTag"] != "ADVENTURE & WATER SPORTS" || first["distanceKm"].(float64) < 1 || first["distanceKm"].(float64) > 2 {
		t.Fatalf("banner = %v", first)
	}
	if n := len(home["experiences"].([]any)); n != 1 {
		t.Fatalf("experiences = %d", n)
	}
	if pk := home["picks"].(map[string]any); pk["reason"] != "popular" || len(pk["items"].([]any)) != 1 { // only the non-featured market
		t.Fatalf("picks = %v", pk)
	}
	for _, id := range ids(home["trending"]) {
		if id == hidden {
			t.Fatal("unpublished place in trending")
		}
	}
	e.must(404, "GET", "/v1/cities/atlantis/home", "", nil)
	e.must(404, "GET", "/v1/cities/hyderabad/home", "", nil) // not active yet
	e.must(422, "GET", "/v1/cities/testville/home?near=999,1", "", nil)

	// Picks follow a signed-in traveller's interests.
	e.must(200, "PUT", "/v1/travellers/me/preferences", trav, map[string]any{"interests": []string{"street_food"}, "ageMin": 18, "ageMax": 45})
	if pk := e.must(200, "GET", "/v1/cities/testville/home", trav, nil)["picks"].(map[string]any); pk["reason"] != "interests" || ids(pk["items"])[0] != market {
		t.Fatalf("personal picks = %v", pk)
	}

	// Listing, distance sort and pages.
	pg := e.must(200, "GET", "/v1/places?city=testville&sort=distance&near=15.0,80.0&limit=2", "", nil)
	if got := ids(pg["items"]); len(got) != 2 || got[0] != beach || got[1] != fort {
		t.Fatalf("page 1 = %v", got)
	}
	cur := pg["page"].(map[string]any)["nextCursor"].(string)
	pg = e.must(200, "GET", "/v1/places?city=testville&sort=distance&near=15.0,80.0&limit=2&cursor="+cur, "", nil)
	if got := ids(pg["items"]); len(got) != 1 || got[0] != market || pg["page"].(map[string]any)["hasMore"] != false {
		t.Fatalf("page 2 = %v", pg)
	}
	e.must(422, "GET", "/v1/places?city=testville&sort=distance", "", nil)
	if got := ids(e.must(200, "GET", "/v1/places?city=testville&category=heritage", "", nil)["items"]); len(got) != 1 || got[0] != fort {
		t.Fatalf("category = %v", got)
	}
	d := e.must(200, "GET", "/v1/places/"+beach, "", nil)
	if d["description"] == nil || d["rating"] != nil || d["category"].(map[string]any)["name"] != "Beaches" {
		t.Fatalf("detail = %v", d)
	}
	e.must(404, "GET", "/v1/places/"+hidden, "", nil)
	if s := e.must(200, "GET", "/v1/experiences/"+expID, "", nil); len(s["stops"].([]any)) != 2 {
		t.Fatalf("experience = %v", s)
	}

	// Search: stemming, a typo, and tags.
	search := func(q string) map[string]any {
		return e.must(200, "GET", "/v1/search?city=testville&q="+strings.ReplaceAll(q, " ", "+"), "", nil)
	}
	if got := ids(search("beaches")["places"]); len(got) == 0 || got[0] != beach {
		t.Fatalf("stemmed search = %v", got)
	}
	if got := ids(search("lighthose")["places"]); len(got) != 1 || got[0] != fort {
		t.Fatalf("typo search = %v", got)
	}
	if got := ids(search("heritage")["experiences"]); len(got) != 1 {
		t.Fatalf("tag search = %v", got)
	}
	e.must(422, "GET", "/v1/search?city=testville&q=a", "", nil)

	// Every edit is audited.
	var n int
	_ = e.pool.QueryRow(`SELECT count(*) FROM platform.audit_log WHERE action LIKE 'catalog.%'`).Scan(&n)
	if n < 6 {
		t.Fatalf("audit entries = %d", n)
	}
}

// nextWeekday returns the next date (at least 2 days ahead) that falls on
// weekday, as YYYY-MM-DD, plus the app's day code.
func nextWeekday(wd time.Weekday) (string, string) {
	d := time.Now().In(time.FixedZone("IST", 19800)).AddDate(0, 0, 2)
	for d.Weekday() != wd {
		d = d.AddDate(0, 0, 1)
	}
	return d.Format("2006-01-02"), strings.ToLower(d.Weekday().String()[:3])
}

type testBuddy struct {
	name, gender, dob string
	languages         []string
	interests         []string
	areas             []string
	rate              int
	verified          bool
}

func (e *env) makeBuddy(b testBuddy, day string) (token, id string) {
	e.t.Helper()
	email := strings.ToLower(strings.ReplaceAll(b.name, " ", ".")) + "@example.com"
	token = e.signUp(email, "buddy")
	e.must(200, "PATCH", "/v1/me", token, map[string]string{"displayName": b.name})
	e.must(200, "PUT", "/v1/buddies/me", token, map[string]any{"citySlug": "testville", "dateOfBirth": b.dob,
		"experience": "three_to_five_years", "gender": b.gender, "background": "local_expert",
		"about": "I grew up here and love showing visitors the coast, the food and the old town."})
	e.must(200, "PUT", "/v1/buddies/me/languages", token, map[string][]string{"languages": b.languages})
	e.must(200, "PUT", "/v1/buddies/me/interests", token, map[string][]string{"interests": b.interests})
	if len(b.areas) > 0 {
		e.must(200, "PUT", "/v1/buddies/me/areas", token, map[string][]string{"areas": b.areas})
	}
	e.must(200, "PUT", "/v1/buddies/me/availability/weekly", token, map[string]any{"slots": []map[string]string{
		{"day": day, "start": "09:00", "end": "17:00"},
	}})
	if b.rate > 0 {
		e.must(200, "PUT", "/v1/buddies/me/rate", token, map[string]any{"amountMinor": b.rate, "currency": "INR"})
	}
	_ = e.pool.QueryRow(`SELECT id::text FROM identity.users WHERE email = $1`, email).Scan(&id)
	if b.verified {
		if _, err := e.pool.Exec(`INSERT INTO verification.badges (user_id, badge) VALUES ($1, 'verified_buddy')`, id); err != nil {
			e.t.Fatal(err)
		}
	}
	return token, id
}

func TestBuddyMatching(t *testing.T) {
	e := setup(t)
	e.discoveryFixture()
	admin := e.admin("match-admin@example.com")
	beach := e.createPlace(admin, map[string]any{"slug": "sunny-beach", "name": "Sunny Beach", "category": "beach",
		"location": map[string]float64{"lat": 15.01, "lng": 80.01}, "isPublished": true})
	date, day := nextWeekday(time.Wednesday)

	anuTok, anu := e.makeBuddy(testBuddy{name: "Anu Rao", gender: "female", dob: "1997-03-10", languages: []string{"te", "en"},
		interests: []string{"food", "beaches"}, areas: []string{"Sunny Beach"}, rate: 30000, verified: true}, day)
	_, ravi := e.makeBuddy(testBuddy{name: "Ravi Kumar", gender: "male", dob: "1985-01-01", languages: []string{"hi"},
		interests: []string{"culture"}, rate: 25000, verified: true}, day)
	_, unverified := e.makeBuddy(testBuddy{name: "Uma Unverified", gender: "female", dob: "1996-01-01", languages: []string{"en"},
		interests: []string{"food"}, rate: 20000}, day)
	_, noRate := e.makeBuddy(testBuddy{name: "Nina Norate", gender: "female", dob: "1996-01-01", languages: []string{"en"},
		interests: []string{"food"}, verified: true}, day)

	// The rate is validated and counts towards completeness.
	e.must(422, "PUT", "/v1/buddies/me/rate", anuTok, map[string]any{"amountMinor": 100, "currency": "INR"})
	e.must(422, "PUT", "/v1/buddies/me/rate", anuTok, map[string]any{"amountMinor": 30000, "currency": "USD"})
	if p := e.must(200, "GET", "/v1/buddies/me", anuTok, nil); p["hourlyRate"].(map[string]any)["amountMinor"].(float64) != 30000 {
		t.Fatalf("rate = %v", p["hourlyRate"])
	}

	trav := e.signUp("match-trav@example.com", "traveller")
	e.must(200, "PUT", "/v1/travellers/me/preferences", trav, map[string]any{
		"languages": []string{"en"}, "interests": []string{"street_food", "photography"}, "ageMin": 21, "ageMax": 35,
	})

	// Only verified buddies with a rate appear; saved preferences rank them.
	res := e.must(200, "GET", "/v1/buddies?city=testville", trav, nil)
	got := ids(res["items"])
	if len(got) != 2 || got[0] != anu || got[1] != ravi {
		t.Fatalf("ranked = %v (want anu, ravi; not %s or %s)", got, unverified, noRate)
	}
	top := res["items"].([]any)[0].(map[string]any)
	reasons := fmt.Sprint(top["match"].(map[string]any)["reasons"])
	if !strings.Contains(reasons, "Speaks English") || !strings.Contains(reasons, "Food & Cuisine") {
		t.Fatalf("reasons = %s", reasons)
	}
	if _, leaked := top["dateOfBirth"]; leaked || top["age"] == nil || top["verified"] != true {
		t.Fatalf("card = %v", top)
	}

	// Explicit filters override saved ones; gender is a hard filter.
	if got := ids(e.must(200, "GET", "/v1/buddies?city=testville&gender=male", trav, nil)["items"]); len(got) != 1 || got[0] != ravi {
		t.Fatalf("male only = %v", got)
	}
	if got := ids(e.must(200, "GET", "/v1/buddies?city=testville&languages=hi&interests=", trav, nil)["items"]); got[0] != ravi {
		t.Fatalf("hindi speakers first = %v", got)
	}
	e.must(422, "GET", "/v1/buddies?city=testville&gender=robot", "", nil)
	e.must(404, "GET", "/v1/buddies?city=atlantis", "", nil)

	// Availability on a date, for a trip length and start time.
	res = e.must(200, "GET", "/v1/buddies?city=testville&date="+date+"&duration=full_day", trav, nil)
	if got := ids(res["items"]); len(got) != 2 {
		t.Fatalf("full day = %v", got)
	}
	first := res["items"].([]any)[0].(map[string]any)
	if first["estimatedPrice"].(map[string]any)["amountMinor"].(float64) != 30000*8 {
		t.Fatalf("estimate = %v", first["estimatedPrice"])
	}
	if got := ids(e.must(200, "GET", "/v1/buddies?city=testville&date="+date+"&start=15:00&duration=three_to_five_hours", trav, nil)["items"]); len(got) != 0 {
		t.Fatalf("15:00 + 5h should not fit 09-17: %v", got)
	}
	// Anu takes the day off.
	e.must(201, "POST", "/v1/buddies/me/availability/exceptions", anuTok, map[string]any{"date": date, "available": false})
	if got := ids(e.must(200, "GET", "/v1/buddies?city=testville&date="+date+"&duration=half_day", trav, nil)["items"]); len(got) != 1 || got[0] != ravi {
		t.Fatalf("after day off = %v", got)
	}
	other, _ := nextWeekday(time.Thursday) // no weekly hours on Thursday
	if got := ids(e.must(200, "GET", "/v1/buddies?city=testville&date="+other, trav, nil)["items"]); len(got) != 0 {
		t.Fatalf("thursday = %v", got)
	}
	e.must(422, "GET", "/v1/buddies?city=testville&date=2020-01-01", trav, nil)
	e.must(422, "GET", "/v1/buddies?city=testville&start=10:00", trav, nil)
	e.must(422, "GET", "/v1/buddies?city=testville&duration=week", trav, nil)

	// Knowing the chosen place adds a reason.
	res = e.must(200, "GET", "/v1/buddies?city=testville&place="+beach, trav, nil)
	if r := fmt.Sprint(res["items"].([]any)[0].(map[string]any)["match"].(map[string]any)["reasons"]); !strings.Contains(r, "Knows Sunny Beach") {
		t.Fatalf("place reason = %s", r)
	}

	// Public profile; unverified buddies are invisible.
	pr := e.must(200, "GET", "/v1/buddies/"+anu, "", nil)
	if pr["displayName"] != "Anu Rao" || pr["weekly"] == nil || pr["match"] != nil {
		t.Fatalf("profile = %v", pr)
	}
	e.must(404, "GET", "/v1/buddies/"+unverified, "", nil)
	e.must(404, "GET", "/v1/buddies/not-a-uuid", "", nil)

	// Search finds buddies by name and area too.
	if got := ids(e.must(200, "GET", "/v1/search?city=testville&q=Anu", "", nil)["buddies"]); len(got) != 1 || got[0] != anu {
		t.Fatalf("buddy search = %v", got)
	}

	// Revoking the badge removes the buddy from results.
	if _, err := e.pool.Exec(`UPDATE verification.badges SET revoked_at = now() WHERE user_id = $1`, anu); err != nil {
		t.Fatal(err)
	}
	if got := ids(e.must(200, "GET", "/v1/buddies?city=testville", "", nil)["items"]); len(got) != 1 {
		t.Fatalf("after revoke = %v", got)
	}
}

func TestWishlistAndCart(t *testing.T) {
	e := setup(t)
	e.discoveryFixture()
	admin := e.admin("cart-admin@example.com")
	beach := e.createPlace(admin, map[string]any{"slug": "sunny-beach", "name": "Sunny Beach", "category": "beach",
		"location": map[string]float64{"lat": 15.01, "lng": 80.01}, "priceFrom": map[string]any{"amountMinor": 49900, "currency": "INR"},
		"trendingScore": 1, "isPublished": true})
	fort := e.createPlace(admin, map[string]any{"slug": "old-lighthouse", "name": "Old Lighthouse", "category": "heritage",
		"location": map[string]float64{"lat": 15.1, "lng": 80.1}, "trendingScore": 3, "isPublished": true})
	exp := e.must(201, "POST", "/v1/admin/experiences", admin, map[string]any{"citySlug": "testville", "slug": "coast-weekend",
		"title": "Coast Weekend", "durationDays": 2, "priceFrom": map[string]any{"amountMinor": 499900, "currency": "INR"}, "isPublished": true})["id"].(string)
	date, day := nextWeekday(time.Friday)
	buddyTok, buddy := e.makeBuddy(testBuddy{name: "Cart Buddy", gender: "female", dob: "1995-05-05", languages: []string{"en"},
		interests: []string{"food"}, rate: 25000, verified: true}, day)
	_, unverified := e.makeBuddy(testBuddy{name: "Not Verified", gender: "male", dob: "1995-05-05", languages: []string{"en"},
		interests: []string{"food"}, rate: 25000}, day)
	trav := e.signUp("cart-trav@example.com", "traveller")
	trav2 := e.signUp("cart-trav2@example.com", "traveller")

	// Wishlist.
	e.must(204, "PUT", "/v1/wishlist/places/"+beach, trav, nil)
	e.must(204, "PUT", "/v1/wishlist/places/"+beach, trav, nil) // twice is fine
	e.must(204, "PUT", "/v1/wishlist/experiences/"+exp, trav, nil)
	e.must(404, "PUT", "/v1/wishlist/places/"+exp, trav, nil) // wrong kind
	e.must(403, "PUT", "/v1/wishlist/places/"+beach, buddyTok, nil)
	wl := e.must(200, "GET", "/v1/wishlist", trav, nil)["items"].([]any)
	if len(wl) != 2 || wl[0].(map[string]any)["kind"] != "experience" || wl[1].(map[string]any)["place"].(map[string]any)["id"] != beach {
		t.Fatalf("wishlist = %v", wl)
	}
	// Saves push a place up "Trending" (beach 1 + 2 saves x 5 > lighthouse 3).
	e.must(204, "PUT", "/v1/wishlist/places/"+beach, trav2, nil)
	if got := ids(e.must(200, "GET", "/v1/places?city=testville", "", nil)["items"]); got[0] != beach || got[1] != fort {
		t.Fatalf("trending = %v", got)
	}
	// Unpublished items drop out of the list.
	e.must(200, "PATCH", "/v1/admin/experiences/"+exp, admin, map[string]any{"isPublished": false})
	if n := len(e.must(200, "GET", "/v1/wishlist", trav, nil)["items"].([]any)); n != 1 {
		t.Fatalf("after unpublish = %d", n)
	}
	e.must(200, "PATCH", "/v1/admin/experiences/"+exp, admin, map[string]any{"isPublished": true})
	e.must(204, "DELETE", "/v1/wishlist/places/"+beach, trav, nil)
	e.must(204, "DELETE", "/v1/wishlist/places/"+beach, trav, nil)

	// Cart.
	item := map[string]any{"placeId": beach, "buddyId": buddy, "date": date, "start": "10:00", "tripDuration": "full_day", "travellers": 2}
	cart := e.must(201, "POST", "/v1/travellers/me/cart/items", trav, item)
	// 8 h x ₹250 + 2 x ₹499
	if total := cart["estimatedTotal"].(map[string]any)["amountMinor"].(float64); total != 25000*8+2*49900 {
		t.Fatalf("total = %v", total)
	}
	cart = e.must(201, "POST", "/v1/travellers/me/cart/items", trav, map[string]any{"experienceId": exp, "date": date, "tripDuration": "half_day"})
	items := cart["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["buddy"].(map[string]any)["displayName"] != "Cart Buddy" ||
		items[0].(map[string]any)["start"] != "10:00" {
		t.Fatalf("cart = %v", cart)
	}
	bad := func(field string, v any) {
		t.Helper()
		b := map[string]any{"placeId": beach, "date": date, "tripDuration": "half_day"}
		b[field] = v
		e.must(422, "POST", "/v1/travellers/me/cart/items", trav, b)
	}
	bad("travellers", 11)
	bad("date", "2020-01-01")
	bad("tripDuration", "week")
	bad("start", "25:00")
	bad("buddyId", unverified)
	bad("experienceId", exp) // both a place and an experience
	e.must(404, "POST", "/v1/travellers/me/cart/items", trav, map[string]any{"placeId": "0190a0a0-0000-7000-8000-000000000000", "date": date, "tripDuration": "half_day"})

	// A buddy who loses their badge makes the item unavailable and leaves the total.
	if _, err := e.pool.Exec(`UPDATE verification.badges SET revoked_at = now() WHERE user_id = $1`, buddy); err != nil {
		t.Fatal(err)
	}
	cart = e.must(200, "GET", "/v1/travellers/me/cart", trav, nil)
	if it := cart["items"].([]any)[0].(map[string]any); it["unavailable"] != true ||
		cart["estimatedTotal"].(map[string]any)["amountMinor"].(float64) != 499900 {
		t.Fatalf("cart after revoke = %v", cart)
	}

	// Remove and clear; carts are private.
	itemID := cart["items"].([]any)[0].(map[string]any)["id"].(string)
	e.must(404, "DELETE", "/v1/travellers/me/cart/items/"+itemID, trav2, nil)
	if n := len(e.must(200, "DELETE", "/v1/travellers/me/cart/items/"+itemID, trav, nil)["items"].([]any)); n != 1 {
		t.Fatalf("after remove = %d", n)
	}
	e.must(204, "DELETE", "/v1/travellers/me/cart", trav, nil)
	if n := len(e.must(200, "GET", "/v1/travellers/me/cart", trav, nil)["items"].([]any)); n != 0 {
		t.Fatalf("after clear = %d", n)
	}
	e.must(403, "GET", "/v1/travellers/me/cart", buddyTok, nil)
}
