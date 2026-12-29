package notification

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFCM(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))

	var exchanges atomic.Int32
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		parts := strings.Split(r.Form.Get("assertion"), ".")
		sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, sum[:], sig) != nil {
			http.Error(w, "bad signature", 401)
			return
		}
		claims, _ := base64.RawURLEncoding.DecodeString(parts[1])
		if !strings.Contains(string(claims), "firebase.messaging") {
			http.Error(w, "bad scope", 401)
			return
		}
		exchanges.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "ya29.test", "expires_in": 3600})
	}))
	defer tokenSrv.Close()

	var sent []string
	sendSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ya29.test" || r.URL.Path != "/v1/projects/demo-proj/messages:send" {
			http.Error(w, "unauthorized", 401)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var m struct {
			Message struct {
				Token        string            `json:"token"`
				Notification map[string]string `json:"notification"`
				Data         map[string]string `json:"data"`
			} `json:"message"`
		}
		_ = json.Unmarshal(b, &m)
		if strings.HasPrefix(m.Message.Token, "dead") {
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":{"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}`))
			return
		}
		if m.Message.Notification != nil {
			http.Error(w, "android must get data only", 400)
			return
		}
		sent = append(sent, m.Message.Token+"|"+m.Message.Data["tb_title"]+"|"+m.Message.Data["bookingId"]+"|"+m.Message.Data["tb_channel"]+"|"+m.Message.Data["tb_actions"])
		_, _ = w.Write([]byte(`{"name":"projects/demo-proj/messages/1"}`))
	}))
	defer sendSrv.Close()

	creds, _ := json.Marshal(map[string]string{"project_id": "demo-proj", "client_email": "push@demo-proj.iam.gserviceaccount.com",
		"private_key": pemKey, "token_uri": tokenSrv.URL})
	f, err := NewFCM(string(creds))
	if err != nil {
		t.Fatal(err)
	}
	f.sendBase = sendSrv.URL
	msg := PushMessage{Title: "Trip accepted", Body: "Ravi accepted", Data: map[string]string{"bookingId": "b1"},
		Channel: "payments", Actions: []PushAction{{ID: "pay", Title: "Pay now", Link: "tb://bookings/b1"}}}
	dead, err := f.Send(context.Background(), []string{"alive-token-1", "dead-token-2"}, msg)
	if err != nil || len(dead) != 1 || dead[0] != "dead-token-2" {
		t.Fatalf("dead=%v err=%v", dead, err)
	}
	if _, err := f.Send(context.Background(), []string{"alive-token-3"}, msg); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || sent[0] != `alive-token-1|Trip accepted|b1|payments|[{"id":"pay","title":"Pay now","link":"tb://bookings/b1"}]` {
		t.Fatalf("sent = %v", sent)
	}
	if exchanges.Load() != 1 {
		t.Fatalf("token exchanged %d times, want 1 (cached)", exchanges.Load())
	}
	if d := fcmData(PushMessage{Title: "t", Channel: "nonsense"}); d["tb_channel"] != "bookings" {
		t.Fatalf("unknown channel kept: %v", d)
	}
	if _, err := NewFCM(`{"project_id":"x"}`); err == nil {
		t.Fatal("incomplete credentials accepted")
	}
}
