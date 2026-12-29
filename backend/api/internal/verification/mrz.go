package verification

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// MRZ is the machine-readable zone of a passport (ICAO 9303, TD3 format:
// two lines of 44 characters at the bottom of the photo page).
type MRZ struct {
	DocumentType   string // "P" plus an optional type letter
	IssuingCountry string // ISO 3166-1 alpha-3 (ICAO codes, e.g. IND, GBR, D for Germany)
	Surname        string
	GivenNames     string
	Number         string
	Nationality    string
	DateOfBirth    time.Time
	Sex            string // M, F or X
	Expiry         time.Time
}

var errMRZ = errors.New("invalid passport MRZ")

// ParseMRZ validates both lines, including every check digit, and returns
// the fields. now decides the century of two-digit birth years.
func ParseMRZ(line1, line2 string, now time.Time) (MRZ, error) {
	l1 := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(line1), " ", ""))
	l2 := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(line2), " ", ""))
	if len(l1) != 44 || len(l2) != 44 {
		return MRZ{}, fmt.Errorf("%w: each line must have 44 characters", errMRZ)
	}
	for _, c := range l1 + l2 {
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '<') {
			return MRZ{}, fmt.Errorf("%w: unexpected character %q", errMRZ, c)
		}
	}
	if l1[0] != 'P' {
		return MRZ{}, fmt.Errorf("%w: not a passport (first character must be P)", errMRZ)
	}

	checks := []struct {
		name  string
		field string
		digit byte
	}{
		{"document number", l2[0:9], l2[9]},
		{"date of birth", l2[13:19], l2[19]},
		{"expiry date", l2[21:27], l2[27]},
		{"composite", l2[0:10] + l2[13:20] + l2[21:43], l2[43]},
	}
	// The personal-number check digit may be '<' when that field is empty.
	if !(strings.Trim(l2[28:42], "<") == "" && (l2[42] == '<' || l2[42] == '0')) {
		checks = append(checks, struct {
			name  string
			field string
			digit byte
		}{"personal number", l2[28:42], l2[42]})
	}
	for _, c := range checks {
		if checkDigit(c.field) != c.digit {
			return MRZ{}, fmt.Errorf("%w: %s check digit does not match (misread?)", errMRZ, c.name)
		}
	}

	dob, err := mrzDate(l2[13:19], now, true)
	if err != nil {
		return MRZ{}, fmt.Errorf("%w: date of birth", errMRZ)
	}
	exp, err := mrzDate(l2[21:27], now, false)
	if err != nil {
		return MRZ{}, fmt.Errorf("%w: expiry date", errMRZ)
	}

	names := l1[5:]
	surname, given, _ := strings.Cut(names, "<<")
	return MRZ{
		DocumentType:   strings.TrimRight(l1[0:2], "<"),
		IssuingCountry: strings.TrimRight(l1[2:5], "<"),
		Surname:        strings.TrimSpace(strings.ReplaceAll(surname, "<", " ")),
		GivenNames:     strings.TrimSpace(strings.Join(strings.Fields(strings.ReplaceAll(given, "<", " ")), " ")),
		Number:         strings.TrimRight(l2[0:9], "<"),
		Nationality:    strings.TrimRight(l2[10:13], "<"),
		DateOfBirth:    dob,
		Sex:            strings.ReplaceAll(l2[20:21], "<", "X"),
		Expiry:         exp,
	}, nil
}

// checkDigit computes the ICAO 9303 check digit: weights 7, 3, 1 repeating;
// digits count as themselves, A-Z as 10-35 and '<' as 0.
func checkDigit(s string) byte {
	weights := [3]int{7, 3, 1}
	sum := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		v := 0
		switch {
		case c >= '0' && c <= '9':
			v = int(c - '0')
		case c >= 'A' && c <= 'Z':
			v = int(c-'A') + 10
		}
		sum += v * weights[i%3]
	}
	return byte('0' + sum%10)
}

// mrzDate parses YYMMDD. Birth dates in the future roll back a century;
// expiry dates are always 20YY.
func mrzDate(s string, now time.Time, birth bool) (time.Time, error) {
	t, err := time.Parse("060102", s)
	if err != nil {
		return time.Time{}, err
	}
	y := t.Year()%100 + 2000
	if birth && y > now.Year() {
		y -= 100
	}
	return time.Date(y, t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), nil
}
