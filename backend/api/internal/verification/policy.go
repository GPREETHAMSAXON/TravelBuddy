package verification

import (
	"regexp"
	"strings"
	"time"
)

// Decision policy. A case is approved automatically only when every check
// is clean; anything doubtful goes to a person. The system never rejects on
// its own: rejection needs a reviewer.
const minFaceScore = 0.80

// Risk flags, stored on the case and shown to reviewers.
const (
	FlagDocumentFailed    = "document_failed"
	FlagDocumentUnclear   = "document_unclear"
	FlagDocumentExpired   = "document_expired"
	FlagFaceMismatch      = "face_mismatch"
	FlagLivenessFailed    = "liveness_failed"
	FlagDOBMismatch       = "dob_mismatch"
	FlagProfileDOBMissing = "profile_dob_missing"
	FlagIDReused          = "id_reused"
	FlagProviderError     = "provider_error"
)

type evidence struct {
	docVerdict  string
	docDOB      *time.Time
	docExpiry   *time.Time
	faceChecked bool // travellers' passport checks have no selfie
	faceScore   float64
	live        bool
	profileDOB  *time.Time
	requireDOB  bool // buddies must have a profile DOB to compare against
	idReused    bool
	now         time.Time
}

// decide returns "approved" or "manual_review" and the flags that explain it.
func decide(e evidence) (string, []string) {
	var flags []string
	switch e.docVerdict {
	case VerdictFail:
		flags = append(flags, FlagDocumentFailed)
	case VerdictUnsure, "":
		flags = append(flags, FlagDocumentUnclear)
	}
	if e.docExpiry != nil && e.docExpiry.Before(e.now) {
		flags = append(flags, FlagDocumentExpired)
	}
	if e.faceChecked {
		if e.faceScore < minFaceScore {
			flags = append(flags, FlagFaceMismatch)
		}
		if !e.live {
			flags = append(flags, FlagLivenessFailed)
		}
	}
	switch {
	case e.profileDOB == nil && e.requireDOB:
		flags = append(flags, FlagProfileDOBMissing)
	case e.profileDOB != nil && e.docDOB != nil && !sameDay(*e.profileDOB, *e.docDOB):
		flags = append(flags, FlagDOBMismatch)
	}
	if e.idReused {
		flags = append(flags, FlagIDReused)
	}
	if len(flags) == 0 {
		return StatusApproved, nil
	}
	return StatusManualReview, flags
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

// ID number formats (after removing spaces and dashes, upper-cased).
var idFormats = map[string]*regexp.Regexp{
	"passport":        regexp.MustCompile(`^[A-Z0-9]{6,9}$`),
	"voter_id":        regexp.MustCompile(`^[A-Z]{3}[0-9]{7}$`),               // EPIC
	"driving_licence": regexp.MustCompile(`^[A-Z]{2}[0-9]{2}[0-9A-Z]{9,12}$`), // e.g. AP0920190012345
}

func normalizeID(s string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '/' {
			return -1
		}
		return r
	}, strings.TrimSpace(s)))
}

// ICAO alpha-3 codes for the countries the app offers (alpha-2 lower case,
// as stored on profiles). Germany is "D" in passports.
var icaoCountry = map[string]string{
	"in": "IND", "us": "USA", "gb": "GBR", "de": "D", "fr": "FRA", "au": "AUS",
	"ca": "CAN", "jp": "JPN", "sg": "SGP", "ae": "ARE", "it": "ITA", "es": "ESP",
	"br": "BRA", "cn": "CHN", "kr": "KOR", "nl": "NLD", "se": "SWE",
}
