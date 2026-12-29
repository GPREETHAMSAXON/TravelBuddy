package identity

import (
	"net/mail"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Password rules follow NIST SP 800-63B: a minimum length, a generous
// maximum, no composition rules, and a check against very common passwords.
const (
	minPasswordLen = 8
	maxPasswordLen = 128
)

var commonPasswords = map[string]bool{
	"password": true, "password1": true, "password123": true, "12345678": true,
	"123456789": true, "1234567890": true, "qwerty123": true, "11111111": true,
	"iloveyou": true, "welcome1": true, "admin123": true, "abcd1234": true,
	"travelbuddy": true, "letmein1": true, "00000000": true, "87654321": true,
}

// checkPassword returns a user-facing problem, or "" if the password is acceptable.
func checkPassword(pw, email string) string {
	n := utf8.RuneCountInString(pw)
	switch {
	case n < minPasswordLen:
		return "must be at least 8 characters"
	case n > maxPasswordLen:
		return "must be at most 128 characters"
	case commonPasswords[strings.ToLower(pw)]:
		return "is too common; choose a less predictable password"
	case email != "" && strings.EqualFold(pw, email):
		return "must not be your email address"
	}
	return ""
}

// normalizeEmail trims and validates an address, lower-casing the domain.
// It returns "" when the address is not a plain, valid email.
func normalizeEmail(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 254 || strings.ContainsAny(s, " <>") {
		return ""
	}
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s || addr.Name != "" {
		return ""
	}
	at := strings.LastIndexByte(s, '@')
	if at < 1 || !strings.Contains(s[at+1:], ".") {
		return ""
	}
	return s[:at] + "@" + strings.ToLower(s[at+1:])
}

var (
	e164      = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)
	indiaE164 = regexp.MustCompile(`^\+91[6-9][0-9]{9}$`)
)

// normalizePhone strips spaces, dashes and brackets and validates E.164.
// Indian numbers must be 10 digits starting with 6-9.
func normalizePhone(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '(' || r == ')' {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if !e164.MatchString(s) {
		return ""
	}
	if strings.HasPrefix(s, "+91") && !indiaE164.MatchString(s) {
		return ""
	}
	return s
}

// maskEmail and maskPhone hide most of a destination for responses and logs.
func maskEmail(e string) string {
	at := strings.LastIndexByte(e, '@')
	if at < 1 {
		return "***"
	}
	return e[:1] + "***" + e[at:]
}

func maskPhone(p string) string {
	if len(p) < 6 {
		return "***"
	}
	return p[:3] + strings.Repeat("*", len(p)-5) + p[len(p)-2:]
}
