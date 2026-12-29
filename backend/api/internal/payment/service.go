package payment

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"travelbuddy/api/internal/platform/db"
)

// Error is a client-facing failure.
type Error struct {
	Status int
	Code   string
	Detail string
	Field  string
}

func (e *Error) Error() string { return e.Code + ": " + e.Detail }

// HTTPProblem implements httpx.ClientError.
func (e *Error) HTTPProblem() (int, string, string, string) {
	return e.Status, e.Code, e.Detail, e.Field
}

func invalid(field, msg string) *Error {
	return &Error{Status: 422, Code: "validation-failed", Field: field, Detail: field + " " + msg}
}

var errBookingNotFound = &Error{Status: 404, Code: "not-found", Detail: "booking not found"}

// Bookings is what payments need from the booking engine.
type Bookings interface {
	ConfirmPaid(ctx context.Context, tx *sql.Tx, bookingID, paymentRef string) (bool, error)
	ResolveDispute(ctx context.Context, tx *sql.Tx, adminID, bookingID, note string) error
	Now() time.Time
}

// Config tunes payments.
type Config struct {
	CommissionPercent int // the platform's share of each booking
}

// Service runs payments, refunds, the buddy's share and the ledger.
type Service struct {
	pool     *sql.DB
	provider Provider
	bookings Bookings
	cfg      Config
	log      *slog.Logger
	kick     func()
}

// NewService wires payments. kick wakes the money worker and notifier.
func NewService(pool *sql.DB, p Provider, b Bookings, cfg Config, log *slog.Logger, kick func()) *Service {
	if kick == nil {
		kick = func() {}
	}
	return &Service{pool: pool, provider: p, bookings: b, cfg: cfg, log: log, kick: kick}
}

func (s *Service) now() time.Time { return s.bookings.Now() }

// split divides a total into the platform's commission and the buddy's
// share (rounded in the buddy's favour).
func (s *Service) split(total int64) (commission, buddy int64) {
	commission = total * int64(s.cfg.CommissionPercent) / 100
	return commission, total - commission
}

// --- the ledger ---------------------------------------------------------------------

type posting struct {
	account       string
	userID        string
	debit, credit int64
}

func dr(account, user string, v int64) posting {
	return posting{account: account, userID: user, debit: v}
}
func cr(account, user string, v int64) posting {
	return posting{account: account, userID: user, credit: v}
}

// post writes a balanced journal entry; the same (kind, ref) is booked once.
// Zero-amount lines are skipped. It reports whether the entry was new.
func post(ctx context.Context, tx *sql.Tx, bookingID, kind, ref string, lines ...posting) (bool, error) {
	var jid string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO payment.journal (booking_id, kind, ref) VALUES (NULLIF($1, '')::uuid, $2, $3)
		ON CONFLICT (kind, ref) DO NOTHING RETURNING id::text`, bookingID, kind, ref).Scan(&jid)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var d, c int64
	for _, l := range lines {
		if l.debit == 0 && l.credit == 0 {
			continue
		}
		if l.debit < 0 || l.credit < 0 {
			return false, fmt.Errorf("ledger: negative amount on %s", l.account)
		}
		d += l.debit
		c += l.credit
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO payment.postings (journal_id, account, user_id, debit_paise, credit_paise)
			VALUES ($1::uuid, $2, NULLIF($3, '')::uuid, $4, $5)`, jid, l.account, l.userID, l.debit, l.credit); err != nil {
			return false, err
		}
	}
	if d != c { // the database checks this too, at commit
		return false, fmt.Errorf("ledger: %s %s unbalanced (%d / %d)", kind, ref, d, c)
	}
	return true, nil
}

func outbox(ctx context.Context, tx *sql.Tx, topic, bookingID string, payload map[string]any) error {
	b, _ := json.Marshal(payload)
	_, err := tx.ExecContext(ctx, `
		INSERT INTO platform.outbox (topic, aggregate_type, aggregate_id, payload)
		VALUES ($1, 'booking', $2::uuid, $3::jsonb)`, topic, bookingID, string(b))
	return err
}

// --- paying -------------------------------------------------------------------------

// CheckoutOrder is what the app passes to Razorpay Checkout.
type CheckoutOrder struct {
	KeyID       string            `json:"keyId"`
	OrderID     string            `json:"orderId"`
	Amount      int64             `json:"amount"`
	Currency    string            `json:"currency"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Prefill     map[string]string `json:"prefill"`
	Notes       map[string]string `json:"notes"`
	PayBy       time.Time         `json:"payBy"`
}

// CreateOrder opens (or reopens) a Razorpay order for an accepted booking.
func (s *Service) CreateOrder(ctx context.Context, travellerID, bookingID string) (CheckoutOrder, error) {
	var status, ref, name, email, phone string
	var total int64
	var due sql.NullTime
	err := s.pool.QueryRowContext(ctx, `
		SELECT b.status, b.reference, b.total_paise, b.payment_due_at, t.display_name, coalesce(t.email::text, ''), coalesce(t.phone_e164, '')
		FROM booking.bookings b JOIN identity.users t ON t.id = b.traveller_id
		WHERE b.id = platform.as_uuid($1) AND b.traveller_id = platform.as_uuid($2)`, bookingID, travellerID).
		Scan(&status, &ref, &total, &due, &name, &email, &phone)
	if errors.Is(err, sql.ErrNoRows) {
		return CheckoutOrder{}, errBookingNotFound
	}
	if err != nil {
		return CheckoutOrder{}, err
	}
	if status != "accepted" || !due.Valid {
		return CheckoutOrder{}, &Error{Status: 409, Code: "not-payable", Detail: "only a trip the buddy has accepted can be paid (this one is " + status + ")"}
	}
	if !s.now().Before(due.Time) {
		return CheckoutOrder{}, &Error{Status: 409, Code: "payment-window-closed", Detail: "the time to pay for this trip has passed"}
	}
	co := CheckoutOrder{KeyID: s.provider.KeyID(), Amount: total, Currency: "INR", Name: "TravelBuddy",
		Description: "Trip " + ref, Prefill: map[string]string{"name": name, "email": email, "contact": phone},
		Notes: map[string]string{"bookingId": bookingID, "reference": ref}, PayBy: due.Time}
	err = s.pool.QueryRowContext(ctx, `
		SELECT provider_order_id FROM payment.orders WHERE booking_id = platform.as_uuid($1) AND status = 'created' AND amount_paise = $2`,
		bookingID, total).Scan(&co.OrderID)
	if err == nil {
		return co, nil // reuse the open order: one payment per booking
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CheckoutOrder{}, err
	}
	co.OrderID, err = s.provider.CreateOrder(ctx, total, ref, co.Notes)
	if err != nil {
		return CheckoutOrder{}, fmt.Errorf("create order: %w", err)
	}
	_, err = s.pool.ExecContext(ctx, `
		INSERT INTO payment.orders (booking_id, provider_order_id, amount_paise) VALUES ($1::uuid, $2, $3)`,
		bookingID, co.OrderID, total)
	if err != nil && strings.Contains(err.Error(), "duplicate key") { // a parallel call won; use its order
		err = s.pool.QueryRowContext(ctx, `SELECT provider_order_id FROM payment.orders WHERE booking_id = platform.as_uuid($1) AND status = 'created'`,
			bookingID).Scan(&co.OrderID)
	}
	return co, err
}

// Verify checks Checkout's result and records the payment. The webhook
// does the same independently; whichever arrives first wins.
func (s *Service) Verify(ctx context.Context, travellerID, orderID, paymentID, signature string) (string, error) {
	if !s.provider.CheckoutSignatureValid(orderID, paymentID, signature) {
		return "", &Error{Status: 400, Code: "invalid-signature", Detail: "the payment signature does not match"}
	}
	var bookingID string
	err := s.pool.QueryRowContext(ctx, `
		SELECT o.booking_id::text FROM payment.orders o JOIN booking.bookings b ON b.id = o.booking_id
		WHERE o.provider_order_id = $1 AND b.traveller_id = platform.as_uuid($2)`, orderID, travellerID).Scan(&bookingID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", &Error{Status: 404, Code: "not-found", Detail: "order not found"}
	}
	if err != nil {
		return "", err
	}
	gp, err := s.provider.FetchPayment(ctx, paymentID)
	if err != nil {
		return "", fmt.Errorf("fetch payment: %w", err)
	}
	if gp.OrderID != orderID {
		return "", &Error{Status: 400, Code: "invalid-signature", Detail: "the payment is not for this order"}
	}
	return bookingID, s.recordPayment(ctx, gp)
}

// recordPayment books a captured payment (capturing it first if needed).
// Safe to call any number of times for the same payment.
func (s *Service) recordPayment(ctx context.Context, gp GatewayPayment) error {
	if gp.Status == "authorized" {
		if err := s.provider.CapturePayment(ctx, gp.ID, gp.Amount); err != nil {
			return fmt.Errorf("capture: %w", err)
		}
		gp.Status = "captured"
	}
	if gp.Status != "captured" && gp.Status != "refunded" {
		return &Error{Status: 402, Code: "payment-not-completed", Detail: "the payment has not gone through (" + gp.Status + ")"}
	}
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error { return s.recordPaymentTx(ctx, tx, gp) })
	s.kick()
	return err
}

func (s *Service) recordPaymentTx(ctx context.Context, tx *sql.Tx, gp GatewayPayment) error {
	var orderID, bookingID, status string
	var amount int64
	err := tx.QueryRowContext(ctx, `
		SELECT id::text, booking_id::text, status, amount_paise FROM payment.orders
		WHERE provider_order_id = $1 FOR UPDATE`, gp.OrderID).Scan(&orderID, &bookingID, &status, &amount)
	if errors.Is(err, sql.ErrNoRows) {
		s.log.Warn("payment for an unknown order", "order", gp.OrderID, "payment", gp.ID)
		return nil
	}
	if err != nil {
		return err
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM payment.payments WHERE provider_payment_id = $1)`, gp.ID).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil // already booked
	}
	if gp.Amount != amount || (gp.Currency != "" && gp.Currency != "INR") {
		s.log.Error("payment amount differs from order", "order", gp.OrderID, "payment", gp.ID, "want", amount, "got", gp.Amount)
		return fmt.Errorf("payment %s amount %d differs from order %d", gp.ID, gp.Amount, amount)
	}
	var already bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM payment.payments WHERE booking_id = $1::uuid AND NOT stray)`, bookingID).Scan(&already); err != nil {
		return err
	}
	var buddyID string
	if err := tx.QueryRowContext(ctx, `SELECT buddy_id::text FROM booking.bookings WHERE id = $1::uuid`, bookingID).Scan(&buddyID); err != nil {
		return err
	}
	if already {
		// A second payment for the same trip (two Checkout attempts both
		// went through). Keep nothing: refund it in full.
		return s.strayPayment(ctx, tx, bookingID, orderID, gp, "duplicate_payment")
	}
	commission, share := s.split(gp.Amount)
	var payID string
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO payment.payments (booking_id, order_id, provider_payment_id, amount_paise, commission_paise, method, captured_at)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7) RETURNING id::text`,
		bookingID, orderID, gp.ID, gp.Amount, commission, gp.Method, time.Unix(gp.CreatedAt, 0)).Scan(&payID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE payment.orders SET status = 'paid' WHERE id = $1::uuid`, orderID); err != nil {
		return err
	}
	if _, err := post(ctx, tx, bookingID, "payment_captured", gp.ID,
		dr("gateway", "", gp.Amount), cr("commission", "", commission), cr("buddy_held", buddyID, share)); err != nil {
		return err
	}
	transferStatus := "awaiting_account"
	var hasAccount bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM payment.payout_accounts WHERE user_id = $1::uuid)`, buddyID).Scan(&hasAccount); err != nil {
		return err
	}
	if hasAccount {
		transferStatus = "to_create"
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO payment.transfers (payment_id, booking_id, buddy_id, amount_paise, status)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5)`, payID, bookingID, buddyID, share, transferStatus); err != nil {
		return err
	}
	confirmed, err := s.bookings.ConfirmPaid(ctx, tx, bookingID, gp.ID)
	if err != nil {
		return err
	}
	if !confirmed {
		// Paid after the trip expired or was cancelled: refund in full.
		return s.refundTx(ctx, tx, bookingID, gp.Amount, "paid_after_close")
	}
	return nil
}

// strayPayment records a payment that cannot be used and refunds it in
// full. It never touches the booking or the buddy's share.
func (s *Service) strayPayment(ctx context.Context, tx *sql.Tx, bookingID, orderID string, gp GatewayPayment, reason string) error {
	var payID string
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO payment.payments (booking_id, order_id, provider_payment_id, amount_paise, commission_paise, method,
		                              captured_at, stray, refunded_paise)
		VALUES ($1::uuid, $2::uuid, $3, $4, 0, $5, $6, true, $4) RETURNING id::text`,
		bookingID, orderID, gp.ID, gp.Amount, gp.Method, time.Unix(gp.CreatedAt, 0)).Scan(&payID); err != nil {
		return err
	}
	if _, err := post(ctx, tx, bookingID, "payment_captured", gp.ID, dr("gateway", "", gp.Amount), cr("refund_due", "", gp.Amount)); err != nil {
		return err
	}
	var refundID string
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO payment.refunds (payment_id, booking_id, amount_paise, reason) VALUES ($1::uuid, $2::uuid, $3, $4)
		RETURNING id::text`, payID, bookingID, gp.Amount, reason).Scan(&refundID); err != nil {
		return err
	}
	_, err := post(ctx, tx, bookingID, "refund", refundID, dr("refund_due", "", gp.Amount), cr("gateway", "", gp.Amount))
	return err
}

// --- refunds and the buddy's share ------------------------------------------------

// RefundPolicy is the share of the price refunded when a paid trip is
// cancelled, in percent.
func RefundPolicy(cancelledBy string, hoursBefore float64) int {
	if cancelledBy != "traveller" {
		return 100 // the buddy, support or the system cancelled
	}
	switch {
	case hoursBefore >= 48:
		return 100
	case hoursBefore >= 24:
		return 50
	}
	return 0
}

// OnCancelled implements booking.Payments.
func (s *Service) OnCancelled(ctx context.Context, tx *sql.Tx, bookingID, cancelledBy, _ string, hoursBefore float64) error {
	var total int64
	err := tx.QueryRowContext(ctx, `SELECT amount_paise FROM payment.payments WHERE booking_id = $1::uuid AND NOT stray`, bookingID).Scan(&total)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // never paid
	}
	if err != nil {
		return err
	}
	refund := total * int64(RefundPolicy(cancelledBy, hoursBefore)) / 100
	if refund > 0 {
		if err := s.refundTx(ctx, tx, bookingID, refund, "cancelled_by_"+cancelledBy); err != nil {
			return err
		}
	}
	// Whatever the buddy keeps (a late cancellation fee) is theirs now.
	_, err = tx.ExecContext(ctx, `
		UPDATE payment.transfers SET release_at = $2 WHERE booking_id = $1::uuid AND release_at IS NULL`, bookingID, s.now())
	return err
}

// OnCompleted implements booking.Payments.
func (s *Service) OnCompleted(ctx context.Context, tx *sql.Tx, bookingID string, releaseAt time.Time) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE payment.transfers SET release_at = $2 WHERE booking_id = $1::uuid`, bookingID, releaseAt)
	return err
}

// refundTx refunds part or all of a booking's payment. What the traveller
// does not get back is split like the original price: the buddy keeps
// their share of it, the platform its commission. The buddy's transfer
// gives back the rest.
func (s *Service) refundTx(ctx context.Context, tx *sql.Tx, bookingID string, refund int64, reason string) error {
	var payID, buddyID string
	var total, commission, refunded int64
	if err := tx.QueryRowContext(ctx, `
		SELECT p.id::text, b.buddy_id::text, p.amount_paise, p.commission_paise, p.refunded_paise
		FROM payment.payments p JOIN booking.bookings b ON b.id = p.booking_id
		WHERE p.booking_id = $1::uuid AND NOT p.stray FOR UPDATE OF p`, bookingID).Scan(&payID, &buddyID, &total, &commission, &refunded); err != nil {
		return err
	}
	if refund <= 0 || refunded+refund > total {
		return invalid("amount", fmt.Sprintf("must be between 1 and %d paise", total-refunded))
	}
	// After this refund, what is kept in total and the buddy's part of it.
	kept := total - refunded - refund
	_, buddyKeeps := s.split(kept)
	var trID, trStatus string
	var trAmount, trReversed, trPending int64
	if err := tx.QueryRowContext(ctx, `
		SELECT id::text, status, amount_paise, reversed_paise, reverse_pending FROM payment.transfers
		WHERE booking_id = $1::uuid FOR UPDATE`, bookingID).Scan(&trID, &trStatus, &trAmount, &trReversed, &trPending); err != nil {
		return err
	}
	buddyNow := trAmount - trReversed - trPending
	if trStatus == "released" || trStatus == "settled" {
		// Already paid out to the buddy: the platform bears the refund.
		buddyKeeps = buddyNow
	}
	fromBuddy := buddyNow - buddyKeeps
	if fromBuddy < 0 {
		fromBuddy = 0
	}
	fromPlatform := refund - fromBuddy
	switch {
	case fromBuddy == 0:
	case trStatus == "awaiting_account" || trStatus == "to_create":
		// Not sent yet: just send less.
		st := trStatus
		if trAmount-fromBuddy == 0 {
			st = "reversed"
		}
		if _, err := tx.ExecContext(ctx, `UPDATE payment.transfers SET amount_paise = amount_paise - $2, status = $3 WHERE id = $1::uuid`,
			trID, fromBuddy, st); err != nil {
			return err
		}
	default:
		if _, err := tx.ExecContext(ctx, `UPDATE payment.transfers SET reverse_pending = reverse_pending + $2 WHERE id = $1::uuid`,
			trID, fromBuddy); err != nil {
			return err
		}
	}
	var refundID string
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO payment.refunds (payment_id, booking_id, amount_paise, reason) VALUES ($1::uuid, $2::uuid, $3, $4)
		RETURNING id::text`, payID, bookingID, refund, reason).Scan(&refundID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE payment.payments SET refunded_paise = refunded_paise + $2 WHERE id = $1::uuid`, payID, refund); err != nil {
		return err
	}
	_, err := post(ctx, tx, bookingID, "refund", refundID,
		dr("buddy_held", buddyID, fromBuddy), dr("commission", "", fromPlatform), cr("gateway", "", refund))
	return err
}

// RefundPreview tells the traveller what they would get back if they
// cancelled now.
func (s *Service) RefundPreview(ctx context.Context, userID, bookingID string) (map[string]any, error) {
	var status, traveller, buddy string
	var start time.Time
	var paid sql.NullInt64
	err := s.pool.QueryRowContext(ctx, `
		SELECT b.status, b.traveller_id::text, b.buddy_id::text, b.start_at, p.amount_paise - p.refunded_paise
		FROM booking.bookings b LEFT JOIN payment.payments p ON p.booking_id = b.id AND NOT p.stray
		WHERE b.id = platform.as_uuid($1)`, bookingID).Scan(&status, &traveller, &buddy, &start, &paid)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && userID != traveller && userID != buddy) {
		return nil, errBookingNotFound
	}
	if err != nil {
		return nil, err
	}
	role := "traveller"
	if userID == buddy {
		role = "buddy"
	}
	pct := 0
	var amount int64
	if paid.Valid && status == "confirmed" {
		pct = RefundPolicy(role, start.Sub(s.now()).Hours())
		amount = paid.Int64 * int64(pct) / 100
	}
	return map[string]any{
		"paid":          map[string]any{"amountMinor": paid.Int64, "currency": "INR"},
		"refundPercent": pct, "refund": map[string]any{"amountMinor": amount, "currency": "INR"},
		"policy": "Travellers: full refund 48 hours or more before the start, half from 24 to 48 hours, none later. " +
			"If the buddy cancels or the trip doesn't happen, the refund is full.",
	}, nil
}

// ResolveDispute closes a disputed trip with a refund of refundAmount
// (0 for none) and releases what is left to the buddy at once.
func (s *Service) ResolveDispute(ctx context.Context, adminID, bookingID string, refundAmount int64, note string) error {
	if len(note) < 5 || len(note) > 500 {
		return invalid("note", "must explain the resolution (5 to 500 characters)")
	}
	if refundAmount < 0 {
		return invalid("refundAmountMinor", "cannot be negative")
	}
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		if err := s.bookings.ResolveDispute(ctx, tx, adminID, bookingID, note); err != nil {
			return err
		}
		if refundAmount > 0 {
			if err := s.refundTx(ctx, tx, bookingID, refundAmount, "dispute_resolution"); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE payment.transfers SET release_at = $2 WHERE booking_id = $1::uuid`, bookingID, s.now()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO platform.audit_log (actor_user_id, actor_role, action, target_type, target_id, metadata)
			VALUES ($1::uuid, 'admin', 'booking.dispute_resolved', 'booking', $2, jsonb_build_object('refund', $3::bigint, 'note', $4::text))`,
			adminID, bookingID, refundAmount, note)
		return err
	})
	s.kick()
	return err
}
