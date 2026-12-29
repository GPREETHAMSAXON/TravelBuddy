package verification

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
)

// Provider is a licensed KYC vendor (IDfy, HyperVerge, Signzy, ...). Every
// vendor-specific detail lives behind this interface, so switching vendors
// is one new adapter. Images are passed as short-lived signed URLs; the
// vendor never gets access to the bucket.
type Provider interface {
	Name() string
	// CheckDocument reads and authenticates an identity document.
	CheckDocument(ctx context.Context, req DocumentRequest) (DocumentResult, error)
	// MatchFace compares a selfie with the document photo and checks that
	// the selfie is of a live person (passive liveness).
	MatchFace(ctx context.Context, req FaceRequest) (FaceResult, error)
	// StartDigiLocker returns the URL to send the user to. The vendor
	// redirects back to callbackURL with state and a code.
	StartDigiLocker(ctx context.Context, state, callbackURL string) (string, error)
	// FinishDigiLocker exchanges the code for the verified Aadhaar details.
	FinishDigiLocker(ctx context.Context, code string) (AadhaarResult, error)
}

// DocumentRequest describes a document to check. IDNumber is passed through
// to the vendor and never stored by TravelBuddy.
type DocumentRequest struct {
	IDType   string
	IDNumber string
	FrontURL string
	BackURL  string // empty when not applicable
}

// Verdicts.
const (
	VerdictPass   = "pass"
	VerdictFail   = "fail"
	VerdictUnsure = "unsure"
)

// DocumentResult is what the vendor read from the document.
type DocumentResult struct {
	Verdict     string
	Name        string
	DateOfBirth *time.Time
	Expiry      *time.Time
	Country     string // ISO alpha-3, when the document has one
	Reasons     []string
	Reference   string
}

// FaceRequest asks for a selfie-to-document comparison.
type FaceRequest struct {
	SelfieURL         string
	ReferenceURL      string // document photo; empty for DigiLocker (the vendor holds the Aadhaar photo)
	DocumentReference string // the vendor's reference from CheckDocument or FinishDigiLocker
}

// FaceResult holds the similarity (0 to 1) and liveness.
type FaceResult struct {
	Score     float64
	Live      bool
	Reference string
}

// AadhaarResult is what DigiLocker confirms. Only the last 4 digits of the
// Aadhaar number come back, by design.
type AadhaarResult struct {
	Name        string
	DateOfBirth *time.Time
	Last4       string
	Reference   string
}

// ErrDigiLockerFailed means the user cancelled or DigiLocker refused.
var ErrDigiLockerFailed = errors.New("DigiLocker verification did not complete")

// StubProvider is a deterministic stand-in for local development, staging
// and tests until a vendor contract exists. Configuration refuses it in
// production. Behaviour is driven by the ID number's last four characters:
//
//	0000  document fails
//	9999  document unreadable (unsure)
//	8888  face does not match (score 0.40)
//	7777  selfie fails liveness
//	anything else passes, face score 0.95
//
// DigiLocker: the start URL points straight back to the callback with code
// "stub-ok"; the code "stub-cancel" simulates the user cancelling.
type StubProvider struct{}

// Name implements Provider.
func (StubProvider) Name() string { return "stub" }

// CheckDocument implements Provider.
func (StubProvider) CheckDocument(_ context.Context, req DocumentRequest) (DocumentResult, error) {
	r := DocumentResult{Verdict: VerdictPass, Reference: "stub-doc-" + last4(req.IDNumber)}
	switch {
	case strings.HasSuffix(req.IDNumber, "0000"):
		r.Verdict, r.Reasons = VerdictFail, []string{"document appears altered"}
	case strings.HasSuffix(req.IDNumber, "9999"):
		r.Verdict, r.Reasons = VerdictUnsure, []string{"document photo is blurred"}
	}
	return r, nil
}

// MatchFace implements Provider. The stub reads the scenario from the
// document reference it issued in CheckDocument.
func (StubProvider) MatchFace(_ context.Context, req FaceRequest) (FaceResult, error) {
	r := FaceResult{Score: 0.95, Live: true, Reference: "stub-face"}
	switch {
	case strings.HasSuffix(req.DocumentReference, "8888"):
		r.Score = 0.40
	case strings.HasSuffix(req.DocumentReference, "7777"):
		r.Live = false
	}
	return r, nil
}

// StartDigiLocker implements Provider.
func (StubProvider) StartDigiLocker(_ context.Context, state, callbackURL string) (string, error) {
	u, err := url.Parse(callbackURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("state", state)
	q.Set("code", "stub-ok")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// FinishDigiLocker implements Provider.
func (StubProvider) FinishDigiLocker(_ context.Context, code string) (AadhaarResult, error) {
	if code != "stub-ok" {
		return AadhaarResult{}, ErrDigiLockerFailed
	}
	return AadhaarResult{Last4: "1234", Reference: "stub-digilocker"}, nil
}

func last4(s string) string {
	s = strings.ToUpper(strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s))
	if len(s) <= 4 {
		return s
	}
	return s[len(s)-4:]
}
