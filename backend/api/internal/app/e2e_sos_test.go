package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"travelbuddy/api/internal/safety"
)

// sosBox records SOS SMS with the time each arrived, and can fail the
// first attempts to a number (a flaky SMS gateway).
type sosBox struct {
	mu   sync.Mutex
	got  []sosSMS
	fail map[string]int // phone -> attempts to fail
}

type sosSMS struct {
	to   string
	msg  safety.Message
	when time.Time
}

func (b *sosBox) SendAlert(_ context.Context, to string, m safety.Message) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.fail[to] > 0 {
		b.fail[to]--
		return errors.New("gateway timeout")
	}
	b.got = append(b.got, sosSMS{to, m, time.Now()})
	return nil
}

// wait returns the first message of kind to the number, waiting up to d.
func (b *sosBox) wait(to, kind string, d time.Duration) (sosSMS, bool) {
	for deadline := time.Now().Add(d); ; time.Sleep(20 * time.Millisecond) {
		b.mu.Lock()
		for _, m := range b.got {
			if m.to == to && m.msg.Kind == kind {
				b.mu.Unlock()
				return m, true
			}
		}
		b.mu.Unlock()
		if time.Now().After(deadline) {
			return sosSMS{}, false
		}
	}
}

func (b *sosBox) count(to, kind string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, m := range b.got {
		if m.to == to && m.msg.Kind == kind {
			n++
		}
	}
	return n
}

// slowPost sends a request over a bad connection: the bytes trickle out in
// small chunks with pauses (about 3 seconds in all). It returns the status.
func (e *env) slowPost(path, token string, body any) int {
	e.t.Helper()
	b, _ := json.Marshal(body)
	req := fmt.Sprintf("POST %s HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		path, token, len(b), b)
	conn, err := net.Dial("tcp", strings.TrimPrefix(e.srv.URL, "http://"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer conn.Close()
	for i := 0; i < len(req); i += 64 {
		end := min(i+64, len(req))
		if _, err := conn.Write([]byte(req[i:end])); err != nil {
			e.t.Fatal(err)
		}
		time.Sleep(3 * time.Second / time.Duration(len(req)/64+1))
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		e.t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode
}

func TestSOSReachesContactsFast(t *testing.T) {
	e := setup(t)
	defer e.out.Safety.SetClock(time.Now)
	trav := e.signUp("sos-trav@example.com", "traveller")
	e.must(200, "PATCH", "/v1/me", trav, map[string]string{"displayName": "Asha Rao"})
	e.device(trav, "trav-sos-token-0000001")
	admin := e.admin("sos-ops@example.com")
	e.device(admin, "ops-phone-token-000001")
	// One contact also uses the app (verified phone): they get a push too.
	friend := e.signUp("sos-friend@example.com", "traveller")
	e.device(friend, "friend-phone-token-0001")
	if _, err := e.pool.Exec(`UPDATE identity.users SET phone_e164 = '+919811122233', phone_verified_at = now() WHERE email = 'sos-friend@example.com'`); err != nil {
		t.Fatal(err)
	}

	// --- Emergency contacts ---------------------------------------------------------
	if c := e.must(200, "GET", "/v1/me/emergency-contacts", trav, nil)["items"].([]any); len(c) != 0 {
		t.Fatalf("contacts = %v", c)
	}
	six := []map[string]string{}
	for i := 0; i < 6; i++ {
		six = append(six, map[string]string{"name": "C", "phone": fmt.Sprintf("+9198000000%02d", i)})
	}
	e.must(422, "PUT", "/v1/me/emergency-contacts", trav, map[string]any{"items": six})
	e.must(422, "PUT", "/v1/me/emergency-contacts", trav, map[string]any{"items": []map[string]string{
		{"name": "A", "phone": "9876500001"}, {"name": "B", "phone": "+91 98765 00001"}}})
	contacts := e.must(200, "PUT", "/v1/me/emergency-contacts", trav, map[string]any{"items": []map[string]string{
		{"name": "Ravi Rao", "phone": "98765 00001", "relationship": "brother"},
		{"name": "Meena", "phone": "+91 98111 22233", "relationship": "friend"},
	}})["items"].([]any)
	if len(contacts) != 2 || contacts[0].(map[string]any)["phone"] != "+919876500001" {
		t.Fatalf("contacts = %v", contacts)
	}

	// --- SOS on a weak network --------------------------------------------------------
	// The SMS gateway fails the first try to Ravi; the request itself trickles
	// in over about three seconds.
	e.sos.mu.Lock()
	e.sos.fail["+919876500001"] = 1
	e.sos.mu.Unlock()
	body := map[string]any{"clientId": "press-0000000001", "location": map[string]any{"lat": 17.7231, "lng": 83.3012, "accuracyM": 25}}
	pressed := time.Now()
	if s := e.slowPost("/v1/sos", trav, body); s != 201 {
		t.Fatalf("SOS: %d", s)
	}
	for _, to := range []string{"+919876500001", "+919811122233"} {
		m, ok := e.sos.wait(to, "sos", 10*time.Second)
		if !ok {
			t.Fatalf("no SOS SMS to %s within 10 seconds", to)
		}
		if took := m.when.Sub(pressed); took > 10*time.Second {
			t.Fatalf("SOS SMS to %s took %s", to, took)
		} else {
			t.Logf("SOS SMS to %s after %s (request upload included)", to, took.Round(time.Millisecond))
		}
		if !strings.Contains(m.msg.Text(), "Asha Rao needs help") || !strings.Contains(m.msg.Link, "/t/") {
			t.Fatalf("SMS = %q", m.msg.Text())
		}
	}
	if !e.push.has("friend-phone-token-0001", "SOS from Asha Rao") {
		t.Fatal("contact with the app got no push")
	}
	if !e.push.has("ops-phone-token-000001", "SOS: Asha Rao") {
		t.Fatal("ops not alerted")
	}

	// The phone never heard the answer and presses again with the same ID;
	// then once more with a new ID. Both return the open incident.
	again := e.must(200, "POST", "/v1/sos", trav, body)
	other := e.must(200, "POST", "/v1/sos", trav, map[string]any{"clientId": "press-0000000002"})
	id := again["id"].(string)
	if other["id"] != id || again["status"] != "open" || again["pingEverySeconds"].(float64) != 10 || again["emergencyNumber"] != "112" {
		t.Fatalf("retry = %v / %v", again, other)
	}
	time.Sleep(300 * time.Millisecond)
	if n := e.sos.count("+919876500001", "sos"); n != 1 {
		t.Fatalf("Ravi got %d SOS messages", n)
	}
	if got := e.must(200, "GET", "/v1/sos/active", trav, nil); got["id"] != id || len(got["alerts"].([]any)) != 3 {
		t.Fatalf("active = %v", got)
	}

	// --- Location, including fixes buffered while offline -------------------------
	now := time.Now()
	fix := func(sec int, lat float64) map[string]any {
		return map[string]any{"at": now.Add(time.Duration(sec) * time.Second).Format(time.RFC3339Nano), "lat": lat, "lng": 83.3012, "accuracyM": 10, "batteryPct": 40}
	}
	r := e.must(202, "POST", "/v1/sos/"+id+"/location", trav, map[string]any{"pings": []any{fix(20, 17.7240), fix(10, 17.7235), fix(30, 17.7250)}})
	if r["accepted"].(float64) != 3 {
		t.Fatalf("pings = %v", r)
	}
	if r := e.must(202, "POST", "/v1/sos/"+id+"/location", trav, map[string]any{"pings": []any{fix(30, 17.7250)}}); r["accepted"].(float64) != 0 {
		t.Fatalf("a resent fix counted again: %v", r)
	}
	e.must(422, "POST", "/v1/sos/"+id+"/location", trav, map[string]any{"pings": []any{map[string]any{"lat": 200, "lng": 1}}})
	other2 := e.signUp("sos-stranger@example.com", "traveller")
	e.must(404, "POST", "/v1/sos/"+id+"/location", other2, map[string]any{"pings": []any{fix(40, 17.7)}})
	e.must(404, "GET", "/v1/sos/"+id, other2, nil)

	// --- The tracking link ------------------------------------------------------------
	link := again["trackingUrl"].(string)
	token := link[strings.LastIndex(link, "/")+1:]
	tr := e.must(200, "GET", "/v1/track/"+token, "", nil)
	last := tr["lastLocation"].(map[string]any)
	if tr["name"] != "Asha" || tr["status"] != "open" || last["lat"].(float64) != 17.7250 || len(tr["trail"].([]any)) != 4 {
		t.Fatalf("tracking = %v", tr)
	}
	if strings.Contains(fmt.Sprint(tr), "+91") {
		t.Fatal("tracking page leaks a phone number")
	}
	e.must(404, "GET", "/v1/track/AAAAAAAAAAAAAAAAAAAAAA", "", nil)
	res, err := http.Get(e.srv.URL + "/t/" + token)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(page), "/v1/track/") || !strings.Contains(res.Header.Get("Content-Security-Policy"), "connect-src 'self'") {
		t.Fatalf("tracking page: %d %s", res.StatusCode, res.Header)
	}

	// --- 112 is dialled on the phone; the server only records it ---------------------
	if c := e.must(201, "POST", "/v1/sos/emergency-calls", trav, map[string]any{"number": "112", "location": map[string]any{"lat": 17.725, "lng": 83.3012}}); c["incidentId"] != id {
		t.Fatalf("call = %v", c)
	}

	// --- Ops -----------------------------------------------------------------------
	list := e.must(200, "GET", "/v1/admin/sos", admin, nil)["items"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["acknowledgedAt"] != nil || list[0].(map[string]any)["calledEmergency"] != true {
		t.Fatalf("ops list = %v", list)
	}
	e.must(403, "GET", "/v1/admin/sos", trav, nil)
	// Nobody acknowledges for two minutes: ops are pinged again.
	e.out.Safety.SetClock(func() time.Time { return time.Now().Add(3 * time.Minute) })
	if n, err := e.out.Safety.RemindOps(t.Context()); err != nil || n != 1 {
		t.Fatalf("reminders: %d, %v", n, err)
	}
	if lost := e.must(200, "GET", "/v1/admin/sos", admin, nil)["items"].([]any)[0].(map[string]any)["signalLost"]; lost != true {
		t.Fatal("three minutes without a fix is not flagged as signal lost")
	}
	e.out.Safety.SetClock(time.Now)
	d := e.must(200, "POST", "/v1/admin/sos/"+id+"/acknowledge", admin, nil)
	if d["acknowledgedAt"] == nil || len(d["trail"].([]any)) != 4 || len(d["emergencyCalls"].([]any)) != 1 || d["alertsSent"].(float64) != 3 {
		t.Fatalf("ops detail = %v", d)
	}
	if !e.push.has("trav-sos-token-0000001", "Support has seen your SOS") {
		t.Fatal("the traveller wasn't told support has it")
	}
	e.must(422, "POST", "/v1/admin/sos/"+id+"/escalate", admin, map[string]string{"note": "x"})
	e.must(200, "POST", "/v1/admin/sos/"+id+"/escalate", admin, map[string]string{"note": "Called Visakhapatnam city police control room at 21:05."})
	if tr := e.must(200, "GET", "/v1/track/"+token, "", nil); tr["supportAware"] != true {
		t.Fatal("tracking page doesn't show support is on it")
	}

	// --- She's safe ------------------------------------------------------------------
	e.must(422, "POST", "/v1/sos/"+id+"/resolve", trav, map[string]string{"outcome": "handled"})
	done := e.must(200, "POST", "/v1/sos/"+id+"/resolve", trav, map[string]string{"outcome": "safe", "note": "Police arrived."})
	if done["status"] != "resolved" || done["outcome"] != "safe" {
		t.Fatalf("resolved = %v", done)
	}
	for _, to := range []string{"+919876500001", "+919811122233"} {
		if _, ok := e.sos.wait(to, "all_clear", 10*time.Second); !ok {
			t.Fatalf("no all-clear to %s", to)
		}
	}
	e.must(409, "POST", "/v1/sos/"+id+"/resolve", trav, map[string]string{"outcome": "safe"})
	e.must(409, "POST", "/v1/sos/"+id+"/location", trav, map[string]any{"pings": []any{fix(50, 17.7)}})
	if tr := e.must(200, "GET", "/v1/track/"+token, "", nil); tr["lastLocation"] != nil || len(tr["trail"].([]any)) != 0 || tr["outcome"] != "safe" {
		t.Fatalf("resolved tracking still shows location: %v", tr)
	}
	if s := e.status("GET", "/v1/sos/active", trav); s != 204 {
		t.Fatalf("active after resolving: %d", s)
	}

	// --- A false alarm later, then retention ------------------------------------------
	fa := e.must(201, "POST", "/v1/sos", trav, map[string]any{"clientId": "press-0000000003", "location": map[string]any{"lat": 17.7, "lng": 83.3}})
	e.must(200, "POST", "/v1/sos/"+fa["id"].(string)+"/resolve", trav, map[string]string{"outcome": "false_alarm"})
	e.out.Safety.SetClock(func() time.Time { return time.Now().Add(91 * 24 * time.Hour) })
	if n, err := e.out.Safety.PurgePings(t.Context()); err != nil || n != 1 {
		t.Fatalf("purged %d, %v (want only the false alarm's fix)", n, err)
	}
	var kept int
	_ = e.pool.QueryRow(`SELECT count(*) FROM safety.location_pings WHERE incident_id = $1`, id).Scan(&kept)
	if kept != 4 {
		t.Fatalf("escalated incident kept %d fixes", kept)
	}
	e.must(404, "GET", "/v1/track/"+token, "", nil) // links die a week after resolution
	var audits int
	_ = e.pool.QueryRow(`SELECT count(*) FROM platform.audit_log WHERE target_type = 'incident' AND target_id = $1`, id).Scan(&audits)
	if audits < 5 {
		t.Fatalf("audit entries = %d", audits)
	}
}

func TestSOSWithoutContactsStillReachesOps(t *testing.T) {
	e := setup(t)
	admin := e.admin("sos-ops2@example.com")
	e.device(admin, "ops-phone-token-000002")
	buddyTok := e.signUp("sos-lonely@example.com", "buddy")
	inc := e.must(201, "POST", "/v1/sos", buddyTok, map[string]any{"clientId": "lonely-press-001"})
	if len(inc["alerts"].([]any)) != 0 || inc["lastLocation"] != nil {
		t.Fatalf("incident = %v", inc)
	}
	if !e.push.has("ops-phone-token-000002", "SOS: Test") {
		t.Fatal("ops not alerted")
	}
	e.must(422, "POST", "/v1/sos", buddyTok, map[string]any{"clientId": "short"})
	e.must(422, "POST", "/v1/admin/sos/"+inc["id"].(string)+"/resolve", admin, map[string]string{"outcome": "safe"})
	if d := e.must(200, "POST", "/v1/admin/sos/"+inc["id"].(string)+"/resolve", admin, map[string]string{"outcome": "handled", "note": "Called her back; she's fine."}); d["status"] != "resolved" {
		t.Fatalf("ops resolve = %v", d)
	}
}
