package payment

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// Fake is an in-process stand-in for Razorpay, for local development and
// tests. It keeps the same rules that matter here: amounts, holds,
// reversals and refunds are checked, and it signs checkout results and
// webhooks the way Razorpay does.
type Fake struct {
	keySecret, webhookSecret string

	mu        sync.Mutex
	orders    map[string]int64 // order -> amount
	payments  map[string]*GatewayPayment
	transfers map[string]*fakeTransfer
	refunds   map[string][]GatewayRefund
	accounts  map[string]string // reference -> account
	FeePaise  func(amount int64) int64
	FailNext  map[string]error // method name -> error to return once (tests)
}

type fakeTransfer struct {
	GatewayTransfer
	payment string
}

// NewFake returns a fake gateway.
func NewFake(keySecret, webhookSecret string) *Fake {
	return &Fake{keySecret: keySecret, webhookSecret: webhookSecret,
		orders: map[string]int64{}, payments: map[string]*GatewayPayment{}, transfers: map[string]*fakeTransfer{},
		refunds: map[string][]GatewayRefund{}, accounts: map[string]string{}, FailNext: map[string]error{},
		FeePaise: func(a int64) int64 { return a * 236 / 10000 }, // 2% + 18% GST
	}
}

func fakeID(prefix string) string {
	var b [7]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func (f *Fake) fail(name string) error {
	if err, ok := f.FailNext[name]; ok {
		delete(f.FailNext, name)
		return err
	}
	return nil
}

// KeyID implements Provider.
func (f *Fake) KeyID() string { return "rzp_test_fake" }

// CheckoutSignatureValid implements Provider.
func (f *Fake) CheckoutSignatureValid(orderID, paymentID, sig string) bool {
	return equalHex(hmacHex([]byte(f.keySecret), []byte(orderID+"|"+paymentID)), sig)
}

// WebhookSignatureValid implements Provider.
func (f *Fake) WebhookSignatureValid(body []byte, sig string) bool {
	return equalHex(hmacHex([]byte(f.webhookSecret), body), sig)
}

// CreateOrder implements Provider.
func (f *Fake) CreateOrder(_ context.Context, amount int64, _ string, _ map[string]string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail("CreateOrder"); err != nil {
		return "", err
	}
	id := fakeID("order")
	f.orders[id] = amount
	return id, nil
}

// Checkout is what Razorpay Checkout hands the app after a payment.
type Checkout struct {
	OrderID   string `json:"razorpay_order_id"`
	PaymentID string `json:"razorpay_payment_id"`
	Signature string `json:"razorpay_signature"`
}

// Webhook is a signed delivery.
type Webhook struct {
	EventID   string
	Body      []byte
	Signature string
}

// Pay simulates a customer paying an order in Checkout: a captured
// payment, the checkout result and the payment.captured webhook.
func (f *Fake) Pay(orderID, method string) (Checkout, Webhook, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	amount, ok := f.orders[orderID]
	if !ok {
		return Checkout{}, Webhook{}, fmt.Errorf("fake: no order %s", orderID)
	}
	p := &GatewayPayment{ID: fakeID("pay"), OrderID: orderID, Amount: amount, Currency: "INR", Status: "captured",
		Method: method, Fee: f.FeePaise(amount), CreatedAt: time.Now().Unix()}
	p.Tax = p.Fee * 18 / 118
	f.payments[p.ID] = p
	c := Checkout{OrderID: orderID, PaymentID: p.ID, Signature: hmacHex([]byte(f.keySecret), []byte(orderID+"|"+p.ID))}
	return c, f.webhook("payment.captured", map[string]any{"payment": map[string]any{"entity": p}}), nil
}

func (f *Fake) webhook(event string, payload map[string]any) Webhook {
	body, _ := json.Marshal(map[string]any{"entity": "event", "event": event, "payload": payload, "created_at": time.Now().Unix()})
	return Webhook{EventID: fakeID("evt"), Body: body, Signature: hmacHex([]byte(f.webhookSecret), body)}
}

// FetchPayment implements Provider.
func (f *Fake) FetchPayment(_ context.Context, id string) (GatewayPayment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.payments[id]
	if !ok {
		return GatewayPayment{}, &ProviderError{Status: 400, Code: "BAD_REQUEST_ERROR", Description: "The id provided does not exist"}
	}
	return *p, nil
}

// CapturePayment implements Provider.
func (f *Fake) CapturePayment(_ context.Context, id string, amount int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.payments[id]; ok && p.Amount == amount {
		p.Status = "captured"
		return nil
	}
	return &ProviderError{Status: 400, Code: "BAD_REQUEST_ERROR", Description: "capture amount mismatch"}
}

// CreateTransfer implements Provider.
func (f *Fake) CreateTransfer(_ context.Context, paymentID, account string, amount int64, notes map[string]string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail("CreateTransfer"); err != nil {
		return "", err
	}
	p, ok := f.payments[paymentID]
	if !ok || p.Status != "captured" {
		return "", &ProviderError{Status: 400, Code: "BAD_REQUEST_ERROR", Description: "payment not captured"}
	}
	var sum int64
	for _, t := range f.transfers {
		if t.payment == paymentID {
			sum += t.Amount
		}
	}
	if sum+amount > p.Amount-p.AmountRefunded {
		return "", &ProviderError{Status: 400, Code: "BAD_REQUEST_ERROR", Description: "transfer exceeds payment"}
	}
	t := &fakeTransfer{GatewayTransfer{ID: fakeID("trf"), Recipient: account, Amount: amount, OnHold: true,
		SettlementStatus: "on_hold", Notes: notes}, paymentID}
	f.transfers[t.ID] = t
	return t.ID, nil
}

// PaymentTransfers implements Provider.
func (f *Fake) PaymentTransfers(_ context.Context, paymentID string) ([]GatewayTransfer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []GatewayTransfer
	for _, t := range f.transfers {
		if t.payment == paymentID {
			out = append(out, t.GatewayTransfer)
		}
	}
	return out, nil
}

// FetchTransfer implements Provider.
func (f *Fake) FetchTransfer(_ context.Context, id string) (GatewayTransfer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.transfers[id]; ok {
		return t.GatewayTransfer, nil
	}
	return GatewayTransfer{}, &ProviderError{Status: 400, Code: "BAD_REQUEST_ERROR", Description: "no such transfer"}
}

// ReleaseTransfer implements Provider.
func (f *Fake) ReleaseTransfer(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail("ReleaseTransfer"); err != nil {
		return err
	}
	t, ok := f.transfers[id]
	if !ok {
		return &ProviderError{Status: 400, Code: "BAD_REQUEST_ERROR", Description: "no such transfer"}
	}
	t.OnHold, t.SettlementStatus = false, "pending"
	return nil
}

// Settle simulates Razorpay paying a released transfer out to the bank.
func (f *Fake) Settle(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.transfers[id]; ok && !t.OnHold {
		t.SettlementStatus = "settled"
	}
}

// ReverseTransfer implements Provider.
func (f *Fake) ReverseTransfer(_ context.Context, id string, amount int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.transfers[id]
	if !ok || t.SettlementStatus == "settled" || t.AmountReversed+amount > t.Amount {
		return &ProviderError{Status: 400, Code: "BAD_REQUEST_ERROR", Description: "cannot reverse"}
	}
	t.AmountReversed += amount
	return nil
}

// Refund implements Provider.
func (f *Fake) Refund(_ context.Context, paymentID string, amount int64, receipt string) (GatewayRefund, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail("Refund"); err != nil {
		return GatewayRefund{}, err
	}
	p, ok := f.payments[paymentID]
	if !ok || p.AmountRefunded+amount > p.Amount {
		return GatewayRefund{}, &ProviderError{Status: 400, Code: "BAD_REQUEST_ERROR", Description: "refund exceeds payment"}
	}
	p.AmountRefunded += amount
	if p.AmountRefunded == p.Amount {
		p.Status = "refunded"
	}
	r := GatewayRefund{ID: fakeID("rfnd"), Amount: amount, Status: "processed", Receipt: receipt}
	f.refunds[paymentID] = append(f.refunds[paymentID], r)
	return r, nil
}

// PaymentRefunds implements Provider.
func (f *Fake) PaymentRefunds(_ context.Context, paymentID string) ([]GatewayRefund, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]GatewayRefund(nil), f.refunds[paymentID]...), nil
}

// CreateLinkedAccount implements Provider.
func (f *Fake) CreateLinkedAccount(_ context.Context, a LinkedAccount) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(a.BeneficiaryName) < 4 {
		return "", "", &ProviderError{Status: 400, Code: "BAD_REQUEST_ERROR", Description: "legal_business_name: The legal business name must be at least 4 characters."}
	}
	if id, ok := f.accounts[a.ReferenceID]; ok {
		return id, "created", nil
	}
	id := fakeID("acc")
	f.accounts[a.ReferenceID] = id
	return id, "created", nil
}
