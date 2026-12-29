package payment

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"travelbuddy/api/internal/platform/db"
)

// ErrBadSignature means the webhook was not signed with our secret.
var ErrBadSignature = errors.New("payment: webhook signature invalid")

type webhookBody struct {
	Event   string `json:"event"`
	Payload struct {
		Payment struct {
			Entity GatewayPayment `json:"entity"`
		} `json:"payment"`
		Refund struct {
			Entity struct {
				ID        string `json:"id"`
				PaymentID string `json:"payment_id"`
				Amount    int64  `json:"amount"`
				Status    string `json:"status"`
			} `json:"entity"`
		} `json:"refund"`
	} `json:"payload"`
}

// HandleWebhook verifies and applies one Razorpay webhook. A delivery seen
// before is acknowledged and ignored. Returning an error makes Razorpay
// retry later.
func (s *Service) HandleWebhook(ctx context.Context, eventID string, body []byte, signature string) error {
	if !s.provider.WebhookSignatureValid(body, signature) {
		return ErrBadSignature
	}
	if eventID == "" { // older deliveries: fall back to the body's hash
		sum := sha256.Sum256(body)
		eventID = "sha256:" + hex.EncodeToString(sum[:])
	}
	var w webhookBody
	if err := json.Unmarshal(body, &w); err != nil {
		return nil // signed but unreadable: nothing to retry
	}
	p := w.Payload.Payment.Entity
	isPayment := (w.Event == "payment.captured" || w.Event == "payment.authorized" || w.Event == "order.paid") && p.ID != ""
	if isPayment && p.Status == "authorized" {
		// Capture before recording; if it fails Razorpay retries the event.
		if err := s.provider.CapturePayment(ctx, p.ID, p.Amount); err != nil {
			return err
		}
		p.Status = "captured"
	}
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO payment.webhook_events (event_id, event) VALUES ($1, $2) ON CONFLICT DO NOTHING`, eventID, w.Event)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil // a redelivery
		}
		switch {
		case isPayment && p.Status == "captured":
			return s.recordPaymentTx(ctx, tx, p)
		case w.Event == "refund.processed":
			_, err := tx.ExecContext(ctx, `
				UPDATE payment.refunds SET status = 'processed', processed_at = coalesce(processed_at, now())
				WHERE provider_refund_id = $1`, w.Payload.Refund.Entity.ID)
			return err
		case w.Event == "refund.failed":
			s.log.Error("refund failed at Razorpay; needs attention", "refund", w.Payload.Refund.Entity.ID)
			_, err := tx.ExecContext(ctx, `
				UPDATE payment.refunds SET status = 'failed', last_error = 'refund.failed webhook' WHERE provider_refund_id = $1`,
				w.Payload.Refund.Entity.ID)
			return err
		case w.Event == "payment.failed":
			s.log.Info("payment attempt failed", "payment", p.ID, "order", p.OrderID)
			// Tell the traveller, so they can try again before the request expires.
			var bookingID, travellerID string
			err := tx.QueryRowContext(ctx, `
				SELECT o.booking_id::text, b.traveller_id::text
				FROM payment.orders o JOIN booking.bookings b ON b.id = o.booking_id
				WHERE o.provider_order_id = $1 AND o.status = 'created'`, p.OrderID).Scan(&bookingID, &travellerID)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			return outbox(ctx, tx, "payment.failed", bookingID, map[string]any{
				"bookingId": bookingID, "travellerId": travellerID, "amount": p.Amount, "reason": p.ErrorDescription,
			})
		}
		return nil
	})
	s.kick()
	return err
}
