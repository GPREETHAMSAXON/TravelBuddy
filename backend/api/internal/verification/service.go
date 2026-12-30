package verification

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"travelbuddy/api/internal/media"
	"travelbuddy/api/internal/platform/db"
)

// Case statuses.
const (
	StatusAwaitingUser         = "awaiting_user"
	StatusProcessing           = "processing"
	StatusManualReview         = "manual_review"
	StatusApproved             = "approved"
	StatusRejected             = "rejected"
	StatusResubmissionRequired = "resubmission_required"
)

// Badges.
const (
	BadgeVerifiedBuddy    = "verified_buddy"
	BadgeVerifiedExplorer = "verified_explorer"
)

const (
	kindBuddy     = "buddy_identity"
	kindPassport  = "traveller_passport"
	fileURLTTL    = 10 * time.Minute // vendor access to images
	reviewURLTTL  = 5 * time.Minute  // reviewer access to images
	sessionTTL    = 15 * time.Minute // DigiLocker hand-off
	FileRetention = 30 * 24 * time.Hour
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

// Profiles gives the date of birth on a user's profile, to compare with the
// document. role is "buddy" or "traveller".
type Profiles interface {
	DateOfBirth(ctx context.Context, userID, role string) (*time.Time, error)
}

// Config configures the Service.
type Config struct {
	IDHashSecret []byte // keys ID-number fingerprints
	APIBaseURL   string // public URL of this API, for the DigiLocker callback
	AppReturnURL string // where the browser goes after DigiLocker, e.g. travelbuddy://kyc-complete
}

// Service runs identity verification.
type Service struct {
	pool     *sql.DB
	media    *media.Media
	provider Provider
	profiles Profiles
	cfg      Config
	log      *slog.Logger
	now      func() time.Time
}

// NewService wires the verification service.
func NewService(pool *sql.DB, m *media.Media, p Provider, profiles Profiles, cfg Config, log *slog.Logger) *Service {
	return &Service{pool: pool, media: m, provider: p, profiles: profiles, cfg: cfg, log: log, now: time.Now}
}

// --- what the user sees -----------------------------------------------------

// CaseView is a case as shown to its owner.
type CaseView struct {
	ID             string     `json:"id"`
	Kind           string     `json:"kind"`
	IDType         string     `json:"idType"`
	IDLast4        *string    `json:"idLast4"`
	Status         string     `json:"status"`
	DecisionReason string     `json:"decisionReason"`
	NextStep       string     `json:"nextStep"`
	SubmittedAt    time.Time  `json:"submittedAt"`
	DecidedAt      *time.Time `json:"decidedAt"`
}

func nextStep(status, reason string) string {
	switch status {
	case StatusAwaitingUser:
		return "Finish the DigiLocker step to continue."
	case StatusProcessing:
		return "We are checking your documents."
	case StatusManualReview:
		return "Our team is reviewing your documents, usually within 24 hours."
	case StatusApproved:
		return "You are verified."
	case StatusResubmissionRequired:
		return "Please submit again. " + reason
	case StatusRejected:
		return "Verification was not successful. Contact support if you think this is a mistake."
	}
	return ""
}

const caseViewColumns = `id::text, kind, id_type, id_last4, status, decision_reason, created_at, decided_at`

func scanCaseView(row interface{ Scan(...any) error }) (CaseView, error) {
	var v CaseView
	var last4 sql.NullString
	var decided sql.NullTime
	if err := row.Scan(&v.ID, &v.Kind, &v.IDType, &last4, &v.Status, &v.DecisionReason, &v.SubmittedAt, &decided); err != nil {
		return CaseView{}, err
	}
	if last4.Valid {
		v.IDLast4 = &last4.String
	}
	if decided.Valid {
		v.DecidedAt = &decided.Time
	}
	v.NextStep = nextStep(v.Status, v.DecisionReason)
	return v, nil
}

func (s *Service) caseView(ctx context.Context, q db.Querier, id string) (CaseView, error) {
	return scanCaseView(q.QueryRowContext(ctx, `SELECT `+caseViewColumns+` FROM verification.cases WHERE id = $1::uuid`, id))
}

// Badge is an active badge.
type Badge struct {
	Badge     string     `json:"badge"`
	GrantedAt time.Time  `json:"grantedAt"`
	ExpiresAt *time.Time `json:"expiresAt"`
}

// Status is the caller's verification summary.
type Status struct {
	BuddyIdentity     *CaseView `json:"buddyIdentity"`
	TravellerPassport *CaseView `json:"travellerPassport"`
	Badges            []Badge   `json:"badges"`
	// DigiLocker says whether Aadhaar through DigiLocker can be used now
	// (false with KYC_PROVIDER=manual); the app hides the option when not.
	DigiLocker bool `json:"digiLocker"`
}

// MyStatus returns the latest case of each kind and active badges.
func (s *Service) MyStatus(ctx context.Context, userID string) (Status, error) {
	out := Status{Badges: []Badge{}, DigiLocker: s.digiLockerAvailable()}
	for _, kind := range []string{kindBuddy, kindPassport} {
		v, err := scanCaseView(s.pool.QueryRowContext(ctx, `
			SELECT `+caseViewColumns+` FROM verification.cases
			WHERE user_id = $1::uuid AND kind = $2 ORDER BY created_at DESC LIMIT 1`, userID, kind))
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return out, err
		}
		if kind == kindBuddy {
			out.BuddyIdentity = &v
		} else {
			out.TravellerPassport = &v
		}
	}
	rows, err := s.pool.QueryContext(ctx, `
		SELECT badge, granted_at, expires_at FROM verification.badges
		WHERE user_id = $1::uuid AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now())
		ORDER BY badge`, userID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var b Badge
		var exp sql.NullTime
		if err := rows.Scan(&b.Badge, &b.GrantedAt, &exp); err != nil {
			return out, err
		}
		if exp.Valid {
			b.ExpiresAt = &exp.Time
		}
		out.Badges = append(out.Badges, b)
	}
	return out, rows.Err()
}

// HasBadge reports whether the user holds an active badge. Search and
// booking (Phases 4 and 5) require BadgeVerifiedBuddy.
func (s *Service) HasBadge(ctx context.Context, userID, badge string) (bool, error) {
	var ok bool
	err := s.pool.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM verification.badges
		WHERE user_id = $1::uuid AND badge = $2 AND revoked_at IS NULL
		  AND (expires_at IS NULL OR expires_at > now()))`, userID, badge).Scan(&ok)
	return ok, err
}

// --- shared steps ---------------------------------------------------------------

func (s *Service) fingerprint(idType, number string) []byte {
	m := hmac.New(sha256.New, s.cfg.IDHashSecret)
	m.Write([]byte(idType + "|" + number))
	return m.Sum(nil)
}

func (s *Service) event(ctx context.Context, q db.Querier, caseID, actor, actorID, event string, detail map[string]any) error {
	if detail == nil {
		detail = map[string]any{}
	}
	b, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `
		INSERT INTO verification.case_events (case_id, actor, actor_user_id, event, detail)
		VALUES ($1::uuid, $2, NULLIF($3, '')::uuid, $4, $5::jsonb)`, caseID, actor, actorID, event, string(b))
	return err
}

func (s *Service) audit(ctx context.Context, q db.Querier, actorID, actorRole, action, caseID string, meta map[string]any) error {
	b, _ := json.Marshal(meta)
	_, err := q.ExecContext(ctx, `
		INSERT INTO platform.audit_log (actor_user_id, actor_role, action, target_type, target_id, metadata)
		VALUES (NULLIF($1, '')::uuid, $2, $3, 'kyc_case', $4, $5::jsonb)`, actorID, actorRole, action, caseID, string(b))
	return err
}

// ensureCanStart refuses a new case while one is open or after approval.
func (s *Service) ensureCanStart(ctx context.Context, userID, kind string) error {
	var status string
	err := s.pool.QueryRowContext(ctx, `
		SELECT status FROM verification.cases WHERE user_id = $1::uuid AND kind = $2
		ORDER BY created_at DESC LIMIT 1`, userID, kind).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	switch status {
	case StatusAwaitingUser, StatusProcessing, StatusManualReview:
		return &Error{Status: 409, Code: "verification-in-progress", Detail: "a verification is already in progress"}
	case StatusApproved:
		return &Error{Status: 409, Code: "already-verified", Detail: "you are already verified"}
	case StatusRejected:
		return &Error{Status: 409, Code: "verification-rejected", Detail: "verification was rejected; contact support"}
	}
	return nil // resubmission_required: may submit again
}

type claimedFile struct {
	role string
	media.Claimed
}

// claimAll claims uploads in order; on any failure it deletes what was
// already claimed, so no document is left without a case.
func (s *Service) claimAll(ctx context.Context, userID string, wanted []struct{ role, uploadID, purpose string }) ([]claimedFile, error) {
	var got []claimedFile
	for _, w := range wanted {
		c, err := s.media.Claim(ctx, userID, w.uploadID, w.purpose)
		if err != nil {
			for _, g := range got {
				_ = s.media.DeletePrivate(ctx, g.Key)
			}
			var me *media.Error
			if errors.As(err, &me) {
				return nil, &Error{Status: me.Status, Code: me.Code, Detail: w.role + ": " + me.Detail, Field: w.role + "UploadId"}
			}
			return nil, err
		}
		got = append(got, claimedFile{w.role, c})
	}
	return got, nil
}

type newCase struct {
	userID, kind, idType, last4, status string
	files                               []claimedFile
	fingerprint                         []byte
}

// createCase inserts the case, its files and fingerprint, and reports
// whether the same ID is already used by another account.
func (s *Service) createCase(ctx context.Context, tx *sql.Tx, n newCase) (id string, reused bool, err error) {
	err = tx.QueryRowContext(ctx, `
		INSERT INTO verification.cases (user_id, kind, id_type, id_last4, status, provider)
		VALUES ($1::uuid, $2, $3, NULLIF($4, ''), $5, $6) RETURNING id::text`,
		n.userID, n.kind, n.idType, n.last4, n.status, s.provider.Name()).Scan(&id)
	if err != nil {
		if strings.Contains(err.Error(), "cases_one_open_idx") {
			return "", false, &Error{Status: 409, Code: "verification-in-progress", Detail: "a verification is already in progress"}
		}
		return "", false, err
	}
	for _, f := range n.files {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO verification.case_files (case_id, role, object_key, content_type, size_bytes)
			VALUES ($1::uuid, $2, $3, $4, $5)`, id, f.role, f.Key, f.ContentType, f.Size); err != nil {
			return "", false, err
		}
	}
	if n.fingerprint != nil {
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM verification.id_fingerprints
			WHERE id_type = $1 AND fingerprint = $2 AND user_id <> $3::uuid)`,
			n.idType, n.fingerprint, n.userID).Scan(&reused); err != nil {
			return "", false, err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO verification.id_fingerprints (id_type, fingerprint, user_id, case_id)
			VALUES ($1, $2, $3::uuid, $4::uuid) ON CONFLICT (id_type, fingerprint, user_id) DO UPDATE SET case_id = EXCLUDED.case_id`,
			n.idType, n.fingerprint, n.userID, id); err != nil {
			return "", false, err
		}
	}
	return id, reused, s.event(ctx, tx, id, "user", n.userID, "submitted", map[string]any{"idType": n.idType})
}

func (s *Service) fileURL(ctx context.Context, files []claimedFile, role string, ttl time.Duration) string {
	for _, f := range files {
		if f.role == role {
			u, err := s.media.PrivateURL(ctx, f.Key, ttl)
			if err == nil {
				return u
			}
		}
	}
	return ""
}

// providerFlag reports whether a risk flag comes from a provider's check
// (as opposed to the user's own records, like a reused ID).
func providerFlag(f string) bool {
	switch f {
	case FlagDocumentFailed, FlagDocumentUnclear, FlagDocumentExpired, FlagFaceMismatch, FlagLivenessFailed, FlagDOBMismatch:
		return true
	}
	return false
}

type outcome struct {
	doc      DocumentResult
	face     *FaceResult
	docError error
}

// finish records provider results, applies the policy, grants a badge on
// approval, and returns the user's view of the case.
func (s *Service) finish(ctx context.Context, caseID, userID, badge string, ev evidence, o outcome, badgeExpiry *time.Time) (CaseView, error) {
	status, flags := decide(ev)
	if o.docError != nil {
		flag := FlagProviderError
		if errors.Is(o.docError, ErrManualCheck) {
			// No automatic check ran, so the flags it would have raised
			// (unclear document, face mismatch, ...) mean nothing here.
			// Keep only what the policy knows without a provider.
			flag, flags = FlagManualCheck, slices.DeleteFunc(flags, providerFlag)
		}
		status, flags = StatusManualReview, append(flags, flag)
	}
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var score any
		var live any
		if o.face != nil {
			score, live = o.face.Score, o.face.Live
		}
		decidedAt := any(nil)
		if status == StatusApproved {
			decidedAt = s.now()
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE verification.cases SET status = $2, risk_flags = ARRAY(SELECT json_array_elements_text($3::json)),
			       provider_ref = $4, doc_verdict = NULLIF($5, ''), doc_name = $6, doc_dob = $7, doc_expiry = $8,
			       doc_country = $9, face_score = $10, liveness_passed = $11, decided_at = $12
			WHERE id = $1::uuid`,
			caseID, status, jsonList(flags), o.doc.Reference, o.doc.Verdict, o.doc.Name,
			o.doc.DateOfBirth, o.doc.Expiry, o.doc.Country, score, live, decidedAt); err != nil {
			return err
		}
		detail := map[string]any{"docVerdict": o.doc.Verdict, "reasons": o.doc.Reasons}
		if o.face != nil {
			detail["faceScore"], detail["live"] = o.face.Score, o.face.Live
		}
		if o.docError != nil {
			detail["error"] = o.docError.Error()
		}
		if err := s.event(ctx, tx, caseID, "provider", "", "provider_result", detail); err != nil {
			return err
		}
		if status == StatusApproved {
			if err := s.grantBadge(ctx, tx, userID, badge, caseID, badgeExpiry); err != nil {
				return err
			}
			if err := s.event(ctx, tx, caseID, "system", "", "auto_approved", nil); err != nil {
				return err
			}
			return s.audit(ctx, tx, "", "system", "kyc.auto_approved", caseID, nil)
		}
		return s.event(ctx, tx, caseID, "system", "", "sent_to_review", map[string]any{"flags": flags})
	})
	if err != nil {
		return CaseView{}, err
	}
	return s.caseView(ctx, s.pool, caseID)
}

func (s *Service) grantBadge(ctx context.Context, tx *sql.Tx, userID, badge, caseID string, expires *time.Time) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO verification.badges (user_id, badge, case_id, expires_at) VALUES ($1::uuid, $2, $3::uuid, $4)
		ON CONFLICT (user_id, badge) DO UPDATE
		SET case_id = EXCLUDED.case_id, granted_at = now(), expires_at = EXCLUDED.expires_at, revoked_at = NULL`,
		userID, badge, caseID, expires)
	return err
}

func jsonList(v []string) string {
	if v == nil {
		v = []string{}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// --- buddy: document + selfie -------------------------------------------------------

// DocumentInput is the buddy identity screen.
type DocumentInput struct {
	IDType         string
	IDNumber       string
	FrontUploadID  string
	BackUploadID   string
	SelfieUploadID string
}

// SubmitDocument verifies a buddy with a Passport, Voter ID or Driving
// Licence plus a selfie. Aadhaar uses StartDigiLocker instead.
func (s *Service) SubmitDocument(ctx context.Context, userID string, in DocumentInput) (CaseView, error) {
	if in.IDType == "aadhaar" {
		return CaseView{}, &Error{Status: 422, Code: "use-digilocker", Field: "idType",
			Detail: "Aadhaar is verified through DigiLocker; call POST /v1/kyc/digilocker/start"}
	}
	format, ok := idFormats[in.IDType]
	if !ok {
		return CaseView{}, invalid("idType", "must be aadhaar, passport, voter_id or driving_licence")
	}
	number := normalizeID(in.IDNumber)
	if !format.MatchString(number) {
		return CaseView{}, invalid("idNumber", "does not look like a valid "+strings.ReplaceAll(in.IDType, "_", " ")+" number")
	}
	needsBack := in.IDType == "voter_id" || in.IDType == "driving_licence"
	switch {
	case in.FrontUploadID == "":
		return CaseView{}, invalid("frontUploadId", "is required")
	case needsBack && in.BackUploadID == "":
		return CaseView{}, invalid("backUploadId", "is required for this document")
	case in.SelfieUploadID == "":
		return CaseView{}, invalid("selfieUploadId", "is required")
	}
	if err := s.ensureCanStart(ctx, userID, kindBuddy); err != nil {
		return CaseView{}, err
	}

	wanted := []struct{ role, uploadID, purpose string }{{"front", in.FrontUploadID, "kyc_document"}}
	if in.BackUploadID != "" {
		wanted = append(wanted, struct{ role, uploadID, purpose string }{"back", in.BackUploadID, "kyc_document"})
	}
	wanted = append(wanted, struct{ role, uploadID, purpose string }{"selfie", in.SelfieUploadID, "kyc_selfie"})
	files, err := s.claimAll(ctx, userID, wanted)
	if err != nil {
		return CaseView{}, err
	}

	var caseID string
	var reused bool
	err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var err error
		caseID, reused, err = s.createCase(ctx, tx, newCase{
			userID: userID, kind: kindBuddy, idType: in.IDType, last4: last4(number),
			status: StatusProcessing, files: files, fingerprint: s.fingerprint(in.IDType, number),
		})
		return err
	})
	if err != nil {
		for _, f := range files {
			_ = s.media.DeletePrivate(ctx, f.Key)
		}
		return CaseView{}, err
	}

	// Provider checks run outside the transaction (network calls).
	var o outcome
	o.doc, o.docError = s.provider.CheckDocument(ctx, DocumentRequest{
		IDType: in.IDType, IDNumber: number,
		FrontURL: s.fileURL(ctx, files, "front", fileURLTTL), BackURL: s.fileURL(ctx, files, "back", fileURLTTL),
	})
	if o.docError == nil {
		f, err := s.provider.MatchFace(ctx, FaceRequest{
			SelfieURL: s.fileURL(ctx, files, "selfie", fileURLTTL), ReferenceURL: s.fileURL(ctx, files, "front", fileURLTTL),
			DocumentReference: o.doc.Reference,
		})
		if err != nil {
			o.docError = err
		} else {
			o.face = &f
		}
	}
	if o.docError != nil && !errors.Is(o.docError, ErrManualCheck) {
		s.log.ErrorContext(ctx, "kyc provider failed", "case", caseID, "error", o.docError)
	}
	profileDOB, err := s.profiles.DateOfBirth(ctx, userID, "buddy")
	if err != nil {
		return CaseView{}, err
	}
	ev := evidence{
		docVerdict: o.doc.Verdict, docDOB: o.doc.DateOfBirth, docExpiry: o.doc.Expiry, faceChecked: true,
		profileDOB: profileDOB, requireDOB: true, idReused: reused, now: s.now(),
	}
	if o.face != nil {
		ev.faceScore, ev.live = o.face.Score, o.face.Live
	}
	return s.finish(ctx, caseID, userID, BadgeVerifiedBuddy, ev, o, nil)
}

// --- buddy: Aadhaar through DigiLocker ---------------------------------------------

// DigiLockerStart tells the app where to send the user.
type DigiLockerStart struct {
	CaseID      string    `json:"caseId"`
	RedirectURL string    `json:"redirectUrl"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

// StartDigiLocker opens an Aadhaar case. The selfie is taken first, in the
// app, and matched against the Aadhaar photo after DigiLocker returns.
func (s *Service) StartDigiLocker(ctx context.Context, userID, selfieUploadID string) (DigiLockerStart, error) {
	if selfieUploadID == "" {
		return DigiLockerStart{}, invalid("selfieUploadId", "is required")
	}
	if a, ok := s.provider.(DigiLockerAvailability); ok && !a.DigiLockerAvailable() {
		return DigiLockerStart{}, errDigiLockerUnavailable
	}
	if err := s.ensureCanStart(ctx, userID, kindBuddy); err != nil {
		return DigiLockerStart{}, err
	}
	files, err := s.claimAll(ctx, userID, []struct{ role, uploadID, purpose string }{{"selfie", selfieUploadID, "kyc_selfie"}})
	if err != nil {
		return DigiLockerStart{}, err
	}
	var rnd [32]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return DigiLockerStart{}, err
	}
	state := hex.EncodeToString(rnd[:])
	expires := s.now().Add(sessionTTL)

	var caseID string
	err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var err error
		caseID, _, err = s.createCase(ctx, tx, newCase{
			userID: userID, kind: kindBuddy, idType: "aadhaar", status: StatusAwaitingUser, files: files,
		})
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO verification.digilocker_sessions (state, case_id, user_id, expires_at)
			VALUES ($1, $2::uuid, $3::uuid, $4)`, state, caseID, userID, expires)
		return err
	})
	if err != nil {
		_ = s.media.DeletePrivate(ctx, files[0].Key)
		return DigiLockerStart{}, err
	}
	redirect, err := s.provider.StartDigiLocker(ctx, state, strings.TrimRight(s.cfg.APIBaseURL, "/")+"/v1/kyc/digilocker/callback")
	if err != nil {
		return DigiLockerStart{}, err
	}
	return DigiLockerStart{CaseID: caseID, RedirectURL: redirect, ExpiresAt: expires}, nil
}

// FinishDigiLocker handles the browser returning from DigiLocker. It always
// answers with a URL to send the browser to (the app), carrying the outcome.
func (s *Service) FinishDigiLocker(ctx context.Context, state, code, providerError string) string {
	result := func(status string) string {
		u, err := url.Parse(s.cfg.AppReturnURL)
		if err != nil {
			return s.cfg.AppReturnURL
		}
		q := u.Query()
		q.Set("status", status)
		u.RawQuery = q.Encode()
		return u.String()
	}

	var caseID, userID string
	err := s.pool.QueryRowContext(ctx, `
		UPDATE verification.digilocker_sessions SET consumed_at = now()
		WHERE state = $1 AND consumed_at IS NULL AND expires_at > $2
		RETURNING case_id::text, user_id::text`, state, s.now()).Scan(&caseID, &userID)
	if err != nil {
		return result("expired")
	}

	fail := func(reason string) string {
		_ = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `
				UPDATE verification.cases SET status = 'resubmission_required', decision_reason = $2, decided_at = now()
				WHERE id = $1::uuid`, caseID, reason); err != nil {
				return err
			}
			return s.event(ctx, tx, caseID, "provider", "", "digilocker_failed", map[string]any{"reason": reason})
		})
		return result("failed")
	}
	if providerError != "" || code == "" {
		return fail("DigiLocker was cancelled. Please try again.")
	}
	aadhaar, err := s.provider.FinishDigiLocker(ctx, code)
	if err != nil {
		return fail("DigiLocker could not confirm your Aadhaar. Please try again.")
	}
	if _, err := s.pool.ExecContext(ctx, `
		UPDATE verification.cases SET status = 'processing', id_last4 = NULLIF($2, '') WHERE id = $1::uuid`,
		caseID, last4(aadhaar.Last4)); err != nil {
		return result("error")
	}

	var selfieKey string
	_ = s.pool.QueryRowContext(ctx, `SELECT object_key FROM verification.case_files WHERE case_id = $1::uuid AND role = 'selfie'`, caseID).Scan(&selfieKey)
	selfieURL, _ := s.media.PrivateURL(ctx, selfieKey, fileURLTTL)

	o := outcome{doc: DocumentResult{Verdict: VerdictPass, Name: aadhaar.Name, DateOfBirth: aadhaar.DateOfBirth, Reference: aadhaar.Reference}}
	f, err := s.provider.MatchFace(ctx, FaceRequest{SelfieURL: selfieURL, DocumentReference: aadhaar.Reference})
	if err != nil {
		o.docError = err
	} else {
		o.face = &f
	}
	profileDOB, _ := s.profiles.DateOfBirth(ctx, userID, "buddy")
	ev := evidence{
		docVerdict: VerdictPass, docDOB: aadhaar.DateOfBirth, faceChecked: true,
		profileDOB: profileDOB, requireDOB: true, now: s.now(),
	}
	if o.face != nil {
		ev.faceScore, ev.live = o.face.Score, o.face.Live
	}
	v, err := s.finish(ctx, caseID, userID, BadgeVerifiedBuddy, ev, o, nil)
	if err != nil {
		return result("error")
	}
	return result(v.Status)
}

// --- traveller: passport ----------------------------------------------------------

// PassportInput is the traveller passport screen, plus the photo page and,
// when the app's camera read it, the MRZ.
type PassportInput struct {
	Number         string
	IssuingCountry string // country code from the reference list, e.g. "in"
	ExpiryDate     string // YYYY-MM-DD
	MRZLine1       string // optional
	MRZLine2       string // optional
	PageUploadID   string
}

// SubmitPassport verifies a traveller's passport for the Verified Explorer
// badge. It is optional for travellers.
func (s *Service) SubmitPassport(ctx context.Context, userID string, in PassportInput) (CaseView, error) {
	number := normalizeID(in.Number)
	if !idFormats["passport"].MatchString(number) {
		return CaseView{}, invalid("passportNumber", "does not look like a passport number")
	}
	icao, ok := icaoCountry[strings.ToLower(in.IssuingCountry)]
	if !ok {
		return CaseView{}, invalid("issuingCountry", "must be a country code from GET /v1/reference/onboarding")
	}
	expiry, err := time.Parse("2006-01-02", in.ExpiryDate)
	if err != nil {
		return CaseView{}, invalid("expiryDate", "must be a date in YYYY-MM-DD format")
	}
	if !expiry.After(s.now()) {
		return CaseView{}, &Error{Status: 422, Code: "passport-expired", Field: "expiryDate", Detail: "this passport has expired"}
	}
	if in.PageUploadID == "" {
		return CaseView{}, invalid("pageUploadId", "is required (photo of the passport's photo page)")
	}

	var mrzDOB *time.Time
	if in.MRZLine1 != "" || in.MRZLine2 != "" {
		m, err := ParseMRZ(in.MRZLine1, in.MRZLine2, s.now())
		if err != nil {
			return CaseView{}, &Error{Status: 422, Code: "invalid-mrz", Field: "mrz", Detail: err.Error() + "; scan the passport again"}
		}
		switch {
		case m.Number != number:
			return CaseView{}, &Error{Status: 422, Code: "mrz-mismatch", Field: "passportNumber", Detail: "the passport number does not match the scanned page"}
		case !sameDay(m.Expiry, expiry):
			return CaseView{}, &Error{Status: 422, Code: "mrz-mismatch", Field: "expiryDate", Detail: "the expiry date does not match the scanned page"}
		case m.IssuingCountry != icao:
			return CaseView{}, &Error{Status: 422, Code: "mrz-mismatch", Field: "issuingCountry", Detail: "the issuing country does not match the scanned page"}
		}
		mrzDOB = &m.DateOfBirth
	}
	if err := s.ensureCanStart(ctx, userID, kindPassport); err != nil {
		return CaseView{}, err
	}
	files, err := s.claimAll(ctx, userID, []struct{ role, uploadID, purpose string }{{"passport_page", in.PageUploadID, "passport_page"}})
	if err != nil {
		return CaseView{}, err
	}
	var caseID string
	var reused bool
	err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var err error
		caseID, reused, err = s.createCase(ctx, tx, newCase{
			userID: userID, kind: kindPassport, idType: "passport", last4: last4(number),
			status: StatusProcessing, files: files, fingerprint: s.fingerprint("passport:"+icao, number),
		})
		return err
	})
	if err != nil {
		_ = s.media.DeletePrivate(ctx, files[0].Key)
		return CaseView{}, err
	}

	var o outcome
	o.doc, o.docError = s.provider.CheckDocument(ctx, DocumentRequest{
		IDType: "passport", IDNumber: number, FrontURL: s.fileURL(ctx, files, "passport_page", fileURLTTL),
	})
	if o.doc.Expiry == nil {
		o.doc.Expiry = &expiry
	}
	if o.doc.Country == "" {
		o.doc.Country = icao
	}
	if o.doc.DateOfBirth == nil {
		o.doc.DateOfBirth = mrzDOB
	}
	profileDOB, err := s.profiles.DateOfBirth(ctx, userID, "traveller")
	if err != nil {
		return CaseView{}, err
	}
	ev := evidence{
		docVerdict: o.doc.Verdict, docDOB: o.doc.DateOfBirth, docExpiry: o.doc.Expiry,
		profileDOB: profileDOB, idReused: reused, now: s.now(),
	}
	return s.finish(ctx, caseID, userID, BadgeVerifiedExplorer, ev, o, o.doc.Expiry)
}

// --- retention ------------------------------------------------------------------------

// PurgeFiles deletes document images for cases decided more than
// FileRetention ago and for deleted accounts. Results, flags and the event
// history are kept; images are not. Run it daily (cmd/admin purge-kyc).
func (s *Service) PurgeFiles(ctx context.Context) (int, error) {
	rows, err := s.pool.QueryContext(ctx, `
		SELECT c.id::text FROM verification.cases c JOIN identity.users u ON u.id = c.user_id
		WHERE c.files_purged_at IS NULL
		  AND ((c.status IN ('approved', 'rejected', 'resubmission_required') AND c.decided_at < $1)
		       OR u.status = 'deleted')
		LIMIT 500`, s.now().Add(-FileRetention))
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

	purged := 0
	for _, id := range ids {
		frows, err := s.pool.QueryContext(ctx, `SELECT object_key FROM verification.case_files WHERE case_id = $1::uuid`, id)
		if err != nil {
			return purged, err
		}
		var keys []string
		for frows.Next() {
			var k string
			if err := frows.Scan(&k); err == nil {
				keys = append(keys, k)
			}
		}
		frows.Close()
		for _, k := range keys {
			if err := s.media.DeletePrivate(ctx, k); err != nil {
				return purged, fmt.Errorf("delete %s: %w", k, err)
			}
		}
		err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `DELETE FROM verification.case_files WHERE case_id = $1::uuid`, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE verification.cases SET files_purged_at = now() WHERE id = $1::uuid`, id); err != nil {
				return err
			}
			return s.event(ctx, tx, id, "system", "", "files_purged", map[string]any{"files": len(keys)})
		})
		if err != nil {
			return purged, err
		}
		purged++
	}
	return purged, nil
}

func (s *Service) digiLockerAvailable() bool {
	if a, ok := s.provider.(DigiLockerAvailability); ok {
		return a.DigiLockerAvailable()
	}
	return true
}
