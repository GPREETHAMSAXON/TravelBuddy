package payment

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"
)

// Money is an amount in paise.
type Money struct {
	AmountMinor int64  `json:"amountMinor"`
	Currency    string `json:"currency"`
}

func inr(v int64) Money { return Money{v, "INR"} }

// --- payout account -----------------------------------------------------------------

// PayoutAccount is where a buddy's earnings settle.
type PayoutAccount struct {
	BeneficiaryName string    `json:"beneficiaryName"`
	AccountLast4    string    `json:"accountLast4"`
	IFSC            string    `json:"ifsc"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"createdAt"`
}

// PayoutInput is the bank account form.
type PayoutInput struct {
	BeneficiaryName string `json:"beneficiaryName"`
	AccountNumber   string `json:"accountNumber"`
	IFSC            string `json:"ifsc"`
	AcceptTerms     bool   `json:"acceptTerms"`
}

var (
	accountRE = regexp.MustCompile(`^[0-9]{9,18}$`)
	ifscRE    = regexp.MustCompile(`^[A-Z]{4}0[A-Z0-9]{6}$`)
	nameRE    = regexp.MustCompile(`^[\p{L} .'-]{4,120}$`)
)

// GetPayoutAccount returns the buddy's account, or nil.
func (s *Service) GetPayoutAccount(ctx context.Context, buddyID string) (*PayoutAccount, error) {
	var a PayoutAccount
	err := s.pool.QueryRowContext(ctx, `
		SELECT beneficiary_name, account_last4, ifsc, status, created_at FROM payment.payout_accounts WHERE user_id = $1::uuid`, buddyID).
		Scan(&a.BeneficiaryName, &a.AccountLast4, &a.IFSC, &a.Status, &a.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &a, err
}

// SetupPayoutAccount creates the buddy's Razorpay linked account with their
// bank account. The full account number goes to Razorpay only.
func (s *Service) SetupPayoutAccount(ctx context.Context, buddyID string, in PayoutInput) (*PayoutAccount, error) {
	in.BeneficiaryName = strings.Join(strings.Fields(in.BeneficiaryName), " ")
	in.AccountNumber = strings.ReplaceAll(strings.TrimSpace(in.AccountNumber), " ", "")
	in.IFSC = strings.ToUpper(strings.TrimSpace(in.IFSC))
	switch {
	case !in.AcceptTerms:
		return nil, invalid("acceptTerms", "must be true: payouts are made through Razorpay Route under its terms")
	case !nameRE.MatchString(in.BeneficiaryName):
		return nil, invalid("beneficiaryName", "must be the name on the bank account, 4 to 120 letters")
	case !accountRE.MatchString(in.AccountNumber):
		return nil, invalid("accountNumber", "must be 9 to 18 digits")
	case !ifscRE.MatchString(in.IFSC):
		return nil, invalid("ifsc", "must look like HDFC0001234")
	}
	if existing, err := s.GetPayoutAccount(ctx, buddyID); err != nil {
		return nil, err
	} else if existing != nil {
		return nil, &Error{Status: 409, Code: "payout-account-exists", Detail: "a payout account is already set up; contact support to change it"}
	}
	var verified bool
	var email, phone string
	if err := s.pool.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM verification.badges WHERE user_id = u.id AND badge = 'verified_buddy' AND revoked_at IS NULL),
		       coalesce(u.email::text, ''), coalesce(u.phone_e164, '')
		FROM identity.users u WHERE u.id = $1::uuid`, buddyID).Scan(&verified, &email, &phone); err != nil {
		return nil, err
	}
	if !verified {
		return nil, &Error{Status: 409, Code: "verification-required", Detail: "verify your identity before adding a payout account"}
	}
	id, status, err := s.provider.CreateLinkedAccount(ctx, LinkedAccount{ReferenceID: buddyID, Email: email, Phone: phone,
		BeneficiaryName: in.BeneficiaryName, AccountNumber: in.AccountNumber, IFSC: in.IFSC})
	var pe *ProviderError
	if errors.As(err, &pe) && pe.Status < 500 {
		return nil, &Error{Status: 422, Code: "payout-account-rejected", Detail: "Razorpay did not accept these details: " + pe.Description}
	}
	if err != nil {
		return nil, err
	}
	if _, err := s.pool.ExecContext(ctx, `
		INSERT INTO payment.payout_accounts (user_id, provider_account_id, beneficiary_name, account_last4, ifsc, status)
		VALUES ($1::uuid, $2, $3, $4, $5, $6)`, buddyID, id, in.BeneficiaryName, in.AccountNumber[len(in.AccountNumber)-4:], in.IFSC, status); err != nil {
		return nil, err
	}
	if _, err := s.pool.ExecContext(ctx, `
		INSERT INTO platform.audit_log (actor_user_id, actor_role, action, target_type, target_id)
		VALUES ($1::uuid, 'user', 'payout_account.created', 'user', $1)`, buddyID); err != nil {
		return nil, err
	}
	if err := s.accountAdded(ctx, buddyID); err != nil {
		return nil, err
	}
	return s.GetPayoutAccount(ctx, buddyID)
}

// --- earnings -----------------------------------------------------------------------

// DayAmount is earnings on one day.
type DayAmount struct {
	Date   string `json:"date"`
	Amount Money  `json:"amount"`
}

// Earnings is the buddy's earnings screen, read from the ledger.
type Earnings struct {
	// Held: trips not finished, or finished less than 72 hours ago.
	OnHold Money `json:"onHold"`
	// Released to the buddy, on its way to their bank.
	Processing Money `json:"processing"`
	// Settled into their bank account.
	PaidOut  Money `json:"paidOut"`
	Lifetime Money `json:"lifetime"`
	Period   struct {
		Name   string      `json:"name"`
		From   string      `json:"from"`
		Earned Money       `json:"earned"`
		Trips  int         `json:"trips"`
		ByDay  []DayAmount `json:"byDay"`
	} `json:"period"`
	PayoutAccount   *PayoutAccount `json:"payoutAccount"`
	CommissionShare int            `json:"commissionPercent"`
}

// Earnings computes the buddy's earnings. period: week, month, year or all.
func (s *Service) Earnings(ctx context.Context, buddyID, period string) (Earnings, error) {
	var e Earnings
	now := s.now().In(ist)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, ist)
	var from time.Time
	switch period {
	case "", "month":
		period, from = "month", time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, ist)
	case "week":
		from = today.AddDate(0, 0, -int((today.Weekday()+6)%7)) // since Monday
	case "year":
		from = time.Date(now.Year(), 1, 1, 0, 0, 0, 0, ist)
	case "all":
		from = time.Date(2000, 1, 1, 0, 0, 0, 0, ist)
	default:
		return e, invalid("period", "must be week, month, year or all")
	}
	var held, released, paid int64
	if err := s.pool.QueryRowContext(ctx, `
		SELECT coalesce(sum(credit_paise - debit_paise) FILTER (WHERE x.account = 'buddy_held'), 0),
		       coalesce(sum(credit_paise - debit_paise) FILTER (WHERE x.account = 'buddy_released'), 0),
		       coalesce(sum(debit_paise) FILTER (WHERE x.account = 'buddy_released' AND j.kind = 'settled'), 0)
		FROM payment.postings x JOIN payment.journal j ON j.id = x.journal_id
		WHERE x.user_id = $1::uuid`, buddyID).Scan(&held, &released, &paid); err != nil {
		return e, err
	}
	e.OnHold, e.Processing, e.PaidOut, e.Lifetime = inr(held), inr(released), inr(paid), inr(held+released+paid)
	e.Period.Name, e.Period.From = period, from.Format("2006-01-02")
	// Earned per day: shares booked, less what refunds took back.
	rows, err := s.pool.QueryContext(ctx, `
		SELECT to_char(j.created_at AT TIME ZONE 'Asia/Kolkata', 'YYYY-MM-DD') d, sum(x.credit_paise - x.debit_paise)
		FROM payment.postings x JOIN payment.journal j ON j.id = x.journal_id
		WHERE x.user_id = $1::uuid AND x.account = 'buddy_held' AND j.kind IN ('payment_captured', 'refund') AND j.created_at >= $2
		GROUP BY d ORDER BY d`, buddyID, from)
	if err != nil {
		return e, err
	}
	defer rows.Close()
	e.Period.ByDay = []DayAmount{}
	var sum int64
	for rows.Next() {
		var d DayAmount
		var v int64
		if err := rows.Scan(&d.Date, &v); err != nil {
			return e, err
		}
		d.Amount = inr(v)
		sum += v
		e.Period.ByDay = append(e.Period.ByDay, d)
	}
	e.Period.Earned = inr(sum)
	if err := s.pool.QueryRowContext(ctx, `
		SELECT count(*) FROM booking.bookings WHERE buddy_id = $1::uuid AND status = 'completed' AND completed_at >= $2`,
		buddyID, from).Scan(&e.Period.Trips); err != nil {
		return e, err
	}
	e.CommissionShare = s.cfg.CommissionPercent
	e.PayoutAccount, err = s.GetPayoutAccount(ctx, buddyID)
	return e, err
}

// Payout is one trip's money on its way to the buddy.
type Payout struct {
	ID         string     `json:"id"`
	BookingID  string     `json:"bookingId"`
	Reference  string     `json:"bookingReference"`
	TripDate   string     `json:"tripDate"`
	Amount     Money      `json:"amount"`
	Status     string     `json:"status"` // waiting_for_bank_details | on_hold | processing | paid | refunded
	ReleaseAt  *time.Time `json:"releaseAt"`
	ReleasedAt *time.Time `json:"releasedAt"`
	PaidAt     *time.Time `json:"paidAt"`
}

var payoutStatus = map[string]string{
	"awaiting_account": "waiting_for_bank_details", "to_create": "on_hold", "held": "on_hold",
	"released": "processing", "settled": "paid", "reversed": "refunded",
}

// Payouts lists the buddy's payouts, newest first.
func (s *Service) Payouts(ctx context.Context, buddyID string, limit int) ([]Payout, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.pool.QueryContext(ctx, `
		SELECT t.id::text, b.id::text, b.reference, to_char(b.start_at AT TIME ZONE 'Asia/Kolkata', 'YYYY-MM-DD'),
		       t.amount_paise - t.reversed_paise - t.reverse_pending, t.status, t.release_at, t.released_at, t.settled_at
		FROM payment.transfers t JOIN booking.bookings b ON b.id = t.booking_id
		WHERE t.buddy_id = $1::uuid ORDER BY t.created_at DESC LIMIT $2`, buddyID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Payout{}
	for rows.Next() {
		var p Payout
		var amount int64
		var status string
		var rel, relAt, paid sql.NullTime
		if err := rows.Scan(&p.ID, &p.BookingID, &p.Reference, &p.TripDate, &amount, &status, &rel, &relAt, &paid); err != nil {
			return nil, err
		}
		p.Amount, p.Status = inr(amount), payoutStatus[status]
		if rel.Valid {
			p.ReleaseAt = &rel.Time
		}
		if relAt.Valid {
			p.ReleasedAt = &relAt.Time
		}
		if paid.Valid {
			p.PaidAt = &paid.Time
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Dashboard is the buddy home screen summary.
type Dashboard struct {
	Requests      int      `json:"pendingRequests"`
	Upcoming      int      `json:"upcomingTrips"`
	Completed     int      `json:"completedTrips"`
	Earnings      Money    `json:"totalEarnings"`
	ThisMonth     Money    `json:"thisMonth"`
	OnHold        Money    `json:"onHold"`
	Rating        *float64 `json:"rating"`
	ReviewCount   int      `json:"reviewCount"`
	Verified      bool     `json:"verified"`
	PayoutAccount bool     `json:"hasPayoutAccount"`
	HourlyRate    *Money   `json:"hourlyRate"`
}

// BuddyDashboard assembles the dashboard.
func (s *Service) BuddyDashboard(ctx context.Context, buddyID string) (Dashboard, error) {
	var d Dashboard
	var rating sql.NullFloat64
	var rate sql.NullInt64
	if err := s.pool.QueryRowContext(ctx, `
		SELECT (SELECT count(*) FROM booking.bookings WHERE buddy_id = u.id AND status = 'requested'),
		       (SELECT count(*) FROM booking.bookings WHERE buddy_id = u.id AND status IN ('accepted', 'confirmed', 'in_progress')),
		       (SELECT count(*) FROM booking.bookings WHERE buddy_id = u.id AND status = 'completed'),
		       (SELECT average::float8 FROM review.ratings WHERE user_id = u.id AND role = 'buddy'),
		       coalesce((SELECT count FROM review.ratings WHERE user_id = u.id AND role = 'buddy'), 0),
		       EXISTS (SELECT 1 FROM verification.badges WHERE user_id = u.id AND badge = 'verified_buddy' AND revoked_at IS NULL
		               AND (expires_at IS NULL OR expires_at > now())),
		       EXISTS (SELECT 1 FROM payment.payout_accounts WHERE user_id = u.id),
		       (SELECT hourly_rate_paise FROM profile.buddies WHERE user_id = u.id)
		FROM identity.users u WHERE u.id = $1::uuid`, buddyID).
		Scan(&d.Requests, &d.Upcoming, &d.Completed, &rating, &d.ReviewCount, &d.Verified, &d.PayoutAccount, &rate); err != nil {
		return d, err
	}
	if rating.Valid {
		d.Rating = &rating.Float64
	}
	if rate.Valid {
		r := inr(rate.Int64)
		d.HourlyRate = &r
	}
	e, err := s.Earnings(ctx, buddyID, "month")
	if err != nil {
		return d, err
	}
	d.Earnings, d.ThisMonth, d.OnHold = e.Lifetime, e.Period.Earned, e.OnHold
	return d, nil
}
