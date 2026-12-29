package payment

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSignatures(t *testing.T) {
	r := NewRazorpay("rzp_test_k", "secret_k", "whsec")
	// Expected values computed independently with Python's hmac module.
	if !r.CheckoutSignatureValid("order_ABC", "pay_XYZ", "4d3441b233f568cebb296c24387c6da790de2f1ee4bd4e03d04614be620d2943") {
		t.Fatal("valid checkout signature rejected")
	}
	if r.CheckoutSignatureValid("order_ABC", "pay_OTHER", "4d3441b233f568cebb296c24387c6da790de2f1ee4bd4e03d04614be620d2943") {
		t.Fatal("signature for another payment accepted")
	}
	body := []byte(`{"event":"payment.captured"}`)
	if !r.WebhookSignatureValid(body, "4673dd707ef4c41b987cb7fefe1583142dc702388c93145b7814b9ad3d3c183e") {
		t.Fatal("valid webhook signature rejected")
	}
	if r.WebhookSignatureValid([]byte(`{"event":"payment.captured" }`), "4673dd707ef4c41b987cb7fefe1583142dc702388c93145b7814b9ad3d3c183e") {
		t.Fatal("re-serialised body accepted")
	}
	if NewRazorpay("k", "s", "").WebhookSignatureValid(body, hmacHex(nil, body)) {
		t.Fatal("empty webhook secret must reject everything")
	}
}

type seen struct {
	method, path, body, idem string
}

func mockRazorpay(t *testing.T) (*Razorpay, *[]seen) {
	var calls []seen
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "rzp_test_k" || pass != "secret_k" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":{"code":"BAD_REQUEST_ERROR","description":"The api key provided is invalid"}}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, seen{r.Method, r.URL.Path, string(b), r.Header.Get("Idempotency-Key")})
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/orders":
			_, _ = w.Write([]byte(`{"id":"order_1","entity":"order","amount":140000,"status":"created"}`))
		case r.Method == "GET" && r.URL.Path == "/v1/payments/pay_1":
			_, _ = w.Write([]byte(`{"id":"pay_1","order_id":"order_1","amount":140000,"currency":"INR","status":"captured","method":"upi","fee":3304,"tax":504,"amount_refunded":0}`))
		case r.Method == "POST" && r.URL.Path == "/v1/payments/pay_1/transfers":
			_, _ = w.Write([]byte(`{"entity":"collection","count":1,"items":[{"id":"trf_1","recipient":"acc_1","amount":119000,"on_hold":true,"notes":{"bookingId":"b1"}}]}`))
		case r.Method == "GET" && r.URL.Path == "/v1/payments/pay_1/transfers":
			_, _ = w.Write([]byte(`{"entity":"collection","count":1,"items":[{"id":"trf_1","recipient":"acc_1","amount":119000,"on_hold":true,"notes":{"bookingId":"b1"}}]}`))
		case r.Method == "GET" && r.URL.Path == "/v1/transfers/trf_2":
			_, _ = w.Write([]byte(`{"id":"trf_2","amount":100,"on_hold":false,"settlement_status":"settled","notes":[]}`))
		case r.Method == "PATCH" && r.URL.Path == "/v1/transfers/trf_1":
			_, _ = w.Write([]byte(`{"id":"trf_1","on_hold":false}`))
		case r.Method == "POST" && r.URL.Path == "/v1/transfers/trf_1/reversals":
			_, _ = w.Write([]byte(`{"id":"rvrsl_1","amount":59500}`))
		case r.Method == "POST" && r.URL.Path == "/v1/payments/pay_1/refund":
			_, _ = w.Write([]byte(`{"id":"rfnd_1","entity":"refund","amount":70000,"status":"processed","receipt":"r-1"}`))
		case r.Method == "POST" && r.URL.Path == "/v2/accounts":
			_, _ = w.Write([]byte(`{"id":"acc_1","entity":"linked_account","status":"created"}`))
		case r.Method == "POST" && r.URL.Path == "/v1/payments/pay_bad/refund":
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"code":"BAD_REQUEST_ERROR","description":"The refund amount provided is greater than amount captured"}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	r := NewRazorpay("rzp_test_k", "secret_k", "whsec")
	r.base = srv.URL
	return r, &calls
}

func TestRazorpayClient(t *testing.T) {
	r, calls := mockRazorpay(t)
	ctx := context.Background()
	if id, err := r.CreateOrder(ctx, 140000, "TB-ABC123", map[string]string{"bookingId": "b1"}); err != nil || id != "order_1" {
		t.Fatal(id, err)
	}
	p, err := r.FetchPayment(ctx, "pay_1")
	if err != nil || p.Status != "captured" || p.Fee != 3304 || p.OrderID != "order_1" {
		t.Fatal(p, err)
	}
	if id, err := r.CreateTransfer(ctx, "pay_1", "acc_1", 119000, map[string]string{"bookingId": "b1"}); err != nil || id != "trf_1" {
		t.Fatal(id, err)
	}
	ts, err := r.PaymentTransfers(ctx, "pay_1")
	if err != nil || ts[0].Notes["bookingId"] != "b1" {
		t.Fatal(ts, err)
	}
	if tr, err := r.FetchTransfer(ctx, "trf_2"); err != nil || tr.SettlementStatus != "settled" {
		t.Fatal(tr, err) // notes as [] must not break decoding
	}
	if err := r.ReleaseTransfer(ctx, "trf_1"); err != nil {
		t.Fatal(err)
	}
	if err := r.ReverseTransfer(ctx, "trf_1", 59500); err != nil {
		t.Fatal(err)
	}
	if rf, err := r.Refund(ctx, "pay_1", 70000, "r-1"); err != nil || rf.ID != "rfnd_1" {
		t.Fatal(rf, err)
	}
	if id, _, err := r.CreateLinkedAccount(ctx, LinkedAccount{ReferenceID: "u1", BeneficiaryName: "Ravi Kumar", AccountNumber: "1234567890", IFSC: "HDFC0000123"}); err != nil || id != "acc_1" {
		t.Fatal(id, err)
	}
	var pe *ProviderError
	if _, err := r.Refund(ctx, "pay_bad", 1, "x"); !errors.As(err, &pe) || pe.Status != 400 || !strings.Contains(pe.Description, "greater") {
		t.Fatalf("error = %v", err)
	}

	// What was sent.
	byPath := map[string]map[string]any{}
	for _, c := range *calls {
		var m map[string]any
		_ = json.Unmarshal([]byte(c.body), &m)
		byPath[c.method+" "+c.path] = m
	}
	if o := byPath["POST /v1/orders"]; o["amount"].(float64) != 140000 || o["currency"] != "INR" || o["receipt"] != "TB-ABC123" {
		t.Fatalf("order body = %v", o)
	}
	tr := byPath["POST /v1/payments/pay_1/transfers"]["transfers"].([]any)[0].(map[string]any)
	if tr["account"] != "acc_1" || tr["on_hold"] != true || tr["amount"].(float64) != 119000 {
		t.Fatalf("transfer body = %v", tr)
	}
	if b := byPath["PATCH /v1/transfers/trf_1"]; b["on_hold"] != false {
		t.Fatalf("release body = %v", b)
	}
	acct := byPath["POST /v2/accounts"]
	sa := acct["settlement_accounts"].([]any)[0].(map[string]any)
	if acct["type"] != "route" || acct["business_type"] != "individual" || acct["tnc_accepted"] != true ||
		sa["method"] != "bank_account" || sa["bank_account"].(map[string]any)["code"] != "HDFC0000123" {
		t.Fatalf("account body = %v", acct)
	}
	for _, c := range *calls {
		if c.path == "/v2/accounts" && !strings.HasPrefix(c.idem, "la-u1-") {
			t.Fatalf("linked account call without an idempotency key: %q", c.idem)
		}
	}
	// Wrong keys surface as an error, not a panic.
	bad := NewRazorpay("wrong", "keys", "")
	bad.base = r.base
	if _, err := bad.CreateOrder(ctx, 100, "x", nil); !errors.As(err, &pe) || pe.Status != 401 {
		t.Fatalf("bad keys: %v", err)
	}
}
