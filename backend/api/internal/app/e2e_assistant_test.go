package app

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"travelbuddy/api/internal/assistant"
)

// fakeAI stands in for the Python service: a toy embedder, and a chat that
// streams whatever the test scripts.
type fakeAI struct {
	mu    sync.Mutex
	chats []map[string]any
	reply func(w io.Writer, req map[string]any)
	fail  bool
}

func toyVector(text string) []float32 {
	v := make([]float32, 512)
	for _, w := range strings.Fields(strings.ToLower(text)) {
		h := fnv.New32a()
		h.Write([]byte(strings.Trim(w, ".,:()")))
		v[h.Sum32()%512]++
	}
	var n float64
	for _, x := range v {
		n += float64(x * x)
	}
	n = math.Sqrt(n) + 1e-9
	for i := range v {
		v[i] = float32(float64(v[i]) / n)
	}
	return v
}

func (f *fakeAI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req map[string]any
	_ = json.NewDecoder(r.Body).Decode(&req)
	switch r.URL.Path {
	case "/v1/embed":
		texts, _ := req["texts"].([]any)
		vecs := [][]float32{}
		for _, t := range texts {
			vecs = append(vecs, toyVector(t.(string)))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "toy-512", "dims": 512, "vectors": vecs})
	case "/v1/chat":
		f.mu.Lock()
		f.chats = append(f.chats, req)
		fail, reply := f.fail, f.reply
		f.mu.Unlock()
		if fail {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		reply(w, req)
	default:
		http.NotFound(w, r)
	}
}

func sseEvent(w io.Writer, name string, data any) {
	b, _ := json.Marshal(data)
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

type streamed struct {
	status int
	events []struct {
		name string
		data map[string]any
	}
	body map[string]any // for non-stream answers
}

func (s streamed) text() string {
	var b strings.Builder
	for _, e := range s.events {
		if e.name == "delta" {
			b.WriteString(e.data["text"].(string))
		}
	}
	return b.String()
}

func (s streamed) last() string { return s.events[len(s.events)-1].name }

func (s streamed) find(name string) map[string]any {
	for _, e := range s.events {
		if e.name == name {
			return e.data
		}
	}
	return nil
}

func (e *env) chat(token, session string, body any) streamed {
	e.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", e.srv.URL+"/v1/assistant/sessions/"+session+"/messages", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	out := streamed{status: res.StatusCode}
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		_ = json.NewDecoder(res.Body).Decode(&out.body)
		return out
	}
	sc := bufio.NewScanner(res.Body)
	var name string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			name = line[7:]
		case strings.HasPrefix(line, "data: "):
			var d map[string]any
			_ = json.Unmarshal([]byte(line[6:]), &d)
			out.events = append(out.events, struct {
				name string
				data map[string]any
			}{name, d})
		}
	}
	return out
}

func (e *env) tool(user, name string, args any) map[string]any {
	e.t.Helper()
	raw, _ := json.Marshal(args)
	out, err := e.out.Tools.Call(e.t.Context(), user, name, raw)
	var te *assistant.ToolError
	if errors.As(err, &te) { // the model sees these as {"error": ...}
		return map[string]any{"error": te.Message}
	}
	if err != nil {
		e.t.Fatalf("%s: %v", name, err)
	}
	b, _ := json.Marshal(out)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func TestAssistant(t *testing.T) {
	ai := &fakeAI{}
	aiSrv := httptest.NewServer(ai)
	defer aiSrv.Close()
	e := setupWith(t, map[string]string{"PAYMENTS_ENABLED": "false", "AI_SERVICE_URL": aiSrv.URL,
		"AI_INTERNAL_TOKEN": "internal-token-for-tests-0123456789", "ASSISTANT_PER_MINUTE": "3"})
	e.discoveryFixture()
	if _, err := e.pool.Exec(`
		INSERT INTO assistant.fare_rates (city_id, vehicle, label, base_paise, base_km, per_km_paise, min_paise, night_percent, seats)
		SELECT id, 'auto', 'Auto', 3000, 1.5, 1500, 3000, 50, 3 FROM catalog.cities WHERE slug = 'testville'
		ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	admin := e.admin("ai-admin@example.com")
	beach := e.createPlace(admin, map[string]any{"slug": "sunny-beach", "name": "Sunny Beach", "category": "beach",
		"tagline": "Golden sand", "shortDescription": "A calm beach with street food stalls in the evening.",
		"location": map[string]float64{"lat": 15.05, "lng": 80.05}, "isPublished": true, "priceFrom": map[string]any{"amountMinor": 19900, "currency": "INR"}})
	fort := e.createPlace(admin, map[string]any{"slug": "old-fort", "name": "Old Fort", "category": "heritage",
		"tagline": "Stone walls", "shortDescription": "Seventeenth-century fort with a museum.",
		"location": map[string]float64{"lat": 15.0, "lng": 80.0}, "isPublished": true})
	trav := e.signUp("ai-trav@example.com", "traveller")
	me := e.must(200, "GET", "/v1/me", trav, nil)
	travID := me["id"].(string)

	// --- tools (what the AI service calls) -------------------------------------------
	places := e.tool(travID, "search_places", map[string]any{"city": "testville", "category": "beach"})["places"].([]any)
	if len(places) != 1 || places[0].(map[string]any)["name"] != "Sunny Beach" ||
		places[0].(map[string]any)["priceFrom"].(map[string]any)["amountMinor"].(float64) != 19900 {
		t.Fatalf("search_places = %v", places)
	}
	fare := e.tool(travID, "estimate_fare", map[string]any{"city": "testville", "from": map[string]any{"placeId": fort}, "to": map[string]any{"name": "Sunny Beach"}})
	opt := fare["options"].([]any)[0].(map[string]any)
	if fare["to"] != "Sunny Beach" || fare["distanceKm"].(float64) < 9 || opt["label"] != "Auto" ||
		int(opt["low"].(map[string]any)["amountMinor"].(float64))%1000 != 0 {
		t.Fatalf("estimate_fare = %v", fare)
	}
	if bad := e.tool(travID, "estimate_fare", map[string]any{"city": "testville", "to": map[string]any{"name": "Atlantis"}}); bad["error"] == nil {
		t.Fatalf("unknown place gave %v", bad)
	}
	plan := e.tool(travID, "plan_day", map[string]any{"city": "testville", "hours": 6, "interests": []string{"heritage"}})
	if stops := plan["stops"].([]any); len(stops) != 2 || stops[0].(map[string]any)["place"].(map[string]any)["name"] != "Old Fort" {
		t.Fatalf("plan_day = %v", plan)
	}
	if w := e.tool(travID, "add_to_wishlist", map[string]any{"placeId": beach}); w["saved"] != true || w["name"] != "Sunny Beach" {
		t.Fatalf("wishlist = %v", w)
	}
	if wl := e.must(200, "GET", "/v1/wishlist", trav, nil)["items"].([]any); len(wl) != 1 {
		t.Fatalf("wishlist after the tool = %v", wl)
	}
	if bad := e.tool(travID, "no_such_tool", nil); bad["error"] == nil {
		t.Fatal("unknown tool accepted")
	}
	// Retrieval, after the indexer embeds the catalog.
	st, err := e.out.Indexer.Run(t.Context())
	if err != nil || st.Model != "toy-512" || st.Embedded < 2 {
		t.Fatalf("index: %+v, %v", st, err)
	}
	if st2, _ := e.out.Indexer.Run(t.Context()); st2.Embedded != 0 {
		t.Fatalf("unchanged documents re-embedded: %+v", st2)
	}
	hits := e.tool(travID, "search_knowledge", map[string]any{"city": "testville", "model": "toy-512",
		"embedding": toyVector("street food stalls beach")})["passages"].([]any)
	if len(hits) == 0 || hits[0].(map[string]any)["title"] != "Sunny Beach" {
		t.Fatalf("knowledge = %v", hits)
	}
	// The internal endpoint wants the shared token.
	internal := httptest.NewServer(e.out.Internal)
	defer internal.Close()
	post := func(token string) int {
		req, _ := http.NewRequest("POST", internal.URL+"/internal/v1/tools/search_places", strings.NewReader(`{"city":"testville"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Assistant-User", travID)
		if token != "" {
			req.Header.Set("X-Internal-Token", token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if post("") != 401 || post("wrong") != 401 || post("internal-token-for-tests-0123456789") != 200 {
		t.Fatal("internal tools are not protected by the token")
	}

	// --- conversation through the API -------------------------------------------------
	qa := e.must(200, "GET", "/v1/assistant/quick-actions?city=testville", trav, nil)["items"].([]any)
	if len(qa) != 6 || qa[0].(map[string]any)["label"] != "Best beaches" || !strings.Contains(qa[0].(map[string]any)["prompt"].(string), "Testville") {
		t.Fatalf("quick actions = %v", qa)
	}
	s := e.must(201, "POST", "/v1/assistant/sessions", trav, map[string]string{"city": "testville", "area": "Old Town"})
	sid := s["id"].(string)
	ai.reply = func(w io.Writer, req map[string]any) {
		sseEvent(w, "status", map[string]string{"tool": "search_places", "text": "Looking through places…"})
		sseEvent(w, "card", map[string]any{"type": "place", "id": beach, "name": "Sunny Beach"})
		sseEvent(w, "delta", map[string]string{"text": "Try **Sunny Beach**, "})
		sseEvent(w, "delta", map[string]string{"text": "from ₹199."})
		sseEvent(w, "done", map[string]any{"model": "toy", "inputTokens": 1200, "outputTokens": 80, "costMicros": 1600,
			"toolCalls": []map[string]any{{"name": "search_places", "ok": true, "ms": 12}}, "blocked": false})
	}
	r := e.chat(trav, sid, map[string]string{"quickAction": "best_beaches"})
	if r.status != 200 || r.text() != "Try **Sunny Beach**, from ₹199." || r.last() != "done" || r.find("card")["name"] != "Sunny Beach" {
		t.Fatalf("stream = %+v", r)
	}
	sent := ai.chats[0]
	if sent["message"] != "What are the best beaches in Testville?" || sent["area"] != "Old Town" ||
		sent["city"].(map[string]any)["slug"] != "testville" || sent["userId"] != travID {
		t.Fatalf("AI got %v", sent)
	}
	replyID := r.find("done")["messageId"].(string)

	// Second turn carries the history.
	ai.reply = func(w io.Writer, req map[string]any) {
		sseEvent(w, "delta", map[string]string{"text": "Old Fort is a short ride away."})
		sseEvent(w, "done", map[string]any{"model": "toy", "costMicros": 900})
	}
	e.chat(trav, sid, map[string]string{"text": "and history?"})
	if h := ai.chats[1]["history"].([]any); len(h) != 2 || h[1].(map[string]any)["content"] != "Try **Sunny Beach**, from ₹199." {
		t.Fatalf("history = %v", h)
	}
	got := e.must(200, "GET", "/v1/assistant/sessions/"+sid, trav, nil)
	msgs := got["messages"].([]any)
	if len(msgs) != 4 || got["title"] != "What are the best beaches in Testville?" ||
		msgs[0].(map[string]any)["quickAction"] != "best_beaches" || len(msgs[1].(map[string]any)["cards"].([]any)) != 1 {
		t.Fatalf("session = %v", got)
	}
	var cost, tokens int64
	_ = e.pool.QueryRow(`SELECT cost_micros, input_tokens FROM assistant.messages WHERE id = $1`, replyID).Scan(&cost, &tokens)
	if cost != 1600 || tokens != 1200 {
		t.Fatalf("stored cost %d, tokens %d", cost, tokens)
	}

	// Feedback.
	e.must(204, "PUT", "/v1/assistant/messages/"+replyID+"/feedback", trav, map[string]string{"rating": "down", "reason": "wrong", "comment": "closed today"})
	e.must(204, "PUT", "/v1/assistant/messages/"+replyID+"/feedback", trav, map[string]string{"rating": "up"})
	e.must(422, "PUT", "/v1/assistant/messages/"+replyID+"/feedback", trav, map[string]string{"rating": "meh"})
	e.must(404, "PUT", "/v1/assistant/messages/"+msgs[0].(map[string]any)["id"].(string)+"/feedback", trav, map[string]string{"rating": "up"})
	other := e.signUp("ai-other@example.com", "traveller")
	e.must(404, "PUT", "/v1/assistant/messages/"+replyID+"/feedback", other, map[string]string{"rating": "up"})
	e.must(404, "GET", "/v1/assistant/sessions/"+sid, other, nil)
	if fb := e.must(200, "GET", "/v1/assistant/sessions/"+sid, trav, nil)["messages"].([]any)[1].(map[string]any)["feedback"]; fb != "up" {
		t.Fatalf("feedback = %v", fb)
	}

	// The AI service is down: a clear error event, and a failed message kept.
	ai.fail = true
	if r := e.chat(trav, sid, map[string]string{"text": "hello?"}); r.find("error")["code"] != "assistant-unavailable" || r.find("done")["status"] != "failed" {
		t.Fatalf("down = %+v", r)
	}
	ai.fail = false

	// Limits: three a minute here.
	if r := e.chat(trav, sid, map[string]string{"text": "one more"}); r.status != 429 || r.body["type"] != "https://api.travelbuddy.app/problems/rate-limited" {
		t.Fatalf("fourth message in a minute: %d %v", r.status, r.body)
	}
	if r := e.chat(trav, sid, map[string]string{"text": strings.Repeat("x", 1001)}); r.status != 422 {
		t.Fatalf("long message: %d", r.status)
	}
	if _, err := e.pool.Exec(`UPDATE assistant.messages SET created_at = created_at - interval '2 minutes'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(`UPDATE assistant.usage_daily SET cost_micros = 50000000`); err != nil {
		t.Fatal(err)
	}
	if r := e.chat(trav, sid, map[string]string{"text": "still there?"}); r.status != 429 || r.body["type"] != "https://api.travelbuddy.app/problems/daily-limit" {
		t.Fatalf("over the daily cost: %d %v", r.status, r.body)
	}
	o := e.must(201, "POST", "/v1/assistant/sessions", other, map[string]string{"city": "testville"})
	if r := e.chat(other, o["id"].(string), map[string]string{"text": "hi"}); r.status != 503 {
		t.Fatalf("over the global budget: %d %v", r.status, r.body)
	}

	stats := e.must(200, "GET", "/v1/admin/assistant/stats?days=2", admin, nil)["items"].([]any)
	today := stats[0].(map[string]any)
	if today["thumbsUp"].(float64) != 1 || today["failedReplies"].(float64) != 1 || today["messages"].(float64) < 3 {
		t.Fatalf("stats = %v", today)
	}
	e.must(204, "DELETE", "/v1/assistant/sessions/"+sid, trav, nil)
	e.must(404, "GET", "/v1/assistant/sessions/"+sid, trav, nil)
	_ = time.Now
}
