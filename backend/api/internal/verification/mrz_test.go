package verification

import (
	"strings"
	"testing"
	"time"
)

// The specimen passport from ICAO Doc 9303 Part 4.
const (
	specimen1 = "P<UTOERIKSSON<<ANNA<MARIA<<<<<<<<<<<<<<<<<<<"
	specimen2 = "L898902C36UTO7408122F1204159ZE184226B<<<<<10"
)

var testNow = time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)

func TestParseICAOSpecimen(t *testing.T) {
	m, err := ParseMRZ(specimen1, specimen2, testNow)
	if err != nil {
		t.Fatal(err)
	}
	want := MRZ{
		DocumentType: "P", IssuingCountry: "UTO", Surname: "ERIKSSON", GivenNames: "ANNA MARIA",
		Number: "L898902C3", Nationality: "UTO", Sex: "F",
		DateOfBirth: time.Date(1974, 8, 12, 0, 0, 0, 0, time.UTC),
		Expiry:      time.Date(2012, 4, 15, 0, 0, 0, 0, time.UTC),
	}
	if m != want {
		t.Fatalf("got  %+v\nwant %+v", m, want)
	}
}

func TestParseRejectsMisreads(t *testing.T) {
	flip := func(s string, i int, c byte) string { b := []byte(s); b[i] = c; return string(b) }
	cases := map[string][2]string{
		"short line":            {specimen1, specimen2[:43]},
		"lower-case junk":       {specimen1, strings.Replace(specimen2, "L", "l", 1) + "!"},
		"not a passport":        {flip(specimen1, 0, 'I'), specimen2},
		"number misread":        {specimen1, flip(specimen2, 3, '7')},
		"birth date misread":    {specimen1, flip(specimen2, 15, '9')},
		"expiry misread":        {specimen1, flip(specimen2, 24, '5')},
		"personal no. misread":  {specimen1, flip(specimen2, 30, '9')},
		"composite digit wrong": {specimen1, flip(specimen2, 43, '1')},
		"bad character":         {specimen1, flip(specimen2, 5, '#')},
	}
	for name, l := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseMRZ(l[0], l[1], testNow); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestCheckDigit(t *testing.T) {
	for in, want := range map[string]byte{"L898902C3": '6', "740812": '2', "120415": '9', "<<<<<<<<<": '0'} {
		if got := checkDigit(in); got != want {
			t.Errorf("checkDigit(%q) = %c, want %c", in, got, want)
		}
	}
}

func TestBirthCentury(t *testing.T) {
	d, _ := mrzDate("050101", testNow, true)
	if d.Year() != 2005 {
		t.Errorf("2005 birth parsed as %d", d.Year())
	}
	d, _ = mrzDate("300101", testNow, true)
	if d.Year() != 1930 {
		t.Errorf("1930 birth parsed as %d", d.Year())
	}
	d, _ = mrzDate("300101", testNow, false)
	if d.Year() != 2030 {
		t.Errorf("2030 expiry parsed as %d", d.Year())
	}
}
