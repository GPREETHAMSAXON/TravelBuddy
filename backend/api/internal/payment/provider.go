package payment

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Provider is the payment gateway (Razorpay, or Fake locally).
type Provider interface {
	KeyID() string
	CreateOrder(ctx context.Context, amount int64, receipt string, notes map[string]string) (string, error)
	FetchPayment(ctx context.Context, paymentID string) (GatewayPayment, error)
	CapturePayment(ctx context.Context, paymentID string, amount int64) error
	// CreateTransfer sends part of a payment to a linked account, on hold.
	CreateTransfer(ctx context.Context, paymentID, account string, amount int64, notes map[string]string) (string, error)
	PaymentTransfers(ctx context.Context, paymentID string) ([]GatewayTransfer, error)
	FetchTransfer(ctx context.Context, transferID string) (GatewayTransfer, error)
	ReleaseTransfer(ctx context.Context, transferID string) error
	ReverseTransfer(ctx context.Context, transferID string, amount int64) error
	Refund(ctx context.Context, paymentID string, amount int64, receipt string) (GatewayRefund, error)
	PaymentRefunds(ctx context.Context, paymentID string) ([]GatewayRefund, error)
	CreateLinkedAccount(ctx context.Context, a LinkedAccount) (id, status string, err error)
	// CheckoutSignatureValid checks the signature Checkout returns to the app.
	CheckoutSignatureValid(orderID, paymentID, signature string) bool
	// WebhookSignatureValid checks X-Razorpay-Signature over the raw body.
	WebhookSignatureValid(body []byte, signature string) bool
}

// GatewayPayment is a payment as the gateway reports it.
type GatewayPayment struct {
	ID             string `json:"id"`
	OrderID        string `json:"order_id"`
	Amount         int64  `json:"amount"`
	Currency       string `json:"currency"`
	Status         string `json:"status"` // created | authorized | captured | refunded | failed
	Method         string `json:"method"`
	Fee            int64  `json:"fee"` // includes tax
	Tax            int64  `json:"tax"`
	AmountRefunded int64  `json:"amount_refunded"`
	CreatedAt      int64  `json:"created_at"`

	ErrorDescription string `json:"error_description"` // why a failed payment failed
}

// GatewayTransfer is a Route transfer.
type GatewayTransfer struct {
	ID               string            `json:"id"`
	Recipient        string            `json:"recipient"`
	Amount           int64             `json:"amount"`
	AmountReversed   int64             `json:"amount_reversed"`
	OnHold           bool              `json:"on_hold"`
	SettlementStatus string            `json:"settlement_status"` // e.g. on_hold, pending, settled
	Notes            map[string]string `json:"-"`
}

// GatewayRefund is a refund.
type GatewayRefund struct {
	ID      string `json:"id"`
	Amount  int64  `json:"amount"`
	Status  string `json:"status"` // pending | processed | failed
	Receipt string `json:"receipt"`
}

// LinkedAccount is a buddy's Route account with a bank settlement account.
type LinkedAccount struct {
	ReferenceID     string // our user ID
	Email, Phone    string
	BeneficiaryName string
	AccountNumber   string
	IFSC            string
}

// ProviderError is an error answer from the gateway.
type ProviderError struct {
	Status      int
	Code        string
	Description string
}

func (e *ProviderError) Error() string {
	return fmt.Sprintf("razorpay %d %s: %s", e.Status, e.Code, e.Description)
}

func hmacHex(key, msg []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write(msg)
	return hex.EncodeToString(m.Sum(nil))
}

func equalHex(a, b string) bool { return hmac.Equal([]byte(a), []byte(b)) }

// --- Razorpay ----------------------------------------------------------------------

// Razorpay talks to api.razorpay.com.
type Razorpay struct {
	keyID, keySecret, webhookSecret string
	base                            string
	client                          *http.Client
}

// NewRazorpay returns a client for the given keys (test or live).
func NewRazorpay(keyID, keySecret, webhookSecret string) *Razorpay {
	return &Razorpay{keyID: keyID, keySecret: keySecret, webhookSecret: webhookSecret,
		base: "https://api.razorpay.com", client: &http.Client{Timeout: 20 * time.Second}}
}

// KeyID implements Provider (the public key the app's Checkout uses).
func (r *Razorpay) KeyID() string { return r.keyID }

// CheckoutSignatureValid implements Provider.
func (r *Razorpay) CheckoutSignatureValid(orderID, paymentID, sig string) bool {
	return equalHex(hmacHex([]byte(r.keySecret), []byte(orderID+"|"+paymentID)), sig)
}

// WebhookSignatureValid implements Provider.
func (r *Razorpay) WebhookSignatureValid(body []byte, sig string) bool {
	return r.webhookSecret != "" && equalHex(hmacHex([]byte(r.webhookSecret), body), sig)
}

func (r *Razorpay) call(ctx context.Context, method, path string, body any, idemKey string, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, r.base+path, rd)
	if err != nil {
		return err
	}
	req.SetBasicAuth(r.keyID, r.keySecret)
	req.Header.Set("Content-Type", "application/json")
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	res, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 300 {
		var e struct {
			Error struct {
				Code        string `json:"code"`
				Description string `json:"description"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		return &ProviderError{Status: res.StatusCode, Code: e.Error.Code, Description: e.Error.Description}
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// CreateOrder implements Provider.
func (r *Razorpay) CreateOrder(ctx context.Context, amount int64, receipt string, notes map[string]string) (string, error) {
	var o struct {
		ID string `json:"id"`
	}
	err := r.call(ctx, http.MethodPost, "/v1/orders", map[string]any{
		"amount": amount, "currency": "INR", "receipt": receipt, "notes": notes,
	}, "", &o)
	return o.ID, err
}

// FetchPayment implements Provider.
func (r *Razorpay) FetchPayment(ctx context.Context, id string) (GatewayPayment, error) {
	var p GatewayPayment
	err := r.call(ctx, http.MethodGet, "/v1/payments/"+url.PathEscape(id), nil, "", &p)
	return p, err
}

// CapturePayment implements Provider (for accounts without auto-capture).
func (r *Razorpay) CapturePayment(ctx context.Context, id string, amount int64) error {
	return r.call(ctx, http.MethodPost, "/v1/payments/"+url.PathEscape(id)+"/capture",
		map[string]any{"amount": amount, "currency": "INR"}, "", nil)
}

type rawTransfer struct {
	GatewayTransfer
	RawNotes json.RawMessage `json:"notes"`
}

func (t rawTransfer) out() GatewayTransfer {
	g := t.GatewayTransfer
	g.Notes = map[string]string{}
	_ = json.Unmarshal(t.RawNotes, &g.Notes) // [] when empty
	return g
}

// CreateTransfer implements Provider.
func (r *Razorpay) CreateTransfer(ctx context.Context, paymentID, account string, amount int64, notes map[string]string) (string, error) {
	var res struct {
		Items []rawTransfer `json:"items"`
	}
	err := r.call(ctx, http.MethodPost, "/v1/payments/"+url.PathEscape(paymentID)+"/transfers", map[string]any{
		"transfers": []map[string]any{{"account": account, "amount": amount, "currency": "INR", "notes": notes, "on_hold": true}},
	}, "", &res)
	if err != nil {
		return "", err
	}
	if len(res.Items) == 0 {
		return "", errors.New("razorpay: transfer response had no items")
	}
	return res.Items[0].ID, nil
}

// PaymentTransfers implements Provider.
func (r *Razorpay) PaymentTransfers(ctx context.Context, paymentID string) ([]GatewayTransfer, error) {
	var res struct {
		Items []rawTransfer `json:"items"`
	}
	if err := r.call(ctx, http.MethodGet, "/v1/payments/"+url.PathEscape(paymentID)+"/transfers", nil, "", &res); err != nil {
		return nil, err
	}
	out := make([]GatewayTransfer, len(res.Items))
	for i, t := range res.Items {
		out[i] = t.out()
	}
	return out, nil
}

// FetchTransfer implements Provider.
func (r *Razorpay) FetchTransfer(ctx context.Context, id string) (GatewayTransfer, error) {
	var t rawTransfer
	err := r.call(ctx, http.MethodGet, "/v1/transfers/"+url.PathEscape(id), nil, "", &t)
	return t.out(), err
}

// ReleaseTransfer implements Provider: lift the settlement hold.
func (r *Razorpay) ReleaseTransfer(ctx context.Context, id string) error {
	return r.call(ctx, http.MethodPatch, "/v1/transfers/"+url.PathEscape(id), map[string]any{"on_hold": false}, "", nil)
}

// ReverseTransfer implements Provider: take money back from the linked account.
func (r *Razorpay) ReverseTransfer(ctx context.Context, id string, amount int64) error {
	return r.call(ctx, http.MethodPost, "/v1/transfers/"+url.PathEscape(id)+"/reversals", map[string]any{"amount": amount}, "", nil)
}

// Refund implements Provider. The receipt (our refund ID) lets a retry find
// a refund that was made before a crash.
func (r *Razorpay) Refund(ctx context.Context, paymentID string, amount int64, receipt string) (GatewayRefund, error) {
	var g GatewayRefund
	err := r.call(ctx, http.MethodPost, "/v1/payments/"+url.PathEscape(paymentID)+"/refund", map[string]any{
		"amount": amount, "speed": "normal", "receipt": receipt, "notes": map[string]string{"refundId": receipt},
	}, "", &g)
	return g, err
}

// PaymentRefunds implements Provider.
func (r *Razorpay) PaymentRefunds(ctx context.Context, paymentID string) ([]GatewayRefund, error) {
	var res struct {
		Items []GatewayRefund `json:"items"`
	}
	err := r.call(ctx, http.MethodGet, "/v1/payments/"+url.PathEscape(paymentID)+"/refunds", nil, "", &res)
	return res.Items, err
}

// CreateLinkedAccount implements Provider with the composite API: account,
// Route product and bank settlement account in one atomic call.
func (r *Razorpay) CreateLinkedAccount(ctx context.Context, a LinkedAccount) (string, string, error) {
	body := map[string]any{
		"type": "route", "tnc_accepted": true, "reference_id": a.ReferenceID,
		"legal_business_name": a.BeneficiaryName, "business_type": "individual",
		"settlement_accounts": []map[string]any{{
			"method": "bank_account",
			"bank_account": map[string]any{
				"account_number": a.AccountNumber, "beneficiary_name": a.BeneficiaryName,
				"code_type": "ifsc", "code": a.IFSC, "currency": "INR", "is_default": true,
			},
		}},
	}
	if a.Email != "" {
		body["email"] = a.Email
	}
	if a.Phone != "" {
		body["phone"] = a.Phone
	}
	var res struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	// The same details give the same key, so a retry returns the first
	// result; corrected details (a typo fixed) get a new key.
	key := "la-" + a.ReferenceID + "-" + hmacHex([]byte("idem"), []byte(a.AccountNumber+"|"+a.IFSC+"|"+a.BeneficiaryName))[:16]
	err := r.call(ctx, http.MethodPost, "/v2/accounts", body, key, &res)
	return res.ID, res.Status, err
}
