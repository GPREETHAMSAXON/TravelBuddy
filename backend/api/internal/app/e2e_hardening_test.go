package app

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // TOTP
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"time"
)

func totp(secret string, at time.Time) string {
	key, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(at.Unix()/30))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[off:off+4])&0x7fffffff)%1_000_000)
}

func TestAdminTwoFactor(t *testing.T) {
	e := setupWith(t, map[string]string{"PAYMENTS_ENABLED": "false", "ADMIN_MFA_REQUIRED": "true"})
	e.admin("mfa-admin@example.com")
	login := func() (string, string) {
		r := e.must(200, "POST", "/v1/auth/login", "", map[string]string{"email": "mfa-admin@example.com", "password": "a good password"})
		return r["accessToken"].(string), r["refreshToken"].(string)
	}
	access, refresh := login()
	if p := problem(e.must(403, "GET", "/v1/admin/kyc/cases", access, nil)); p != "mfa-required" {
		t.Fatalf("admin route without MFA: %s", p)
	}
	if st := e.must(200, "GET", "/v1/me/mfa", access, nil); st["enabled"] != false {
		t.Fatalf("status = %v", st)
	}
	e.must(409, "POST", "/v1/auth/mfa/verify", access, map[string]string{"code": "123456"})

	setup := e.must(200, "POST", "/v1/me/mfa/totp", access, nil)
	secret := setup["secret"].(string)
	if !strings.HasPrefix(setup["otpauthUrl"].(string), "otpauth://totp/TravelBuddy:mfa-admin@example.com?") {
		t.Fatalf("setup = %v", setup)
	}
	e.must(422, "POST", "/v1/me/mfa/totp/confirm", access, map[string]string{"code": "000000"})
	code := totp(secret, time.Now())
	confirmed := e.must(200, "POST", "/v1/me/mfa/totp/confirm", access, map[string]string{"code": code})
	recovery := confirmed["recoveryCodes"].([]any)
	if len(recovery) != 10 {
		t.Fatalf("recovery codes = %v", recovery)
	}
	// The old access token still lacks MFA; a refresh carries it.
	e.must(403, "GET", "/v1/admin/kyc/cases", access, nil)
	r := e.must(200, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": refresh})
	e.must(200, "GET", "/v1/admin/kyc/cases", r["accessToken"].(string), nil)
	r = e.must(200, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": r["refreshToken"].(string)})
	e.must(200, "GET", "/v1/admin/kyc/cases", r["accessToken"].(string), nil) // survives rotation

	// A new sign-in needs its own second factor; a code works only once.
	access2, refresh2 := login()
	e.must(403, "GET", "/v1/admin/kyc/cases", access2, nil)
	if p := problem(e.must(422, "POST", "/v1/auth/mfa/verify", access2, map[string]string{"code": code})); p != "invalid-code" {
		t.Fatalf("replayed code: %s", p)
	}
	rc := recovery[0].(string)
	st := e.must(200, "POST", "/v1/auth/mfa/verify", access2, map[string]string{"code": rc})
	if st["verifiedForSession"] != true || st["recoveryCodesLeft"].(float64) != 9 {
		t.Fatalf("after recovery code: %v", st)
	}
	e.must(422, "POST", "/v1/auth/mfa/verify", access2, map[string]string{"code": rc})
	r2 := e.must(200, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": refresh2})
	e.must(200, "GET", "/v1/admin/kyc/cases", r2["accessToken"].(string), nil)

	// Turning it off needs a code, and admin access goes with it.
	e.must(422, "POST", "/v1/me/mfa/totp/disable", access2, map[string]string{"code": "111111"})
	e.must(204, "POST", "/v1/me/mfa/totp/disable", access2, map[string]string{"code": recovery[1].(string)})
	r2 = e.must(200, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": r2["refreshToken"].(string)})
	e.must(403, "GET", "/v1/admin/kyc/cases", r2["accessToken"].(string), nil)
	var audits int
	_ = e.pool.QueryRow(`SELECT count(*) FROM platform.audit_log WHERE action LIKE 'mfa.%'`).Scan(&audits)
	if audits < 4 {
		t.Fatalf("mfa audit entries = %d", audits)
	}
}

func TestDataExport(t *testing.T) {
	e := setup(t)
	tok := e.signUp("export-me@example.com", "traveller")
	e.must(200, "PUT", "/v1/me/emergency-contacts", tok, map[string]any{"items": []map[string]string{{"name": "Mom", "phone": "9876500099"}}})
	e.must(201, "POST", "/v1/sos", tok, map[string]any{"clientId": "export-press-01", "location": map[string]any{"lat": 17.7, "lng": 83.3}})
	e.device(tok, "export-device-token-01")
	out := e.must(200, "GET", "/v1/me/export", tok, nil)
	data := out["data"].(map[string]any)
	for _, k := range []string{"account", "consents", "sessions", "devices", "emergencyContacts", "sosIncidents", "sosLocations", "bookings", "assistantMessages", "activityLog"} {
		if _, ok := data[k]; !ok {
			t.Fatalf("export lacks %s", k)
		}
	}
	if data["account"].(map[string]any)["email"] != "export-me@example.com" || len(data["sosLocations"].([]any)) != 1 ||
		len(data["emergencyContacts"].([]any)) != 1 || len(data["sessions"].([]any)) == 0 {
		t.Fatalf("export = %v", data)
	}
	raw := fmt.Sprint(out)
	for _, secret := range []string{"password_hash", "token_hash", "share_token", "fcm_token", "export-device-token-01"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("export contains %s", secret)
		}
	}
	other := e.signUp("export-other@example.com", "traveller")
	if strings.Contains(fmt.Sprint(e.must(200, "GET", "/v1/me/export", other, nil)), "export-me@example.com") {
		t.Fatal("export leaks another user's data")
	}
}

// Every foreign key that points at a user or a booking needs an index on the
// referencing column, or deleting a user (DPDP erasure) or a booking scans the
// whole child table once per row. Catalog references are exempt: places and
// experiences are unpublished, never deleted.
func TestForeignKeysAreIndexed(t *testing.T) {
	e := setupWith(t, map[string]string{"PAYMENTS_ENABLED": "false"})
	rows, err := e.pool.Query(`
		SELECT c.conrelid::regclass::text || '(' || a.attname || ') -> ' || c.confrelid::regclass::text
		FROM pg_constraint c
		JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
		WHERE c.contype = 'f'
		  AND c.confrelid::regclass::text NOT LIKE 'catalog.%'
		  AND NOT EXISTS (SELECT 1 FROM pg_index i
		                  WHERE i.indrelid = c.conrelid AND i.indkey[0] = c.conkey[1])
		ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var missing []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		missing = append(missing, s)
	}
	if len(missing) > 0 {
		t.Fatalf("foreign keys without an index on the referencing column:\n%s", strings.Join(missing, "\n"))
	}
}

// Ids arrive as text; a malformed one must read as "not found", never a 500.
func TestMalformedIDsAreNotFound(t *testing.T) {
	e := setupWith(t, map[string]string{"PAYMENTS_ENABLED": "false"})
	tok := e.signUp("ids@example.com", "traveller")
	for _, path := range []string{
		"/v1/bookings/not-a-uuid", "/v1/bookings/01A25ED4-905A-7266-8F12-0E851A2F580A",
		"/v1/conversations/nope/messages", "/v1/buddies/nope",
	} {
		if st := e.status("GET", path, tok); st != 404 {
			t.Errorf("GET %s: status %d, want 404", path, st)
		}
	}
}

// KYC_PROVIDER=manual (production until a KYC vendor is contracted): every
// case waits for a person, flagged manual_check, and DigiLocker is refused.
func TestManualKYC(t *testing.T) {
	e := setupWith(t, map[string]string{"PAYMENTS_ENABLED": "false", "KYC_PROVIDER": "manual"})
	reviewer := e.admin("manual-reviewer@example.com")
	buddy := e.buddyWithDOB("manual-buddy@example.com")

	selfie := e.uploadFor("kyc_selfie", buddy, photo(600, 800), "image/jpeg", true)
	if got := problem(e.must(409, "POST", "/v1/kyc/digilocker/start", buddy, map[string]string{"selfieUploadId": selfie})); got != "digilocker-unavailable" {
		t.Fatalf("digilocker: %s", got)
	}

	c := e.submitID(buddy, "passport", "Z7654321", 201)
	if c["status"] != "manual_review" {
		t.Fatalf("case = %v", c)
	}
	d := e.must(200, "GET", "/v1/admin/kyc/cases/"+c["id"].(string), reviewer, nil)
	flags := d["riskFlags"].([]any)
	if len(flags) != 1 || flags[0] != "manual_check" {
		t.Fatalf("flags = %v", flags)
	}
	if b := badges(e.must(200, "GET", "/v1/kyc/me", buddy, nil)); len(b) != 0 {
		t.Fatalf("badge before review: %v", b)
	}
	e.must(200, "POST", "/v1/admin/kyc/cases/"+c["id"].(string)+"/decision", reviewer, map[string]string{"decision": "approve"})
	if b := badges(e.must(200, "GET", "/v1/kyc/me", buddy, nil)); len(b) != 1 || b[0] != "verified_buddy" {
		t.Fatalf("badge after approval: %v", b)
	}
}

// The retention job removes only rows past their period.
func TestRetention(t *testing.T) {
	e := setupWith(t, map[string]string{"PAYMENTS_ENABLED": "false"})
	e.signUp("retention@example.com", "traveller")
	var user string
	if err := e.pool.QueryRow(`SELECT id::text FROM identity.users WHERE email = 'retention@example.com'`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := e.pool.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`DELETE FROM platform.notifications WHERE user_id = $1::uuid`, user)
	mustExec(`INSERT INTO platform.notifications (user_id, kind, title, body, created_at) VALUES
		($1::uuid, 'test.old', 'old', 'old', now() - interval '367 days'),
		($1::uuid, 'test.new', 'new', 'new', now() - interval '360 days')`, user)
	mustExec(`UPDATE identity.sessions SET revoked_at = now() - interval '367 days' WHERE user_id = $1::uuid`, user)

	got, err := e.out.Retention.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got["notifications"] < 1 || got["sessions"] < 1 {
		t.Fatalf("deleted = %v", got)
	}
	var kinds []string
	rows, err := e.pool.Query(`SELECT kind FROM platform.notifications WHERE user_id = $1::uuid AND kind LIKE 'test.%'`, user)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k string
		_ = rows.Scan(&k)
		kinds = append(kinds, k)
	}
	rows.Close()
	if len(kinds) != 1 || kinds[0] != "test.new" {
		t.Fatalf("notifications left = %v", kinds)
	}
	var audits int
	_ = e.pool.QueryRow(`SELECT count(*) FROM platform.audit_log WHERE action = 'privacy.retention'`).Scan(&audits)
	if audits != 1 {
		t.Fatalf("audit rows = %d", audits)
	}
	// A second run finds nothing more.
	if again, err := e.out.Retention.Run(t.Context()); err != nil || len(again) != 0 {
		t.Fatalf("second run = %v, %v", again, err)
	}
}

func TestSuspendAndReinstate(t *testing.T) {
	e := setupWith(t, map[string]string{"PAYMENTS_ENABLED": "false"})
	admin := e.admin("suspender@example.com")
	e.signUp("suspended@example.com", "traveller")
	login := func(status int) map[string]any {
		return e.must(status, "POST", "/v1/auth/login", "", map[string]string{"email": "suspended@example.com", "password": "a good password"})
	}
	refresh := login(200)["refreshToken"].(string)
	var id, adminID string
	_ = e.pool.QueryRow(`SELECT id::text FROM identity.users WHERE email = 'suspended@example.com'`).Scan(&id)
	_ = e.pool.QueryRow(`SELECT id::text FROM identity.users WHERE email = 'suspender@example.com'`).Scan(&adminID)

	found := e.must(200, "GET", "/v1/admin/users?q=suspended%40example.com", admin, nil)["items"].([]any)
	if len(found) != 1 || found[0].(map[string]any)["id"] != id {
		t.Fatalf("search = %v", found)
	}
	e.must(422, "GET", "/v1/admin/users?q=ab", admin, nil)
	reason := map[string]string{"reason": "Reported for harassment on a trip; under review."}
	e.must(403, "POST", "/v1/admin/users/"+id+"/suspend", e.signUp("not-admin@example.com", "traveller"), reason)
	e.must(422, "POST", "/v1/admin/users/"+id+"/suspend", admin, map[string]string{"reason": "bad"})
	e.must(404, "POST", "/v1/admin/users/nope/suspend", admin, reason)
	if got := problem(e.must(409, "POST", "/v1/admin/users/"+adminID+"/suspend", admin, reason)); got != "cannot-suspend-self" {
		t.Fatalf("self: %s", got)
	}
	if st := e.must(200, "POST", "/v1/admin/users/"+id+"/suspend", admin, reason); st["status"] != "suspended" {
		t.Fatalf("suspend = %v", st)
	}
	if got := problem(login(403)); got != "account-unavailable" {
		t.Fatalf("login while suspended: %s", got)
	}
	if st := e.status("POST", "/v1/auth/refresh", ""); st == 200 {
		t.Fatal("refresh without a token worked")
	}
	if got := problem(e.must(401, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": refresh})); got == "" {
		t.Fatal("old refresh token still works")
	}

	if st := e.must(200, "POST", "/v1/admin/users/"+id+"/reinstate", admin, map[string]string{"reason": "Investigated; report not upheld."}); st["status"] != "active" {
		t.Fatalf("reinstate = %v", st)
	}
	login(200)
	var audits int
	_ = e.pool.QueryRow(`SELECT count(*) FROM platform.audit_log WHERE target_id = $1 AND action IN ('user.suspended', 'user.reinstated')`, id).Scan(&audits)
	if audits != 2 {
		t.Fatalf("audit rows = %d", audits)
	}
}

// Deleting an account erases what no one else needs, and keeps the records
// the law or the other party relies on.
func TestAccountDeletionErases(t *testing.T) {
	e := setupWith(t, map[string]string{"PAYMENTS_ENABLED": "false"})
	tok := e.signUp("erase-me@example.com", "traveller")
	e.verifyEmailAndPhone(tok, "erase-me@example.com", "+919876500123")
	e.must(200, "PUT", "/v1/travellers/me", tok, map[string]any{"nationality": "in", "dateOfBirth": "1990-05-05"})
	e.must(200, "PUT", "/v1/me/emergency-contacts", tok, map[string]any{"items": []map[string]string{{"name": "Mom", "phone": "9876500099"}}})
	var id string
	_ = e.pool.QueryRow(`SELECT id::text FROM identity.users WHERE email = 'erase-me@example.com'`).Scan(&id)
	if _, err := e.pool.Exec(`INSERT INTO platform.notifications (user_id, kind, title, body) VALUES ($1::uuid, 'test', 't', 'b')`, id); err != nil {
		t.Fatal(err)
	}

	e.must(204, "DELETE", "/v1/me", tok, map[string]string{"password": "a good password"})

	count := func(q string) int {
		var n int
		if err := e.pool.QueryRow(q, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for table, q := range map[string]string{
		"traveller profile":  `SELECT count(*) FROM profile.travellers WHERE user_id = $1::uuid`,
		"emergency contacts": `SELECT count(*) FROM safety.emergency_contacts WHERE user_id = $1::uuid`,
		"notifications":      `SELECT count(*) FROM platform.notifications WHERE user_id = $1::uuid`,
		"email or phone":     `SELECT count(*) FROM identity.users WHERE id = $1::uuid AND (email IS NOT NULL OR phone_e164 IS NOT NULL)`,
	} {
		if n := count(q); n != 0 {
			t.Errorf("%s left after deletion: %d", table, n)
		}
	}
	if n := count(`SELECT count(*) FROM identity.consents WHERE user_id = $1::uuid`); n == 0 {
		t.Error("consent records should be kept")
	}
}
