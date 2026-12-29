// Package matching finds and ranks buddies for travellers. Phase 4.
//
// It is a read model: it queries the profile, availability, verification
// and identity tables together, read-only, because a ranked search across
// modules cannot be done efficiently one interface call per buddy. Writes
// stay with the owning modules.
package matching

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"travelbuddy/api/internal/platform/i18n"
	"unicode/utf8"

	"travelbuddy/api/internal/availability"
	"travelbuddy/api/internal/media"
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

// TripMinutes is how long each trip length on the booking screen lasts.
// Matching needs a buddy free for this long; prices are estimated from it.
var TripMinutes = map[string]int{
	"one_to_three_hours":  180,
	"three_to_five_hours": 300,
	"half_day":            240,
	"full_day":            480,
}

// Preferences are a traveller's saved buddy preferences (profile module).
type Preferences struct {
	Languages  []string
	Interests  []string
	AgeMin     int
	AgeMax     int
	Gender     string
	Background string
}

// PreferenceSource reads saved preferences. ok is false when the traveller
// has no profile yet.
type PreferenceSource interface {
	BuddyPreferences(ctx context.Context, userID string) (p Preferences, ok bool, err error)
}

// Service ranks buddies.
type Service struct {
	pool  *sql.DB
	media *media.Media
	avail *availability.Service
	prefs PreferenceSource
	now   func() time.Time
}

// NewService wires matching.
func NewService(pool *sql.DB, m *media.Media, avail *availability.Service, prefs PreferenceSource) *Service {
	return &Service{pool: pool, media: m, avail: avail, prefs: prefs, now: time.Now}
}

// --- shapes ---------------------------------------------------------------------

// Money is an amount in paise.
type Money struct {
	AmountMinor int64  `json:"amountMinor"`
	Currency    string `json:"currency"`
}

// Avatar holds photo URLs.
type Avatar struct {
	Large string `json:"large"`
	Small string `json:"small"`
}

// Match explains a ranking.
type Match struct {
	Score   int      `json:"score"` // 0-100
	Reasons []string `json:"reasons"`
}

// Availability is the buddy's free time on the requested date.
type Availability struct {
	Date    string                `json:"date"`
	Windows []availability.Window `json:"windows"`
}

// Buddy is a buddy as travellers see them. Date of birth, ID details and
// contact details are never included.
type Buddy struct {
	ID             string        `json:"id"`
	DisplayName    string        `json:"displayName"`
	Avatar         *Avatar       `json:"avatar"`
	City           string        `json:"citySlug"`
	Age            *int          `json:"age"`
	Gender         *string       `json:"gender"`
	Background     *string       `json:"background"`
	Experience     *string       `json:"experience"`
	About          string        `json:"about"`
	Languages      []string      `json:"languages"`
	Interests      []string      `json:"interests"`
	Areas          []string      `json:"areas"`
	HourlyRate     Money         `json:"hourlyRate"`
	EstimatedPrice *Money        `json:"estimatedPrice"` // rate x trip length, when a length was given
	Verified       bool          `json:"verified"`
	Rating         *float64      `json:"rating"` // average of visible reviews, null until the first
	ReviewCount    int           `json:"reviewCount"`
	Match          *Match        `json:"match,omitempty"`
	Availability   *Availability `json:"availability,omitempty"`
	Weekly         any           `json:"weekly,omitempty"` // detail only

	dob    *time.Time
	covers bool // covers the requested place
}

// PageInfo is cursor pagination.
type PageInfo struct {
	NextCursor *string `json:"nextCursor"`
	HasMore    bool    `json:"hasMore"`
}

// Query is a buddy search. Empty preference fields are filled from the
// signed-in traveller's saved preferences.
type Query struct {
	CitySlug     string
	Date         string // YYYY-MM-DD, optional
	Start        string // HH:MM, optional, needs Date
	TripDuration string // code, optional
	Languages    []string
	Interests    []string
	Gender       string // "male" | "female" | "" (any)
	AgeMin       int
	AgeMax       int
	Background   string
	PlaceID      string
	Cursor       string
	Limit        int
}

// --- ranking ----------------------------------------------------------------------

// Traveller interests that a buddy interest also satisfies.
var interestAffinity = map[string][]string{
	"street_food":   {"food"},
	"art_museums":   {"culture", "heritage"},
	"culture":       {"heritage"},
	"yoga_wellness": {"nature"},
	"adventure":     {"beaches", "nature"},
}

func matchesInterest(traveller string, buddy []string) (string, bool) {
	if slices.Contains(buddy, traveller) {
		return traveller, true
	}
	for _, alt := range interestAffinity[traveller] {
		if slices.Contains(buddy, alt) {
			return alt, true
		}
	}
	return "", false
}

// labels are reference-list labels (kind -> code -> label) in the request's
// language.
type labels struct {
	m      map[string]map[string]string
	locale string
}

// t formats a reason in the labels' language.
func (l labels) t(key string, args ...any) string { return i18n.T(l.locale, key, args...) }

func (l labels) of(kind string, codes []string) string {
	var out []string
	for _, c := range codes {
		if v := l.m[kind][c]; v != "" {
			out = append(out, v)
		} else {
			out = append(out, c)
		}
	}
	switch len(out) {
	case 0:
		return ""
	case 1:
		return out[0]
	}
	return strings.Join(out[:len(out)-1], ", ") + l.t("list.and") + out[len(out)-1]
}

func ageOn(dob *time.Time, day time.Time) *int {
	if dob == nil {
		return nil
	}
	a := day.Year() - dob.Year()
	if day.YearDay() < dob.YearDay() {
		a--
	}
	return &a
}

// score ranks one buddy against the preferences (weights sum to 100).
func score(b *Buddy, p Preferences, place string, l labels) Match {
	m := Match{Reasons: []string{}}
	// Language (30): talking to each other matters most.
	if len(p.Languages) == 0 {
		m.Score += 15
	} else {
		var shared []string
		for _, lang := range p.Languages {
			if slices.Contains(b.Languages, lang) {
				shared = append(shared, lang)
			}
		}
		if len(shared) > 0 {
			m.Score += 30
			m.Reasons = append(m.Reasons, l.t("reason.speaks", l.of("language", shared)))
		}
	}
	// Interests (25), in proportion to how many of the traveller's are covered.
	if len(p.Interests) == 0 {
		m.Score += 12
	} else {
		var hit []string
		for _, i := range p.Interests {
			if got, ok := matchesInterest(i, b.Interests); ok && !slices.Contains(hit, got) {
				hit = append(hit, got)
			}
		}
		covered := 0
		for _, i := range p.Interests {
			if _, ok := matchesInterest(i, b.Interests); ok {
				covered++
			}
		}
		m.Score += 25 * covered / len(p.Interests)
		if len(hit) > 0 {
			m.Reasons = append(m.Reasons, l.t("reason.into", l.of("interest", hit)))
		}
	}
	// Age (15): full marks inside the preferred range, 3 fewer per year outside.
	switch {
	case b.Age == nil:
		m.Score += 5
	case p.AgeMin == 0 && p.AgeMax == 0:
		m.Score += 8
	default:
		off := 0
		if *b.Age < p.AgeMin {
			off = p.AgeMin - *b.Age
		} else if *b.Age > p.AgeMax {
			off = *b.Age - p.AgeMax
		}
		m.Score += max(0, 15-3*off)
	}
	// Background (10).
	switch {
	case p.Background == "":
		m.Score += 5
	case b.Background != nil && *b.Background == p.Background:
		m.Score += 10
		m.Reasons = append(m.Reasons, l.of("background", []string{p.Background}))
	}
	// Knows the place the traveller picked (10).
	switch {
	case place == "":
		m.Score += 5
	case b.covers:
		m.Score += 10
		m.Reasons = append(m.Reasons, l.t("reason.knows", place))
	}
	// Rating (10): neutral until the buddy has three reviews, so one early
	// review can't sink or float a new buddy.
	if b.Rating == nil || b.ReviewCount < 3 {
		m.Score += 5
	} else {
		m.Score += int(*b.Rating * 2)
	}
	return m
}

// --- search -----------------------------------------------------------------------

var clockRE = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d)$`)

func (s *Service) labels(ctx context.Context) (labels, error) {
	locale := i18n.From(ctx)
	rows, err := s.pool.QueryContext(ctx, `SELECT kind, code, coalesce(nullif(i18n->$1->>'label', ''), label) FROM profile.reference_items`, locale)
	if err != nil {
		return labels{}, err
	}
	defer rows.Close()
	l := labels{m: map[string]map[string]string{}, locale: locale}
	for rows.Next() {
		var k, c, v string
		if err := rows.Scan(&k, &c, &v); err != nil {
			return labels{}, err
		}
		if l.m[k] == nil {
			l.m[k] = map[string]string{}
		}
		l.m[k][c] = v
	}
	return l, rows.Err()
}

type city struct{ id, slug, tz string }

func (s *Service) city(ctx context.Context, slug string) (city, error) {
	var c city
	err := s.pool.QueryRowContext(ctx, `SELECT id::text, slug::text, timezone FROM catalog.cities WHERE slug = $1 AND is_active`,
		strings.ToLower(slug)).Scan(&c.id, &c.slug, &c.tz)
	if errors.Is(err, sql.ErrNoRows) {
		return c, &Error{Status: 404, Code: "not-found", Field: "city", Detail: "city not found (use a slug from GET /v1/cities)"}
	}
	return c, err
}

func (c city) today(now time.Time) time.Time {
	loc, err := time.LoadLocation(c.tz)
	if err != nil {
		loc = time.FixedZone("IST", 5*3600+1800)
	}
	n := now.In(loc)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// candidates loads verified, bookable buddies in a city. When q is set,
// only buddies whose name, areas or bio match.
type filter struct {
	cityID, callerID, gender, placeName, q, only string
}

func (s *Service) candidates(ctx context.Context, f filter) ([]*Buddy, error) {
	rows, err := s.pool.QueryContext(ctx, `
		SELECT u.id::text, u.display_name, c.slug::text, b.date_of_birth, b.gender, b.background, b.experience, b.about,
		       array_to_json(b.languages)::text, array_to_json(b.interests)::text, array_to_json(b.areas)::text,
		       b.hourly_rate_paise, coalesce(av.large_key, ''), coalesce(av.small_key, ''),
		       ($5 <> '' AND EXISTS (SELECT 1 FROM unnest(b.areas) a
		                             WHERE word_similarity(a, $5) > 0.5 OR word_similarity($5, a) > 0.5)),
		       rt.average::float8, coalesce(rt.count, 0)
		FROM profile.buddies b
		JOIN identity.users u ON u.id = b.user_id
		JOIN catalog.cities c ON c.id = b.city_id
		JOIN verification.badges vb ON vb.user_id = b.user_id AND vb.badge = 'verified_buddy'
		     AND vb.revoked_at IS NULL AND (vb.expires_at IS NULL OR vb.expires_at > now())
		LEFT JOIN profile.avatars av ON av.user_id = b.user_id
		LEFT JOIN review.ratings rt ON rt.user_id = b.user_id AND rt.role = 'buddy'
		WHERE b.city_id = $1::uuid AND u.status = 'active' AND 'buddy' = ANY (u.roles)
		  AND b.hourly_rate_paise IS NOT NULL
		  AND u.id::text <> $2
		  AND ($3 = '' OR b.gender = $3)
		  AND ($4 = '' OR word_similarity($4, u.display_name) > 0.5
		       OR EXISTS (SELECT 1 FROM unnest(b.areas) a WHERE word_similarity($4, a) > 0.5)
		       OR to_tsvector('english', b.about) @@ websearch_to_tsquery('english', $4))
		  AND ($6 = '' OR u.id = platform.as_uuid($6))
		ORDER BY u.id
		LIMIT 1000`, f.cityID, f.callerID, f.gender, f.q, f.placeName, f.only)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Buddy
	for rows.Next() {
		b := &Buddy{Verified: true}
		var dob sql.NullTime
		var gender, bg, exp sql.NullString
		var langs, ints, areas, large, small string
		var rating sql.NullFloat64
		if err := rows.Scan(&b.ID, &b.DisplayName, &b.City, &dob, &gender, &bg, &exp, &b.About, &langs, &ints, &areas,
			&b.HourlyRate.AmountMinor, &large, &small, &b.covers, &rating, &b.ReviewCount); err != nil {
			return nil, err
		}
		if rating.Valid {
			b.Rating = &rating.Float64
		}
		b.HourlyRate.Currency = "INR"
		if dob.Valid {
			b.dob = &dob.Time
		}
		if gender.Valid {
			b.Gender = &gender.String
		}
		if bg.Valid {
			b.Background = &bg.String
		}
		if exp.Valid {
			b.Experience = &exp.String
		}
		for dst, src := range map[*[]string]string{&b.Languages: langs, &b.Interests: ints, &b.Areas: areas} {
			_ = json.Unmarshal([]byte(src), dst)
			if *dst == nil {
				*dst = []string{}
			}
		}
		if large != "" {
			b.Avatar = &Avatar{Large: s.media.URL(ctx, large), Small: s.media.URL(ctx, small)}
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

var codeRE = regexp.MustCompile(`^[a-z0-9_]{2,30}$`)

func validCodes(field string, codes []string) error {
	for _, c := range codes {
		if !codeRE.MatchString(c) {
			return invalid(field, "must be codes from GET /v1/reference/onboarding")
		}
	}
	if len(codes) > 20 {
		return invalid(field, "may have at most 20 codes")
	}
	return nil
}

// Find returns ranked buddies. callerID may be empty.
func (s *Service) Find(ctx context.Context, callerID string, q Query) ([]*Buddy, PageInfo, error) {
	c, err := s.city(ctx, q.CitySlug)
	if err != nil {
		return nil, PageInfo{}, err
	}
	today := c.today(s.now())

	// Fill blanks from saved preferences.
	if callerID != "" && s.prefs != nil {
		saved, ok, err := s.prefs.BuddyPreferences(ctx, callerID)
		if err != nil {
			return nil, PageInfo{}, err
		}
		if ok {
			if q.Languages == nil {
				q.Languages = saved.Languages
			}
			if q.Interests == nil {
				q.Interests = saved.Interests
			}
			if q.AgeMin == 0 && q.AgeMax == 0 {
				q.AgeMin, q.AgeMax = saved.AgeMin, saved.AgeMax
			}
			if q.Gender == "" {
				q.Gender = saved.Gender
			}
			if q.Background == "" {
				q.Background = saved.Background
			}
		}
	}
	if q.Gender == "any" {
		q.Gender = ""
	}
	switch {
	case q.Gender != "" && q.Gender != "male" && q.Gender != "female":
		return nil, PageInfo{}, invalid("gender", "must be male, female or any")
	case q.AgeMin != 0 || q.AgeMax != 0:
		if q.AgeMin < 18 || q.AgeMax > 99 || q.AgeMin > q.AgeMax {
			return nil, PageInfo{}, invalid("ageMin", "and ageMax must satisfy 18 <= ageMin <= ageMax <= 99")
		}
	}
	for f, v := range map[string][]string{"languages": q.Languages, "interests": q.Interests} {
		if err := validCodes(f, v); err != nil {
			return nil, PageInfo{}, err
		}
	}

	// Date, start and length.
	var date time.Time
	start, minutes := -1, 0
	if q.TripDuration != "" {
		m, ok := TripMinutes[q.TripDuration]
		if !ok {
			return nil, PageInfo{}, invalid("duration", "must be one_to_three_hours, three_to_five_hours, half_day or full_day")
		}
		minutes = m
	}
	if q.Date != "" {
		d, err := time.Parse("2006-01-02", q.Date)
		if err != nil {
			return nil, PageInfo{}, invalid("date", "must be YYYY-MM-DD")
		}
		if d.Before(today) || d.After(today.AddDate(0, 6, 0)) {
			return nil, PageInfo{}, invalid("date", "must be between today and six months ahead")
		}
		date = d
		if minutes == 0 {
			minutes = 60 // free for at least an hour
		}
	}
	if q.Start != "" {
		mm := clockRE.FindStringSubmatch(q.Start)
		if mm == nil {
			return nil, PageInfo{}, invalid("start", "must be HH:MM")
		}
		if q.Date == "" {
			return nil, PageInfo{}, invalid("start", "needs a date")
		}
		h, _ := strconv.Atoi(mm[1])
		mi, _ := strconv.Atoi(mm[2])
		start = h*60 + mi
	}

	var placeName string
	if q.PlaceID != "" {
		err := s.pool.QueryRowContext(ctx, `SELECT name FROM catalog.places WHERE id = platform.as_uuid($1) AND city_id = $2::uuid AND is_published`,
			q.PlaceID, c.id).Scan(&placeName)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, PageInfo{}, invalid("place", "is not a place in this city")
		}
		if err != nil {
			return nil, PageInfo{}, err
		}
	}

	offset := 0
	if q.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(q.Cursor)
		n, err2 := strconv.Atoi(string(raw))
		if err != nil || err2 != nil || n < 0 {
			return nil, PageInfo{}, invalid("cursor", "is not a cursor from this endpoint")
		}
		offset = n
	}
	limit := q.Limit
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	list, err := s.candidates(ctx, filter{cityID: c.id, callerID: callerID, gender: q.Gender, placeName: placeName})
	if err != nil {
		return nil, PageInfo{}, err
	}

	// Availability is a hard filter when a date is given.
	if !date.IsZero() {
		ids := make([]string, len(list))
		for i, b := range list {
			ids[i] = b.ID
		}
		windows, err := s.avail.Windows(ctx, ids, date)
		if err != nil {
			return nil, PageInfo{}, err
		}
		kept := list[:0]
		for _, b := range list {
			var fit []availability.Window
			for _, w := range windows[b.ID] {
				if w.Fits(start, minutes) {
					fit = append(fit, w)
				}
			}
			if len(fit) == 0 {
				continue
			}
			b.Availability = &Availability{Date: q.Date, Windows: fit}
			kept = append(kept, b)
		}
		list = kept
	}

	l, err := s.labels(ctx)
	if err != nil {
		return nil, PageInfo{}, err
	}
	ageDay := today
	if !date.IsZero() {
		ageDay = date
	}
	prefs := Preferences{Languages: q.Languages, Interests: q.Interests, AgeMin: q.AgeMin, AgeMax: q.AgeMax, Background: q.Background}
	for _, b := range list {
		b.Age = ageOn(b.dob, ageDay)
		m := score(b, prefs, placeName, l)
		if b.Availability != nil {
			w := b.Availability.Windows[0]
			m.Reasons = append(m.Reasons, l.t("reason.free", fmt.Sprintf("%02d:%02d–%02d:%02d", w.Start/60, w.Start%60, w.End/60, w.End%60)))
		}
		b.Match = &m
		if q.TripDuration != "" {
			b.EstimatedPrice = &Money{b.HourlyRate.AmountMinor * int64(TripMinutes[q.TripDuration]) / 60, "INR"}
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Match.Score != list[j].Match.Score {
			return list[i].Match.Score > list[j].Match.Score
		}
		return list[i].ID < list[j].ID
	})

	pi := PageInfo{}
	if offset > len(list) {
		offset = len(list)
	}
	end := min(len(list), offset+limit)
	if end < len(list) {
		c := base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(end)))
		pi = PageInfo{NextCursor: &c, HasMore: true}
	}
	return list[offset:end], pi, nil
}

// Search finds verified buddies by name, area or bio (GET /v1/search).
func (s *Service) Search(ctx context.Context, citySlug, q string) ([]*Buddy, error) {
	q = strings.Join(strings.Fields(q), " ")
	if n := utf8.RuneCountInString(q); n < 2 || n > 100 {
		return nil, invalid("q", "must be 2 to 100 characters")
	}
	c, err := s.city(ctx, citySlug)
	if err != nil {
		return nil, err
	}
	list, err := s.candidates(ctx, filter{cityID: c.id, q: q})
	if err != nil {
		return nil, err
	}
	today := c.today(s.now())
	for _, b := range list {
		b.Age = ageOn(b.dob, today)
	}
	if len(list) > 10 {
		list = list[:10]
	}
	if list == nil {
		list = []*Buddy{}
	}
	return list, nil
}

// Profile returns one verified buddy's public profile with weekly hours.
func (s *Service) Profile(ctx context.Context, buddyID string) (*Buddy, error) {
	var cityID, citySlug string
	err := s.pool.QueryRowContext(ctx, `
		SELECT b.city_id::text, c.slug::text FROM profile.buddies b JOIN catalog.cities c ON c.id = b.city_id
		WHERE b.user_id = platform.as_uuid($1)`, buddyID).Scan(&cityID, &citySlug)
	notFound := &Error{Status: 404, Code: "not-found", Detail: "buddy not found"}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFound
	}
	if err != nil {
		return nil, err
	}
	list, err := s.candidates(ctx, filter{cityID: cityID, only: buddyID})
	if err != nil {
		return nil, err
	}
	if len(list) == 1 {
		b := list[0]
		c, err := s.city(ctx, citySlug)
		if err != nil {
			return nil, err
		}
		b.Age = ageOn(b.dob, c.today(s.now()))
		a, err := s.avail.Get(ctx, buddyID)
		if err != nil {
			return nil, err
		}
		b.Weekly = map[string]any{"timezone": a.Timezone, "slots": a.Weekly}
		return b, nil
	}
	return nil, notFound
}
