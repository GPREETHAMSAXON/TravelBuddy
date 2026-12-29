package verification

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"travelbuddy/api/internal/platform/db"
)

// Reviewer actions. Every view and decision is written to the audit log.

// QueueItem is one row of the review queue.
type QueueItem struct {
	ID          string    `json:"id"`
	UserID      string    `json:"userId"`
	DisplayName string    `json:"displayName"`
	Kind        string    `json:"kind"`
	IDType      string    `json:"idType"`
	Status      string    `json:"status"`
	RiskFlags   []string  `json:"riskFlags"`
	SubmittedAt time.Time `json:"submittedAt"`
}

// Queue lists cases by status, oldest first (default: manual_review).
func (s *Service) Queue(ctx context.Context, status string, limit int) ([]QueueItem, error) {
	if status == "" {
		status = StatusManualReview
	}
	switch status {
	case StatusAwaitingUser, StatusProcessing, StatusManualReview, StatusApproved, StatusRejected, StatusResubmissionRequired:
	default:
		return nil, invalid("status", "is not a case status")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.QueryContext(ctx, `
		SELECT c.id::text, c.user_id::text, u.display_name, c.kind, c.id_type, c.status,
		       array_to_json(c.risk_flags)::text, c.created_at
		FROM verification.cases c JOIN identity.users u ON u.id = c.user_id
		WHERE c.status = $1 ORDER BY c.created_at LIMIT $2`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QueueItem{}
	for rows.Next() {
		var q QueueItem
		var flags string
		if err := rows.Scan(&q.ID, &q.UserID, &q.DisplayName, &q.Kind, &q.IDType, &q.Status, &flags, &q.SubmittedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(flags), &q.RiskFlags)
		if q.RiskFlags == nil {
			q.RiskFlags = []string{}
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// CaseFile is a document image with a short-lived link.
type CaseFile struct {
	Role string `json:"role"`
	URL  string `json:"url"`
}

// CaseEvent is one history entry.
type CaseEvent struct {
	At     time.Time       `json:"at"`
	Actor  string          `json:"actor"`
	Event  string          `json:"event"`
	Detail json.RawMessage `json:"detail"`
}

// CaseDetail is everything a reviewer needs to decide.
type CaseDetail struct {
	QueueItem
	IDLast4        *string     `json:"idLast4"`
	ProfileDOB     *string     `json:"profileDateOfBirth"`
	DocVerdict     *string     `json:"docVerdict"`
	DocName        string      `json:"docName"`
	DocDOB         *string     `json:"docDateOfBirth"`
	DocExpiry      *string     `json:"docExpiry"`
	DocCountry     string      `json:"docCountry"`
	FaceScore      *float64    `json:"faceScore"`
	LivenessPassed *bool       `json:"livenessPassed"`
	DecisionReason string      `json:"decisionReason"`
	DecidedAt      *time.Time  `json:"decidedAt"`
	FilesPurged    bool        `json:"filesPurged"`
	Files          []CaseFile  `json:"files"`
	Events         []CaseEvent `json:"events"`
}

var errCaseNotFound = &Error{Status: 404, Code: "not-found", Detail: "case not found"}

// CaseForReview loads a case with 5-minute image links and records the view.
func (s *Service) CaseForReview(ctx context.Context, reviewerID, caseID string) (CaseDetail, error) {
	var d CaseDetail
	var flags string
	var last4, verdict sql.NullString
	var dob, expiry sql.NullTime
	var score sql.NullFloat64
	var live sql.NullBool
	var decided, purged sql.NullTime
	err := s.pool.QueryRowContext(ctx, `
		SELECT c.id::text, c.user_id::text, u.display_name, c.kind, c.id_type, c.status,
		       array_to_json(c.risk_flags)::text, c.created_at, c.id_last4, c.doc_verdict, c.doc_name,
		       c.doc_dob, c.doc_expiry, c.doc_country, c.face_score::float8, c.liveness_passed,
		       c.decision_reason, c.decided_at, c.files_purged_at
		FROM verification.cases c JOIN identity.users u ON u.id = c.user_id
		WHERE c.id = $1::uuid`, caseID).Scan(
		&d.ID, &d.UserID, &d.DisplayName, &d.Kind, &d.IDType, &d.Status, &flags, &d.SubmittedAt,
		&last4, &verdict, &d.DocName, &dob, &expiry, &d.DocCountry, &score, &live,
		&d.DecisionReason, &decided, &purged)
	if errors.Is(err, sql.ErrNoRows) {
		return d, errCaseNotFound
	}
	if err != nil {
		return d, err
	}
	_ = json.Unmarshal([]byte(flags), &d.RiskFlags)
	if d.RiskFlags == nil {
		d.RiskFlags = []string{}
	}
	d.IDLast4 = strPtr(last4)
	d.DocVerdict = strPtr(verdict)
	d.DocDOB, d.DocExpiry = datePtr(dob), datePtr(expiry)
	if score.Valid {
		d.FaceScore = &score.Float64
	}
	if live.Valid {
		d.LivenessPassed = &live.Bool
	}
	if decided.Valid {
		d.DecidedAt = &decided.Time
	}
	d.FilesPurged = purged.Valid

	role := "buddy"
	if d.Kind == kindPassport {
		role = "traveller"
	}
	if p, err := s.profiles.DateOfBirth(ctx, d.UserID, role); err == nil && p != nil {
		v := p.Format("2006-01-02")
		d.ProfileDOB = &v
	}

	d.Files = []CaseFile{}
	rows, err := s.pool.QueryContext(ctx, `SELECT role, object_key FROM verification.case_files WHERE case_id = $1::uuid ORDER BY role`, caseID)
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var role, key string
		if err := rows.Scan(&role, &key); err != nil {
			rows.Close()
			return d, err
		}
		u, err := s.media.PrivateURL(ctx, key, reviewURLTTL)
		if err != nil {
			rows.Close()
			return d, err
		}
		d.Files = append(d.Files, CaseFile{Role: role, URL: u})
	}
	rows.Close()

	d.Events = []CaseEvent{}
	rows, err = s.pool.QueryContext(ctx, `
		SELECT occurred_at, actor, event, detail::text FROM verification.case_events
		WHERE case_id = $1::uuid ORDER BY occurred_at, id`, caseID)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		var e CaseEvent
		var detail string
		if err := rows.Scan(&e.At, &e.Actor, &e.Event, &detail); err != nil {
			return d, err
		}
		e.Detail = json.RawMessage(detail)
		d.Events = append(d.Events, e)
	}
	if err := rows.Err(); err != nil {
		return d, err
	}
	// Looking at someone's identity documents is itself an audited action.
	return d, s.audit(ctx, s.pool, reviewerID, "admin", "kyc.viewed", caseID, map[string]any{"files": len(d.Files)})
}

// Decision values.
const (
	DecisionApprove      = "approve"
	DecisionReject       = "reject"
	DecisionResubmission = "request_resubmission"
)

// Decide records a reviewer's decision on a case in manual review.
func (s *Service) Decide(ctx context.Context, reviewerID, caseID, decision, reason string) (CaseDetail, error) {
	reason = strings.TrimSpace(reason)
	var status string
	switch decision {
	case DecisionApprove:
		status = StatusApproved
	case DecisionReject:
		status = StatusRejected
	case DecisionResubmission:
		status = StatusResubmissionRequired
	default:
		return CaseDetail{}, invalid("decision", "must be approve, reject or request_resubmission")
	}
	if status != StatusApproved && len(reason) < 5 {
		return CaseDetail{}, invalid("reason", "must explain the decision to the user (at least 5 characters)")
	}
	if len(reason) > 500 {
		return CaseDetail{}, invalid("reason", "must be at most 500 characters")
	}
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var userID, kind, current string
		var expiry sql.NullTime
		err := tx.QueryRowContext(ctx, `
			SELECT user_id::text, kind, status, doc_expiry FROM verification.cases
			WHERE id = $1::uuid FOR UPDATE`, caseID).Scan(&userID, &kind, &current, &expiry)
		if errors.Is(err, sql.ErrNoRows) {
			return errCaseNotFound
		}
		if err != nil {
			return err
		}
		if current != StatusManualReview {
			return &Error{Status: 409, Code: "case-not-in-review", Detail: "only cases in manual review can be decided (this one is " + current + ")"}
		}
		if userID == reviewerID {
			return &Error{Status: 403, Code: "forbidden", Detail: "you cannot review your own verification"}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE verification.cases SET status = $2, decision_reason = $3, decided_by = $4::uuid, decided_at = now()
			WHERE id = $1::uuid`, caseID, status, reason, reviewerID); err != nil {
			return err
		}
		if status == StatusApproved {
			badge, exp := BadgeVerifiedBuddy, (*time.Time)(nil)
			if kind == kindPassport {
				badge = BadgeVerifiedExplorer
				if expiry.Valid {
					exp = &expiry.Time
				}
			}
			if err := s.grantBadge(ctx, tx, userID, badge, caseID, exp); err != nil {
				return err
			}
		}
		if err := s.event(ctx, tx, caseID, "reviewer", reviewerID, "decided", map[string]any{"decision": decision, "reason": reason}); err != nil {
			return err
		}
		return s.audit(ctx, tx, reviewerID, "admin", "kyc."+decision, caseID, map[string]any{"reason": reason})
	})
	if err != nil {
		return CaseDetail{}, err
	}
	return s.CaseForReview(ctx, reviewerID, caseID)
}

// RevokeBadge withdraws a badge (for example after a safety report).
func (s *Service) RevokeBadge(ctx context.Context, reviewerID, userID, badge, reason string) error {
	if badge != BadgeVerifiedBuddy && badge != BadgeVerifiedExplorer {
		return invalid("badge", "must be verified_buddy or verified_explorer")
	}
	if len(strings.TrimSpace(reason)) < 5 {
		return invalid("reason", "is required (at least 5 characters)")
	}
	return db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE verification.badges SET revoked_at = now()
			WHERE user_id = $1::uuid AND badge = $2 AND revoked_at IS NULL`, userID, badge)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return &Error{Status: 404, Code: "not-found", Detail: "no active badge to revoke"}
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO platform.audit_log (actor_user_id, actor_role, action, target_type, target_id, metadata)
			VALUES ($1::uuid, 'admin', 'badge.revoked', 'user', $2, jsonb_build_object('badge', $3::text, 'reason', $4::text))`,
			reviewerID, userID, badge, reason)
		return err
	})
}

func strPtr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	return &v.String
}

func datePtr(v sql.NullTime) *string {
	if !v.Valid {
		return nil
	}
	s := v.Time.Format("2006-01-02")
	return &s
}
