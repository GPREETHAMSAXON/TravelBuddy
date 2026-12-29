package profile

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"travelbuddy/api/internal/platform/i18n"
	"unicode/utf8"

	"travelbuddy/api/internal/media"
	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/db"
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

func quote(s string) string { return strconv.Quote(s) }
func itoa(n int) string     { return strconv.Itoa(n) }

// Account is what profiles need from the identity module.
type Account struct {
	DisplayName   string
	EmailVerified bool
	PhoneVerified bool
}

// Accounts reads account facts owned by the identity module.
type Accounts interface {
	Account(ctx context.Context, userID string) (Account, error)
}

// SlotCounter reports how many weekly slots a buddy has (availability module).
type SlotCounter interface {
	WeeklySlotCount(ctx context.Context, buddyID string) (int, error)
}

// Badges reports verification badges (verification module).
type Badges interface {
	HasBadge(ctx context.Context, userID, badge string) (bool, error)
}

// Service manages traveller and buddy profiles and avatars.
type Service struct {
	pool     *sql.DB
	refs     *refCache
	media    *media.Media
	accounts Accounts
	slots    SlotCounter
	badges   Badges // nil until UseBadges is called
	now      func() time.Time
}

// NewService wires the profile service.
func NewService(pool *sql.DB, m *media.Media, accounts Accounts, slots SlotCounter) *Service {
	return &Service{pool: pool, refs: newRefCache(pool), media: m, accounts: accounts, slots: slots, now: time.Now}
}

// UseBadges connects the verification module. It is set after
// construction because verification itself reads profiles.
func (s *Service) UseBadges(b Badges) { s.badges = b }

func (s *Service) hasBadge(ctx context.Context, userID, badge string) (bool, error) {
	if s.badges == nil {
		return false, nil
	}
	return s.badges.HasBadge(ctx, userID, badge)
}

// DateOfBirth returns the date of birth on the user's buddy or traveller
// profile, or nil when none is saved. Verification compares it with the
// document.
func (s *Service) DateOfBirth(ctx context.Context, userID, role string) (*time.Time, error) {
	table := map[string]string{auth.RoleBuddy: "profile.buddies", auth.RoleTraveller: "profile.travellers"}[role]
	if table == "" {
		return nil, fmt.Errorf("profile: unknown role %q", role)
	}
	var dob sql.NullTime
	err := s.pool.QueryRowContext(ctx, `SELECT date_of_birth FROM `+table+` WHERE user_id = $1::uuid`, userID).Scan(&dob)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !dob.Valid) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &dob.Time, nil
}

// Reference returns the onboarding lists.
func (s *Service) Reference(ctx context.Context) (Reference, error) {
	ref, _, _, err := s.refs.get(ctx)
	return ref.localized(i18n.From(ctx)), err
}

// --- shared helpers ------------------------------------------------------------

const dateLayout = "2006-01-02"

// parseAdultDOB validates a date of birth: a real date, 18 to 100 years ago.
func parseAdultDOB(field, s string, now time.Time) (time.Time, *Error) {
	d, err := time.Parse(dateLayout, s)
	if err != nil {
		return time.Time{}, invalid(field, "must be a date in YYYY-MM-DD format")
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if age(d, today) < 18 {
		return time.Time{}, &Error{Status: 422, Code: "underage", Field: field, Detail: "you must be at least 18 to use TravelBuddy"}
	}
	if age(d, today) > 100 {
		return time.Time{}, invalid(field, "is not plausible")
	}
	return d, nil
}

func age(dob, today time.Time) int {
	a := today.Year() - dob.Year()
	if today.Month() < dob.Month() || (today.Month() == dob.Month() && today.Day() < dob.Day()) {
		a--
	}
	return a
}

func jsonArray(v []string) string {
	if v == nil {
		v = []string{}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func parseArray(s string) []string {
	var out []string
	_ = json.Unmarshal([]byte(s), &out)
	if out == nil {
		out = []string{}
	}
	return out
}

func nullable(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	return &s.String
}

func dateOrNil(t sql.NullTime) *string {
	if !t.Valid {
		return nil
	}
	s := t.Time.Format(dateLayout)
	return &s
}

// Completeness tells the app what is left to fill in.
type Completeness struct {
	Percent int      `json:"percent"`
	Missing []string `json:"missing"`
}

func completeness(checks [][2]any) Completeness {
	c := Completeness{Missing: []string{}}
	for _, ch := range checks {
		if !ch[1].(bool) {
			c.Missing = append(c.Missing, ch[0].(string))
		}
	}
	c.Percent = int(math.Round(100 * float64(len(checks)-len(c.Missing)) / float64(len(checks))))
	return c
}

// --- avatar -----------------------------------------------------------------------

// AvatarURLs are links to the processed profile photo.
type AvatarURLs struct {
	Large string `json:"large"`
	Small string `json:"small"`
}

func (s *Service) avatar(ctx context.Context, userID string) (*AvatarURLs, error) {
	var large, small string
	err := s.pool.QueryRowContext(ctx,
		`SELECT large_key, small_key FROM profile.avatars WHERE user_id = $1::uuid`, userID).Scan(&large, &small)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &AvatarURLs{Large: s.media.URL(ctx, large), Small: s.media.URL(ctx, small)}, nil
}

// SetAvatar processes an uploaded photo and makes it the profile photo.
func (s *Service) SetAvatar(ctx context.Context, userID, uploadID string) (AvatarURLs, error) {
	data, err := s.media.Consume(ctx, userID, uploadID, "avatar")
	if err != nil {
		return AvatarURLs{}, err
	}
	av, err := media.ProcessAvatar(data)
	if err != nil {
		return AvatarURLs{}, &Error{Status: 422, Code: "invalid-image", Field: "uploadId",
			Detail: "the file is not a usable photo (JPEG, PNG or WebP, at least 64 x 64 pixels)"}
	}
	base, err := media.NewKey("avatars/" + userID)
	if err != nil {
		return AvatarURLs{}, err
	}
	largeKey, smallKey := base+"-512.jpg", base+"-128.jpg"
	if err := s.media.PutPublic(ctx, largeKey, av.Large, "image/jpeg"); err != nil {
		return AvatarURLs{}, err
	}
	if err := s.media.PutPublic(ctx, smallKey, av.Small, "image/jpeg"); err != nil {
		s.media.Delete(ctx, largeKey)
		return AvatarURLs{}, err
	}

	// Lock the current row, remember its keys, then replace it. (A single
	// CTE + upsert statement cannot do this: a CTE that locks the row it
	// then upserts returns nothing.)
	var oldLarge, oldSmall sql.NullString
	err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx,
			`SELECT large_key, small_key FROM profile.avatars WHERE user_id = $1::uuid FOR UPDATE`, userID).
			Scan(&oldLarge, &oldSmall)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO profile.avatars (user_id, large_key, small_key) VALUES ($1::uuid, $2, $3)
			ON CONFLICT (user_id) DO UPDATE
			SET large_key = EXCLUDED.large_key, small_key = EXCLUDED.small_key, updated_at = now()`,
			userID, largeKey, smallKey)
		return err
	})
	if err != nil {
		s.media.Delete(ctx, largeKey)
		s.media.Delete(ctx, smallKey)
		return AvatarURLs{}, err
	}
	if oldLarge.Valid {
		s.media.Delete(ctx, oldLarge.String)
		s.media.Delete(ctx, oldSmall.String)
	}
	return AvatarURLs{Large: s.media.URL(ctx, largeKey), Small: s.media.URL(ctx, smallKey)}, nil
}

// DeleteAvatar removes the profile photo.
func (s *Service) DeleteAvatar(ctx context.Context, userID string) error {
	var large, small string
	err := s.pool.QueryRowContext(ctx,
		`DELETE FROM profile.avatars WHERE user_id = $1::uuid RETURNING large_key, small_key`, userID).Scan(&large, &small)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	s.media.Delete(ctx, large)
	s.media.Delete(ctx, small)
	return nil
}

// --- traveller --------------------------------------------------------------------

// TravellerProfile is everything the traveller onboarding screens collect.
type TravellerProfile struct {
	Nationality  *string        `json:"nationality"`
	DateOfBirth  *string        `json:"dateOfBirth"`
	Gender       *string        `json:"gender"`
	Preferences  TravellerPrefs `json:"preferences"`
	TripIntent   TripIntent     `json:"tripIntent"`
	Avatar       *AvatarURLs    `json:"avatar"`
	Completeness Completeness   `json:"completeness"`
}

// TravellerPrefs is the "Local Buddy Preferences" screen.
type TravellerPrefs struct {
	Languages  []string `json:"languages"`
	AgeMin     int      `json:"ageMin"`
	AgeMax     int      `json:"ageMax"`
	Gender     *string  `json:"gender"`     // male | female | null (no preference)
	Background *string  `json:"background"` // null = any
	Interests  []string `json:"interests"`
}

// TripIntent is the purpose and duration screens.
type TripIntent struct {
	Purpose      *string `json:"purpose"`
	StayDuration *string `json:"stayDuration"`
}

// Traveller returns the caller's traveller profile (empty if never saved).
func (s *Service) Traveller(ctx context.Context, userID string) (TravellerProfile, error) {
	var nat, gender, pg, pb, purpose, stay sql.NullString
	var dob sql.NullTime
	var langs, interests string
	p := TravellerProfile{Preferences: TravellerPrefs{AgeMin: 18, AgeMax: 45}}
	err := s.pool.QueryRowContext(ctx, `
		SELECT nationality, date_of_birth, gender, array_to_json(pref_languages)::text, pref_age_min, pref_age_max,
		       pref_gender, pref_background, array_to_json(interests)::text, trip_purpose, stay_duration
		FROM profile.travellers WHERE user_id = $1::uuid`, userID).
		Scan(&nat, &dob, &gender, &langs, &p.Preferences.AgeMin, &p.Preferences.AgeMax, &pg, &pb, &interests, &purpose, &stay)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return TravellerProfile{}, err
	}
	p.Nationality, p.DateOfBirth, p.Gender = nullable(nat), dateOrNil(dob), nullable(gender)
	p.Preferences.Languages, p.Preferences.Interests = parseArray(langs), parseArray(interests)
	p.Preferences.Gender, p.Preferences.Background = nullable(pg), nullable(pb)
	p.TripIntent = TripIntent{Purpose: nullable(purpose), StayDuration: nullable(stay)}
	if p.Avatar, err = s.avatar(ctx, userID); err != nil {
		return TravellerProfile{}, err
	}
	acct, err := s.accounts.Account(ctx, userID)
	if err != nil {
		return TravellerProfile{}, err
	}
	p.Completeness = completeness([][2]any{
		{"nationality", p.Nationality != nil},
		{"dateOfBirth", p.DateOfBirth != nil},
		{"emailVerified", acct.EmailVerified},
		{"phoneVerified", acct.PhoneVerified},
		{"preferences.languages", len(p.Preferences.Languages) > 0},
		{"preferences.interests", len(p.Preferences.Interests) > 0},
		{"tripIntent.purpose", p.TripIntent.Purpose != nil},
		{"avatar", p.Avatar != nil},
	})
	return p, nil
}

// TravellerBasics is the profile screen (name, email and phone are on the account).
type TravellerBasics struct {
	Nationality string
	DateOfBirth string
	Gender      string // optional
}

// SaveTravellerBasics saves nationality, date of birth and gender.
func (s *Service) SaveTravellerBasics(ctx context.Context, userID string, in TravellerBasics) error {
	_, byKind, _, err := s.refs.get(ctx)
	if err != nil {
		return err
	}
	v := validator{byKind: byKind, audience: auth.RoleTraveller}
	v.one("nationality", "country", in.Nationality, false)
	v.one("gender", "gender", in.Gender, true)
	if v.err != nil {
		return v.err
	}
	dob, verr := parseAdultDOB("dateOfBirth", in.DateOfBirth, s.now())
	if verr != nil {
		return verr
	}
	if err := s.checkDOBLock(ctx, userID, auth.RoleTraveller, "verified_explorer", dob); err != nil {
		return err
	}
	_, err = s.pool.ExecContext(ctx, `
		INSERT INTO profile.travellers (user_id, nationality, date_of_birth, gender)
		VALUES ($1::uuid, $2, $3, NULLIF($4, ''))
		ON CONFLICT (user_id) DO UPDATE
		SET nationality = EXCLUDED.nationality, date_of_birth = EXCLUDED.date_of_birth, gender = EXCLUDED.gender`,
		userID, in.Nationality, dob, in.Gender)
	return err
}

// PrefsInput is the preferences screen. Gender: "male", "female" or "" for
// no preference. Background: "" for any.
type PrefsInput struct {
	Languages  []string
	AgeMin     int
	AgeMax     int
	Gender     string
	Background string
	Interests  []string
}

// SaveTravellerPrefs saves buddy preferences.
func (s *Service) SaveTravellerPrefs(ctx context.Context, userID string, in PrefsInput) error {
	_, byKind, _, err := s.refs.get(ctx)
	if err != nil {
		return err
	}
	v := validator{byKind: byKind, audience: auth.RoleTraveller}
	langs := v.many("languages", "language", in.Languages, 10)
	interests := v.many("interests", "interest", in.Interests, 12)
	v.one("background", "background", in.Background, true)
	if v.err != nil {
		return v.err
	}
	switch {
	case in.Gender != "" && in.Gender != "male" && in.Gender != "female":
		return invalid("gender", "must be male, female or null")
	case in.AgeMin < 18 || in.AgeMax > 99 || in.AgeMin > in.AgeMax:
		return invalid("ageMin", "and ageMax must satisfy 18 <= ageMin <= ageMax <= 99")
	}
	_, err = s.pool.ExecContext(ctx, `
		INSERT INTO profile.travellers (user_id, pref_languages, pref_age_min, pref_age_max, pref_gender, pref_background, interests)
		VALUES ($1::uuid, ARRAY(SELECT json_array_elements_text($2::json)), $3, $4, NULLIF($5, ''), NULLIF($6, ''),
		        ARRAY(SELECT json_array_elements_text($7::json)))
		ON CONFLICT (user_id) DO UPDATE
		SET pref_languages = EXCLUDED.pref_languages, pref_age_min = EXCLUDED.pref_age_min,
		    pref_age_max = EXCLUDED.pref_age_max, pref_gender = EXCLUDED.pref_gender,
		    pref_background = EXCLUDED.pref_background, interests = EXCLUDED.interests`,
		userID, jsonArray(langs), in.AgeMin, in.AgeMax, in.Gender, in.Background, jsonArray(interests))
	return err
}

// SaveTripIntent saves purpose and stay duration. Either may be "" (the
// screens have a Skip button).
func (s *Service) SaveTripIntent(ctx context.Context, userID, purpose, stay string) error {
	_, byKind, _, err := s.refs.get(ctx)
	if err != nil {
		return err
	}
	v := validator{byKind: byKind, audience: auth.RoleTraveller}
	v.one("purpose", "purpose", purpose, true)
	v.one("stayDuration", "stay_duration", stay, true)
	if v.err != nil {
		return v.err
	}
	_, err = s.pool.ExecContext(ctx, `
		INSERT INTO profile.travellers (user_id, trip_purpose, stay_duration)
		VALUES ($1::uuid, NULLIF($2, ''), NULLIF($3, ''))
		ON CONFLICT (user_id) DO UPDATE SET trip_purpose = EXCLUDED.trip_purpose, stay_duration = EXCLUDED.stay_duration`,
		userID, purpose, stay)
	return err
}

// --- buddy ------------------------------------------------------------------------

// BuddyProfile is everything the buddy onboarding screens collect, plus the
// fields travellers filter on.
type BuddyProfile struct {
	City         *City        `json:"city"`
	DateOfBirth  *string      `json:"dateOfBirth"`
	Gender       *string      `json:"gender"`
	Background   *string      `json:"background"`
	Experience   *string      `json:"experience"`
	About        string       `json:"about"`
	Languages    []string     `json:"languages"`
	Interests    []string     `json:"interests"`
	Areas        []string     `json:"areas"`
	HourlyRate   *Money       `json:"hourlyRate"`
	Avatar       *AvatarURLs  `json:"avatar"`
	Completeness Completeness `json:"completeness"`
}

// Money is an amount in the smallest unit (paise).
type Money struct {
	AmountMinor int64  `json:"amountMinor"`
	Currency    string `json:"currency"`
}

const minAboutLen = 50

// Hourly rate bounds: ₹50 to ₹5,000 an hour.
const (
	MinHourlyRatePaise = 5_000
	MaxHourlyRatePaise = 500_000
)

// SaveBuddyRate sets what the buddy charges per hour.
func (s *Service) SaveBuddyRate(ctx context.Context, userID string, rate Money) error {
	if rate.Currency != "INR" {
		return invalid("currency", "must be INR")
	}
	if rate.AmountMinor < MinHourlyRatePaise || rate.AmountMinor > MaxHourlyRatePaise {
		return invalid("amountMinor", "must be between 5000 and 500000 paise (₹50 to ₹5,000 an hour)")
	}
	res, err := s.pool.ExecContext(ctx, `UPDATE profile.buddies SET hourly_rate_paise = $2 WHERE user_id = $1::uuid`, userID, rate.AmountMinor)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &Error{Status: 409, Code: "profile-incomplete", Detail: "save your professional details (PUT /v1/buddies/me) first"}
	}
	return nil
}

// Buddy returns the caller's buddy profile (empty if never saved).
func (s *Service) Buddy(ctx context.Context, userID string) (BuddyProfile, error) {
	var cityID, gender, bg, exp sql.NullString
	var dob sql.NullTime
	var rate sql.NullInt64
	var langs, interests, areas string
	var p BuddyProfile
	err := s.pool.QueryRowContext(ctx, `
		SELECT city_id::text, date_of_birth, gender, background, experience, about,
		       array_to_json(languages)::text, array_to_json(interests)::text, array_to_json(areas)::text,
		       hourly_rate_paise
		FROM profile.buddies WHERE user_id = $1::uuid`, userID).
		Scan(&cityID, &dob, &gender, &bg, &exp, &p.About, &langs, &interests, &areas, &rate)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return BuddyProfile{}, err
	}
	if cityID.Valid {
		ref, _, _, err := s.refs.get(ctx)
		if err != nil {
			return BuddyProfile{}, err
		}
		for _, c := range ref.Cities {
			if c.ID == cityID.String {
				c := localizedCity(c, i18n.From(ctx))
				p.City = &c
			}
		}
	}
	p.DateOfBirth, p.Gender, p.Background, p.Experience = dateOrNil(dob), nullable(gender), nullable(bg), nullable(exp)
	p.Languages, p.Interests, p.Areas = parseArray(langs), parseArray(interests), parseArray(areas)
	if rate.Valid {
		p.HourlyRate = &Money{AmountMinor: rate.Int64, Currency: "INR"}
	}
	if p.Avatar, err = s.avatar(ctx, userID); err != nil {
		return BuddyProfile{}, err
	}
	acct, err := s.accounts.Account(ctx, userID)
	if err != nil {
		return BuddyProfile{}, err
	}
	slots, err := s.slots.WeeklySlotCount(ctx, userID)
	if err != nil {
		return BuddyProfile{}, err
	}
	verified, err := s.hasBadge(ctx, userID, "verified_buddy")
	if err != nil {
		return BuddyProfile{}, err
	}
	p.Completeness = completeness([][2]any{
		{"city", p.City != nil},
		{"dateOfBirth", p.DateOfBirth != nil},
		{"experience", p.Experience != nil},
		{"about", utf8.RuneCountInString(p.About) >= minAboutLen},
		{"areas", len(p.Areas) > 0},
		{"interests", len(p.Interests) > 0},
		{"languages", len(p.Languages) > 0},
		{"availability", slots > 0},
		{"hourlyRate", p.HourlyRate != nil},
		{"avatar", p.Avatar != nil},
		{"emailVerified", acct.EmailVerified},
		{"phoneVerified", acct.PhoneVerified},
		{"identityVerified", verified},
	})
	return p, nil
}

// BuddyBasics is the professional-details screen, plus optional fields.
type BuddyBasics struct {
	CitySlug    string
	DateOfBirth string
	Gender      string // optional
	Background  string // optional
	Experience  string
	About       string
}

// SaveBuddyBasics saves the buddy's core details.
func (s *Service) SaveBuddyBasics(ctx context.Context, userID string, in BuddyBasics) error {
	_, byKind, cities, err := s.refs.get(ctx)
	if err != nil {
		return err
	}
	city, ok := cities[strings.ToLower(strings.TrimSpace(in.CitySlug))]
	if !ok {
		return invalid("citySlug", "is not a known city; see GET /v1/reference/onboarding")
	}
	v := validator{byKind: byKind, audience: auth.RoleBuddy}
	v.one("gender", "gender", in.Gender, true)
	v.one("background", "background", in.Background, true)
	v.one("experience", "experience", in.Experience, false)
	if v.err != nil {
		return v.err
	}
	dob, verr := parseAdultDOB("dateOfBirth", in.DateOfBirth, s.now())
	if verr != nil {
		return verr
	}
	if err := s.checkDOBLock(ctx, userID, auth.RoleBuddy, "verified_buddy", dob); err != nil {
		return err
	}
	about := strings.TrimSpace(in.About)
	if n := utf8.RuneCountInString(about); n > 1000 {
		return invalid("about", "must be at most 1000 characters")
	}
	_, err = s.pool.ExecContext(ctx, `
		INSERT INTO profile.buddies (user_id, city_id, date_of_birth, gender, background, experience, about)
		VALUES ($1::uuid, $2::uuid, $3, NULLIF($4, ''), NULLIF($5, ''), $6, $7)
		ON CONFLICT (user_id) DO UPDATE
		SET city_id = EXCLUDED.city_id, date_of_birth = EXCLUDED.date_of_birth, gender = EXCLUDED.gender,
		    background = EXCLUDED.background, experience = EXCLUDED.experience, about = EXCLUDED.about`,
		userID, city.ID, dob, in.Gender, in.Background, in.Experience, about)
	return err
}

// SaveBuddyList replaces one of the buddy's lists: "languages", "interests"
// or "areas".
func (s *Service) SaveBuddyList(ctx context.Context, userID, list string, items []string) ([]string, error) {
	var clean []string
	switch list {
	case "languages", "interests":
		_, byKind, _, err := s.refs.get(ctx)
		if err != nil {
			return nil, err
		}
		v := validator{byKind: byKind, audience: auth.RoleBuddy}
		kind := map[string]string{"languages": "language", "interests": "interest"}[list]
		clean = v.many(list, kind, items, 12)
		if v.err != nil {
			return nil, v.err
		}
	case "areas":
		seen := map[string]bool{}
		for _, a := range items {
			a = strings.Join(strings.Fields(a), " ")
			n := utf8.RuneCountInString(a)
			if n < 2 || n > 60 {
				return nil, invalid("areas", "entries must be 2 to 60 characters")
			}
			if k := strings.ToLower(a); !seen[k] {
				seen[k] = true
				clean = append(clean, a)
			}
		}
		if len(clean) > 20 {
			return nil, invalid("areas", "may have at most 20 items")
		}
	default:
		return nil, errors.New("unknown list " + list)
	}
	// The column name comes from the switch above, never from input.
	_, err := s.pool.ExecContext(ctx, `
		INSERT INTO profile.buddies (user_id, `+list+`)
		VALUES ($1::uuid, ARRAY(SELECT json_array_elements_text($2::json)))
		ON CONFLICT (user_id) DO UPDATE SET `+list+` = EXCLUDED.`+list,
		userID, jsonArray(clean))
	if clean == nil {
		clean = []string{}
	}
	return clean, err
}

// checkDOBLock stops a verified user changing the date of birth that their
// document was checked against.
func (s *Service) checkDOBLock(ctx context.Context, userID, role, badge string, dob time.Time) error {
	ok, err := s.hasBadge(ctx, userID, badge)
	if err != nil || !ok {
		return err
	}
	cur, err := s.DateOfBirth(ctx, userID, role)
	if err != nil {
		return err
	}
	if cur != nil && cur.Format("2006-01-02") != dob.Format("2006-01-02") {
		return &Error{Status: 409, Code: "date-of-birth-locked", Field: "dateOfBirth",
			Detail: "your date of birth was verified against your ID and cannot be changed; contact support"}
	}
	return nil
}
