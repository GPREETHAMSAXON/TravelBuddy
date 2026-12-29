package payment

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"travelbuddy/api/internal/platform/db"
	"travelbuddy/api/internal/platform/metrics"
)

// RunOnce moves money that is due to move: creates the buddy's transfers,
// reverses parts of them for refunds, issues refunds and releases holds.
// Each step first asks Razorpay whether it already happened (by our ID in
// the notes or receipt), so a crash between Razorpay's answer and our
// commit never makes it happen twice. Several instances may run it.
func (s *Service) RunOnce(ctx context.Context) (int, error) {
	total := 0
	for _, step := range []func(context.Context) (int, error){s.createTransfers, s.reverseTransfers, s.issueRefunds, s.releaseTransfers} {
		n, err := step(ctx)
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// claim locks up to 20 rows matching where and runs fn on each in its own
// transaction; a failure is recorded on the row and the rest carry on.
func (s *Service) claim(ctx context.Context, table, where string, args []any, fn func(*sql.Tx, string) error) (int, error) {
	rows, err := s.pool.QueryContext(ctx, `SELECT id::text FROM payment.`+table+` WHERE `+where+` ORDER BY created_at LIMIT 20`, args...)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	done := 0
	for _, id := range ids {
		err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
			var got string
			// Re-check under lock; another instance may have done it.
			// The ID goes last so where's own placeholders keep their numbers.
			err := tx.QueryRowContext(ctx, `SELECT id::text FROM payment.`+table+` WHERE (`+where+`) AND id = $`+
				fmt.Sprint(len(args)+1)+`::uuid FOR UPDATE SKIP LOCKED`, append(append([]any{}, args...), id)...).Scan(&got)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			return fn(tx, id)
		})
		if err != nil {
			s.log.Warn("payment step failed; will retry", "table", table, "id", id, "error", err)
			metrics.Count("PaymentStepFailed", 1, "Table", table)
			_, _ = s.pool.ExecContext(ctx, `UPDATE payment.`+table+` SET last_error = $2 WHERE id = $1::uuid`, id, trim(err.Error()))
			continue
		}
		done++
	}
	return done, nil
}

func trim(s string) string {
	if len(s) > 500 {
		return s[:500]
	}
	return s
}

func (s *Service) createTransfers(ctx context.Context) (int, error) {
	return s.claim(ctx, "transfers", `status = 'to_create'`, nil, func(tx *sql.Tx, id string) error {
		var payRef, account, bookingID string
		var amount int64
		if err := tx.QueryRowContext(ctx, `
			SELECT p.provider_payment_id, a.provider_account_id, t.booking_id::text, t.amount_paise
			FROM payment.transfers t JOIN payment.payments p ON p.id = t.payment_id
			JOIN payment.payout_accounts a ON a.user_id = t.buddy_id
			WHERE t.id = $1::uuid`, id).Scan(&payRef, &account, &bookingID, &amount); err != nil {
			return err
		}
		if amount == 0 {
			_, err := tx.ExecContext(ctx, `UPDATE payment.transfers SET status = 'reversed' WHERE id = $1::uuid`, id)
			return err
		}
		// Made already, before a crash?
		existing, err := s.provider.PaymentTransfers(ctx, payRef)
		if err != nil {
			return err
		}
		var trID string
		for _, t := range existing {
			if t.Notes["transferId"] == id {
				trID = t.ID
			}
		}
		if trID == "" {
			trID, err = s.provider.CreateTransfer(ctx, payRef, account, amount, map[string]string{"transferId": id, "bookingId": bookingID})
			if err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE payment.transfers SET provider_transfer_id = $2, status = 'held', last_error = NULL WHERE id = $1::uuid`, id, trID)
		return err
	})
}

func (s *Service) reverseTransfers(ctx context.Context) (int, error) {
	return s.claim(ctx, "transfers", `reverse_pending > 0 AND provider_transfer_id IS NOT NULL`, nil, func(tx *sql.Tx, id string) error {
		var trID string
		var amount, reversed, pending int64
		if err := tx.QueryRowContext(ctx, `
			SELECT provider_transfer_id, amount_paise, reversed_paise, reverse_pending FROM payment.transfers WHERE id = $1::uuid`, id).
			Scan(&trID, &amount, &reversed, &pending); err != nil {
			return err
		}
		// Razorpay keeps the reversed total: only ask for what is missing.
		g, err := s.provider.FetchTransfer(ctx, trID)
		if err != nil {
			return err
		}
		if missing := reversed + pending - g.AmountReversed; missing > 0 {
			if err := s.provider.ReverseTransfer(ctx, trID, missing); err != nil {
				return err
			}
		}
		status := "held"
		if reversed+pending == amount {
			status = "reversed"
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE payment.transfers SET reversed_paise = reversed_paise + reverse_pending, reverse_pending = 0,
			       status = CASE WHEN status IN ('held', 'to_create') THEN $2 ELSE status END, last_error = NULL
			WHERE id = $1::uuid`, id, status)
		return err
	})
}

func (s *Service) issueRefunds(ctx context.Context) (int, error) {
	// A refund waits until any reversal it needs is done.
	return s.claim(ctx, "refunds", `status = 'pending' AND NOT EXISTS (
		SELECT 1 FROM payment.transfers t WHERE t.payment_id = refunds.payment_id AND t.reverse_pending > 0)`, nil,
		func(tx *sql.Tx, id string) error {
			var payRef, bookingID, traveller string
			var amount int64
			if err := tx.QueryRowContext(ctx, `
				SELECT p.provider_payment_id, r.booking_id::text, b.traveller_id::text, r.amount_paise
				FROM payment.refunds r JOIN payment.payments p ON p.id = r.payment_id
				JOIN booking.bookings b ON b.id = r.booking_id WHERE r.id = $1::uuid`, id).Scan(&payRef, &bookingID, &traveller, &amount); err != nil {
				return err
			}
			existing, err := s.provider.PaymentRefunds(ctx, payRef)
			if err != nil {
				return err
			}
			var g GatewayRefund
			for _, r := range existing {
				if r.Receipt == id {
					g = r
				}
			}
			if g.ID == "" {
				if g, err = s.provider.Refund(ctx, payRef, amount, id); err != nil {
					return err
				}
			}
			status := "initiated"
			switch g.Status {
			case "processed":
				status = "processed"
			case "failed":
				return fmt.Errorf("refund %s failed at the gateway", g.ID)
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE payment.refunds SET provider_refund_id = $2, status = $3, last_error = NULL,
				       processed_at = CASE WHEN $3 = 'processed' THEN now() END
				WHERE id = $1::uuid`, id, g.ID, status); err != nil {
				return err
			}
			return outbox(ctx, tx, "payment.refund_issued", bookingID, map[string]any{
				"bookingId": bookingID, "travellerId": traveller, "amount": amount})
		})
}

func (s *Service) releaseTransfers(ctx context.Context) (int, error) {
	// Held until release time, and never while a problem report is open.
	return s.claim(ctx, "transfers", `status = 'held' AND reverse_pending = 0 AND release_at <= $1
		AND NOT EXISTS (SELECT 1 FROM booking.bookings b WHERE b.id = transfers.booking_id AND b.status = 'disputed')`,
		[]any{s.now()}, func(tx *sql.Tx, id string) error {
			var trID, bookingID, buddyID string
			var net int64
			if err := tx.QueryRowContext(ctx, `
				SELECT provider_transfer_id, booking_id::text, buddy_id::text, amount_paise - reversed_paise
				FROM payment.transfers WHERE id = $1::uuid`, id).Scan(&trID, &bookingID, &buddyID, &net); err != nil {
				return err
			}
			if err := s.provider.ReleaseTransfer(ctx, trID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE payment.transfers SET status = 'released', released_at = now(), last_error = NULL WHERE id = $1::uuid`, id); err != nil {
				return err
			}
			if _, err := post(ctx, tx, bookingID, "release", id, dr("buddy_held", buddyID, net), cr("buddy_released", buddyID, net)); err != nil {
				return err
			}
			return outbox(ctx, tx, "payment.released", bookingID, map[string]any{"bookingId": bookingID, "buddyId": buddyID, "amount": net})
		})
}

// AccountAdded queues transfers that were waiting for the buddy's account.
func (s *Service) accountAdded(ctx context.Context, buddyID string) error {
	_, err := s.pool.ExecContext(ctx, `
		UPDATE payment.transfers SET status = 'to_create' WHERE buddy_id = $1::uuid AND status = 'awaiting_account' AND amount_paise > 0`, buddyID)
	s.kick()
	return err
}
