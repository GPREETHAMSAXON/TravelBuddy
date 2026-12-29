package notification

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMSG91(t *testing.T) {
	var got map[string]any
	var key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v5/flow" || r.Method != "POST" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		key = r.Header.Get("authkey")
		_ = json.NewDecoder(r.Body).Decode(&got)
		if got["template_id"] == "bad" {
			w.Write([]byte(`{"type":"error","message":"Template not approved"}`))
			return
		}
		w.Write([]byte(`{"type":"success","message":"3763646c3058373530393831"}`))
	}))
	defer srv.Close()
	m := MSG91{AuthKey: "k123", BaseURL: srv.URL}
	if err := m.SendTemplate(t.Context(), "tpl1", "+919876543210", map[string]string{"name": "Asha", "link": "https://x/t/abc"}); err != nil {
		t.Fatal(err)
	}
	r := got["recipients"].([]any)[0].(map[string]any)
	if key != "k123" || got["template_id"] != "tpl1" || r["mobiles"] != "919876543210" || r["name"] != "Asha" || r["link"] != "https://x/t/abc" {
		t.Fatalf("sent %v with key %q", got, key)
	}
	if err := m.SendTemplate(t.Context(), "bad", "+919876543210", nil); err == nil {
		t.Fatal("an error answer was taken as success")
	}
}

func TestMSG91OTP(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"type":"success","message":"ok"}`))
	}))
	defer srv.Close()
	m := MSG91OTP{MSG91: MSG91{AuthKey: "k", BaseURL: srv.URL}, TemplateID: "otp-tpl"}
	if err := m.SendSMS(t.Context(), "+919876543210", "482913 is your TravelBuddy code to sign in."); err != nil {
		t.Fatal(err)
	}
	r := got["recipients"].([]any)[0].(map[string]any)
	if got["template_id"] != "otp-tpl" || r["otp"] != "482913" {
		t.Fatalf("sent %v", got)
	}
	if err := m.SendSMS(t.Context(), "+919876543210", "no code here"); err == nil {
		t.Fatal("sent a message without a code")
	}
}
