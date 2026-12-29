package payment

import (
	"errors"
	"html/template"
	"io"
	"net/http"
	"strconv"
	"time"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Module serves payments, buddy earnings and payment administration.
type Module struct {
	svc      *Service
	verifier *auth.Verifier
	// Fake is set only with the in-memory provider (local and tests): it
	// enables /v1/dev/checkout to stand in for Razorpay Checkout.
	Fake *Fake
	// TestCheckout serves a page that opens real Razorpay Checkout in test
	// mode, for trying the flow without the app. Never in production.
	TestCheckout bool
	// Respond writes a booking as the caller sees it after a payment.
	Respond func(w http.ResponseWriter, r *http.Request, bookingID string)
}

// NewModule returns the payment HTTP module.
func NewModule(s *Service, v *auth.Verifier) *Module { return &Module{svc: s, verifier: v} }

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	user := func(h http.HandlerFunc) http.Handler { return auth.RequireAuth(m.verifier)(h) }
	traveller := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleTraveller)(h))
	}
	buddy := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleBuddy)(h))
	}
	admin := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleAdmin)(h))
	}
	rt.Handle(http.MethodPost, "/v1/bookings/{id}/payment-order", traveller(m.order))
	rt.Handle(http.MethodPost, "/v1/payments/verify", traveller(m.verify))
	rt.Handle(http.MethodGet, "/v1/bookings/{id}/refund-preview", user(m.refundPreview))
	rt.HandleFunc(http.MethodPost, "/v1/webhooks/razorpay", m.webhook)

	rt.Handle(http.MethodGet, "/v1/buddies/me/payout-account", buddy(m.getPayoutAccount))
	rt.Handle(http.MethodPut, "/v1/buddies/me/payout-account", buddy(m.setPayoutAccount))
	rt.Handle(http.MethodGet, "/v1/buddies/me/earnings", buddy(m.earnings))
	rt.Handle(http.MethodGet, "/v1/buddies/me/payouts", buddy(m.payouts))
	rt.Handle(http.MethodGet, "/v1/buddies/me/dashboard", buddy(m.dashboard))

	rt.Handle(http.MethodPost, "/v1/admin/bookings/{id}/resolve", admin(m.resolve))
	rt.Handle(http.MethodGet, "/v1/admin/reconciliation", admin(m.runs))
	rt.Handle(http.MethodPost, "/v1/admin/reconciliation", admin(m.reconcile))

	if m.Fake != nil {
		rt.Handle(http.MethodPost, "/v1/dev/checkout/{orderId}/pay", traveller(m.devPay))
	}
	if m.TestCheckout {
		rt.HandleFunc(http.MethodGet, "/dev/razorpay-checkout", m.testCheckout)
	}
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
}

func me(r *http.Request) string { return auth.MustPrincipal(r.Context()).UserID }

func private(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, status, v)
}

func bookingParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !httpx.ValidUUID(id) {
		httpx.Error(w, r, http.StatusNotFound, httpx.CodeNotFound, "booking not found")
		return "", false
	}
	return id, true
}

func (m *Module) order(w http.ResponseWriter, r *http.Request) {
	id, ok := bookingParam(w, r)
	if !ok {
		return
	}
	co, err := m.svc.CreateOrder(r.Context(), me(r), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, co)
}

// verifyBody is Razorpay Checkout's success response, passed on unchanged.
type verifyBody struct {
	OrderID   string `json:"razorpay_order_id"`
	PaymentID string `json:"razorpay_payment_id"`
	Signature string `json:"razorpay_signature"`
}

func (m *Module) verify(w http.ResponseWriter, r *http.Request) {
	var b verifyBody
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	if b.OrderID == "" || b.PaymentID == "" || b.Signature == "" {
		fail(w, r, invalid("razorpay_signature", "and razorpay_order_id and razorpay_payment_id are required"))
		return
	}
	bookingID, err := m.svc.Verify(r.Context(), me(r), b.OrderID, b.PaymentID, b.Signature)
	if err != nil {
		fail(w, r, err)
		return
	}
	m.svc.kick()
	if m.Respond != nil {
		m.Respond(w, r, bookingID)
		return
	}
	private(w, http.StatusOK, map[string]string{"bookingId": bookingID})
}

func (m *Module) refundPreview(w http.ResponseWriter, r *http.Request) {
	id, ok := bookingParam(w, r)
	if !ok {
		return
	}
	p, err := m.svc.RefundPreview(r.Context(), me(r), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, p)
}

// webhook receives Razorpay events. 200 acknowledges (including repeats);
// anything else makes Razorpay retry.
func (m *Module) webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		httpx.Error(w, r, http.StatusBadRequest, httpx.CodeBadRequest, "could not read the body")
		return
	}
	err = m.svc.HandleWebhook(r.Context(), r.Header.Get("X-Razorpay-Event-Id"), body, r.Header.Get("X-Razorpay-Signature"))
	if errors.Is(err, ErrBadSignature) {
		logging.FromContext(r.Context()).Warn("razorpay webhook with a bad signature")
		httpx.Error(w, r, http.StatusUnauthorized, httpx.CodeUnauthorized, "signature does not match")
		return
	}
	if err != nil {
		logging.FromContext(r.Context()).Error("razorpay webhook failed; Razorpay will retry", "error", err)
		httpx.Error(w, r, http.StatusServiceUnavailable, httpx.CodeUnavailable, "try again later")
		return
	}
	m.svc.kick()
	w.WriteHeader(http.StatusOK)
}

func (m *Module) getPayoutAccount(w http.ResponseWriter, r *http.Request) {
	a, err := m.svc.GetPayoutAccount(r.Context(), me(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	if a == nil {
		httpx.Error(w, r, http.StatusNotFound, httpx.CodeNotFound, "no payout account yet")
		return
	}
	private(w, http.StatusOK, a)
}

func (m *Module) setPayoutAccount(w http.ResponseWriter, r *http.Request) {
	var in PayoutInput
	if p := httpx.DecodeJSON(r, &in); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	a, err := m.svc.SetupPayoutAccount(r.Context(), me(r), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusCreated, a)
}

func (m *Module) earnings(w http.ResponseWriter, r *http.Request) {
	e, err := m.svc.Earnings(r.Context(), me(r), r.URL.Query().Get("period"))
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, e)
}

func (m *Module) payouts(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := m.svc.Payouts(r.Context(), me(r), limit)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, map[string]any{"items": list})
}

func (m *Module) dashboard(w http.ResponseWriter, r *http.Request) {
	d, err := m.svc.BuddyDashboard(r.Context(), me(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, d)
}

func (m *Module) resolve(w http.ResponseWriter, r *http.Request) {
	id, ok := bookingParam(w, r)
	if !ok {
		return
	}
	var b struct {
		RefundAmountMinor int64  `json:"refundAmountMinor"`
		Note              string `json:"note"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	if err := m.svc.ResolveDispute(r.Context(), me(r), id, b.RefundAmountMinor, b.Note); err != nil {
		fail(w, r, err)
		return
	}
	if m.Respond != nil {
		m.Respond(w, r, id)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) runs(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := m.svc.Runs(r.Context(), limit)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, map[string]any{"items": list})
}

func (m *Module) reconcile(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Date string `json:"date"` // YYYY-MM-DD in IST; default yesterday
	}
	if r.ContentLength != 0 {
		if p := httpx.DecodeJSON(r, &b); p != nil {
			httpx.WriteProblem(w, r, *p)
			return
		}
	}
	day := m.svc.now().In(ist).AddDate(0, 0, -1)
	if b.Date != "" {
		d, err := time.ParseInLocation("2006-01-02", b.Date, ist)
		if err != nil {
			fail(w, r, invalid("date", "must be YYYY-MM-DD"))
			return
		}
		day = d
	}
	run, err := m.svc.Reconcile(r.Context(), day)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, run)
}

// devPay stands in for Razorpay Checkout with the in-memory provider: it
// pays the order, delivers the webhook (unless ?webhook=false) and returns
// what Checkout would hand the app, ready for POST /v1/payments/verify.
func (m *Module) devPay(w http.ResponseWriter, r *http.Request) {
	method := r.URL.Query().Get("method")
	if method == "" {
		method = "upi"
	}
	co, hook, err := m.Fake.Pay(r.PathValue("orderId"), method)
	if err != nil {
		httpx.Error(w, r, http.StatusNotFound, httpx.CodeNotFound, err.Error())
		return
	}
	if r.URL.Query().Get("webhook") != "false" {
		if err := m.svc.HandleWebhook(r.Context(), hook.EventID, hook.Body, hook.Signature); err != nil {
			fail(w, r, err)
			return
		}
		m.svc.kick()
	}
	private(w, http.StatusOK, co)
}

var checkoutPage = template.Must(template.New("checkout").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>TravelBuddy test checkout</title>
<style>body{font:16px system-ui,sans-serif;max-width:40rem;margin:2rem auto;padding:0 1rem}
pre{background:#f4f4f4;padding:1rem;white-space:pre-wrap;word-break:break-all}button{font-size:1rem;padding:.6rem 1.2rem}</style>
</head><body>
<h1>Razorpay test checkout</h1>
<p>Order <code>{{.Order}}</code>, amount {{.Amount}} paise. Test mode only: use Razorpay's test cards or test UPI IDs.</p>
<button id="pay">Pay</button>
<p>After paying, send this to <code>POST /v1/payments/verify</code> as the traveller:</p>
<pre id="out">(waiting)</pre>
<script src="https://checkout.razorpay.com/v1/checkout.js"></script>
<script>
document.getElementById('pay').onclick = function () {
  new Razorpay({
    key: {{.Key}}, order_id: {{.Order}}, amount: {{.Amount}}, currency: 'INR', name: 'TravelBuddy (test)',
    handler: function (res) { document.getElementById('out').textContent = JSON.stringify(res, null, 2); }
  }).open();
};
</script>
</body></html>`))

// testCheckout serves a page that opens real Razorpay Checkout (test keys
// only), so the full flow can be tried before the app integrates it.
func (m *Module) testCheckout(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	amount, err := strconv.ParseInt(q.Get("amount"), 10, 64)
	if q.Get("order") == "" || err != nil || amount <= 0 {
		httpx.Error(w, r, http.StatusBadRequest, httpx.CodeBadRequest, "pass ?order=<orderId>&amount=<paise> from POST /v1/bookings/{id}/payment-order")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline' https://checkout.razorpay.com; "+
		"style-src 'unsafe-inline'; frame-src https://api.razorpay.com https://checkout.razorpay.com; "+
		"connect-src https://api.razorpay.com https://lumberjack.razorpay.com; img-src https: data:")
	_ = checkoutPage.Execute(w, map[string]any{"Key": m.svc.provider.KeyID(), "Order": q.Get("order"), "Amount": amount})
}
