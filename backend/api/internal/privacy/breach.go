package privacy

import (
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Breach notices (DPDP Rules 2025, rule 7(1)): after a personal data
// breach, every affected person is told, by their registered contact,
// what happened, what it means for them, what we did and what they can do.
// This file only picks recipients, sends the notice and keeps the record
// the Board's detailed report asks for; deciding that a breach happened
// and writing the notice are people's work (see the breach plan).

// Mailer is the email channel (notification.Email satisfies it).
type Mailer interface {
	SendEmail(ctx context.Context, to, subject, body string) error
}

// Recipient is one affected person with an email address.
type Recipient struct {
	UserID string
	Name   string
	Email  string
}

// BreachNotice is the text sent to each recipient. {name} in Body is
// replaced with the person's display name.
type BreachNotice struct {
	Subject string
	Body    string
}

// Validate checks the notice says enough to be sent.
func (n BreachNotice) Validate() error {
	if s := strings.TrimSpace(n.Subject); s == "" || len(s) > 150 || strings.ContainsAny(s, "\r\n") {
		return errors.New("subject: one line, 1 to 150 characters")
	}
	if len(strings.TrimSpace(n.Body)) < 200 {
		return errors.New("body: under 200 characters is too short to cover what rule 7(1) asks for (what happened, consequences, what we did, what to do, a contact)")
	}
	return nil
}

// BreachRecipients returns the people to notify: everyone with an
// account and an email ("all"), or the listed user IDs or emails. People
// without an email are returned in noEmail so they can be reached another
// way (push or SMS).
func BreachRecipients(ctx context.Context, db *sql.DB, all bool, ids []string) (with []Recipient, noEmail []string, err error) {
	q := `SELECT id::text, display_name, coalesce(email::text, '') FROM identity.users WHERE status <> 'deleted'`
	var args []any
	if !all {
		if len(ids) == 0 {
			return nil, nil, errors.New("no recipients: pass all, or a list of user IDs or emails")
		}
		q += ` AND (id::text = ANY($1) OR lower(email::text) = ANY($1))`
		lower := make([]string, len(ids))
		for i, v := range ids {
			lower[i] = strings.ToLower(strings.TrimSpace(v))
		}
		args = append(args, "{"+quoteArray(lower)+"}")
	}
	rows, err := db.QueryContext(ctx, q+` ORDER BY created_at`, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Recipient
		if err := rows.Scan(&r.UserID, &r.Name, &r.Email); err != nil {
			return nil, nil, err
		}
		if r.Email == "" {
			noEmail = append(noEmail, r.UserID)
			continue
		}
		with = append(with, r)
	}
	return with, noEmail, rows.Err()
}

func quoteArray(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		s = strings.ReplaceAll(s, `\`, `\\`)
		q[i] = `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return strings.Join(q, ",")
}

// SendBreachNotices emails each recipient, pausing between messages so
// the mail provider's limits hold (Gmail allows a few hundred a day), and
// writes one CSV row per person: the proof of intimation for the Board.
// It stops early, with what it has written so far, if ctx ends.
func SendBreachNotices(ctx context.Context, m Mailer, rs []Recipient, n BreachNotice, gap time.Duration, record io.Writer) (sent, failed int, err error) {
	if err := n.Validate(); err != nil {
		return 0, 0, err
	}
	w := csv.NewWriter(record)
	_ = w.Write([]string{"user_id", "email", "sent_at_utc", "result"})
	for i, r := range rs {
		if i > 0 && gap > 0 {
			select {
			case <-ctx.Done():
				w.Flush()
				return sent, failed, ctx.Err()
			case <-time.After(gap):
			}
		}
		body := strings.ReplaceAll(n.Body, "{name}", r.Name)
		result := "sent"
		if e := m.SendEmail(ctx, r.Email, n.Subject, body); e != nil {
			result = "failed: " + e.Error()
			failed++
		} else {
			sent++
		}
		_ = w.Write([]string{r.UserID, r.Email, time.Now().UTC().Format(time.RFC3339), result})
		w.Flush()
	}
	w.Flush()
	return sent, failed, w.Error()
}

// Summary is a one-line count for the console.
func Summary(sent, failed, noEmail int) string {
	return fmt.Sprintf("%d sent, %d failed, %d without an email (reach them by push or SMS)", sent, failed, noEmail)
}
