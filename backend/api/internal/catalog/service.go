package catalog

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"travelbuddy/api/internal/media"
	"travelbuddy/api/internal/platform/db"
	"travelbuddy/api/internal/platform/i18n"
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

var (
	errCityNotFound       = &Error{Status: 404, Code: "not-found", Detail: "city not found"}
	errPlaceNotFound      = &Error{Status: 404, Code: "not-found", Detail: "place not found"}
	errExperienceNotFound = &Error{Status: 404, Code: "not-found", Detail: "experience not found"}
)

// --- shapes -------------------------------------------------------------------

// LatLng is a point.
type LatLng struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// ParseNear reads "lat,lng". Empty means no location.
func ParseNear(s string) (*LatLng, error) {
	if s == "" {
		return nil, nil
	}
	a, b, ok := strings.Cut(s, ",")
	lat, err1 := strconv.ParseFloat(strings.TrimSpace(a), 64)
	lng, err2 := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if !ok || err1 != nil || err2 != nil || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		return nil, invalid("near", "must be latitude,longitude, e.g. 17.7142,83.3237")
	}
	return &LatLng{lat, lng}, nil
}

// Money is an amount in paise.
type Money struct {
	AmountMinor int64  `json:"amountMinor"`
	Currency    string `json:"currency"`
}

// Image is either a hosted photo or, for seed data, a picture bundled in
// the app.
type Image struct {
	URL      *string `json:"url"`
	ThumbURL *string `json:"thumbUrl"`
	Asset    *string `json:"asset"`
}

// City is an active city.
type City struct {
	ID       string `json:"id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	State    string `json:"state"`
	Timezone string `json:"timezone"`
	Center   LatLng `json:"center"`
	// Shown on the SOS screen: 112 everywhere in India, plus the city's
	// police control room when known.
	EmergencyNumber   string `json:"emergencyNumber"`
	PoliceControlRoom string `json:"policeControlRoom"`
}

const cityColumns = `id::text, slug::text, name, state, timezone, ST_Y(center::geometry), ST_X(center::geometry),
	emergency_number, police_control_room, i18n::text`

func scanCity(ctx context.Context, row interface{ Scan(...any) error }) (City, error) {
	var c City
	var tr string
	err := row.Scan(&c.ID, &c.Slug, &c.Name, &c.State, &c.Timezone, &c.Center.Lat, &c.Center.Lng,
		&c.EmergencyNumber, &c.PoliceControlRoom, &tr)
	i18n.Localize(ctx, tr, map[string]*string{"name": &c.Name, "state": &c.State})
	return c, err
}

// Category is a kind of place.
type Category struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	Icon string `json:"icon"`
}

// Place is a destination card. Description is filled only on the detail.
type Place struct {
	ID               string   `json:"id"`
	Slug             string   `json:"slug"`
	CitySlug         string   `json:"citySlug"`
	Name             string   `json:"name"`
	Category         Category `json:"category"`
	Tagline          string   `json:"tagline"`
	ShortDescription string   `json:"shortDescription"`
	Description      *string  `json:"description,omitempty"`
	Location         LatLng   `json:"location"`
	Address          string   `json:"address"`
	Image            Image    `json:"image"`
	PriceFrom        *Money   `json:"priceFrom"`
	PriceNote        string   `json:"priceNote"`
	FeaturedTag      string   `json:"featuredTag"`
	DistanceKm       *float64 `json:"distanceKm"`
	// Ratings arrive with reviews (Phase 6).
	Rating      *float64 `json:"rating"`
	ReviewCount int      `json:"reviewCount"`
	Published   bool     `json:"isPublished"`
	// Translations are returned to admins only (the editing view).
	Translations i18n.Texts `json:"translations,omitempty"`

	translations string
}

// Experience is a multi-day package. Stops are filled only on the detail.
type Experience struct {
	ID           string   `json:"id"`
	Slug         string   `json:"slug"`
	CitySlug     string   `json:"citySlug"`
	Title        string   `json:"title"`
	Summary      string   `json:"summary"`
	Description  *string  `json:"description,omitempty"`
	DurationDays int      `json:"durationDays"`
	Tags         []string `json:"tags"`
	PriceFrom    Money    `json:"priceFrom"`
	Image        Image    `json:"image"`
	IsFeatured   bool     `json:"isFeatured"`
	Published    bool     `json:"isPublished"`
	Stops        []Place  `json:"stops,omitempty"`
	// Translations are returned to admins only (the editing view).
	Translations i18n.Texts `json:"translations,omitempty"`

	translations string
}

// PageInfo is cursor pagination.
type PageInfo struct {
	NextCursor *string `json:"nextCursor"`
	HasMore    bool    `json:"hasMore"`
}

// --- service -----------------------------------------------------------------

// Interests reads a traveller's interests (profile module) for picks.
type Interests interface {
	TravellerInterests(ctx context.Context, userID string) ([]string, error)
}

// Service serves and edits the catalog.
type Service struct {
	pool      *sql.DB
	media     *media.Media
	interests Interests
	now       func() time.Time

	// DefaultCity is the city used when a client names none (DEFAULT_CITY).
	DefaultCity string
}

// NewService wires the catalog.
func NewService(pool *sql.DB, m *media.Media, interests Interests) *Service {
	return &Service{pool: pool, media: m, interests: interests, now: time.Now, DefaultCity: "visakhapatnam"}
}

func (s *Service) image(ctx context.Context, key, thumb string) Image {
	if key == "" {
		return Image{}
	}
	if strings.HasPrefix(key, "assets/") {
		return Image{Asset: &key}
	}
	u := s.media.URL(ctx, key)
	img := Image{URL: &u}
	if thumb != "" {
		t := s.media.URL(ctx, thumb)
		img.ThumbURL = &t
	}
	return img
}

// City returns an active city by slug.
func (s *Service) City(ctx context.Context, slug string) (City, error) {
	c, err := scanCity(ctx, s.pool.QueryRowContext(ctx, `
		SELECT `+cityColumns+` FROM catalog.cities WHERE slug = $1 AND is_active`, strings.ToLower(slug)))
	if errors.Is(err, sql.ErrNoRows) {
		return c, errCityNotFound
	}
	return c, err
}

// ActiveCityNames lists active cities' names, for messages.
func (s *Service) ActiveCityNames(ctx context.Context) string {
	cities, err := s.Cities(ctx)
	if err != nil || len(cities) == 0 {
		return "no city yet"
	}
	names := make([]string, len(cities))
	for i, c := range cities {
		names[i] = c.Name
	}
	return strings.Join(names, ", ")
}

// Cities lists active cities.
func (s *Service) Cities(ctx context.Context) ([]City, error) {
	rows, err := s.pool.QueryContext(ctx, `
		SELECT `+cityColumns+` FROM catalog.cities WHERE is_active ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []City{}
	for rows.Next() {
		c, err := scanCity(ctx, rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Categories lists place categories.
func (s *Service) Categories(ctx context.Context) ([]Category, error) {
	rows, err := s.pool.QueryContext(ctx, `SELECT slug, name, icon, i18n::text FROM catalog.categories ORDER BY sort_order, slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Category{}
	for rows.Next() {
		var c Category
		var tr string
		if err := rows.Scan(&c.Slug, &c.Name, &c.Icon, &tr); err != nil {
			return nil, err
		}
		i18n.Localize(ctx, tr, map[string]*string{"name": &c.Name})
		out = append(out, c)
	}
	return out, rows.Err()
}

// placeSelect returns columns for scanPlace. $1 and $2 are the lat/lng for
// distance (NULL for none).
const placeColumns = `
	p.id::text, p.slug::text, c.slug::text, p.name, k.slug, k.name, k.icon, p.tagline, p.short_description,
	p.description, ST_Y(p.location::geometry), ST_X(p.location::geometry), p.address, p.image_key,
	p.image_thumb_key, p.price_from_paise, p.price_note, p.featured_tag, p.is_published,
	CASE WHEN $1::float8 IS NULL THEN NULL
	     ELSE ST_Distance(p.location, ST_SetSRID(ST_MakePoint($2::float8, $1::float8), 4326)::geography) / 1000 END,
	p.i18n::text, k.i18n::text`

const placeFrom = `
	FROM catalog.places p
	JOIN catalog.cities c ON c.id = p.city_id
	JOIN catalog.categories k ON k.slug = p.category_slug`

func nearArgs(near *LatLng) (any, any) {
	if near == nil {
		return nil, nil
	}
	return near.Lat, near.Lng
}

func (s *Service) scanPlaces(ctx context.Context, rows *sql.Rows, withDescription bool) ([]Place, error) {
	defer rows.Close()
	out := []Place{}
	for rows.Next() {
		var p Place
		var desc, key, thumb, tr, ktr string
		var price sql.NullInt64
		var dist sql.NullFloat64
		if err := rows.Scan(&p.ID, &p.Slug, &p.CitySlug, &p.Name, &p.Category.Slug, &p.Category.Name, &p.Category.Icon,
			&p.Tagline, &p.ShortDescription, &desc, &p.Location.Lat, &p.Location.Lng, &p.Address, &key, &thumb,
			&price, &p.PriceNote, &p.FeaturedTag, &p.Published, &dist, &tr, &ktr); err != nil {
			return nil, err
		}
		i18n.Localize(ctx, tr, map[string]*string{"name": &p.Name, "tagline": &p.Tagline,
			"shortDescription": &p.ShortDescription, "description": &desc, "address": &p.Address,
			"priceNote": &p.PriceNote, "featuredTag": &p.FeaturedTag})
		i18n.Localize(ctx, ktr, map[string]*string{"name": &p.Category.Name})
		p.translations = tr
		if withDescription {
			p.Description = &desc
		}
		p.Image = s.image(ctx, key, thumb)
		if price.Valid {
			p.PriceFrom = &Money{price.Int64, "INR"}
		}
		if dist.Valid {
			d := math.Round(dist.Float64*10) / 10
			p.DistanceKm = &d
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PlaceQuery filters ListPlaces.
type PlaceQuery struct {
	CitySlug string
	Category string
	Near     *LatLng
	Sort     string // "trending" (default) | "distance" | "name"
	Cursor   string
	Limit    int
}

func decodeCursor(c string) (int, error) {
	if c == "" {
		return 0, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(c)
	n, err2 := strconv.Atoi(string(b))
	if err != nil || err2 != nil || n < 0 || n > 10_000 {
		return 0, invalid("cursor", "is not a cursor from this endpoint")
	}
	return n, nil
}

func page(offset, limit, got int) PageInfo {
	if got <= limit {
		return PageInfo{}
	}
	c := base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(offset + limit)))
	return PageInfo{NextCursor: &c, HasMore: true}
}

func clampLimit(n, def int) int {
	if n <= 0 {
		return def
	}
	return min(n, 50)
}

// trendingScore ranks by the editorial score plus recent wishlist saves.
const trendingScore = `(p.trending_score + 5 * (SELECT count(*) FROM booking.wishlist_items w
	WHERE w.place_id = p.id AND w.created_at > now() - interval '30 days'))`

// ListPlaces lists published places in a city.
func (s *Service) ListPlaces(ctx context.Context, q PlaceQuery) ([]Place, PageInfo, error) {
	city, err := s.City(ctx, q.CitySlug)
	if err != nil {
		return nil, PageInfo{}, err
	}
	offset, err := decodeCursor(q.Cursor)
	if err != nil {
		return nil, PageInfo{}, err
	}
	limit := clampLimit(q.Limit, 20)
	order := trendingScore + ` DESC, p.name`
	switch q.Sort {
	case "", "trending":
	case "name":
		order = `p.name`
	case "distance":
		if q.Near == nil {
			return nil, PageInfo{}, invalid("near", "is required to sort by distance")
		}
		order = `p.location <-> ST_SetSRID(ST_MakePoint($2::float8, $1::float8), 4326)::geography, p.name`
	default:
		return nil, PageInfo{}, invalid("sort", "must be trending, distance or name")
	}
	lat, lng := nearArgs(q.Near)
	rows, err := s.pool.QueryContext(ctx, `SELECT `+placeColumns+placeFrom+`
		WHERE p.city_id = $3::uuid AND p.is_published AND ($4 = '' OR p.category_slug = $4)
		ORDER BY `+order+` LIMIT $5 OFFSET $6`, lat, lng, city.ID, q.Category, limit+1, offset)
	if err != nil {
		return nil, PageInfo{}, err
	}
	places, err := s.scanPlaces(ctx, rows, false)
	if err != nil {
		return nil, PageInfo{}, err
	}
	pi := page(offset, limit, len(places))
	return places[:min(len(places), limit)], pi, nil
}

// Place returns one place. Unpublished places are visible to admins only.
func (s *Service) Place(ctx context.Context, id string, near *LatLng, includeUnpublished bool) (Place, error) {
	lat, lng := nearArgs(near)
	rows, err := s.pool.QueryContext(ctx, `SELECT `+placeColumns+placeFrom+`
		WHERE p.id = $3::uuid AND (p.is_published OR $4)`, lat, lng, id, includeUnpublished)
	if err != nil {
		return Place{}, err
	}
	places, err := s.scanPlaces(ctx, rows, true)
	if err != nil {
		return Place{}, err
	}
	if len(places) == 0 {
		return Place{}, errPlaceNotFound
	}
	p := places[0]
	if includeUnpublished { // the admin editing view
		p.Translations = i18n.Parse(p.translations)
	}
	return p, nil
}

// PlacesByID returns published places by ID, in no particular order.
func (s *Service) PlacesByID(ctx context.Context, ids []string) (map[string]Place, error) {
	out := map[string]Place{}
	if len(ids) == 0 {
		return out, nil
	}
	b, _ := json.Marshal(ids)
	rows, err := s.pool.QueryContext(ctx, `SELECT `+placeColumns+placeFrom+`
		WHERE p.id IN (SELECT json_array_elements_text($3::json)::uuid)`, nil, nil, string(b))
	if err != nil {
		return nil, err
	}
	places, err := s.scanPlaces(ctx, rows, false)
	if err != nil {
		return nil, err
	}
	for _, p := range places {
		out[p.ID] = p
	}
	return out, nil
}

// --- experiences ---------------------------------------------------------------

const experienceColumns = `
	e.id::text, e.slug::text, c.slug::text, e.title, e.summary, e.description, e.duration_days,
	array_to_json(e.tags)::text, e.price_from_paise, e.image_key, e.image_thumb_key, e.is_featured, e.is_published,
	e.i18n::text`

const experienceFrom = `
	FROM catalog.experiences e JOIN catalog.cities c ON c.id = e.city_id`

func (s *Service) scanExperiences(ctx context.Context, rows *sql.Rows, withDescription bool) ([]Experience, error) {
	defer rows.Close()
	out := []Experience{}
	for rows.Next() {
		var e Experience
		var desc, tags, key, thumb, tr string
		if err := rows.Scan(&e.ID, &e.Slug, &e.CitySlug, &e.Title, &e.Summary, &desc, &e.DurationDays, &tags,
			&e.PriceFrom.AmountMinor, &key, &thumb, &e.IsFeatured, &e.Published, &tr); err != nil {
			return nil, err
		}
		i18n.Localize(ctx, tr, map[string]*string{"title": &e.Title, "summary": &e.Summary, "description": &desc})
		e.translations = tr
		e.PriceFrom.Currency = "INR"
		if withDescription {
			e.Description = &desc
		}
		_ = json.Unmarshal([]byte(tags), &e.Tags)
		if e.Tags == nil {
			e.Tags = []string{}
		}
		e.Image = s.image(ctx, key, thumb)
		out = append(out, e)
	}
	return out, rows.Err()
}

// ListExperiences lists published experiences in a city, featured first.
func (s *Service) ListExperiences(ctx context.Context, citySlug string, featuredOnly bool) ([]Experience, error) {
	city, err := s.City(ctx, citySlug)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.QueryContext(ctx, `SELECT `+experienceColumns+experienceFrom+`
		WHERE e.city_id = $1::uuid AND e.is_published AND (e.is_featured OR NOT $2)
		ORDER BY e.is_featured DESC, e.sort_order, e.title`, city.ID, featuredOnly)
	if err != nil {
		return nil, err
	}
	return s.scanExperiences(ctx, rows, false)
}

// Experience returns one experience with its stops in order.
func (s *Service) Experience(ctx context.Context, id string, includeUnpublished bool) (Experience, error) {
	rows, err := s.pool.QueryContext(ctx, `SELECT `+experienceColumns+experienceFrom+`
		WHERE e.id = $1::uuid AND (e.is_published OR $2)`, id, includeUnpublished)
	if err != nil {
		return Experience{}, err
	}
	list, err := s.scanExperiences(ctx, rows, true)
	if err != nil {
		return Experience{}, err
	}
	if len(list) == 0 {
		return Experience{}, errExperienceNotFound
	}
	e := list[0]
	if includeUnpublished { // the admin editing view
		e.Translations = i18n.Parse(e.translations)
	}
	prow, err := s.pool.QueryContext(ctx, `SELECT `+placeColumns+placeFrom+`
		JOIN catalog.experience_places ep ON ep.place_id = p.id
		WHERE ep.experience_id = $3::uuid ORDER BY ep.position`, nil, nil, id)
	if err != nil {
		return Experience{}, err
	}
	if e.Stops, err = s.scanPlaces(ctx, prow, false); err != nil {
		return Experience{}, err
	}
	return e, nil
}

// ExperiencesByID returns published experiences by ID.
func (s *Service) ExperiencesByID(ctx context.Context, ids []string) (map[string]Experience, error) {
	out := map[string]Experience{}
	if len(ids) == 0 {
		return out, nil
	}
	b, _ := json.Marshal(ids)
	rows, err := s.pool.QueryContext(ctx, `SELECT `+experienceColumns+experienceFrom+`
		WHERE e.id IN (SELECT json_array_elements_text($1::json)::uuid)`, string(b))
	if err != nil {
		return nil, err
	}
	list, err := s.scanExperiences(ctx, rows, false)
	if err != nil {
		return nil, err
	}
	for _, e := range list {
		out[e.ID] = e
	}
	return out, nil
}

// --- home ----------------------------------------------------------------------

// Picks is the "recommended for you" row.
type Picks struct {
	Reason string  `json:"reason"` // "interests" or "popular"
	Items  []Place `json:"items"`
}

// Home is everything the traveller home screen shows, in one call.
type Home struct {
	City        City         `json:"city"`
	Categories  []Category   `json:"categories"`
	Featured    []Place      `json:"featured"`
	Experiences []Experience `json:"experiences"`
	Trending    []Place      `json:"trending"`
	Picks       Picks        `json:"picks"`
}

// Which place categories suit which traveller interests.
var interestCategories = map[string][]string{
	"beaches":       {"beach"},
	"culture":       {"culture", "heritage"},
	"heritage":      {"heritage"},
	"food":          {"food"},
	"street_food":   {"food"},
	"adventure":     {"adventure", "beach"},
	"nature":        {"nature", "hills"},
	"photography":   {"viewpoint", "hills"},
	"art_museums":   {"heritage", "culture"},
	"yoga_wellness": {"nature"},
}

// Home assembles the home screen. userID may be empty (signed out).
func (s *Service) Home(ctx context.Context, citySlug string, near *LatLng, userID string) (Home, error) {
	city, err := s.City(ctx, citySlug)
	if err != nil {
		return Home{}, err
	}
	h := Home{City: city}
	if h.Categories, err = s.Categories(ctx); err != nil {
		return Home{}, err
	}
	lat, lng := nearArgs(near)
	rows, err := s.pool.QueryContext(ctx, `SELECT `+placeColumns+placeFrom+`
		WHERE p.city_id = $3::uuid AND p.is_published AND p.is_featured
		ORDER BY p.trending_score DESC, p.name LIMIT 10`, lat, lng, city.ID)
	if err != nil {
		return Home{}, err
	}
	if h.Featured, err = s.scanPlaces(ctx, rows, false); err != nil {
		return Home{}, err
	}
	if h.Experiences, err = s.ListExperiences(ctx, citySlug, true); err != nil {
		return Home{}, err
	}
	if h.Trending, _, err = s.ListPlaces(ctx, PlaceQuery{CitySlug: citySlug, Near: near, Limit: 8}); err != nil {
		return Home{}, err
	}

	// Picks: places matching the traveller's interests, else popular ones
	// that are not already featured. The AI assistant (Phase 7) will
	// replace this rule.
	cats := []string{}
	if userID != "" && s.interests != nil {
		ints, err := s.interests.TravellerInterests(ctx, userID)
		if err != nil {
			return Home{}, err
		}
		seen := map[string]bool{}
		for _, i := range ints {
			for _, c := range interestCategories[i] {
				if !seen[c] {
					seen[c] = true
					cats = append(cats, c)
				}
			}
		}
	}
	h.Picks.Reason = "popular"
	if len(cats) > 0 {
		h.Picks.Reason = "interests"
	}
	cb, _ := json.Marshal(cats)
	rows, err = s.pool.QueryContext(ctx, `SELECT `+placeColumns+placeFrom+`
		WHERE p.city_id = $3::uuid AND p.is_published
		  AND (json_array_length($4::json) = 0 OR p.category_slug IN (SELECT json_array_elements_text($4::json)))
		  AND (json_array_length($4::json) > 0 OR NOT p.is_featured)
		ORDER BY `+trendingScore+` DESC, p.name LIMIT 6`, lat, lng, city.ID, string(cb))
	if err != nil {
		return Home{}, err
	}
	if h.Picks.Items, err = s.scanPlaces(ctx, rows, false); err != nil {
		return Home{}, err
	}
	return h, nil
}

// --- search --------------------------------------------------------------------

// SearchResult groups matches by kind.
type SearchResult struct {
	Places      []Place      `json:"places"`
	Experiences []Experience `json:"experiences"`
}

// Search finds places and experiences by words (full text, with stemming)
// or by a misspelt name (trigram similarity).
func (s *Service) Search(ctx context.Context, citySlug, q string, near *LatLng) (SearchResult, error) {
	q = strings.Join(strings.Fields(q), " ")
	if n := utf8.RuneCountInString(q); n < 2 || n > 100 {
		return SearchResult{}, invalid("q", "must be 2 to 100 characters")
	}
	city, err := s.City(ctx, citySlug)
	if err != nil {
		return SearchResult{}, err
	}
	lat, lng := nearArgs(near)
	rows, err := s.pool.QueryContext(ctx, `SELECT `+placeColumns+placeFrom+`
		WHERE p.city_id = $3::uuid AND p.is_published
		  AND (p.search @@ websearch_to_tsquery('english', $4) OR p.search @@ websearch_to_tsquery('simple', $4)
		       OR word_similarity($4, p.name) > 0.4
		       OR to_tsvector('simple', p.i18n_text) @@ websearch_to_tsquery('simple', $4)
		       OR word_similarity($4, p.i18n_text) > 0.4)
		ORDER BY greatest(ts_rank(p.search, websearch_to_tsquery('english', $4)),
		                  ts_rank(p.search, websearch_to_tsquery('simple', $4)),
		                  word_similarity($4, p.name) * 0.5,
		                  ts_rank(to_tsvector('simple', p.i18n_text), websearch_to_tsquery('simple', $4)),
		                  word_similarity($4, p.i18n_text) * 0.5) DESC, p.name
		LIMIT 20`, lat, lng, city.ID, q)
	if err != nil {
		return SearchResult{}, err
	}
	var out SearchResult
	if out.Places, err = s.scanPlaces(ctx, rows, false); err != nil {
		return SearchResult{}, err
	}
	erows, err := s.pool.QueryContext(ctx, `SELECT `+experienceColumns+experienceFrom+`
		WHERE e.city_id = $1::uuid AND e.is_published
		  AND (e.search @@ websearch_to_tsquery('english', $2) OR e.search @@ websearch_to_tsquery('simple', $2)
		       OR word_similarity($2, e.title) > 0.4 OR $3 = ANY (e.tags)
		       OR to_tsvector('simple', e.i18n_text) @@ websearch_to_tsquery('simple', $2)
		       OR word_similarity($2, e.i18n_text) > 0.4)
		ORDER BY ts_rank(e.search, websearch_to_tsquery('english', $2)) DESC, e.title
		LIMIT 10`, city.ID, q, strings.ToLower(q))
	if err != nil {
		return SearchResult{}, err
	}
	if out.Experiences, err = s.scanExperiences(ctx, erows, false); err != nil {
		return SearchResult{}, err
	}
	return out, nil
}

// --- admin editing ---------------------------------------------------------------

var slugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// PlaceInput creates or updates a place. On update, nil fields are left
// unchanged.
type PlaceInput struct {
	CitySlug         *string         `json:"citySlug"`
	Slug             *string         `json:"slug"`
	Name             *string         `json:"name"`
	Category         *string         `json:"category"`
	Tagline          *string         `json:"tagline"`
	ShortDescription *string         `json:"shortDescription"`
	Description      *string         `json:"description"`
	Location         *LatLng         `json:"location"`
	Address          *string         `json:"address"`
	PriceFrom        json.RawMessage `json:"priceFrom"` // absent: unchanged; null: cleared
	PriceNote        *string         `json:"priceNote"`
	FeaturedTag      *string         `json:"featuredTag"`
	IsFeatured       *bool           `json:"isFeatured"`
	TrendingScore    *int            `json:"trendingScore"`
	IsPublished      *bool           `json:"isPublished"`
	ImageUploadID    *string         `json:"imageUploadId"`
	// Translations replace all of the place's Hindi and Telugu text when sent.
	Translations *i18n.Texts `json:"translations"`

	price      *Money // parsed PriceFrom
	priceGiven bool
}

func textField(field string, v *string, minLen, maxLen int) error {
	if v == nil {
		return nil
	}
	*v = strings.TrimSpace(*v)
	if n := utf8.RuneCountInString(*v); n < minLen || n > maxLen {
		return invalid(field, fmt.Sprintf("must be %d to %d characters", minLen, maxLen))
	}
	return nil
}

func (in *PlaceInput) validate(create bool) error {
	if create {
		switch {
		case in.CitySlug == nil:
			return invalid("citySlug", "is required")
		case in.Slug == nil:
			return invalid("slug", "is required")
		case in.Name == nil:
			return invalid("name", "is required")
		case in.Category == nil:
			return invalid("category", "is required")
		case in.Location == nil:
			return invalid("location", "is required")
		}
	} else if in.CitySlug != nil {
		return invalid("citySlug", "cannot be changed")
	}
	if in.Slug != nil && !slugRE.MatchString(*in.Slug) {
		return invalid("slug", "must be lower-case letters, digits and single dashes")
	}
	for _, f := range []struct {
		name     string
		v        *string
		min, max int
	}{
		{"name", in.Name, 2, 120}, {"tagline", in.Tagline, 0, 120}, {"shortDescription", in.ShortDescription, 0, 200},
		{"description", in.Description, 0, 4000}, {"address", in.Address, 0, 300}, {"priceNote", in.PriceNote, 0, 60},
		{"featuredTag", in.FeaturedTag, 0, 40},
	} {
		if err := textField(f.name, f.v, f.min, f.max); err != nil {
			return err
		}
	}
	if l := in.Location; l != nil && (l.Lat < -90 || l.Lat > 90 || l.Lng < -180 || l.Lng > 180 || (l.Lat == 0 && l.Lng == 0)) {
		return invalid("location", "is not a valid point")
	}
	if len(in.PriceFrom) > 0 {
		in.priceGiven = true
		if string(in.PriceFrom) != "null" {
			var m Money
			if err := json.Unmarshal(in.PriceFrom, &m); err != nil || m.Currency != "INR" || m.AmountMinor < 0 || m.AmountMinor > 100_000_000 {
				return invalid("priceFrom", "must be a non-negative INR amount or null")
			}
			in.price = &m
		}
	}
	if in.TrendingScore != nil && (*in.TrendingScore < 0 || *in.TrendingScore > 1000) {
		return invalid("trendingScore", "must be 0 to 1000")
	}
	return checkTranslations(in.Translations, placeTranslatable)
}

// Fields an admin may translate.
var (
	placeTranslatable      = []string{"name", "tagline", "shortDescription", "description", "address", "priceNote", "featuredTag"}
	experienceTranslatable = []string{"title", "summary", "description"}
)

func checkTranslations(t *i18n.Texts, allowed []string) error {
	if t == nil {
		return nil
	}
	if field, msg, ok := i18n.Validate(*t, allowed, 5000); !ok {
		return invalid(field, msg)
	}
	return nil
}

func setTranslations(ctx context.Context, tx *sql.Tx, table, id string, t *i18n.Texts) error {
	if t == nil {
		return nil
	}
	b, _ := json.Marshal(*t)
	_, err := tx.ExecContext(ctx, `UPDATE catalog.`+table+` SET i18n = $2::jsonb WHERE id = $1::uuid`, id, string(b))
	return err
}

func (s *Service) checkCategory(ctx context.Context, q db.Querier, slug *string) error {
	if slug == nil {
		return nil
	}
	var ok bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM catalog.categories WHERE slug = $1)`, *slug).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return invalid("category", "is not a known category")
	}
	return nil
}

func uniqueViolation(err error, field, what string) error {
	if err != nil && strings.Contains(err.Error(), "duplicate key") {
		return &Error{Status: 409, Code: "slug-taken", Field: field, Detail: what + " with this slug already exists in the city"}
	}
	return err
}

// coverImage turns an admin upload into catalog photos.
func (s *Service) coverImage(ctx context.Context, adminID, uploadID, prefix string) (string, string, error) {
	data, err := s.media.Consume(ctx, adminID, uploadID, "catalog_image")
	if err != nil {
		return "", "", err
	}
	c, err := media.ProcessCover(data)
	if err != nil {
		return "", "", &Error{Status: 422, Code: "invalid-image", Field: "imageUploadId", Detail: "the file is not a usable photo (JPEG, PNG or WebP)"}
	}
	key, err := media.NewKey(prefix)
	if err != nil {
		return "", "", err
	}
	if err := s.media.PutPublic(ctx, key+".jpg", c.Large, "image/jpeg"); err != nil {
		return "", "", err
	}
	if err := s.media.PutPublic(ctx, key+"-thumb.jpg", c.Thumb, "image/jpeg"); err != nil {
		return "", "", err
	}
	return key + ".jpg", key + "-thumb.jpg", nil
}

func (s *Service) audit(ctx context.Context, q db.Querier, adminID, action, targetType, id string) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO platform.audit_log (actor_user_id, actor_role, action, target_type, target_id)
		VALUES (NULLIF($1, '')::uuid, CASE WHEN $1 = '' THEN 'system' ELSE 'admin' END, $2, $3, $4)`, adminID, action, targetType, id)
	return err
}

// CreatePlace adds a place.
func (s *Service) CreatePlace(ctx context.Context, adminID string, in PlaceInput) (Place, error) {
	if err := in.validate(true); err != nil {
		return Place{}, err
	}
	city, err := s.cityAny(ctx, *in.CitySlug)
	if err != nil {
		return Place{}, err
	}
	if err := s.checkCategory(ctx, s.pool, in.Category); err != nil {
		return Place{}, err
	}
	var id string
	err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			INSERT INTO catalog.places (city_id, slug, name, category_slug, location, is_published)
			VALUES ($1::uuid, $2, $3, $4, ST_SetSRID(ST_MakePoint($6, $5), 4326)::geography, false)
			RETURNING id::text`, city, *in.Slug, *in.Name, *in.Category, in.Location.Lat, in.Location.Lng).Scan(&id)
		if err != nil {
			return uniqueViolation(err, "slug", "a place")
		}
		in.CitySlug, in.Slug, in.Name, in.Category, in.Location = nil, nil, nil, nil, nil
		if in.IsPublished == nil {
			f := false // new places start hidden unless asked otherwise
			in.IsPublished = &f
		}
		return s.applyPlace(ctx, tx, adminID, id, in, "catalog.place_created")
	})
	if err != nil {
		return Place{}, err
	}
	return s.Place(ctx, id, nil, true)
}

// UpdatePlace edits a place.
func (s *Service) UpdatePlace(ctx context.Context, adminID, id string, in PlaceInput) (Place, error) {
	if err := in.validate(false); err != nil {
		return Place{}, err
	}
	if err := s.checkCategory(ctx, s.pool, in.Category); err != nil {
		return Place{}, err
	}
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM catalog.places WHERE id = $1::uuid)`, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errPlaceNotFound
		}
		return s.applyPlace(ctx, tx, adminID, id, in, "catalog.place_updated")
	})
	if err != nil {
		return Place{}, err
	}
	return s.Place(ctx, id, nil, true)
}

func (s *Service) applyPlace(ctx context.Context, tx *sql.Tx, adminID, id string, in PlaceInput, action string) error {
	set := func(col string, v any) error {
		_, err := tx.ExecContext(ctx, `UPDATE catalog.places SET `+col+` = $2 WHERE id = $1::uuid`, id, v)
		return uniqueViolation(err, "slug", "a place")
	}
	for col, v := range map[string]*string{
		"slug": in.Slug, "name": in.Name, "category_slug": in.Category, "tagline": in.Tagline,
		"short_description": in.ShortDescription, "description": in.Description, "address": in.Address,
		"price_note": in.PriceNote, "featured_tag": in.FeaturedTag,
	} {
		if v != nil {
			if err := set(col, *v); err != nil {
				return err
			}
		}
	}
	if in.Location != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE catalog.places SET location = ST_SetSRID(ST_MakePoint($3, $2), 4326)::geography WHERE id = $1::uuid`,
			id, in.Location.Lat, in.Location.Lng); err != nil {
			return err
		}
	}
	if in.priceGiven {
		var v any
		if in.price != nil {
			v = in.price.AmountMinor
		}
		if err := set("price_from_paise", v); err != nil {
			return err
		}
	}
	if in.IsFeatured != nil {
		if err := set("is_featured", *in.IsFeatured); err != nil {
			return err
		}
	}
	if in.TrendingScore != nil {
		if err := set("trending_score", *in.TrendingScore); err != nil {
			return err
		}
	}
	if in.IsPublished != nil {
		if err := set("is_published", *in.IsPublished); err != nil {
			return err
		}
	}
	if in.ImageUploadID != nil {
		key, thumb, err := s.coverImage(ctx, adminID, *in.ImageUploadID, "catalog/places/"+id)
		if err != nil {
			return err
		}
		var oldKey, oldThumb string
		_ = tx.QueryRowContext(ctx, `SELECT image_key, image_thumb_key FROM catalog.places WHERE id = $1::uuid`, id).Scan(&oldKey, &oldThumb)
		if _, err := tx.ExecContext(ctx, `UPDATE catalog.places SET image_key = $2, image_thumb_key = $3 WHERE id = $1::uuid`, id, key, thumb); err != nil {
			return err
		}
		for _, k := range []string{oldKey, oldThumb} {
			if strings.HasPrefix(k, "catalog/") {
				s.media.Delete(ctx, k)
			}
		}
	}
	if err := setTranslations(ctx, tx, "places", id, in.Translations); err != nil {
		return err
	}
	return s.audit(ctx, tx, adminID, action, "place", id)
}

// cityAny finds a city by slug, active or not (admins prepare new cities).
func (s *Service) cityAny(ctx context.Context, slug string) (string, error) {
	var id string
	err := s.pool.QueryRowContext(ctx, `SELECT id::text FROM catalog.cities WHERE slug = $1`, strings.ToLower(slug)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", invalid("citySlug", "is not a known city")
	}
	return id, err
}

// ExperienceInput creates or updates an experience. Nil fields are unchanged.
type ExperienceInput struct {
	CitySlug      *string   `json:"citySlug"`
	Slug          *string   `json:"slug"`
	Title         *string   `json:"title"`
	Summary       *string   `json:"summary"`
	Description   *string   `json:"description"`
	DurationDays  *int      `json:"durationDays"`
	Tags          *[]string `json:"tags"`
	PriceFrom     *Money    `json:"priceFrom"`
	IsFeatured    *bool     `json:"isFeatured"`
	SortOrder     *int      `json:"sortOrder"`
	IsPublished   *bool     `json:"isPublished"`
	StopPlaceIDs  *[]string `json:"stopPlaceIds"` // replaces the itinerary, in order
	ImageUploadID *string   `json:"imageUploadId"`
	// Translations replace all of the experience's Hindi and Telugu text when sent.
	Translations *i18n.Texts `json:"translations"`
}

var tagRE = regexp.MustCompile(`^[a-z0-9_]{2,30}$`)

func (in *ExperienceInput) validate(create bool) error {
	if create {
		switch {
		case in.CitySlug == nil:
			return invalid("citySlug", "is required")
		case in.Slug == nil:
			return invalid("slug", "is required")
		case in.Title == nil:
			return invalid("title", "is required")
		case in.DurationDays == nil:
			return invalid("durationDays", "is required")
		case in.PriceFrom == nil:
			return invalid("priceFrom", "is required")
		}
	} else if in.CitySlug != nil {
		return invalid("citySlug", "cannot be changed")
	}
	if in.Slug != nil && !slugRE.MatchString(*in.Slug) {
		return invalid("slug", "must be lower-case letters, digits and single dashes")
	}
	if err := textField("title", in.Title, 2, 120); err != nil {
		return err
	}
	if err := textField("summary", in.Summary, 0, 200); err != nil {
		return err
	}
	if err := textField("description", in.Description, 0, 4000); err != nil {
		return err
	}
	if in.DurationDays != nil && (*in.DurationDays < 1 || *in.DurationDays > 30) {
		return invalid("durationDays", "must be 1 to 30")
	}
	if p := in.PriceFrom; p != nil && (p.Currency != "INR" || p.AmountMinor < 0 || p.AmountMinor > 100_000_000) {
		return invalid("priceFrom", "must be a non-negative INR amount")
	}
	if in.Tags != nil {
		if len(*in.Tags) > 10 {
			return invalid("tags", "may have at most 10 items")
		}
		for i, t := range *in.Tags {
			t = strings.ToLower(strings.TrimSpace(t))
			if !tagRE.MatchString(t) {
				return invalid("tags", "entries must be 2 to 30 lower-case letters, digits or underscores")
			}
			(*in.Tags)[i] = t
		}
	}
	if in.StopPlaceIDs != nil && len(*in.StopPlaceIDs) > 30 {
		return invalid("stopPlaceIds", "may have at most 30 places")
	}
	return checkTranslations(in.Translations, experienceTranslatable)
}

// CreateExperience adds an experience (hidden until published).
func (s *Service) CreateExperience(ctx context.Context, adminID string, in ExperienceInput) (Experience, error) {
	if err := in.validate(true); err != nil {
		return Experience{}, err
	}
	city, err := s.cityAny(ctx, *in.CitySlug)
	if err != nil {
		return Experience{}, err
	}
	var id string
	err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			INSERT INTO catalog.experiences (city_id, slug, title, duration_days, price_from_paise, is_published)
			VALUES ($1::uuid, $2, $3, $4, $5, false) RETURNING id::text`,
			city, *in.Slug, *in.Title, *in.DurationDays, in.PriceFrom.AmountMinor).Scan(&id)
		if err != nil {
			return uniqueViolation(err, "slug", "an experience")
		}
		in.CitySlug, in.Slug, in.Title, in.DurationDays, in.PriceFrom = nil, nil, nil, nil, nil
		return s.applyExperience(ctx, tx, adminID, id, city, in, "catalog.experience_created")
	})
	if err != nil {
		return Experience{}, err
	}
	return s.Experience(ctx, id, true)
}

// UpdateExperience edits an experience.
func (s *Service) UpdateExperience(ctx context.Context, adminID, id string, in ExperienceInput) (Experience, error) {
	if err := in.validate(false); err != nil {
		return Experience{}, err
	}
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var city string
		err := tx.QueryRowContext(ctx, `SELECT city_id::text FROM catalog.experiences WHERE id = $1::uuid FOR UPDATE`, id).Scan(&city)
		if errors.Is(err, sql.ErrNoRows) {
			return errExperienceNotFound
		}
		if err != nil {
			return err
		}
		return s.applyExperience(ctx, tx, adminID, id, city, in, "catalog.experience_updated")
	})
	if err != nil {
		return Experience{}, err
	}
	return s.Experience(ctx, id, true)
}

func (s *Service) applyExperience(ctx context.Context, tx *sql.Tx, adminID, id, cityID string, in ExperienceInput, action string) error {
	set := func(col string, v any) error {
		_, err := tx.ExecContext(ctx, `UPDATE catalog.experiences SET `+col+` = $2 WHERE id = $1::uuid`, id, v)
		return uniqueViolation(err, "slug", "an experience")
	}
	for col, v := range map[string]*string{"slug": in.Slug, "title": in.Title, "summary": in.Summary, "description": in.Description} {
		if v != nil {
			if err := set(col, *v); err != nil {
				return err
			}
		}
	}
	for col, v := range map[string]*int{"duration_days": in.DurationDays, "sort_order": in.SortOrder} {
		if v != nil {
			if err := set(col, *v); err != nil {
				return err
			}
		}
	}
	for col, v := range map[string]*bool{"is_featured": in.IsFeatured, "is_published": in.IsPublished} {
		if v != nil {
			if err := set(col, *v); err != nil {
				return err
			}
		}
	}
	if in.PriceFrom != nil {
		if err := set("price_from_paise", in.PriceFrom.AmountMinor); err != nil {
			return err
		}
	}
	if in.Tags != nil {
		b, _ := json.Marshal(*in.Tags)
		if _, err := tx.ExecContext(ctx, `UPDATE catalog.experiences SET tags = ARRAY(SELECT json_array_elements_text($2::json)) WHERE id = $1::uuid`, id, string(b)); err != nil {
			return err
		}
	}
	if in.StopPlaceIDs != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM catalog.experience_places WHERE experience_id = $1::uuid`, id); err != nil {
			return err
		}
		seen := map[string]bool{}
		for i, pid := range *in.StopPlaceIDs {
			if seen[pid] {
				return invalid("stopPlaceIds", "must not repeat a place")
			}
			seen[pid] = true
			var ok bool
			if err := tx.QueryRowContext(ctx, `
				SELECT EXISTS (SELECT 1 FROM catalog.places WHERE id = platform.as_uuid($1) AND city_id = $2::uuid)`, pid, cityID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return invalid("stopPlaceIds", "contains a place that is not in this city")
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO catalog.experience_places (experience_id, place_id, position) VALUES ($1::uuid, $2::uuid, $3)`,
				id, pid, i); err != nil {
				return err
			}
		}
	}
	if in.ImageUploadID != nil {
		key, thumb, err := s.coverImage(ctx, adminID, *in.ImageUploadID, "catalog/experiences/"+id)
		if err != nil {
			return err
		}
		var oldKey, oldThumb string
		_ = tx.QueryRowContext(ctx, `SELECT image_key, image_thumb_key FROM catalog.experiences WHERE id = $1::uuid`, id).Scan(&oldKey, &oldThumb)
		if _, err := tx.ExecContext(ctx, `UPDATE catalog.experiences SET image_key = $2, image_thumb_key = $3 WHERE id = $1::uuid`, id, key, thumb); err != nil {
			return err
		}
		for _, k := range []string{oldKey, oldThumb} {
			if strings.HasPrefix(k, "catalog/") {
				s.media.Delete(ctx, k)
			}
		}
	}
	if err := setTranslations(ctx, tx, "experiences", id, in.Translations); err != nil {
		return err
	}
	return s.audit(ctx, tx, adminID, action, "experience", id)
}
