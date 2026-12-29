package review

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"travelbuddy/api/internal/media"
)

// Windows for writing and editing a review.
const (
	WriteWindow = 14 * 24 * time.Hour // after the trip completes
	EditWindow  = 7 * 24 * time.Hour  // after the review is first written
	MaxBody     = 1000
)

// Error is a review error with an HTTP mapping.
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

var errNotFound = &Error{Status: 404, Code: "not-found", Detail: "booking not found"}

// Review is one review as shown in the app.
type Review struct {
	ID         string    `json:"id"`
	BookingID  string    `json:"bookingId"`
	AuthorRole string    `json:"authorRole"`
	Author     Author    `json:"author"`
	SubjectID  string    `json:"subjectId"`
	Rating     int       `json:"rating"`
	Body       string    `json:"body"`
	Hidden     bool      `json:"hidden,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	Editable   bool      `json:"editable"`
}

// Author is who wrote a review.
type Author struct {
	ID          string  `json:"id"`
	DisplayName string  `json:"displayName"`
	AvatarURL   *string `json:"avatarUrl"`
}

// Summary is a user's rating in one role.
type Summary struct {
	Average   *float64    `json:"average"`
	Count     int         `json:"count"`
	Histogram map[int]int `json:"histogram"` // stars -> visible reviews
}

// Service stores reviews and keeps the rating aggregates current.
type Service struct {
	pool  *sql.DB
	media *media.Media
	now   func() time.Time
}

// NewService returns the review service. now is the shared clock.
func NewService(pool *sql.DB, m *media.Media, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{pool: pool, media: m, now: now}
}

// Input is a review being written or edited.
type Input struct {
	Rating int    `json:"rating"`
	Body   string `json:"body"`
}

// Submit writes the caller's review of the other side of a completed trip,
// or edits it within the edit window. created reports a new review.
func (s *Service) Submit(ctx context.Context, userID, bookingID string, in Input) (r *Review, created bool, err error) {
	in.Body = strings.TrimSpace(in.Body)
	if in.Rating < 1 || in.Rating > 5 {
		return nil, false, invalid("rating", "must be 1 to 5 stars")
	}
	if utf8.RuneCountInString(in.Body) > MaxBody {
		return nil, false, invalid("body", "must be at most 1000 characters")
	}
	tx, err := s.pool.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	var traveller, buddy, status string
	var completed sql.NullTime
	err = tx.QueryRowContext(ctx, `
		SELECT traveller_id::text, buddy_id::text, status, completed_at FROM booking.bookings WHERE id = $1::uuid`, bookingID).
		Scan(&traveller, &buddy, &status, &completed)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && userID != traveller && userID != buddy) {
		return nil, false, errNotFound
	}
	if err != nil {
		return nil, false, err
	}
	if status != "completed" || !completed.Valid {
		return nil, false, &Error{Status: 409, Code: "review-not-open", Detail: "you can review a trip once it is complete"}
	}
	now := s.now()
	role, subject, subjectRole := "traveller", buddy, "buddy"
	if userID == buddy {
		role, subject, subjectRole = "buddy", traveller, "traveller"
	}
	var id string
	var createdAt time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT id::text, created_at FROM review.reviews WHERE booking_id = $1::uuid AND author_id = $2::uuid FOR UPDATE`,
		bookingID, userID).Scan(&id, &createdAt)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if now.Sub(completed.Time) > WriteWindow {
			return nil, false, &Error{Status: 409, Code: "review-closed", Detail: "reviews close 14 days after the trip"}
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO review.reviews (booking_id, author_id, subject_id, author_role, rating, body, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7, $7)
			ON CONFLICT (booking_id, author_id) DO NOTHING RETURNING id::text`,
			bookingID, userID, subject, role, in.Rating, in.Body, now).Scan(&id); err != nil {
			if errors.Is(err, sql.ErrNoRows) { // a concurrent first submit won
				return nil, false, &Error{Status: 409, Code: "conflict", Detail: "review was just written; reload and edit it"}
			}
			return nil, false, err
		}
		created = true
	case err != nil:
		return nil, false, err
	default:
		if now.Sub(createdAt) > EditWindow {
			return nil, false, &Error{Status: 409, Code: "review-locked", Detail: "reviews can be edited for 7 days"}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE review.reviews SET rating = $2, body = $3, updated_at = $4 WHERE id = $1::uuid`,
			id, in.Rating, in.Body, now); err != nil {
			return nil, false, err
		}
	}
	if err := recompute(ctx, tx, subject, subjectRole); err != nil {
		return nil, false, err
	}
	if created {
		payload, _ := json.Marshal(map[string]any{"bookingId": bookingID, "subjectId": subject, "rating": in.Rating})
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO platform.outbox (topic, aggregate_type, aggregate_id, payload)
			VALUES ('review.received', 'booking', $1::uuid, $2::jsonb)`, bookingID, string(payload)); err != nil {
			return nil, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	r, err = s.get(ctx, id)
	return r, created, err
}

// recompute rebuilds a user's rating in one role from visible reviews. It
// runs in the writer's transaction, so the aggregate never lags.
func recompute(ctx context.Context, tx *sql.Tx, userID, role string) error {
	authorRole := map[string]string{"buddy": "traveller", "traveller": "buddy"}[role]
	// Serialise recomputes for this user and role.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('rating:' || $1 || ':' || $2))`, userID, role); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		WITH agg AS (
			SELECT round(avg(rating)::numeric, 2) average, count(*)::int count FROM review.reviews
			WHERE subject_id = $1::uuid AND author_role = $3 AND NOT hidden
		), del AS (
			DELETE FROM review.ratings WHERE user_id = $1::uuid AND role = $2 AND (SELECT count FROM agg) = 0
		)
		INSERT INTO review.ratings (user_id, role, average, count)
		SELECT $1::uuid, $2, average, count FROM agg WHERE count > 0
		ON CONFLICT (user_id, role) DO UPDATE SET average = EXCLUDED.average, count = EXCLUDED.count`,
		userID, role, authorRole)
	return err
}

const columns = `
	r.id::text, r.booking_id::text, r.author_role, u.id::text, u.display_name, coalesce(av.small_key, ''),
	r.subject_id::text, r.rating, r.body, r.hidden, r.created_at, r.updated_at`

const joins = `
	FROM review.reviews r
	JOIN identity.users u ON u.id = r.author_id
	LEFT JOIN profile.avatars av ON av.user_id = u.id`

func (s *Service) scan(ctx context.Context, rows *sql.Rows) ([]Review, error) {
	defer rows.Close()
	out := []Review{}
	for rows.Next() {
		var r Review
		var avatar string
		if err := rows.Scan(&r.ID, &r.BookingID, &r.AuthorRole, &r.Author.ID, &r.Author.DisplayName, &avatar,
			&r.SubjectID, &r.Rating, &r.Body, &r.Hidden, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		if avatar != "" && s.media != nil {
			u := s.media.URL(ctx, avatar)
			r.Author.AvatarURL = &u
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) get(ctx context.Context, id string) (*Review, error) {
	rows, err := s.pool.QueryContext(ctx, `SELECT `+columns+joins+` WHERE r.id = $1::uuid`, id)
	if err != nil {
		return nil, err
	}
	list, err := s.scan(ctx, rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	list[0].Editable = s.now().Sub(list[0].CreatedAt) <= EditWindow
	return &list[0], nil
}

// ForBooking returns both reviews of a trip, for its participants or an
// admin. A participant sees the other side's review only once they have
// written theirs or the review window has closed, so neither review is
// written in reaction to the other.
func (s *Service) ForBooking(ctx context.Context, userID, bookingID string, admin bool) ([]Review, error) {
	var traveller, buddy string
	var completed sql.NullTime
	err := s.pool.QueryRowContext(ctx, `
		SELECT traveller_id::text, buddy_id::text, completed_at FROM booking.bookings WHERE id = $1::uuid`, bookingID).
		Scan(&traveller, &buddy, &completed)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !admin && userID != traveller && userID != buddy) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.QueryContext(ctx, `SELECT `+columns+joins+` WHERE r.booking_id = $1::uuid ORDER BY r.created_at`, bookingID)
	if err != nil {
		return nil, err
	}
	all, err := s.scan(ctx, rows)
	if err != nil {
		return nil, err
	}
	if admin {
		return all, nil
	}
	wrote := false
	for _, r := range all {
		wrote = wrote || r.Author.ID == userID
	}
	closed := completed.Valid && s.now().Sub(completed.Time) > WriteWindow
	out := []Review{}
	for _, r := range all {
		switch {
		case r.Author.ID == userID:
			r.Editable = s.now().Sub(r.CreatedAt) <= EditWindow
		case r.Hidden || (!wrote && !closed):
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

// ForBuddy returns the visible reviews travellers wrote about a buddy,
// newest first, with the rating summary.
func (s *Service) ForBuddy(ctx context.Context, buddyID string, limit int, before time.Time) ([]Review, Summary, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if before.IsZero() {
		before = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	sum := Summary{Histogram: map[int]int{1: 0, 2: 0, 3: 0, 4: 0, 5: 0}}
	var exists bool
	if err := s.pool.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM identity.users WHERE id = $1::uuid AND 'buddy' = ANY (roles))`, buddyID).Scan(&exists); err != nil {
		return nil, sum, err
	}
	if !exists {
		return nil, sum, &Error{Status: 404, Code: "not-found", Detail: "buddy not found"}
	}
	hist, err := s.pool.QueryContext(ctx, `
		SELECT rating, count(*) FROM review.reviews WHERE subject_id = $1::uuid AND author_role = 'traveller' AND NOT hidden
		GROUP BY rating`, buddyID)
	if err != nil {
		return nil, sum, err
	}
	for hist.Next() {
		var r, n int
		if err := hist.Scan(&r, &n); err != nil {
			hist.Close()
			return nil, sum, err
		}
		sum.Histogram[r] = n
	}
	hist.Close()
	var avg sql.NullFloat64
	if err := s.pool.QueryRowContext(ctx, `
		SELECT average::float8, count FROM review.ratings WHERE user_id = $1::uuid AND role = 'buddy'`, buddyID).
		Scan(&avg, &sum.Count); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, sum, err
	}
	if avg.Valid {
		sum.Average = &avg.Float64
	}
	rows, err := s.pool.QueryContext(ctx, `SELECT `+columns+joins+`
		WHERE r.subject_id = $1::uuid AND r.author_role = 'traveller' AND NOT r.hidden AND r.created_at < $2
		ORDER BY r.created_at DESC LIMIT $3`, buddyID, before, limit)
	if err != nil {
		return nil, sum, err
	}
	list, err := s.scan(ctx, rows)
	return list, sum, err
}

// SetHidden hides or restores a review (moderation) and recomputes the
// subject's rating.
func (s *Service) SetHidden(ctx context.Context, adminID, reviewID string, hidden bool, note string) (*Review, error) {
	tx, err := s.pool.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var subject, authorRole string
	err = tx.QueryRowContext(ctx, `
		UPDATE review.reviews SET hidden = $2 WHERE id = $1::uuid RETURNING subject_id::text, author_role`,
		reviewID, hidden).Scan(&subject, &authorRole)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &Error{Status: 404, Code: "not-found", Detail: "review not found"}
	}
	if err != nil {
		return nil, err
	}
	role := map[string]string{"traveller": "buddy", "buddy": "traveller"}[authorRole]
	if err := recompute(ctx, tx, subject, role); err != nil {
		return nil, err
	}
	action := "review.hidden"
	if !hidden {
		action = "review.restored"
	}
	meta, _ := json.Marshal(map[string]string{"note": note})
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO platform.audit_log (actor_user_id, actor_role, action, target_type, target_id, metadata)
		VALUES ($1::uuid, 'admin', $2, 'review', $3, $4::jsonb)`, adminID, action, reviewID, string(meta)); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.get(ctx, reviewID)
}
