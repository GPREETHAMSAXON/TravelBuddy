package verification

import (
	"slices"
	"testing"
	"time"
)

func TestDecide(t *testing.T) {
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	dob := time.Date(1999, 4, 2, 0, 0, 0, 0, time.UTC)
	otherDOB := time.Date(1999, 4, 3, 0, 0, 0, 0, time.UTC)
	past := now.AddDate(0, 0, -1)
	clean := func() evidence {
		return evidence{docVerdict: VerdictPass, docDOB: &dob, faceChecked: true, faceScore: 0.93, live: true,
			profileDOB: &dob, requireDOB: true, now: now}
	}
	cases := map[string]struct {
		edit func(*evidence)
		want []string
	}{
		"all clean":         {func(*evidence) {}, nil},
		"document fail":     {func(e *evidence) { e.docVerdict = VerdictFail }, []string{FlagDocumentFailed}},
		"document unsure":   {func(e *evidence) { e.docVerdict = VerdictUnsure }, []string{FlagDocumentUnclear}},
		"no verdict":        {func(e *evidence) { e.docVerdict = "" }, []string{FlagDocumentUnclear}},
		"expired":           {func(e *evidence) { e.docExpiry = &past }, []string{FlagDocumentExpired}},
		"weak face match":   {func(e *evidence) { e.faceScore = 0.79 }, []string{FlagFaceMismatch}},
		"face at threshold": {func(e *evidence) { e.faceScore = 0.80 }, nil},
		"not live":          {func(e *evidence) { e.live = false }, []string{FlagLivenessFailed}},
		"dob mismatch":      {func(e *evidence) { e.docDOB = &otherDOB }, []string{FlagDOBMismatch}},
		"no profile dob":    {func(e *evidence) { e.profileDOB = nil }, []string{FlagProfileDOBMissing}},
		"doc has no dob":    {func(e *evidence) { e.docDOB = nil }, nil},
		"id reused":         {func(e *evidence) { e.idReused = true }, []string{FlagIDReused}},
		"passport, no selfie": {func(e *evidence) {
			e.faceChecked, e.faceScore, e.live, e.requireDOB, e.profileDOB = false, 0, false, false, nil
		}, nil},
		"several": {func(e *evidence) { e.docVerdict, e.live, e.idReused = VerdictFail, false, true },
			[]string{FlagDocumentFailed, FlagLivenessFailed, FlagIDReused}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := clean()
			c.edit(&e)
			status, flags := decide(e)
			wantStatus := StatusApproved
			if len(c.want) > 0 {
				wantStatus = StatusManualReview
			}
			if status != wantStatus || !slices.Equal(flags, c.want) {
				t.Fatalf("got %s %v, want %s %v", status, flags, wantStatus, c.want)
			}
		})
	}
}

func TestIDFormats(t *testing.T) {
	ok := map[string][]string{
		"passport":        {"K1234567", "l898902c3"},
		"voter_id":        {"ABC1234567", "abc 123 4567"},
		"driving_licence": {"AP0920190012345", "ap-09 2019 0012345", "MH1420110062821"},
	}
	bad := map[string][]string{
		"passport":        {"12345", "K12345678901", "K12345*7"},
		"voter_id":        {"AB12345678", "ABC123456"},
		"driving_licence": {"0920190012345", "AP09201", "APXX20190012345"},
	}
	for kind, list := range ok {
		for _, v := range list {
			if !idFormats[kind].MatchString(normalizeID(v)) {
				t.Errorf("%s %q rejected", kind, v)
			}
		}
	}
	for kind, list := range bad {
		for _, v := range list {
			if idFormats[kind].MatchString(normalizeID(v)) {
				t.Errorf("%s %q accepted", kind, v)
			}
		}
	}
}

func TestNextStepCoversEveryStatus(t *testing.T) {
	for _, s := range []string{StatusAwaitingUser, StatusProcessing, StatusManualReview, StatusApproved, StatusRejected, StatusResubmissionRequired} {
		if nextStep(s, "") == "" {
			t.Errorf("no next step for %s", s)
		}
	}
}
