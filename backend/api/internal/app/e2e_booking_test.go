package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"travelbuddy/api/internal/notification"
	"travelbuddy/api/internal/platform/ws"
)

// pushBox records pushes instead of sending them.
type pushBox struct {
	mu   sync.Mutex
	sent []string // "token|title"
}

func (p *pushBox) Send(_ context.Context, tokens []string, m notification.PushMessage) ([]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var dead []string
	for _, t := range tokens {
		if strings.HasPrefix(t, "dead") {
			dead = append(dead, t)
			continue
		}
		p.sent = append(p.sent, t+"|"+m.Title)
	}
	return dead, nil
}

// has reports whether the push was sent, waiting up to two seconds: the
// push follows the live event the test usually waits for.
func (p *pushBox) has(token, title string) bool {
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if p.sent1(token, title) || time.Now().After(deadline) {
			return p.sent1(token, title)
		}
	}
}

func (p *pushBox) sent1(token, title string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.sent {
		if s == token+"|"+title {
			return true
		}
	}
	return false
}

// live is one phone's WebSocket, collecting events in the background.
type live struct {
	t      *testing.T
	mu     sync.Mutex
	events []map[string]any
}

func (e *env) connectLive(token string) *live {
	e.t.Helper()
	c, err := ws.Dial("ws"+strings.TrimPrefix(e.srv.URL, "http")+"/v1/ws", nil)
	if err != nil {
		e.t.Fatal(err)
	}
	_ = c.WriteText([]byte(`{"type":"auth","token":"` + token + `"}`))
	l := &live{t: e.t}
	ready := make(chan struct{})
	go func() {
		for {
			_, msg, err := c.ReadMessage()
			if err != nil {
				return
			}
			var m map[string]any
			_ = json.Unmarshal(msg, &m)
			if m["type"] == "ready" {
				close(ready)
				continue
			}
			l.mu.Lock()
			l.events = append(l.events, m)
			l.mu.Unlock()
		}
	}()
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		e.t.Fatal("websocket not ready")
	}
	e.t.Cleanup(func() { c.Close(ws.CloseNormal, "") })
	return l
}

// wait returns the first event matching, waiting up to 5 seconds.
func (l *live) wait(match func(map[string]any) bool, what string) map[string]any {
	l.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		for i, ev := range l.events {
			if match(ev) {
				l.events = append(l.events[:i], l.events[i+1:]...)
				l.mu.Unlock()
				return ev
			}
		}
		l.mu.Unlock()
		time.Sleep(20 * time.Millisecond)
	}
	l.t.Fatalf("no live event: %s", what)
	return nil
}

func bookingUpdate(status string) func(map[string]any) bool {
	return func(m map[string]any) bool {
		d, _ := m["data"].(map[string]any)
		return m["type"] == "booking.updated" && d["status"] == status
	}
}

func notificationTitled(title string) func(map[string]any) bool {
	return func(m map[string]any) bool {
		d, _ := m["data"].(map[string]any)
		return m["type"] == "notification" && d["title"] == title
	}
}

func (e *env) device(token, fcm string) {
	e.t.Helper()
	e.must(200, "POST", "/v1/me/devices", token, map[string]string{"platform": "android", "fcmToken": fcm})
}

// request posts a booking with an idempotency key.
func (e *env) request(token, key string, body map[string]any, status int) map[string]any {
	e.t.Helper()
	return e.mustH(status, "POST", "/v1/bookings", token, body, http.Header{"Idempotency-Key": {key}})
}

// bookingWorld: a city, a place, a verified buddy free 08:00-20:00 on the
// returned date, and two travellers.
func bookingWorld(t *testing.T) (e *env, place, date, buddyTok, buddy, trav1, trav2 string) {
	return bookingWorldIn(setup(t))
}

func bookingWorldIn(e *env) (out *env, place, date, buddyTok, buddy, trav1, trav2 string) {
	out = e
	e.discoveryFixture()
	admin := e.admin("book-admin@example.com")
	place = e.createPlace(admin, map[string]any{"slug": "sunny-beach", "name": "Sunny Beach", "category": "beach",
		"location": map[string]float64{"lat": 15.01, "lng": 80.01}, "isPublished": true})
	var day string
	date, day = nextWeekday(time.Tuesday)
	buddyTok, buddy = e.makeBuddy(testBuddy{name: "Ravi Guide", gender: "male", dob: "1994-04-04", languages: []string{"en", "te"},
		interests: []string{"food"}, rate: 25000, verified: true}, day)
	e.must(200, "PUT", "/v1/buddies/me/availability/weekly", buddyTok, map[string]any{"slots": []map[string]string{
		{"day": day, "start": "08:00", "end": "20:00"},
	}})
	trav1 = e.signUp("trav-one@example.com", "traveller")
	trav2 = e.signUp("trav-two@example.com", "traveller")
	return
}

func at(date, clock string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02 15:04", date+" "+clock, time.FixedZone("IST", 19800))
	return t
}

func TestBookingLiveAcrossDevices(t *testing.T) {
	e, place, date, buddyTok, buddy, trav, trav2 := bookingWorld(t)
	e.device(buddyTok, "buddy-phone-token-0001")
	e.device(trav, "trav-phone-token-00001")
	buddyPhone := e.connectLive(buddyTok)
	travPhone := e.connectLive(trav)

	// Quote: 4 h x ₹250 = ₹1,000, plus 20% for each of 2 extra travellers.
	q := e.must(200, "POST", "/v1/bookings/quote", trav, map[string]any{"buddyId": buddy, "tripDuration": "half_day", "partySize": 4})
	if q["total"].(map[string]any)["amountMinor"].(float64) != 140000 || q["partySurcharge"].(map[string]any)["amountMinor"].(float64) != 40000 {
		t.Fatalf("quote = %v", q)
	}

	body := map[string]any{"buddyId": buddy, "date": date, "start": "10:00", "tripDuration": "half_day", "partySize": 4,
		"placeId": place, "note": "We'd love the sunset point."}
	if got := problem(e.must(400, "POST", "/v1/bookings", trav, body)); got != "idempotency-key-required" {
		t.Fatalf("got %s", got)
	}
	b := e.request(trav, "trip-key-000001", body, 201)
	id := b["id"].(string)
	if again := e.request(trav, "trip-key-000001", body, 200); again["id"] != id {
		t.Fatal("idempotent retry created another booking")
	}
	if b["status"] != "requested" || b["quote"].(map[string]any)["total"].(map[string]any)["amountMinor"].(float64) != 140000 ||
		b["contactPhone"] != nil || b["conversationId"] == nil || !strings.HasPrefix(b["reference"].(string), "TB-") {
		t.Fatalf("booking = %v", b)
	}
	if acts := b["allowedActions"].([]any); len(acts) != 1 || acts[0] != "cancel" {
		t.Fatalf("traveller actions = %v", acts)
	}

	// The buddy's phone hears about it live and by push.
	buddyPhone.wait(bookingUpdate("requested"), "request reaches the buddy")
	buddyPhone.wait(notificationTitled("New trip request"), "bell notification")
	if !e.push.has("buddy-phone-token-0001", "New trip request") {
		t.Fatal("no push to the buddy")
	}
	reqs := e.must(200, "GET", "/v1/buddies/me/bookings?status=requests", buddyTok, nil)["items"].([]any)
	if len(reqs) != 1 || reqs[0].(map[string]any)["allowedActions"].([]any)[0] != "accept" {
		t.Fatalf("requests = %v", reqs)
	}

	// Chat before confirmation hides contact details.
	conv := b["conversationId"].(string)
	m := e.must(201, "POST", "/v1/conversations/"+conv+"/messages", trav, map[string]any{
		"body": "Call me on +91 98765 43210 or mail asha@example.com", "clientId": "msg-0000001"})
	if m["masked"] != true || strings.Contains(m["body"].(string), "98765") || strings.Contains(m["body"].(string), "asha@") {
		t.Fatalf("message = %v", m)
	}
	buddyPhone.wait(func(ev map[string]any) bool { return ev["type"] == "chat.message" }, "chat reaches the buddy")
	if again := e.must(201, "POST", "/v1/conversations/"+conv+"/messages", trav, map[string]any{"body": "dup", "clientId": "msg-0000001"}); again["id"] != m["id"] {
		t.Fatal("retried message stored twice")
	}

	// Another traveller asks for an overlapping time: requests don't block.
	other := e.request(trav2, "trip-key-000002", map[string]any{"buddyId": buddy, "date": date, "start": "11:00",
		"tripDuration": "one_to_three_hours"}, 201)

	// The buddy accepts on their phone; the traveller's phone updates live.
	acc := e.must(200, "POST", "/v1/bookings/"+id+"/accept", buddyTok, map[string]string{"note": "Meet at the beach gate."})
	if acc["status"] != "confirmed" || acc["buddyNote"] != "Meet at the beach gate." {
		t.Fatalf("accepted = %v", acc)
	}
	travPhone.wait(bookingUpdate("confirmed"), "confirmation reaches the traveller")
	travPhone.wait(notificationTitled("Trip confirmed"), "traveller bell")
	if !e.push.has("trav-phone-token-00001", "Trip confirmed") {
		t.Fatal("no push to the traveller")
	}
	// The clashing request was declined automatically.
	if o := e.must(200, "GET", "/v1/bookings/"+other["id"].(string), trav2, nil); o["status"] != "declined" || o["declineReason"] != "buddy_booked" {
		t.Fatalf("clashing request = %v", o)
	}
	// The slot is gone for everyone else.
	if got := problem(e.request(trav2, "trip-key-000003", map[string]any{"buddyId": buddy, "date": date, "start": "12:00",
		"tripDuration": "one_to_three_hours"}, 409)); got != "buddy-unavailable" {
		t.Fatalf("got %s", got)
	}
	if got := e.must(200, "GET", "/v1/buddies?city=testville&date="+date+"&start=10:00&duration=half_day", trav2, nil)["items"].([]any); len(got) != 0 {
		t.Fatalf("booked buddy still offered: %v", got)
	}

	// Contact details now show, and chat is no longer masked.
	if _, err := e.pool.Exec(`UPDATE identity.users SET phone_e164 = '+919876500001', phone_verified_at = now() WHERE id = $1`, buddy); err != nil {
		t.Fatal(err)
	}
	if g := e.must(200, "GET", "/v1/bookings/"+id, trav, nil); g["contactPhone"] != "+919876500001" {
		t.Fatalf("contact = %v", g["contactPhone"])
	}
	if m := e.must(201, "POST", "/v1/conversations/"+conv+"/messages", buddyTok, map[string]any{"body": "Sure, I'm on 98765 00001"}); m["masked"] != false {
		t.Fatalf("message = %v", m)
	}
	convs := e.must(200, "GET", "/v1/conversations", trav, nil)["items"].([]any)
	if c := convs[0].(map[string]any); c["unread"].(float64) < 1 || c["contactHidden"] != false || c["with"].(map[string]any)["displayName"] != "Ravi Guide" {
		t.Fatalf("conversation = %v", c)
	}

	// Trip day: too early, then start, complete and report a problem.
	if got := problem(e.must(409, "POST", "/v1/bookings/"+id+"/start", buddyTok, nil)); got != "too-early" {
		t.Fatalf("got %s", got)
	}
	e.out.Engine.SetClock(func() time.Time { return at(date, "09:45") })
	if s := e.must(200, "POST", "/v1/bookings/"+id+"/start", buddyTok, nil); s["status"] != "in_progress" {
		t.Fatalf("start = %v", s)
	}
	travPhone.wait(notificationTitled("Trip started"), "trip started")
	e.must(403, "POST", "/v1/bookings/"+id+"/complete", trav, nil)
	if c := e.must(200, "POST", "/v1/bookings/"+id+"/complete", buddyTok, nil); c["status"] != "completed" {
		t.Fatalf("complete = %v", c)
	}
	travPhone.wait(notificationTitled("How was your trip?"), "completion")
	e.must(422, "POST", "/v1/bookings/"+id+"/dispute", trav, map[string]string{"reason": "bad"})
	d := e.must(200, "POST", "/v1/bookings/"+id+"/dispute", trav, map[string]string{"reason": "The trip ended an hour early."})
	if d["status"] != "disputed" {
		t.Fatalf("dispute = %v", d)
	}
	buddyPhone.wait(notificationTitled("Problem reported"), "dispute notice")

	// Full history, append-only.
	tl := d["timeline"].([]any)
	var steps []string
	for _, ev := range tl {
		steps = append(steps, ev.(map[string]any)["to"].(string))
	}
	if strings.Join(steps, ",") != "requested,accepted,confirmed,in_progress,completed,disputed" {
		t.Fatalf("timeline = %v", steps)
	}
	if _, err := e.pool.Exec(`UPDATE booking.events SET actor = 'admin' WHERE booking_id = $1`, id); err == nil {
		t.Fatal("booking events could be edited")
	}
	admin := e.admin("book-admin2@example.com")
	if got := ids(e.must(200, "GET", "/v1/admin/bookings?status=disputed", admin, nil)["items"]); len(got) != 1 || got[0] != id {
		t.Fatalf("admin disputed = %v", got)
	}
	e.must(404, "GET", "/v1/bookings/"+id, trav2, nil) // not a participant

	// The bell: unread count, then all read.
	n := e.must(200, "GET", "/v1/notifications", trav, nil)
	if n["unread"].(float64) < 3 {
		t.Fatalf("notifications = %v", n)
	}
	e.must(204, "POST", "/v1/notifications/read", trav, map[string]any{"all": true})
	if n := e.must(200, "GET", "/v1/notifications", trav, nil); n["unread"].(float64) != 0 {
		t.Fatalf("after read = %v", n["unread"])
	}
}

func TestBookingRules(t *testing.T) {
	e, _, date, buddyTok, buddy, trav, trav2 := bookingWorld(t)
	e.device(trav, "dead-token-uninstalled")
	req := func(tok, key, start, dur string, status int) map[string]any {
		return e.request(tok, key, map[string]any{"buddyId": buddy, "date": date, "start": start, "tripDuration": dur}, status)
	}

	// Input rules.
	e.request(trav, "rules-key-01", map[string]any{"buddyId": buddy, "date": date, "start": "10:00", "tripDuration": "half_day", "partySize": 7}, 422)
	e.request(trav, "rules-key-02", map[string]any{"buddyId": buddy, "date": date, "start": "25:00", "tripDuration": "half_day"}, 422)
	e.request(trav, "rules-key-03", map[string]any{"buddyId": buddy, "date": date, "start": "06:00", "tripDuration": "half_day"}, 409) // before her hours
	_, notVerified := e.makeBuddy(testBuddy{name: "Not Yet", gender: "male", dob: "1990-01-01", languages: []string{"en"}, interests: []string{"food"}, rate: 20000}, "mon")
	e.request(trav, "rules-key-04", map[string]any{"buddyId": notVerified, "date": date, "start": "10:00", "tripDuration": "half_day"}, 422)
	e.must(403, "POST", "/v1/bookings", buddyTok, map[string]any{})

	// Decline, with a reason.
	a := req(trav, "rules-key-10", "08:00", "one_to_three_hours", 201)
	e.must(422, "POST", "/v1/bookings/"+a["id"].(string)+"/decline", buddyTok, map[string]string{"reason": "meh"})
	if d := e.must(200, "POST", "/v1/bookings/"+a["id"].(string)+"/decline", buddyTok, map[string]string{"reason": "busy"}); d["status"] != "declined" {
		t.Fatalf("decline = %v", d)
	}
	// Chat closes with the request.
	conv := a["conversationId"].(string)
	if got := problem(e.must(409, "POST", "/v1/conversations/"+conv+"/messages", trav, map[string]any{"body": "hello?"})); got != "conversation-closed" {
		t.Fatalf("got %s", got)
	}
	msgs := e.must(200, "GET", "/v1/conversations/"+conv+"/messages", trav, nil)["items"].([]any)
	if len(msgs) != 2 || msgs[0].(map[string]any)["senderId"] != nil { // two system lines
		t.Fatalf("messages = %v", msgs)
	}
	e.must(404, "GET", "/v1/conversations/"+conv+"/messages", trav2, nil)

	// A traveller can't double-book themselves, and has a cap on open requests.
	req(trav, "rules-key-20", "09:00", "one_to_three_hours", 201)
	if got := problem(req(trav, "rules-key-21", "10:00", "one_to_three_hours", 409)); got != "traveller-busy" {
		t.Fatalf("got %s", got)
	}
	// Four more on the same weekday in later weeks: five open in all.
	week := func(n int) string {
		d, _ := time.Parse("2006-01-02", date)
		return d.AddDate(0, 0, 7*n).Format("2006-01-02")
	}
	for n := 1; n <= 4; n++ {
		e.request(trav, fmt.Sprintf("rules-key-3%d", n), map[string]any{"buddyId": buddy, "date": week(n), "start": "09:00", "tripDuration": "one_to_three_hours"}, 201)
	}
	if got := problem(e.request(trav, "rules-key-40", map[string]any{"buddyId": buddy, "date": week(5), "start": "09:00", "tripDuration": "one_to_three_hours"}, 409)); got != "too-many-requests" {
		t.Fatalf("got %s", got)
	}

	// Cancelling: reasons differ by side.
	c := req(trav2, "rules-key-50", "17:00", "one_to_three_hours", 201)
	cid := c["id"].(string)
	e.must(422, "POST", "/v1/bookings/"+cid+"/cancel", trav2, map[string]string{"reason": "unavailable"}) // a buddy reason
	e.must(200, "POST", "/v1/bookings/"+cid+"/accept", buddyTok, nil)
	can := e.must(200, "POST", "/v1/bookings/"+cid+"/cancel", buddyTok, map[string]string{"reason": "emergency", "note": "Family emergency, sorry."})
	if can["status"] != "cancelled" || can["cancellation"].(map[string]any)["by"] != "buddy" {
		t.Fatalf("cancel = %v", can)
	}
	e.must(409, "POST", "/v1/bookings/"+cid+"/cancel", trav2, map[string]string{"reason": "change_of_plans"})

	// Unanswered requests expire after 12 hours (or at the start time).
	e.out.Engine.SetClock(func() time.Time { return time.Now().Add(13 * time.Hour) })
	n, err := e.out.Engine.ExpireRequests(t.Context())
	if err != nil || n != 5 {
		t.Fatalf("expired %d, err %v", n, err)
	}
	open := e.must(200, "GET", "/v1/travellers/me/bookings?status=past", trav, nil)["items"].([]any)
	expired := 0
	for _, o := range open {
		if o.(map[string]any)["status"] == "expired" {
			expired++
		}
	}
	if expired != 5 {
		t.Fatalf("expired = %d", expired)
	}
	var reqID string
	for _, o := range open {
		if o.(map[string]any)["status"] == "expired" {
			reqID = o.(map[string]any)["id"].(string)
		}
	}
	if got := problem(e.must(409, "POST", "/v1/bookings/"+reqID+"/accept", buddyTok, nil)); got != "invalid-transition" {
		t.Fatalf("got %s", got)
	}

	// Trips the buddy forgets to end are completed 12 h after their end.
	e.out.Engine.SetClock(time.Now)
	f := req(trav2, "rules-key-60", "08:00", "one_to_three_hours", 201)
	fid := f["id"].(string)
	e.must(200, "POST", "/v1/bookings/"+fid+"/accept", buddyTok, nil)
	e.out.Engine.SetClock(func() time.Time { return at(date, "08:05") })
	e.must(200, "POST", "/v1/bookings/"+fid+"/start", buddyTok, nil)
	e.out.Engine.SetClock(func() time.Time { return at(date, "23:30") })
	if n, err := e.out.Engine.AutoComplete(t.Context()); err != nil || n != 1 {
		t.Fatalf("auto-completed %d, %v", n, err)
	}
	if g := e.must(200, "GET", "/v1/bookings/"+fid, trav2, nil); g["status"] != "completed" {
		t.Fatalf("auto-complete = %v", g["status"])
	}

	// The dead push token was removed when the push service rejected it.
	deadline := time.Now().Add(5 * time.Second)
	for {
		var left int
		_ = e.pool.QueryRow(`SELECT count(*) FROM identity.devices WHERE fcm_token = 'dead-token-uninstalled'`).Scan(&left)
		if left == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("dead token kept")
		}
		e.out.Dispatcher.Kick()
		time.Sleep(50 * time.Millisecond)
	}
}

// TestDoubleBookingRace has two buddies' worth of requests accepted at the
// same moment: the database lets exactly one through.
func TestDoubleBookingRace(t *testing.T) {
	e, _, date, buddyTok, buddy, trav, trav2 := bookingWorld(t)
	a := e.request(trav, "race-key-0001", map[string]any{"buddyId": buddy, "date": date, "start": "10:00", "tripDuration": "half_day"}, 201)
	b := e.request(trav2, "race-key-0002", map[string]any{"buddyId": buddy, "date": date, "start": "11:00", "tripDuration": "half_day"}, 201)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, id := range []string{a["id"].(string), b["id"].(string)} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = e.status("POST", "/v1/bookings/"+id+"/accept", buddyTok)
		}()
	}
	wg.Wait()
	ok, refused := 0, 0
	for _, c := range codes {
		switch c {
		case 200:
			ok++
		case 409:
			refused++
		}
	}
	if ok != 1 || refused != 1 {
		t.Fatalf("accept results = %v, want one 200 and one 409", codes)
	}
	var held int
	_ = e.pool.QueryRow(`SELECT count(*) FROM booking.bookings WHERE buddy_id = $1 AND status IN ('accepted', 'confirmed')`, buddy).Scan(&held)
	if held != 1 {
		t.Fatalf("held = %d", held)
	}
}
