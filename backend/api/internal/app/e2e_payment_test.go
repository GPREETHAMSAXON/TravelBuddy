package app

import (
	"bytes"
	"fmt"
	"net/http"
	"testing"
	"time"

	"travelbuddy/api/internal/payment"
)

// paidWorld is bookingWorld with payments required, on the fake gateway.
func paidWorld(t *testing.T) (e *env, place, date, buddyTok, buddy, trav1, trav2 string) {
	return bookingWorldIn(setupWith(t, map[string]string{"PAYMENTS_ENABLED": "true", "PAYMENT_PROVIDER": "fake"}))
}

func (e *env) webhook(h payment.Webhook, sig string) int {
	e.t.Helper()
	req, _ := http.NewRequest("POST", e.srv.URL+"/v1/webhooks/razorpay", bytes.NewReader(h.Body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Razorpay-Event-Id", h.EventID)
	req.Header.Set("X-Razorpay-Signature", sig)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

// moneySettled runs the payment worker until nothing is left to do now
// (the background loop may be running the same work concurrently).
func (e *env) moneySettled() {
	e.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if err := e.out.MoneyWork(e.t.Context()); err != nil {
			e.t.Fatal(err)
		}
		var n int
		if err := e.pool.QueryRow(`
			SELECT (SELECT count(*) FROM payment.refunds WHERE status = 'pending')
			     + (SELECT count(*) FROM payment.transfers WHERE status = 'to_create' OR reverse_pending > 0
			              OR (status = 'held' AND release_at <= $1))`, e.out.Engine.Now()).Scan(&n); err != nil {
			e.t.Fatal(err)
		}
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			var detail string
			_ = e.pool.QueryRow(`
				SELECT coalesce(string_agg(status || ' ' || coalesce(last_error, '-'), '; '), '') FROM (
					SELECT status, last_error FROM payment.refunds WHERE status = 'pending'
					UNION ALL SELECT status || ' rp=' || reverse_pending, last_error FROM payment.transfers
					WHERE status = 'to_create' OR reverse_pending > 0 OR (status = 'held' AND release_at <= $1)) x`,
				e.out.Engine.Now()).Scan(&detail)
			e.t.Fatalf("payment work still pending: %d: %s", n, detail)
		}
	}
}

func amount(m map[string]any, key string) int64 {
	return int64(m[key].(map[string]any)["amountMinor"].(float64))
}

// book requests and accepts a half-day trip (4 h x ₹250 = ₹1,000).
func (e *env) book(trav, buddyTok, buddy, place, date, start, key string) string {
	e.t.Helper()
	b := e.request(trav, key, map[string]any{"buddyId": buddy, "date": date, "start": start, "tripDuration": "half_day",
		"partySize": 1, "placeId": place}, 201)
	id := b["id"].(string)
	acc := e.must(200, "POST", "/v1/bookings/"+id+"/accept", buddyTok, nil)
	if acc["status"] != "accepted" || acc["paymentDueAt"] == nil {
		e.t.Fatalf("accepted booking = %v", acc)
	}
	return id
}

// payDev pays through the dev checkout (webhook included) and verifies.
func (e *env) payDev(trav, id string) map[string]any {
	e.t.Helper()
	o := e.must(200, "POST", "/v1/bookings/"+id+"/payment-order", trav, nil)
	co := e.must(200, "POST", "/v1/dev/checkout/"+o["orderId"].(string)+"/pay?method=card", trav, nil)
	return e.must(200, "POST", "/v1/payments/verify", trav, co)
}

func TestPaidBookingReconcilesToThePaisa(t *testing.T) {
	e, place, date, buddyTok, buddy, trav, trav2 := paidWorld(t)
	admin := e.admin("money-admin@example.com")
	clock := func(ts time.Time) { e.out.Engine.SetClock(func() time.Time { return ts }) }
	defer e.out.Engine.SetClock(time.Now)
	e.device(trav, "trav-pay-token-000001")
	e.device(buddyTok, "buddy-pay-token-00001")
	date2 := func() string { d, _ := time.Parse("2006-01-02", date); return d.AddDate(0, 0, 7).Format("2006-01-02") }()

	// --- A: the happy path, paid through Checkout + webhook by hand ------------------
	a := e.book(trav, buddyTok, buddy, place, date, "10:00", "pay-key-a-000001")
	got := e.must(200, "GET", "/v1/bookings/"+a, trav, nil)
	if acts := fmt.Sprint(got["allowedActions"]); acts != "[pay cancel]" && acts != "[cancel pay]" {
		t.Fatalf("traveller actions while unpaid = %v", got["allowedActions"])
	}
	order := e.must(200, "POST", "/v1/bookings/"+a+"/payment-order", trav, nil)
	if order["amount"].(float64) != 100000 || order["keyId"] != "rzp_test_fake" || order["currency"] != "INR" {
		t.Fatalf("order = %v", order)
	}
	if again := e.must(200, "POST", "/v1/bookings/"+a+"/payment-order", trav, nil); again["orderId"] != order["orderId"] {
		t.Fatal("a second order was opened for the same booking")
	}
	if p := problem(e.must(403, "POST", "/v1/bookings/"+a+"/payment-order", buddyTok, nil)); p != "forbidden" {
		t.Fatalf("buddy opening an order: %s", p)
	}
	co, hook, err := e.out.Fake.Pay(order["orderId"].(string), "upi")
	if err != nil {
		t.Fatal(err)
	}
	if s := e.webhook(hook, "00"+hook.Signature[2:]); s != 401 {
		t.Fatalf("forged webhook: %d", s)
	}
	if s := e.webhook(hook, hook.Signature); s != 200 {
		t.Fatalf("webhook: %d", s)
	}
	if s := e.webhook(hook, hook.Signature); s != 200 { // Razorpay redelivers
		t.Fatalf("repeated webhook: %d", s)
	}
	bad := map[string]string{"razorpay_order_id": co.OrderID, "razorpay_payment_id": co.PaymentID, "razorpay_signature": "ab" + co.Signature[2:]}
	if p := problem(e.must(400, "POST", "/v1/payments/verify", trav, bad)); p != "invalid-signature" {
		t.Fatalf("bad checkout signature: %s", p)
	}
	paid := e.must(200, "POST", "/v1/payments/verify", trav, co) // after the webhook: idempotent
	if paid["status"] != "confirmed" || amount(paid["payment"].(map[string]any), "paid") != 100000 {
		t.Fatalf("paid booking = %v", paid)
	}
	if !e.push.has("trav-pay-token-000001", "Payment received") || !e.push.has("buddy-pay-token-00001", "Trip confirmed") {
		t.Fatal("payment confirmation not pushed to both sides")
	}
	var payments int
	_ = e.pool.QueryRow(`SELECT count(*) FROM payment.payments WHERE booking_id = $1`, a).Scan(&payments)
	if payments != 1 {
		t.Fatalf("webhook + verify recorded %d payments", payments)
	}

	// No payout account yet: the buddy's share waits for bank details.
	if p := e.must(200, "GET", "/v1/buddies/me/payouts", buddyTok, nil)["items"].([]any); len(p) != 1 ||
		p[0].(map[string]any)["status"] != "waiting_for_bank_details" {
		t.Fatalf("payouts = %v", p)
	}
	e.must(404, "GET", "/v1/buddies/me/payout-account", buddyTok, nil)
	if p := problem(e.must(422, "PUT", "/v1/buddies/me/payout-account", buddyTok, map[string]any{
		"beneficiaryName": "Ravi Guide", "accountNumber": "123456789012", "ifsc": "HDFC123", "acceptTerms": true})); p != "validation-failed" {
		t.Fatalf("bad IFSC: %s", p)
	}
	acct := e.must(201, "PUT", "/v1/buddies/me/payout-account", buddyTok, map[string]any{
		"beneficiaryName": "Ravi Guide", "accountNumber": "1234 5678 9012", "ifsc": "hdfc0001234", "acceptTerms": true})
	if acct["accountLast4"] != "9012" || acct["ifsc"] != "HDFC0001234" {
		t.Fatalf("payout account = %v", acct)
	}
	e.must(409, "PUT", "/v1/buddies/me/payout-account", buddyTok, map[string]any{
		"beneficiaryName": "Ravi Guide", "accountNumber": "123456789012", "ifsc": "HDFC0001234", "acceptTerms": true})

	// --- B, C, D: paid through the dev checkout -------------------------------------
	b := e.book(trav2, buddyTok, buddy, place, date, "15:00", "pay-key-b-000001")
	c := e.book(trav, buddyTok, buddy, place, date2, "10:00", "pay-key-c-000001")
	d := e.book(trav2, buddyTok, buddy, place, date2, "15:00", "pay-key-d-000001")
	for _, x := range []struct{ tok, id string }{{trav2, b}, {trav, c}, {trav2, d}} {
		if got := e.payDev(x.tok, x.id); got["status"] != "confirmed" {
			t.Fatalf("dev checkout: %v", got)
		}
	}
	e.moneySettled()
	if p := e.must(200, "GET", "/v1/buddies/me/payouts", buddyTok, nil)["items"].([]any); len(p) != 4 {
		t.Fatalf("payouts = %v", p)
	} else {
		for _, x := range p {
			if x.(map[string]any)["status"] != "on_hold" || amount(x.(map[string]any), "amount") != 85000 {
				t.Fatalf("payout = %v", x)
			}
		}
	}
	earn := e.must(200, "GET", "/v1/buddies/me/earnings?period=all", buddyTok, nil)
	if amount(earn, "onHold") != 340000 || amount(earn, "paidOut") != 0 || earn["commissionPercent"].(float64) != 15 {
		t.Fatalf("earnings = %v", earn)
	}

	// --- A paid twice: the stray second payment is refunded in full ------------------
	_, hook2, err := e.out.Fake.Pay(order["orderId"].(string), "card")
	if err != nil {
		t.Fatal(err)
	}
	if s := e.webhook(hook2, hook2.Signature); s != 200 {
		t.Fatalf("stray webhook: %d", s)
	}
	e.moneySettled()
	if got := e.must(200, "GET", "/v1/bookings/"+a, trav, nil); amount(got["payment"].(map[string]any), "paid") != 100000 ||
		amount(got["payment"].(map[string]any), "refunded") != 0 {
		t.Fatalf("stray payment leaked into the booking: %v", got["payment"])
	}

	// --- B: traveller cancels 30 hours before: half back ----------------------------
	clock(at(date, "15:00").Add(-30 * time.Hour))
	prev := e.must(200, "GET", "/v1/bookings/"+b+"/refund-preview", trav2, nil)
	if prev["refundPercent"].(float64) != 50 || amount(prev, "refund") != 50000 {
		t.Fatalf("refund preview = %v", prev)
	}
	e.must(200, "POST", "/v1/bookings/"+b+"/cancel", trav2, map[string]string{"reason": "change_of_plans"})
	e.moneySettled()
	if !e.push.has("buddy-pay-token-00001", "Payout released") {
		t.Fatal("buddy not told about the released share of a cancelled trip")
	}

	// --- A: the trip happens; both sides review --------------------------------------
	clock(at(date, "10:00"))
	e.must(200, "POST", "/v1/bookings/"+a+"/start", buddyTok, nil)
	clock(at(date, "14:00"))
	e.must(200, "POST", "/v1/bookings/"+a+"/complete", buddyTok, nil)
	if p := problem(e.must(422, "PUT", "/v1/bookings/"+a+"/review", trav, map[string]any{"rating": 6})); p != "validation-failed" {
		t.Fatalf("6 stars: %s", p)
	}
	e.must(404, "PUT", "/v1/bookings/"+a+"/review", trav2, map[string]any{"rating": 1})
	e.must(201, "PUT", "/v1/bookings/"+a+"/review", trav, map[string]any{"rating": 4, "body": "Great beach walk."})
	if r := e.must(200, "PUT", "/v1/bookings/"+a+"/review", trav, map[string]any{"rating": 5, "body": "Great beach walk!"}); r["rating"].(float64) != 5 || r["editable"] != true {
		t.Fatalf("edited review = %v", r)
	}
	if items := e.must(200, "GET", "/v1/bookings/"+a+"/reviews", buddyTok, nil)["items"].([]any); len(items) != 0 {
		t.Fatalf("buddy saw the traveller's review before writing theirs: %v", items)
	}
	e.must(201, "PUT", "/v1/bookings/"+a+"/review", buddyTok, map[string]any{"rating": 5, "body": "Lovely guest."})
	if items := e.must(200, "GET", "/v1/bookings/"+a+"/reviews", buddyTok, nil)["items"].([]any); len(items) != 2 {
		t.Fatalf("reviews after both wrote = %v", items)
	}
	pub := e.must(200, "GET", "/v1/buddies/"+buddy+"/reviews", "", nil)
	sum := pub["summary"].(map[string]any)
	if sum["average"].(float64) != 5 || sum["count"].(float64) != 1 || len(pub["items"].([]any)) != 1 {
		t.Fatalf("public reviews = %v", pub)
	}
	if !e.push.has("buddy-pay-token-00001", "New review") {
		t.Fatal("buddy not told about the review")
	}
	if got := e.must(200, "GET", "/v1/bookings/"+a, trav, nil)["buddy"].(map[string]any); got["rating"].(float64) != 5 || got["reviewCount"].(float64) != 1 {
		t.Fatalf("booking's buddy rating = %v", got)
	}
	rid := pub["items"].([]any)[0].(map[string]any)["id"].(string)
	e.must(200, "POST", "/v1/admin/reviews/"+rid+"/visibility", admin, map[string]any{"hidden": true, "note": "test"})
	if s := e.must(200, "GET", "/v1/buddies/"+buddy+"/reviews", "", nil)["summary"].(map[string]any); s["average"] != nil || s["count"].(float64) != 0 {
		t.Fatalf("hidden review still counted: %v", s)
	}
	e.must(200, "POST", "/v1/admin/reviews/"+rid+"/visibility", admin, map[string]any{"hidden": false})

	// Held until 72 hours after completion.
	clock(at(date, "14:00").Add(71 * time.Hour))
	e.moneySettled()
	if earn := e.must(200, "GET", "/v1/buddies/me/earnings?period=all", buddyTok, nil); amount(earn, "processing") != 42500 {
		t.Fatalf("released before 72 hours: %v", earn)
	}
	clock(at(date, "14:00").Add(73 * time.Hour))
	e.moneySettled()

	// --- C: completed, disputed, resolved with a ₹300 refund ------------------------
	clock(at(date2, "10:05"))
	e.must(200, "POST", "/v1/bookings/"+c+"/start", buddyTok, nil)
	clock(at(date2, "14:00"))
	e.must(200, "POST", "/v1/bookings/"+c+"/complete", buddyTok, nil)
	clock(at(date2, "15:00"))
	e.must(200, "POST", "/v1/bookings/"+c+"/dispute", trav, map[string]string{"reason": "The buddy left an hour early."})
	clock(at(date2, "18:00"))
	e.moneySettled()
	if res := e.must(200, "POST", "/v1/admin/bookings/"+c+"/resolve", admin, map[string]any{"refundAmountMinor": 30000, "note": "Left an hour early; partial refund."}); res["status"] != "completed" {
		t.Fatalf("resolved booking = %v", res)
	}

	// --- D: confirmed but never started: full refund ----------------------------------
	clock(at(date2, "20:01"))
	if n, err := e.out.Engine.NoShows(t.Context()); err != nil || n != 1 {
		t.Fatalf("no-shows: %d, %v", n, err)
	}
	e.moneySettled()

	// --- Razorpay settles; reconciliation runs ----------------------------------------
	rows, err := e.pool.Query(`SELECT provider_transfer_id FROM payment.transfers WHERE status = 'released'`)
	if err != nil {
		t.Fatal(err)
	}
	var released []string
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		released = append(released, id)
	}
	rows.Close()
	if len(released) != 3 { // A, B (the part kept), C
		t.Fatalf("released transfers = %d", len(released))
	}
	for _, id := range released {
		e.out.Fake.Settle(id)
	}
	days, err := e.pool.Query(`SELECT DISTINCT to_char(captured_at AT TIME ZONE 'Asia/Kolkata', 'YYYY-MM-DD') FROM payment.payments`)
	if err != nil {
		t.Fatal(err)
	}
	var dayList []string
	for days.Next() {
		var s string
		_ = days.Scan(&s)
		dayList = append(dayList, s)
	}
	days.Close()
	checked := 0
	for _, day := range dayList {
		run := e.must(200, "POST", "/v1/admin/reconciliation", admin, map[string]string{"date": day})
		if run["status"] != "ok" || len(run["mismatches"].([]any)) != 0 {
			t.Fatalf("reconciliation %s = %v", day, run)
		}
		checked += int(run["checked"].(float64))
	}
	if checked != 5 { // four bookings and the stray payment
		t.Fatalf("reconciled %d payments", checked)
	}
	if runs := e.must(200, "GET", "/v1/admin/reconciliation", admin, nil)["items"].([]any); len(runs) < len(dayList) {
		t.Fatalf("runs = %v", runs)
	}

	// --- To the paisa ---------------------------------------------------------------
	// Buddy: A 850 + B 425 (half kept, 85%) + C 595 (₹700 kept, 85%) = ₹1,870.
	earn = e.must(200, "GET", "/v1/buddies/me/earnings?period=all", buddyTok, nil)
	if amount(earn, "paidOut") != 187000 || amount(earn, "onHold") != 0 || amount(earn, "processing") != 0 || amount(earn, "lifetime") != 187000 {
		t.Fatalf("final earnings = %v", earn)
	}
	balance := func(account string) int64 {
		var v int64
		if err := e.pool.QueryRow(`SELECT coalesce(sum(debit_paise - credit_paise), 0) FROM payment.postings WHERE account = $1`, account).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	// Gateway: 5 x ₹1,000 captured - ₹2,800 refunded - 5 x ₹23.60 fees - ₹1,870 settled.
	if g := balance("gateway"); g != 500000-280000-11800-187000 {
		t.Fatalf("gateway balance = %d", g)
	}
	// Platform: commission A 150 + B 75 + C 105 = ₹330, less fees.
	if c, f := -balance("commission"), balance("gateway_fees"); c != 33000 || f != 11800 {
		t.Fatalf("commission %d, fees %d", c, f)
	}
	for _, acct := range []string{"buddy_held", "buddy_released", "refund_due"} {
		if v := balance(acct); v != 0 {
			t.Fatalf("%s left with %d", acct, v)
		}
	}
	// The same at the gateway.
	var gwIn int64
	rows, err = e.pool.Query(`SELECT provider_payment_id FROM payment.payments`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		gp, err := e.out.Fake.FetchPayment(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		gwIn += gp.Amount - gp.AmountRefunded - gp.Fee
		trs, _ := e.out.Fake.PaymentTransfers(t.Context(), id)
		for _, tr := range trs {
			if tr.SettlementStatus == "settled" {
				gwIn -= tr.Amount - tr.AmountReversed
			}
		}
	}
	rows.Close()
	if gwIn != balance("gateway") {
		t.Fatalf("gateway says %d, ledger says %d", gwIn, balance("gateway"))
	}

	byStatus := map[string]int{}
	for _, p := range e.must(200, "GET", "/v1/buddies/me/payouts", buddyTok, nil)["items"].([]any) {
		byStatus[p.(map[string]any)["status"].(string)]++
	}
	if byStatus["paid"] != 3 || byStatus["refunded"] != 1 {
		t.Fatalf("payout statuses = %v", byStatus)
	}
	if !e.push.has("trav-pay-token-000001", "Refund issued") {
		t.Fatal("traveller not told about the dispute refund")
	}
	dash := e.must(200, "GET", "/v1/buddies/me/dashboard", buddyTok, nil)
	if dash["completedTrips"].(float64) != 2 || amount(dash, "totalEarnings") != 187000 || dash["hasPayoutAccount"] != true || dash["rating"].(float64) != 5 {
		t.Fatalf("dashboard = %v", dash)
	}
}

func TestUnpaidBookingExpires(t *testing.T) {
	e, place, date, buddyTok, buddy, trav, _ := paidWorld(t)
	defer e.out.Engine.SetClock(time.Now)
	id := e.book(trav, buddyTok, buddy, place, date, "10:00", "unpaid-key-00001")
	order := e.must(200, "POST", "/v1/bookings/"+id+"/payment-order", trav, nil)
	e.out.Engine.SetClock(func() time.Time { return time.Now().Add(7 * time.Hour) })
	if n, err := e.out.Engine.ExpireRequests(t.Context()); err != nil || n != 1 {
		t.Fatalf("expired %d, %v", n, err)
	}
	if got := e.must(200, "GET", "/v1/bookings/"+id, trav, nil); got["status"] != "expired" {
		t.Fatalf("unpaid booking = %v", got["status"])
	}
	if p := problem(e.must(409, "POST", "/v1/bookings/"+id+"/payment-order", trav, nil)); p != "not-payable" {
		t.Fatalf("paying an expired booking: %s", p)
	}
	// Paid anyway in a Checkout left open: refunded in full.
	e.out.Engine.SetClock(time.Now)
	co := e.must(200, "POST", "/v1/dev/checkout/"+order["orderId"].(string)+"/pay", trav, nil)
	e.must(200, "POST", "/v1/payments/verify", trav, co)
	e.moneySettled()
	var refunded int64
	if err := e.pool.QueryRow(`SELECT coalesce(sum(amount_paise), 0) FROM payment.refunds WHERE booking_id = $1 AND status <> 'failed'`, id).Scan(&refunded); err != nil || refunded != 100000 {
		t.Fatalf("late payment refunded %d, %v", refunded, err)
	}
}
