package app

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Hotels, transport and car rentals through provider adapters: the stub
// partner, our fare table, signed "book with partner" links and click logs.
func TestPartners(t *testing.T) {
	// Without partners configured the screens say "coming soon".
	plain := setup(t)
	plain.discoveryFixture()
	in := time.Now().AddDate(0, 0, 10).Format(time.DateOnly)
	out := time.Now().AddDate(0, 0, 12).Format(time.DateOnly)
	if res := plain.must(200, "GET", "/v1/partners/hotels?city=testville&checkIn="+in+"&checkOut="+out, "", nil); res["available"] != false {
		t.Fatalf("hotels without partners = %v", res)
	}

	e := setupWith(t, map[string]string{"PARTNER_HOTEL_PROVIDERS": "stub", "PARTNER_RENTAL_PROVIDERS": "stub"})
	e.discoveryFixture()
	admin := e.admin("partners-admin@example.com")
	trav := e.signUp("partners-trav@example.com", "traveller")

	// Hotels: sample offers, cheapest first, total = two nights.
	res := e.must(200, "GET", "/v1/partners/hotels?city=testville&checkIn="+in+"&checkOut="+out+"&guests=2", "", nil)
	items := res["items"].([]any)
	if res["available"] != true || len(items) != 4 {
		t.Fatalf("hotels = %v", res)
	}
	var last float64
	for _, it := range items {
		h := it.(map[string]any)
		total := h["totalPrice"].(map[string]any)["amountMinor"].(float64)
		night := h["pricePerNight"].(map[string]any)["amountMinor"].(float64)
		if h["sample"] != true || total != 2*night || total < last || !strings.HasPrefix(h["bookUrl"].(string), "/v1/partners/go/") ||
			!strings.Contains(h["name"].(string), "test data") || h["Link"] != nil {
			t.Fatalf("hotel = %v", h)
		}
		last = total
	}
	past := time.Now().AddDate(0, 0, -1).Format(time.DateOnly)
	for _, q := range []string{
		"checkIn=" + out + "&checkOut=" + in,                       // backwards
		"checkIn=" + past + "&checkOut=" + in,                      // past
		"checkIn=" + in + "&checkOut=" + out + "&guests=1&rooms=2", // more rooms than guests
		"checkIn=tomorrow&checkOut=" + out,
	} {
		e.must(422, "GET", "/v1/partners/hotels?city=testville&"+q, "", nil)
	}

	// Following bookUrl logs a click and redirects to the partner; a forged
	// or damaged link is refused.
	book := items[0].(map[string]any)["bookUrl"].(string)
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest("GET", e.srv.URL+book, nil)
	req.Header.Set("Authorization", "Bearer "+trav)
	r, err := noFollow.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 302 || !strings.HasPrefix(r.Header.Get("Location"), "https://example.com/sample/hotel") {
		t.Fatalf("follow = %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	tampered := book[:len(book)-3] + "AAA"
	if st, _ := e.do("GET", tampered, "", nil); st != 410 {
		t.Fatalf("tampered link = %d", st)
	}
	clicks := e.must(200, "GET", "/v1/admin/partners/clicks?days=7", admin, nil)["items"].([]any)
	if len(clicks) != 1 || clicks[0].(map[string]any)["provider"] != "stub" || clicks[0].(map[string]any)["users"].(float64) != 1 {
		t.Fatalf("clicks = %v", clicks)
	}
	e.must(403, "GET", "/v1/admin/partners/clicks", trav, nil)

	// Car rentals: with a driver, the tempo traveller too; self-drive asks a deposit.
	from := time.Now().Add(48 * time.Hour).Truncate(time.Hour)
	q := "/v1/partners/rentals?city=testville&pickupAt=" + from.Format(time.RFC3339) + "&dropoffAt=" + from.Add(48*time.Hour).Format(time.RFC3339)
	q = strings.ReplaceAll(q, "+", "%2B")
	driven := e.must(200, "GET", q+"&withDriver=true", "", nil)["items"].([]any)
	self := e.must(200, "GET", q, "", nil)["items"].([]any)
	if len(driven) != 4 || len(self) != 3 || self[0].(map[string]any)["deposit"] == nil || driven[0].(map[string]any)["deposit"] != nil {
		t.Fatalf("rentals: driven=%d self=%d %v", len(driven), len(self), self[0])
	}
	e.must(422, "GET", strings.Replace(q, "dropoffAt=", "dropoffAt=x", 1), "", nil)

	// Transport: estimates from our fare table, nothing to book.
	if _, err := e.pool.Exec(`INSERT INTO assistant.fare_rates (city_id, vehicle, label, base_paise, base_km, per_km_paise, seats)
		SELECT id, 'auto', 'Auto', 3000, 1.5, 1500, 3 FROM catalog.cities WHERE slug = 'testville'
		ON CONFLICT (city_id, vehicle) DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	beach := e.createPlace(admin, map[string]any{"slug": "partner-beach", "name": "Partner Beach", "category": "beach",
		"location": map[string]float64{"lat": 15.05, "lng": 80.05}, "isPublished": true})
	tr := e.must(200, "GET", "/v1/partners/transport?city=testville&toPlace="+beach, "", nil)
	opts := tr["items"].([]any)
	if len(opts) == 0 || opts[0].(map[string]any)["estimate"] != true || opts[0].(map[string]any)["bookUrl"] != "" {
		t.Fatalf("transport = %v", tr)
	}
	e.must(422, "GET", "/v1/partners/transport?city=testville", "", nil)
	e.must(422, "GET", "/v1/partners/transport?city=testville&to=north", "", nil)
}
