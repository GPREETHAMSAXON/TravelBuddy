package identity

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// FirebaseCertsURL publishes the keys that sign Firebase Authentication ID
// tokens (JWK format).
const FirebaseCertsURL = "https://www.googleapis.com/service_accounts/v1/jwk/securetoken@system.gserviceaccount.com"

// FirebaseVerifier checks Firebase Authentication ID tokens from phone
// sign-in on the device. Google sends the SMS; the token proves that the
// holder received it. Checked: RS256 signature, issuer and audience (our
// Firebase project), expiry, and that the sign-in method was phone.
type FirebaseVerifier struct {
	projectID string
	keys      *GoogleVerifier // only its key cache is used
}

// NewFirebaseVerifier accepts tokens from projectID; empty disables it.
func NewFirebaseVerifier(projectID, certsURL string) *FirebaseVerifier {
	return &FirebaseVerifier{projectID: projectID, keys: NewGoogleVerifier(nil, certsURL)}
}

// Enabled reports whether a Firebase project is configured.
func (f *FirebaseVerifier) Enabled() bool { return f != nil && f.projectID != "" }

var errFirebaseToken = errors.New("invalid Firebase ID token")

// VerifyPhone returns the phone number (E.164) a phone sign-in token proves.
func (f *FirebaseVerifier) VerifyPhone(ctx context.Context, token string) (string, error) {
	parts, err := f.keys.checkSignature(ctx, token, errFirebaseToken)
	if err != nil {
		return "", err
	}
	var c struct {
		Iss      string `json:"iss"`
		Aud      string `json:"aud"`
		Sub      string `json:"sub"`
		Exp      int64  `json:"exp"`
		Iat      int64  `json:"iat"`
		AuthTime int64  `json:"auth_time"`
		Phone    string `json:"phone_number"`
		Firebase struct {
			Provider string `json:"sign_in_provider"`
		} `json:"firebase"`
	}
	if err := decodeSegment(parts[1], &c); err != nil {
		return "", fmt.Errorf("%w: claims", errFirebaseToken)
	}
	now := f.keys.now()
	switch {
	case c.Iss != "https://securetoken.google.com/"+f.projectID:
		return "", fmt.Errorf("%w: issuer", errFirebaseToken)
	case c.Aud != f.projectID:
		return "", fmt.Errorf("%w: audience", errFirebaseToken)
	case c.Sub == "":
		return "", fmt.Errorf("%w: subject", errFirebaseToken)
	case now.After(time.Unix(c.Exp, 0).Add(time.Minute)):
		return "", fmt.Errorf("%w: expired", errFirebaseToken)
	case time.Unix(c.Iat, 0).After(now.Add(5 * time.Minute)):
		return "", fmt.Errorf("%w: issued in the future", errFirebaseToken)
	case c.AuthTime == 0 || now.Sub(time.Unix(c.AuthTime, 0)) > 10*time.Minute:
		// A fresh SMS, not an old Firebase session.
		return "", fmt.Errorf("%w: sign-in too old", errFirebaseToken)
	case c.Firebase.Provider != "phone":
		return "", fmt.Errorf("%w: not a phone sign-in", errFirebaseToken)
	}
	phone := normalizePhone(c.Phone)
	if phone == "" {
		return "", fmt.Errorf("%w: no phone number", errFirebaseToken)
	}
	return phone, nil
}
