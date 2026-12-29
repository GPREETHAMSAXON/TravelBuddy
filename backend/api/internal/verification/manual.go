package verification

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
)

// ErrManualCheck means no automatic check ran: a reviewer compares the
// document and selfie by eye. Cases land in the review queue with the
// manual_check flag.
var ErrManualCheck = errors.New("no automatic check: compare the document, the selfie and the profile by eye")

// FlagManualCheck marks cases checked by a person only.
const FlagManualCheck = "manual_check"

// DigiLockerAvailability is implemented by providers that may not offer
// DigiLocker; the service refuses to start an Aadhaar case without it.
type DigiLockerAvailability interface {
	DigiLockerAvailable() bool
}

// ManualProvider does no automatic checks. Every case goes to the reviewer
// queue (GET /v1/admin/kyc/cases), where an admin compares the document with
// the selfie and the profile. It is safe for production at launch volumes,
// before a KYC vendor contract exists; DigiLocker (Aadhaar) is unavailable
// until then, so buddies verify with a Passport, Voter ID or Driving Licence.
type ManualProvider struct{}

// Name implements Provider.
func (ManualProvider) Name() string { return "manual" }

// DigiLockerAvailable implements DigiLockerAvailability.
func (ManualProvider) DigiLockerAvailable() bool { return false }

// CheckDocument implements Provider.
func (ManualProvider) CheckDocument(context.Context, DocumentRequest) (DocumentResult, error) {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return DocumentResult{Verdict: VerdictUnsure, Reference: "manual-" + hex.EncodeToString(b[:])}, ErrManualCheck
}

// MatchFace implements Provider.
func (ManualProvider) MatchFace(context.Context, FaceRequest) (FaceResult, error) {
	return FaceResult{}, ErrManualCheck
}

// StartDigiLocker implements Provider.
func (ManualProvider) StartDigiLocker(context.Context, string, string) (string, error) {
	return "", errDigiLockerUnavailable
}

// FinishDigiLocker implements Provider.
func (ManualProvider) FinishDigiLocker(context.Context, string) (AadhaarResult, error) {
	return AadhaarResult{}, ErrDigiLockerFailed
}

var errDigiLockerUnavailable = &Error{Status: 409, Code: "digilocker-unavailable",
	Detail: "Aadhaar verification through DigiLocker isn't available yet; verify with a Passport, Voter ID or Driving Licence"}
