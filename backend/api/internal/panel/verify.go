package panel

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

// KYC is the identity review the backend console uses. The panel's
// Approve and Reject buttons go through it, so a buddy is verified only
// after their ID document has been reviewed, with the same audit trail.
type KYC interface {
	// Decide approves or rejects a buddy's case in manual review.
	Decide(ctx context.Context, adminID, caseID string, approve bool, reason string) error
	// Revoke takes back a buddy's Verified Buddy badge.
	Revoke(ctx context.Context, adminID, userID, reason string) error
}

// UseKYC connects the KYC review. Without it the buttons answer 409.
func (m *Module) UseKYC(k KYC) { m.kyc = k }

// verifyBuddy: POST /buddies/{id}/verification {status: verified|rejected, note}.
func (m *Module) verifyBuddy(w http.ResponseWriter, r *http.Request) {
	if m.kyc == nil {
		notYet(w, r)
		return
	}
	id, err := pathUUID(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	body, err := readJSON(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	status, _ := body["status"].(string)
	note, _ := body["note"].(string)
	note = strings.TrimSpace(note)
	if status != "verified" && status != "rejected" {
		fail(w, r, invalid("status", "Choose approve or reject."))
		return
	}
	ctx := r.Context()

	var name string
	var verified bool
	err = m.pool.QueryRowContext(ctx, `
		SELECT full_name, verification_status = 'verified' FROM panel.buddies WHERE id = $1`, id).Scan(&name, &verified)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, r, notFound("This buddy"))
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	// Their latest ID check.
	var caseID, caseStatus string
	err = m.pool.QueryRowContext(ctx, `
		SELECT id::text, status FROM verification.cases
		WHERE user_id = $1::uuid AND kind = 'buddy_identity'
		ORDER BY created_at DESC LIMIT 1`, id).Scan(&caseID, &caseStatus)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		fail(w, r, err)
		return
	}
	inReview := caseStatus == "manual_review"
	admin := m.adminID(r)

	switch {
	case status == "verified" && verified:
		fail(w, r, errf(409, "already_verified", name+" is already verified."))
		return
	case status == "verified" && inReview:
		if err := m.kyc.Decide(ctx, admin, caseID, true, note); err != nil {
			fail(w, r, err)
			return
		}
	case status == "verified":
		fail(w, r, errf(409, "no_document", noDocument(name, caseStatus)))
		return
	case len([]rune(note)) < 5:
		fail(w, r, invalid("note", "Write a reason of at least 5 characters. The buddy sees it."))
		return
	case inReview:
		if err := m.kyc.Decide(ctx, admin, caseID, false, note); err != nil {
			fail(w, r, err)
			return
		}
	case verified:
		if err := m.kyc.Revoke(ctx, admin, id, note); err != nil {
			fail(w, r, err)
			return
		}
	default:
		fail(w, r, errf(409, "no_document", name+" has no ID document waiting for review, so there is nothing to reject."))
		return
	}
	m.audit(r, "verification."+status, "buddy", id, map[string]any{"note": note})
	row, err := m.row(ctx, `SELECT to_jsonb(b.*) FROM panel.buddies b WHERE b.id = $1`, id)
	m.reply(w, r, row, err)
}

// noDocument explains why a buddy can't be approved yet.
func noDocument(name, caseStatus string) string {
	switch caseStatus {
	case "":
		return name + " hasn't sent an ID document yet. Ask them to open Verification in the app and upload their Aadhaar or another government ID; it then shows here to approve."
	case "rejected", "resubmission_required":
		return name + "'s last ID document was turned down. They need to upload a new one in the app first."
	case "approved":
		return name + "'s badge was taken back. They need to upload their ID again in the app before you approve them."
	case "expired":
		return name + "'s ID check expired. They need to upload their ID again in the app."
	default:
		return name + "'s ID document is still being checked automatically (" + strings.ReplaceAll(caseStatus, "_", " ") + "). Try again in a minute."
	}
}
