package payment

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"travelbuddy/api/internal/platform/db"
	"travelbuddy/api/internal/platform/metrics"
)

type reconPay struct {
	id, booking, ref                 string
	amount, commission, rfd, pending int64
	fee                              sql.NullInt64
}

// Mismatch is one difference between our books and Razorpay.
type Mismatch struct {
	BookingID string `json:"bookingId"`
	Ref       string `json:"ref"` // payment or transfer ID
	Kind      string `json:"kind"`
	Ours      int64  `json:"ours"`
	Theirs    int64  `json:"theirs"`
}

// Totals sum the day's money, all in paise.
type Totals struct {
	Captured   int64 `json:"captured"`
	Refunded   int64 `json:"refunded"`
	Fees       int64 `json:"fees"`
	Commission int64 `json:"commission"`
	ToBuddies  int64 `json:"toBuddies"`
}

// Run is one reconciliation.
type Run struct {
	Day        string     `json:"day"`
	Status     string     `json:"status"` // ok | mismatches | failed
	Checked    int        `json:"checked"`
	Mismatches []Mismatch `json:"mismatches"`
	Totals     Totals     `json:"totals"`
	At         time.Time  `json:"at"`
}

var ist = time.FixedZone("IST", 5*3600+1800)

// Reconcile checks every payment captured on day (India time) against
// Razorpay, books gateway fees and settlements it learns about, and checks
// each booking's balance at the gateway to the paisa. It also picks up
// settlements of any released transfer.
func (s *Service) Reconcile(ctx context.Context, day time.Time) (Run, error) {
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, ist)
	run := Run{Day: from.Format("2006-01-02"), Mismatches: []Mismatch{}, At: s.now()}
	if err := s.settlements(ctx); err != nil {
		return run, err
	}
	rows, err := s.pool.QueryContext(ctx, `
		SELECT p.id::text, p.booking_id::text, p.provider_payment_id, p.amount_paise, p.commission_paise, p.fee_paise,
		       (SELECT coalesce(sum(amount_paise), 0) FROM payment.refunds r WHERE r.payment_id = p.id AND r.status IN ('initiated', 'processed')),
		       (SELECT coalesce(sum(amount_paise), 0) FROM payment.refunds r WHERE r.payment_id = p.id AND r.status = 'pending')
		FROM payment.payments p WHERE p.captured_at >= $1 AND p.captured_at < $2 ORDER BY p.captured_at`, from, from.AddDate(0, 0, 1))
	if err != nil {
		return run, err
	}
	var pays []reconPay
	for rows.Next() {
		var p reconPay
		if err := rows.Scan(&p.id, &p.booking, &p.ref, &p.amount, &p.commission, &p.fee, &p.rfd, &p.pending); err != nil {
			rows.Close()
			return run, err
		}
		pays = append(pays, p)
	}
	rows.Close()

	miss := func(m Mismatch) { run.Mismatches = append(run.Mismatches, m) }
	for _, p := range pays {
		run.Checked++
		g, err := s.provider.FetchPayment(ctx, p.ref)
		if err != nil {
			miss(Mismatch{BookingID: p.booking, Ref: p.ref, Kind: "missing_at_gateway"})
			continue
		}
		if g.Amount != p.amount {
			miss(Mismatch{p.booking, p.ref, "amount", p.amount, g.Amount})
		}
		if g.AmountRefunded != p.rfd {
			miss(Mismatch{p.booking, p.ref, "refunded", p.rfd, g.AmountRefunded})
		}
		run.Totals.Captured += g.Amount
		run.Totals.Refunded += g.AmountRefunded
		run.Totals.Fees += g.Fee
		run.Totals.Commission += p.commission
		switch {
		case !p.fee.Valid && g.Fee > 0:
			err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
				if _, err := tx.ExecContext(ctx, `UPDATE payment.payments SET fee_paise = $2 WHERE id = $1::uuid`, p.id, g.Fee); err != nil {
					return err
				}
				_, err := post(ctx, tx, p.booking, "gateway_fee", p.ref, dr("gateway_fees", "", g.Fee), cr("gateway", "", g.Fee))
				return err
			})
			if err != nil {
				return run, err
			}
		case p.fee.Valid && p.fee.Int64 != g.Fee:
			miss(Mismatch{p.booking, p.ref, "fee", p.fee.Int64, g.Fee})
		}

		// The buddy's transfer.
		var trRef sql.NullString
		var trAmount, trReversed int64
		err = s.pool.QueryRowContext(ctx, `
			SELECT provider_transfer_id, amount_paise, reversed_paise FROM payment.transfers WHERE payment_id = $1::uuid`, p.id).
			Scan(&trRef, &trAmount, &trReversed)
		var settled int64
		if err == nil && trRef.Valid {
			gt, err := s.provider.FetchTransfer(ctx, trRef.String)
			switch {
			case err != nil:
				miss(Mismatch{BookingID: p.booking, Ref: trRef.String, Kind: "transfer_missing_at_gateway"})
			default:
				if gt.Amount != trAmount {
					miss(Mismatch{p.booking, trRef.String, "transfer_amount", trAmount, gt.Amount})
				}
				if gt.AmountReversed != trReversed {
					miss(Mismatch{p.booking, trRef.String, "transfer_reversed", trReversed, gt.AmountReversed})
				}
				run.Totals.ToBuddies += gt.Amount - gt.AmountReversed
				if gt.SettlementStatus == "settled" {
					settled = gt.Amount - gt.AmountReversed
				}
			}
		} else if err != nil && err != sql.ErrNoRows {
			return run, err
		}

		// To the paisa: what our ledger says is still at Razorpay for this
		// booking must equal what Razorpay's own figures leave there.
		var ledger int64
		if err := s.pool.QueryRowContext(ctx, `
			SELECT coalesce(sum(debit_paise - credit_paise), 0) FROM payment.postings x
			JOIN payment.journal j ON j.id = x.journal_id
			WHERE j.booking_id = $1::uuid AND x.account = 'gateway'`, p.booking).Scan(&ledger); err != nil {
			return run, err
		}
		// Refunds we have decided but not yet sent are already in the ledger.
		if want := g.Amount - g.AmountRefunded - p.pending - g.Fee - settled; ledger != want && !hasStray(pays, p.booking) {
			miss(Mismatch{p.booking, p.ref, "gateway_balance", ledger, want})
		}
	}
	run.Status = "ok"
	metrics.Count("ReconciliationMismatches", float64(len(run.Mismatches)))
	if len(run.Mismatches) > 0 {
		run.Status = "mismatches"
		s.log.Error("reconciliation found differences", "day", run.Day, "count", len(run.Mismatches))
	}
	b, _ := json.Marshal(run.Mismatches)
	_, err = s.pool.ExecContext(ctx, `
		INSERT INTO payment.reconciliation_runs (day, status, checked, mismatches) VALUES ($1, $2, $3, $4::jsonb)`,
		run.Day, run.Status, run.Checked, string(b))
	return run, err
}

// hasStray reports whether a booking had a stray payment too (its gateway
// balance spans two payments; each is checked on its own).
func hasStray(pays []reconPay, booking string) bool {
	n := 0
	for _, p := range pays {
		if p.booking == booking {
			n++
		}
	}
	return n > 1
}

// settlements marks released transfers that Razorpay has paid out to the
// buddy's bank, and books the money leaving the gateway.
func (s *Service) settlements(ctx context.Context) error {
	rows, err := s.pool.QueryContext(ctx, `
		SELECT id::text, provider_transfer_id FROM payment.transfers WHERE status = 'released' ORDER BY released_at LIMIT 500`)
	if err != nil {
		return err
	}
	type tr struct{ id, ref string }
	var list []tr
	for rows.Next() {
		var t tr
		if err := rows.Scan(&t.id, &t.ref); err != nil {
			rows.Close()
			return err
		}
		list = append(list, t)
	}
	rows.Close()
	for _, t := range list {
		g, err := s.provider.FetchTransfer(ctx, t.ref)
		if err != nil {
			s.log.Warn("could not check a transfer's settlement", "transfer", t.ref, "error", err)
			continue
		}
		if g.SettlementStatus != "settled" {
			continue
		}
		err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
			var booking, buddy string
			var net int64
			err := tx.QueryRowContext(ctx, `
				UPDATE payment.transfers SET status = 'settled', settled_at = now() WHERE id = $1::uuid AND status = 'released'
				RETURNING booking_id::text, buddy_id::text, amount_paise - reversed_paise`, t.id).Scan(&booking, &buddy, &net)
			if err == sql.ErrNoRows {
				return nil
			}
			if err != nil {
				return err
			}
			_, err = post(ctx, tx, booking, "settled", t.id, dr("buddy_released", buddy, net), cr("gateway", "", net))
			return err
		})
		if err != nil {
			return fmt.Errorf("settle %s: %w", t.id, err)
		}
	}
	return nil
}

// Runs lists recent reconciliation runs (admin).
func (s *Service) Runs(ctx context.Context, limit int) ([]Run, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.pool.QueryContext(ctx, `
		SELECT day, status, checked, mismatches::text, created_at FROM payment.reconciliation_runs
		ORDER BY day DESC, created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		var r Run
		var day time.Time
		var mm string
		if err := rows.Scan(&day, &r.Status, &r.Checked, &mm, &r.At); err != nil {
			return nil, err
		}
		r.Day = day.Format("2006-01-02")
		_ = json.Unmarshal([]byte(mm), &r.Mismatches)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReconcileDue runs yesterday's reconciliation once (called hourly).
func (s *Service) ReconcileDue(ctx context.Context) error {
	yesterday := s.now().In(ist).AddDate(0, 0, -1)
	var done bool
	if err := s.pool.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM payment.reconciliation_runs WHERE day = $1)`,
		yesterday.Format("2006-01-02")).Scan(&done); err != nil {
		return err
	}
	if done {
		return nil
	}
	_, err := s.Reconcile(ctx, yesterday)
	return err
}
