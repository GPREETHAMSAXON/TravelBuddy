package app

// End-to-end tests through the production wiring: real PostgreSQL and an
// S3-compatible server. Skipped unless both are configured:
//
//	TEST_DATABASE_URL=postgres://...  TEST_S3_ENDPOINT=http://localhost:8333  TEST_S3_BUCKET=tb-test
//
// The tests truncate identity tables (which cascades to profiles).

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"sync"
	"testing"
	"time"

	"travelbuddy/api/internal/platform/config"
	"travelbuddy/api/internal/platform/db"
	"travelbuddy/api/internal/platform/server"
)

type capture struct {
	mu   sync.Mutex
	last map[string]string
}

var sixDigits = regexp.MustCompile(`\b\d{6}\b`)

func (c *capture) SendSMS(_ context.Context, to, msg string) error { c.put(to, msg); return nil }
func (c *capture) SendEmail(_ context.Context, to, _, body string) error {
	c.put(to, body)
	return nil
}
func (c *capture) put(to, msg string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.last[to] = sixDigits.FindString(msg)
}
func (c *capture) code(to string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last[to]
}

type env struct {
	t    *testing.T
	srv  *httptest.Server
	box  *capture
	pool *sql.DB
	cfg  config.Config
	out  Out
	push *pushBox
	sos  *sosBox
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func setup(t *testing.T) *env {
	t.Helper()
	return setupWith(t, map[string]string{"PAYMENTS_ENABLED": "false"})
}

// setupWith starts the API with extra settings.
func setupWith(t *testing.T, extra map[string]string) *env {
	t.Helper()
	dbURL, s3URL, bucket := os.Getenv("TEST_DATABASE_URL"), os.Getenv("TEST_S3_ENDPOINT"), os.Getenv("TEST_S3_BUCKET")
	if dbURL == "" || s3URL == "" || bucket == "" {
		t.Skip("TEST_DATABASE_URL, TEST_S3_ENDPOINT and TEST_S3_BUCKET are required")
	}
	vars := map[string]string{
		"APP_ENV": "local", "DATABASE_URL": "postgres://placeholder/db", "S3_BUCKET": bucket,
		"S3_ENDPOINT": s3URL, "S3_FORCE_PATH_STYLE": "true", "S3_REGION": "us-east-1",
		"S3_ACCESS_KEY_ID": "test", "S3_SECRET_ACCESS_KEY": "test", "KYC_S3_BUCKET": bucket + "-kyc",
		"AUTH_RATE_LIMIT_BURST": "100",
	}
	for k, v := range extra {
		vars[k] = v
	}
	cfg, err := config.LoadFrom(func(k string) (string, bool) { v, ok := vars[k]; return v, ok })
	if err != nil {
		t.Fatal(err)
	}
	log := quietLog()
	if os.Getenv("TEST_LOG") != "" { // TEST_LOG=1 shows the server's log
		log = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, db.Options{URL: dbURL, MaxConns: 10, MinConns: 1, ConnectWait: 5 * time.Second}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	if _, err := pool.ExecContext(ctx, `TRUNCATE identity.users, identity.otp_challenges, platform.audit_log CASCADE`); err != nil {
		t.Fatal(err)
	}
	box := &capture{last: map[string]string{}}
	push := &pushBox{}
	sos := &sosBox{fail: map[string]int{}}
	var out Out
	if _, err := pool.ExecContext(ctx, `UPDATE platform.outbox SET published_at = now() WHERE published_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	mods, err := Modules(cfg, pool, log, Options{SMS: box, Email: box, Context: t.Context(), Push: push, SOSSMS: sos, Out: &out})
	if err != nil {
		t.Fatal(err)
	}
	cfg.RateLimitRPS, cfg.RateLimitBurst = 1000, 1000
	h, _ := server.New(server.Deps{Config: cfg, Log: log}, mods...)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &env{t: t, srv: srv, box: box, pool: pool, cfg: cfg, out: out, push: push, sos: sos}
}

func (e *env) do(method, path, token string, body any) (int, map[string]any) {
	e.t.Helper()
	return e.doH(method, path, token, body, nil)
}

func (e *env) doH(method, path, token string, body any, hdr http.Header) (int, map[string]any) {
	e.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, r)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			e.t.Fatalf("%s %s: %d non-JSON: %s", method, path, res.StatusCode, raw)
		}
	}
	return res.StatusCode, out
}

func (e *env) must(status int, method, path, token string, body any) map[string]any {
	e.t.Helper()
	got, out := e.do(method, path, token, body)
	if got != status {
		e.t.Fatalf("%s %s: status %d, want %d: %v", method, path, got, status, out)
	}
	return out
}

func (e *env) mustH(status int, method, path, token string, body any, hdr http.Header) map[string]any {
	e.t.Helper()
	got, out := e.doH(method, path, token, body, hdr)
	if got != status {
		e.t.Fatalf("%s %s: status %d, want %d: %v", method, path, got, status, out)
	}
	return out
}

// status makes a request and returns only the status (safe in goroutines).
func (e *env) status(method, path, token string) int {
	req, _ := http.NewRequest(method, e.srv.URL+path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	res.Body.Close()
	return res.StatusCode
}

func problem(m map[string]any) string {
	s, _ := m["type"].(string)
	return s[len("https://api.travelbuddy.app/problems/"):]
}

func (e *env) signUp(email, role string) string {
	e.t.Helper()
	out := e.must(201, "POST", "/v1/auth/register", "", map[string]any{
		"displayName": "Test", "email": email, "password": "a good password", "role": role,
		"consents": map[string]string{"termsVersion": "2026-12-01", "privacyVersion": "2026-12-01"},
	})
	return out["accessToken"].(string)
}

func (e *env) verifyEmailAndPhone(token, email, phone string) {
	e.t.Helper()
	c := e.must(202, "POST", "/v1/auth/otp/send", token, map[string]string{"purpose": "verify_email"})
	e.must(200, "POST", "/v1/auth/otp/verify", token, map[string]string{"challengeId": c["challengeId"].(string), "code": e.box.code(email)})
	c = e.must(202, "POST", "/v1/auth/otp/send", token, map[string]string{"purpose": "verify_phone", "destination": phone})
	e.must(200, "POST", "/v1/auth/otp/verify", token, map[string]string{"challengeId": c["challengeId"].(string), "code": e.box.code(phone)})
}

func photo(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, nil)
	return buf.Bytes()
}

// upload performs the app's side of an upload: ask, then PUT to S3.
func (e *env) upload(token string, data []byte, contentType string, doPut bool) string {
	e.t.Helper()
	return e.uploadFor("avatar", token, data, contentType, doPut)
}

func (e *env) uploadFor(purpose, token string, data []byte, contentType string, doPut bool) string {
	e.t.Helper()
	up := e.must(201, "POST", "/v1/uploads", token, map[string]any{
		"purpose": purpose, "contentType": contentType, "sizeBytes": len(data),
	})
	if doPut {
		e.putTo(up, data)
	}
	return up["uploadId"].(string)
}

func (e *env) putTo(up map[string]any, data []byte) {
	e.t.Helper()
	req, _ := http.NewRequest(up["method"].(string), up["url"].(string), bytes.NewReader(data))
	for k, v := range up["headers"].(map[string]any) {
		if k == "Content-Length" {
			n, _ := strconv.ParseInt(v.(string), 10, 64)
			req.ContentLength = n
			continue
		}
		req.Header.Set(k, v.(string))
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		e.t.Fatalf("S3 PUT: status %d", res.StatusCode)
	}
}

func fetch(t *testing.T, url string) (int, []byte) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

func TestReferenceLists(t *testing.T) {
	e := setup(t)
	ref := e.must(200, "GET", "/v1/reference/onboarding", "", nil) // public
	if n := len(ref["languages"].([]any)); n != 17 {
		t.Errorf("languages = %d", n)
	}
	if n := len(ref["interests"].([]any)); n != 12 {
		t.Errorf("interests = %d", n)
	}
	var cities []map[string]any
	for _, c := range ref["cities"].([]any) {
		if c := c.(map[string]any); c["slug"] != "testville" { // created by the discovery tests
			cities = append(cities, c)
		}
	}
	if len(cities) != 9 || cities[0]["slug"] != "visakhapatnam" || cities[0]["isActive"] != true {
		t.Errorf("cities = %v", cities)
	}
	if n := len(ref["tripDurations"].([]any)); n != 4 {
		t.Errorf("tripDurations = %d", n)
	}
}

func TestTravellerOnboarding(t *testing.T) {
	e := setup(t)
	tok := e.signUp("trav@example.com", "traveller")

	p := e.must(200, "GET", "/v1/travellers/me", tok, nil)
	if c := p["completeness"].(map[string]any); c["percent"].(float64) != 0 {
		t.Fatalf("fresh profile completeness = %v", c)
	}
	if p["preferences"].(map[string]any)["ageMin"].(float64) != 18 {
		t.Fatalf("defaults = %v", p)
	}

	// Basics.
	under := time.Now().AddDate(-17, 0, 0).Format("2006-01-02")
	if got := problem(e.must(422, "PUT", "/v1/travellers/me", tok, map[string]any{"nationality": "in", "dateOfBirth": under})); got != "underage" {
		t.Fatalf("got %s", got)
	}
	e.must(422, "PUT", "/v1/travellers/me", tok, map[string]any{"nationality": "xx", "dateOfBirth": "1999-04-12"})
	e.must(422, "PUT", "/v1/travellers/me", tok, map[string]any{"nationality": "in", "dateOfBirth": "12/04/1999"})
	p = e.must(200, "PUT", "/v1/travellers/me", tok, map[string]any{"nationality": "gb", "dateOfBirth": "1999-04-12", "gender": "female"})
	if p["nationality"] != "gb" || p["dateOfBirth"] != "1999-04-12" || p["gender"] != "female" {
		t.Fatalf("basics = %v", p)
	}

	// Preferences: unknown code, buddy-only interest, bad age range.
	e.must(422, "PUT", "/v1/travellers/me/preferences", tok, map[string]any{"languages": []string{"xx"}, "ageMin": 20, "ageMax": 40})
	e.must(422, "PUT", "/v1/travellers/me/preferences", tok, map[string]any{"interests": []string{"beaches"}, "ageMin": 20, "ageMax": 40})
	e.must(422, "PUT", "/v1/travellers/me/preferences", tok, map[string]any{"ageMin": 50, "ageMax": 40})
	p = e.must(200, "PUT", "/v1/travellers/me/preferences", tok, map[string]any{
		"languages": []string{"en", "te", "en"}, "ageMin": 21, "ageMax": 35, "gender": nil,
		"background": "local_expert", "interests": []string{"food", "street_food", "photography"},
	})
	prefs := p["preferences"].(map[string]any)
	if len(prefs["languages"].([]any)) != 2 || prefs["gender"] != nil || prefs["background"] != "local_expert" {
		t.Fatalf("prefs = %v", prefs)
	}

	// Trip intent: skipping leaves nulls; then set.
	p = e.must(200, "PUT", "/v1/travellers/me/trip-intent", tok, map[string]any{"purpose": nil, "stayDuration": nil})
	if p["tripIntent"].(map[string]any)["purpose"] != nil {
		t.Fatal("skip should leave purpose empty")
	}
	p = e.must(200, "PUT", "/v1/travellers/me/trip-intent", tok, map[string]any{"purpose": "leisure", "stayDuration": "two_three_days"})
	missing := p["completeness"].(map[string]any)["missing"].([]any)
	if len(missing) != 3 { // emailVerified, phoneVerified, avatar
		t.Fatalf("missing = %v", missing)
	}

	// Finish: verify contacts and add a photo.
	e.verifyEmailAndPhone(tok, "trav@example.com", "+919811111111")
	id := e.upload(tok, photo(900, 600), "image/jpeg", true)
	av := e.must(200, "PUT", "/v1/me/avatar", tok, map[string]string{"uploadId": id})["avatar"].(map[string]any)
	status, body := fetch(t, av["small"].(string))
	if status != 200 {
		t.Fatalf("avatar fetch: %d", status)
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(body)); err != nil || cfg.Width != 128 {
		t.Fatalf("small avatar: %+v %v", cfg, err)
	}
	p = e.must(200, "GET", "/v1/travellers/me", tok, nil)
	if c := p["completeness"].(map[string]any); c["percent"].(float64) != 100 {
		t.Fatalf("completeness = %v", c)
	}

	// Display name and role guard.
	if u := e.must(200, "PATCH", "/v1/me", tok, map[string]string{"displayName": "  Emily   Clarke "}); u["displayName"] != "Emily Clarke" {
		t.Fatalf("name = %v", u["displayName"])
	}
	e.must(403, "GET", "/v1/buddies/me", tok, nil)
	e.must(401, "GET", "/v1/travellers/me", "", nil)
}

func TestBuddyOnboardingAndAvailability(t *testing.T) {
	e := setup(t)
	tok := e.signUp("buddy@example.com", "buddy")
	other := e.signUp("other-buddy@example.com", "buddy")

	e.must(422, "PUT", "/v1/buddies/me", tok, map[string]any{"citySlug": "atlantis", "dateOfBirth": "1995-01-01", "experience": "one_to_three_years"})
	e.must(422, "PUT", "/v1/buddies/me", tok, map[string]any{"citySlug": "visakhapatnam", "dateOfBirth": "1995-01-01", "experience": "forever"})
	p := e.must(200, "PUT", "/v1/buddies/me", tok, map[string]any{
		"citySlug": "visakhapatnam", "dateOfBirth": "1995-01-01", "experience": "three_to_five_years",
		"gender": "male", "about": "Born and raised in Vizag. I know every beach, food stall and sunset spot in the city.",
	})
	if p["city"].(map[string]any)["slug"] != "visakhapatnam" || p["experience"] != "three_to_five_years" {
		t.Fatalf("basics = %v", p)
	}

	p = e.must(200, "PUT", "/v1/buddies/me/areas", tok, map[string][]string{"areas": {"Rushikonda Beach", "  rushikonda   beach ", "Kailasagiri"}})
	if areas := p["areas"].([]any); len(areas) != 2 {
		t.Fatalf("areas not de-duplicated: %v", areas)
	}
	e.must(422, "PUT", "/v1/buddies/me/areas", tok, map[string][]string{"areas": {"x"}})
	e.must(422, "PUT", "/v1/buddies/me/interests", tok, map[string][]string{"interests": {"shopping"}}) // traveller-only
	e.must(200, "PUT", "/v1/buddies/me/interests", tok, map[string][]string{"interests": {"beaches", "food", "nightlife"}})
	e.must(200, "PUT", "/v1/buddies/me/languages", tok, map[string][]string{"languages": {"te", "en", "hi"}})
	e.must(422, "PUT", "/v1/buddies/me/languages", tok, map[string]any{"wrong": []string{}})

	// Weekly availability, including two slots on Monday ("Add time slot").
	bad := []map[string]string{{"day": "mon", "start": "09:00", "end": "12:00"}, {"day": "mon", "start": "11:00", "end": "13:00"}}
	if got := problem(e.must(422, "PUT", "/v1/buddies/me/availability/weekly", tok, map[string]any{"slots": bad})); got != "slots-overlap" {
		t.Fatalf("got %s", got)
	}
	e.must(422, "PUT", "/v1/buddies/me/availability/weekly", tok, map[string]any{"slots": []map[string]string{{"day": "funday", "start": "09:00", "end": "10:00"}}})
	e.must(422, "PUT", "/v1/buddies/me/availability/weekly", tok, map[string]any{"slots": []map[string]string{{"day": "mon", "start": "9am", "end": "10:00"}}})
	e.must(422, "PUT", "/v1/buddies/me/availability/weekly", tok, map[string]any{"slots": []map[string]string{{"day": "mon", "start": "10:00", "end": "09:00"}}})
	a := e.must(200, "PUT", "/v1/buddies/me/availability/weekly", tok, map[string]any{"slots": []map[string]string{
		{"day": "sat", "start": "08:00", "end": "13:00"},
		{"day": "mon", "start": "14:00", "end": "17:00"},
		{"day": "mon", "start": "09:00", "end": "12:00"},
		{"day": "sun", "start": "18:00", "end": "24:00"},
	}})
	weekly := a["weekly"].([]any)
	if len(weekly) != 4 || weekly[0].(map[string]any)["start"] != "09:00" || a["timezone"] != "Asia/Kolkata" {
		t.Fatalf("weekly = %v", a)
	}

	// Exceptions.
	tomorrow := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	ex := e.must(201, "POST", "/v1/buddies/me/availability/exceptions", tok, map[string]any{"date": tomorrow, "available": false, "note": "Family function"})
	e.must(422, "POST", "/v1/buddies/me/availability/exceptions", tok, map[string]any{"date": tomorrow, "available": true})
	e.must(422, "POST", "/v1/buddies/me/availability/exceptions", tok, map[string]any{"date": "2020-01-01", "available": false})
	e.must(201, "POST", "/v1/buddies/me/availability/exceptions", tok, map[string]any{"date": tomorrow, "available": true, "start": "19:00", "end": "21:00"})
	if n := len(e.must(200, "GET", "/v1/buddies/me/availability", tok, nil)["exceptions"].([]any)); n != 2 {
		t.Fatalf("exceptions = %d", n)
	}
	e.must(404, "DELETE", "/v1/buddies/me/availability/exceptions/"+ex["id"].(string), other, nil) // not theirs
	e.must(204, "DELETE", "/v1/buddies/me/availability/exceptions/"+ex["id"].(string), tok, nil)
	e.must(404, "DELETE", "/v1/buddies/me/availability/exceptions/not-a-uuid", tok, nil)

	// Completeness: rate, photo, verified contacts and ID verification remain.
	p = e.must(200, "GET", "/v1/buddies/me", tok, nil)
	missing := p["completeness"].(map[string]any)["missing"].([]any)
	if len(missing) != 5 {
		t.Fatalf("missing = %v", missing)
	}
	e.must(403, "GET", "/v1/travellers/me", tok, nil)
}

func TestUploadRules(t *testing.T) {
	e := setup(t)
	tok := e.signUp("up@example.com", "traveller")
	other := e.signUp("up2@example.com", "traveller")

	e.must(422, "POST", "/v1/uploads", tok, map[string]any{"purpose": "avatar", "contentType": "image/gif", "sizeBytes": 100})
	e.must(422, "POST", "/v1/uploads", tok, map[string]any{"purpose": "avatar", "contentType": "image/jpeg", "sizeBytes": 11 << 20})
	e.must(422, "POST", "/v1/uploads", tok, map[string]any{"purpose": "passport", "contentType": "image/jpeg", "sizeBytes": 100})
	e.must(401, "POST", "/v1/uploads", "", map[string]any{"purpose": "avatar", "contentType": "image/jpeg", "sizeBytes": 100})

	// Confirming before the file arrives: 409, and the upload stays usable.
	img := photo(300, 300)
	up := e.must(201, "POST", "/v1/uploads", tok, map[string]any{"purpose": "avatar", "contentType": "image/jpeg", "sizeBytes": len(img)})
	id := up["uploadId"].(string)
	if got := problem(e.must(409, "PUT", "/v1/me/avatar", tok, map[string]string{"uploadId": id})); got != "upload-incomplete" {
		t.Fatalf("got %s", got)
	}
	e.putTo(up, img)
	e.must(404, "PUT", "/v1/me/avatar", other, map[string]string{"uploadId": id}) // someone else's upload
	first := e.must(200, "PUT", "/v1/me/avatar", tok, map[string]string{"uploadId": id})["avatar"].(map[string]any)
	e.must(404, "PUT", "/v1/me/avatar", tok, map[string]string{"uploadId": id}) // single use

	// Not an image.
	junk := e.upload(tok, []byte("this is not a photo at all, just text"), "image/png", true)
	if got := problem(e.must(422, "PUT", "/v1/me/avatar", tok, map[string]string{"uploadId": junk})); got != "invalid-image" {
		t.Fatalf("got %s", got)
	}

	// Replacing the photo deletes the old files.
	second := e.upload(tok, photo(400, 500), "image/jpeg", true)
	e.must(200, "PUT", "/v1/me/avatar", tok, map[string]string{"uploadId": second})
	if status, _ := fetch(t, first["large"].(string)); status != 404 {
		t.Fatalf("old avatar still served: %d", status)
	}
	e.must(204, "DELETE", "/v1/me/avatar", tok, nil)
	if p := e.must(200, "GET", "/v1/travellers/me", tok, nil); p["avatar"] != nil {
		t.Fatal("avatar not removed")
	}
}
