package app

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// buddyWithDOB signs up a buddy and saves the basics, including the date of
// birth that verification compares against.
func (e *env) buddyWithDOB(email string) string {
	e.t.Helper()
	tok := e.signUp(email, "buddy")
	e.must(200, "PUT", "/v1/buddies/me", tok, map[string]any{
		"citySlug": "visakhapatnam", "dateOfBirth": "1995-01-01", "experience": "one_to_three_years",
	})
	return tok
}

func (e *env) kycFiles(tok string, back bool) map[string]any {
	e.t.Helper()
	body := map[string]any{
		"frontUploadId":  e.uploadFor("kyc_document", tok, photo(800, 500), "image/jpeg", true),
		"selfieUploadId": e.uploadFor("kyc_selfie", tok, photo(600, 800), "image/jpeg", true),
	}
	if back {
		body["backUploadId"] = e.uploadFor("kyc_document", tok, photo(800, 500), "image/jpeg", true)
	}
	return body
}

func (e *env) submitID(tok, idType, number string, status int) map[string]any {
	e.t.Helper()
	body := e.kycFiles(tok, idType != "passport")
	body["idType"], body["idNumber"] = idType, number
	return e.must(status, "POST", "/v1/kyc/cases", tok, body)
}

// admin signs up an account, grants the admin role in the database and logs
// in again so the token carries it.
func (e *env) admin(email string) string {
	e.t.Helper()
	e.signUp(email, "traveller")
	if _, err := e.pool.Exec(`UPDATE identity.users SET roles = array_append(roles, 'admin') WHERE email = $1`, email); err != nil {
		e.t.Fatal(err)
	}
	return e.must(200, "POST", "/v1/auth/login", "", map[string]string{"email": email, "password": "a good password"})["accessToken"].(string)
}

func badges(m map[string]any) []string {
	var out []string
	for _, b := range m["badges"].([]any) {
		out = append(out, b.(map[string]any)["badge"].(string))
	}
	return out
}

func TestBuddyKYCAutoApproval(t *testing.T) {
	e := setup(t)
	tok := e.buddyWithDOB("kyc-ok@example.com")

	// Format and input checks happen before any file is touched.
	e.must(422, "POST", "/v1/kyc/cases", tok, map[string]any{"idType": "pan", "idNumber": "ABCDE1234F"})
	e.must(422, "POST", "/v1/kyc/cases", tok, map[string]any{"idType": "voter_id", "idNumber": "12345"})
	if got := problem(e.must(422, "POST", "/v1/kyc/cases", tok, map[string]any{"idType": "aadhaar", "idNumber": "123412341234"})); got != "use-digilocker" {
		t.Fatalf("got %s", got)
	}
	noBack := e.kycFiles(tok, false)
	noBack["idType"], noBack["idNumber"] = "driving_licence", "AP0920190012345"
	e.must(422, "POST", "/v1/kyc/cases", tok, noBack)

	// An avatar upload cannot be passed off as a document.
	wrong := e.kycFiles(tok, false)
	wrong["frontUploadId"] = e.upload(tok, photo(400, 400), "image/jpeg", true)
	wrong["idType"], wrong["idNumber"] = "passport", "K1234567"
	e.must(404, "POST", "/v1/kyc/cases", tok, wrong)

	c := e.submitID(tok, "voter_id", "ABC 123 4567", 201)
	if c["status"] != "approved" || c["idLast4"] != "4567" || c["kind"] != "buddy_identity" {
		t.Fatalf("case = %v", c)
	}
	st := e.must(200, "GET", "/v1/kyc/me", tok, nil)
	if b := badges(st); len(b) != 1 || b[0] != "verified_buddy" {
		t.Fatalf("badges = %v", b)
	}
	if got := problem(e.submitID(tok, "passport", "M7654321", 409)); got != "already-verified" {
		t.Fatalf("got %s", got)
	}

	// The profile counts it, and the verified date of birth is locked.
	p := e.must(200, "GET", "/v1/buddies/me", tok, nil)
	for _, m := range p["completeness"].(map[string]any)["missing"].([]any) {
		if m == "identityVerified" {
			t.Fatal("identityVerified still missing after approval")
		}
	}
	basics := map[string]any{"citySlug": "visakhapatnam", "dateOfBirth": "1990-05-05", "experience": "one_to_three_years"}
	if got := problem(e.must(409, "PUT", "/v1/buddies/me", tok, basics)); got != "date-of-birth-locked" {
		t.Fatalf("got %s", got)
	}
	basics["dateOfBirth"] = "1995-01-01"
	e.must(200, "PUT", "/v1/buddies/me", tok, basics)

	// Only a fingerprint and the last four characters are stored.
	var stored int
	_ = e.pool.QueryRow(`SELECT count(*) FROM verification.cases WHERE id_last4 = '4567'`).Scan(&stored)
	var leaked int
	_ = e.pool.QueryRow(`SELECT count(*) FROM verification.cases c WHERE c::text LIKE '%1234567%'`).Scan(&leaked)
	if stored != 1 || leaked != 0 {
		t.Fatalf("stored=%d leaked=%d", stored, leaked)
	}

	// Travellers cannot use the buddy flow.
	trav := e.signUp("kyc-trav@example.com", "traveller")
	e.must(403, "POST", "/v1/kyc/cases", trav, map[string]any{})
}

func TestBuddyKYCReview(t *testing.T) {
	e := setup(t)
	reviewer := e.admin("reviewer@example.com")
	first := e.buddyWithDOB("kyc-first@example.com")
	second := e.buddyWithDOB("kyc-second@example.com")
	noDOB := e.signUp("kyc-nodob@example.com", "buddy")

	// The same passport on a second account goes to review.
	e.submitID(first, "passport", "Z1234567", 201)
	c := e.submitID(second, "passport", "z123 4567", 201)
	if c["status"] != "manual_review" {
		t.Fatalf("reused ID case = %v", c)
	}
	// A blurred document, and a missing profile date of birth, also go to review.
	unsure := e.submitID(noDOB, "driving_licence", "AP0920190019999", 201)
	if unsure["status"] != "manual_review" {
		t.Fatalf("unsure case = %v", unsure)
	}
	// While a case is open, a second submission is refused.
	if got := problem(e.submitID(second, "passport", "M7654321", 409)); got != "verification-in-progress" {
		t.Fatalf("got %s", got)
	}

	// Reviewer queue and detail.
	e.must(403, "GET", "/v1/admin/kyc/cases", first, nil)
	q := e.must(200, "GET", "/v1/admin/kyc/cases", reviewer, nil)["items"].([]any)
	if len(q) != 2 {
		t.Fatalf("queue = %v", q)
	}
	id := c["id"].(string)
	d := e.must(200, "GET", "/v1/admin/kyc/cases/"+id, reviewer, nil)
	flags := d["riskFlags"].([]any)
	if len(flags) != 1 || flags[0] != "id_reused" || d["profileDateOfBirth"] != "1995-01-01" {
		t.Fatalf("detail = %v", d)
	}
	files := d["files"].([]any)
	if len(files) != 2 {
		t.Fatalf("files = %v", files)
	}
	if status, _ := fetch(t, files[0].(map[string]any)["url"].(string)); status != 200 {
		t.Fatalf("reviewer cannot open the document: %d", status)
	}
	unsureDetail := e.must(200, "GET", "/v1/admin/kyc/cases/"+unsure["id"].(string), reviewer, nil)
	if got := unsureDetail["riskFlags"].([]any); len(got) != 2 {
		t.Fatalf("unsure flags = %v", got)
	}
	e.must(404, "GET", "/v1/admin/kyc/cases/not-a-uuid", reviewer, nil)

	// Decisions.
	e.must(422, "POST", "/v1/admin/kyc/cases/"+id+"/decision", reviewer, map[string]string{"decision": "reject"})
	e.must(422, "POST", "/v1/admin/kyc/cases/"+id+"/decision", reviewer, map[string]string{"decision": "maybe"})
	d = e.must(200, "POST", "/v1/admin/kyc/cases/"+id+"/decision", reviewer, map[string]string{
		"decision": "request_resubmission", "reason": "The photo of your passport is cut off. Please retake it.",
	})
	if d["status"] != "resubmission_required" {
		t.Fatalf("decision = %v", d)
	}
	if got := problem(e.must(409, "POST", "/v1/admin/kyc/cases/"+id+"/decision", reviewer, map[string]string{"decision": "approve"})); got != "case-not-in-review" {
		t.Fatalf("got %s", got)
	}
	st := e.must(200, "GET", "/v1/kyc/me", second, nil)
	bi := st["buddyIdentity"].(map[string]any)
	if bi["status"] != "resubmission_required" || !strings.Contains(bi["nextStep"].(string), "cut off") || len(badges(st)) != 0 {
		t.Fatalf("status = %v", st)
	}

	// Resubmitting is allowed; approve it this time.
	again := e.submitID(second, "voter_id", "XYZ7654321", 201)
	if again["status"] != "approved" {
		t.Fatalf("resubmission = %v", again)
	}
	d = e.must(200, "POST", "/v1/admin/kyc/cases/"+unsure["id"].(string)+"/decision", reviewer, map[string]string{"decision": "approve"})
	if d["status"] != "approved" {
		t.Fatalf("approve = %v", d)
	}
	if b := badges(e.must(200, "GET", "/v1/kyc/me", noDOB, nil)); len(b) != 1 {
		t.Fatalf("badges after manual approval = %v", b)
	}

	// Revoking a badge.
	var userID string
	_ = e.pool.QueryRow(`SELECT id::text FROM identity.users WHERE email = 'kyc-nodob@example.com'`).Scan(&userID)
	e.must(204, "POST", "/v1/admin/users/"+userID+"/badges/verified_buddy/revoke", reviewer, map[string]string{"reason": "Safety report under investigation"})
	e.must(404, "POST", "/v1/admin/users/"+userID+"/badges/verified_buddy/revoke", reviewer, map[string]string{"reason": "Safety report under investigation"})
	if b := badges(e.must(200, "GET", "/v1/kyc/me", noDOB, nil)); len(b) != 0 {
		t.Fatalf("badges after revoke = %v", b)
	}

	// Every view and decision is in the audit log.
	var views, decisions int
	_ = e.pool.QueryRow(`SELECT count(*) FILTER (WHERE action = 'kyc.viewed'), count(*) FILTER (WHERE action LIKE 'kyc.%' AND action <> 'kyc.viewed' AND actor_role = 'admin') FROM platform.audit_log`).Scan(&views, &decisions)
	if views < 3 || decisions != 2 {
		t.Fatalf("audit views=%d decisions=%d", views, decisions)
	}
}

func TestDigiLocker(t *testing.T) {
	e := setup(t)
	tok := e.buddyWithDOB("kyc-aadhaar@example.com")
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	follow := func(u string) *url.URL {
		t.Helper()
		// The stub's DigiLocker URL is our own callback on the configured
		// public URL; point it at the test server.
		parsed, _ := url.Parse(u)
		res, err := noRedirect.Get(e.srv.URL + parsed.RequestURI())
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusFound {
			t.Fatalf("callback status %d", res.StatusCode)
		}
		loc, _ := url.Parse(res.Header.Get("Location"))
		return loc
	}

	e.must(422, "POST", "/v1/kyc/digilocker/start", tok, map[string]string{})
	selfie := e.uploadFor("kyc_selfie", tok, photo(600, 800), "image/jpeg", true)

	// Cancelling sends the user back to the app with a failure and lets them retry.
	start := e.must(201, "POST", "/v1/kyc/digilocker/start", tok, map[string]string{"selfieUploadId": selfie})
	if st := e.must(200, "GET", "/v1/kyc/me", tok, nil)["buddyIdentity"].(map[string]any); st["status"] != "awaiting_user" {
		t.Fatalf("status = %v", st)
	}
	cancelled := strings.Replace(start["redirectUrl"].(string), "code=stub-ok", "code=stub-cancel", 1)
	if loc := follow(cancelled); loc.Scheme != "travelbuddy" || loc.Query().Get("status") != "failed" {
		t.Fatalf("cancel redirect = %v", loc)
	}

	// Happy path.
	selfie = e.uploadFor("kyc_selfie", tok, photo(600, 800), "image/jpeg", true)
	start = e.must(201, "POST", "/v1/kyc/digilocker/start", tok, map[string]string{"selfieUploadId": selfie})
	if loc := follow(start["redirectUrl"].(string)); loc.Query().Get("status") != "approved" {
		t.Fatalf("redirect = %v", loc)
	}
	// The state is single use.
	if loc := follow(start["redirectUrl"].(string)); loc.Query().Get("status") != "expired" {
		t.Fatalf("replay redirect = %v", loc)
	}
	if loc := follow("/v1/kyc/digilocker/callback?state=forged&code=stub-ok"); loc.Query().Get("status") != "expired" {
		t.Fatalf("forged redirect = %v", loc)
	}
	st := e.must(200, "GET", "/v1/kyc/me", tok, nil)
	bi := st["buddyIdentity"].(map[string]any)
	if bi["idType"] != "aadhaar" || bi["idLast4"] != "1234" || len(badges(st)) != 1 {
		t.Fatalf("status = %v", st)
	}
}

func TestTravellerPassport(t *testing.T) {
	e := setup(t)
	tok := e.signUp("passport@example.com", "traveller")
	e.must(200, "PUT", "/v1/travellers/me", tok, map[string]any{"nationality": "gb", "dateOfBirth": "1974-08-12"})
	page := func() string { return e.uploadFor("passport_page", tok, photo(900, 640), "image/jpeg", true) }
	expiry := time.Now().AddDate(3, 0, 0).Format("2006-01-02")

	e.must(422, "POST", "/v1/kyc/passport", tok, map[string]any{"passportNumber": "K1", "issuingCountry": "gb", "expiryDate": expiry, "pageUploadId": "x"})
	e.must(422, "POST", "/v1/kyc/passport", tok, map[string]any{"passportNumber": "K1234567", "issuingCountry": "zz", "expiryDate": expiry, "pageUploadId": "x"})
	if got := problem(e.must(422, "POST", "/v1/kyc/passport", tok, map[string]any{"passportNumber": "K1234567", "issuingCountry": "gb", "expiryDate": "2020-01-01", "pageUploadId": "x"})); got != "passport-expired" {
		t.Fatalf("got %s", got)
	}
	// A scanned MRZ must agree with what was typed.
	mrz1 := "P<GBRCLARKE<<EMILY<<<<<<<<<<<<<<<<<<<<<<<<<<"
	mrz2 := "L898902C36GBR7408122F1204159ZE184226B<<<<<10" // expired in 2012
	if got := problem(e.must(422, "POST", "/v1/kyc/passport", tok, map[string]any{
		"passportNumber": "K1234567", "issuingCountry": "gb", "expiryDate": expiry, "pageUploadId": "x", "mrzLine1": mrz1, "mrzLine2": mrz2,
	})); got != "invalid-mrz" && got != "mrz-mismatch" {
		t.Fatalf("got %s", got)
	}

	c := e.must(201, "POST", "/v1/kyc/passport", tok, map[string]any{
		"passportNumber": "K1234567", "issuingCountry": "gb", "expiryDate": expiry, "pageUploadId": page(),
	})
	if c["status"] != "approved" || c["kind"] != "traveller_passport" {
		t.Fatalf("case = %v", c)
	}
	st := e.must(200, "GET", "/v1/kyc/me", tok, nil)
	b := st["badges"].([]any)
	if len(b) != 1 || b[0].(map[string]any)["badge"] != "verified_explorer" || b[0].(map[string]any)["expiresAt"] == nil {
		t.Fatalf("badges = %v", b)
	}
	e.must(403, "POST", "/v1/kyc/digilocker/start", tok, map[string]string{"selfieUploadId": "x"})
}

func TestKYCPurge(t *testing.T) {
	e := setup(t)
	tok := e.buddyWithDOB("kyc-purge@example.com")
	c := e.submitID(tok, "passport", "P7654321", 201)

	svc, err := Purger(e.cfg, e.pool, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	if n, err := svc.PurgeFiles(t.Context()); err != nil || n != 0 {
		t.Fatalf("fresh case purged: %d %v", n, err)
	}
	var key string
	_ = e.pool.QueryRow(`SELECT object_key FROM verification.case_files WHERE case_id = $1 AND role = 'front'`, c["id"]).Scan(&key)
	if !strings.HasPrefix(key, "documents/") {
		t.Fatalf("claimed document stored at %q, want documents/...", key)
	}
	if _, err := e.pool.Exec(`UPDATE verification.cases SET decided_at = now() - interval '31 days' WHERE id = $1`, c["id"]); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.PurgeFiles(t.Context()); err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	var files int
	var purged bool
	_ = e.pool.QueryRow(`SELECT (SELECT count(*) FROM verification.case_files WHERE case_id = $1), files_purged_at IS NOT NULL FROM verification.cases WHERE id = $1`, c["id"]).Scan(&files, &purged)
	if files != 0 || !purged {
		t.Fatalf("files=%d purged=%v", files, purged)
	}
	// The badge survives; only the images are gone.
	if b := badges(e.must(200, "GET", "/v1/kyc/me", tok, nil)); len(b) != 1 {
		t.Fatalf("badges = %v", b)
	}
	// The image is gone from the bucket too.
	m, err := Media(e.cfg, e.pool, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	u, err := m.PrivateURL(t.Context(), key, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if status, _ := fetch(t, u); status != 404 {
		t.Fatalf("purged object still served: %d", status)
	}
}
