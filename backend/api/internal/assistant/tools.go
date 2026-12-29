package assistant

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"travelbuddy/api/internal/booking"
	"travelbuddy/api/internal/catalog"
	"travelbuddy/api/internal/matching"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Tools is what the AI service may call while answering, on behalf of the
// user it names. Every answer it gives about places, buddies, prices or
// fares comes from here, never from the model's memory.
//
// Tools are served on the internal listener only (INTERNAL_HTTP_ADDR,
// never exposed through the load balancer) and need the shared
// X-Internal-Token.
type Tools struct {
	pool     *sql.DB
	catalog  *catalog.Service
	matching *matching.Service
	trips    *booking.Trips
	token    string
	now      func() time.Time
}

// NewTools returns the tool server.
func NewTools(pool *sql.DB, c *catalog.Service, m *matching.Service, t *booking.Trips, internalToken string) *Tools {
	return &Tools{pool: pool, catalog: c, matching: m, trips: t, token: internalToken, now: time.Now}
}

// Handler serves POST /internal/v1/tools/{name}.
func (t *Tools) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /internal/v1/health", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /internal/v1/tools/{name}", t.serve)
	return mux
}

// ToolError is a tool failure the model should see and work around (a bad
// argument, nothing found), as opposed to a server fault.
type ToolError struct{ Message string }

func (e *ToolError) Error() string { return e.Message }

func toolErr(format string, a ...any) error { return &ToolError{fmt.Sprintf(format, a...)} }

func (t *Tools) serve(w http.ResponseWriter, r *http.Request) {
	// No token is allowed only locally (configuration requires one elsewhere).
	if t.token != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Internal-Token")), []byte(t.token)) != 1 {
		httpx.Error(w, r, http.StatusUnauthorized, httpx.CodeUnauthorized, "missing or invalid internal token")
		return
	}
	user := r.Header.Get("X-Assistant-User")
	if !httpx.ValidUUID(user) {
		httpx.Error(w, r, http.StatusBadRequest, httpx.CodeBadRequest, "X-Assistant-User must be the user's ID")
		return
	}
	var args json.RawMessage
	if p := httpx.DecodeJSON(r, &args); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	out, err := t.Call(r.Context(), user, r.PathValue("name"), args)
	var te *ToolError
	switch {
	case errors.As(err, &te):
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"error": te.Message})
	case err != nil:
		var ce httpx.ClientError
		if errors.As(err, &ce) { // a module's validation error: tell the model
			_, _, detail, _ := ce.HTTPProblem()
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"error": detail})
			return
		}
		logging.FromContext(r.Context()).Error("assistant tool failed", "tool", r.PathValue("name"), "error", err)
		httpx.Error(w, r, http.StatusInternalServerError, httpx.CodeInternal, "tool failed")
	default:
		httpx.WriteJSON(w, http.StatusOK, out)
	}
}

// Call runs one tool.
func (t *Tools) Call(ctx context.Context, userID, name string, raw json.RawMessage) (any, error) {
	decode := func(v any) error {
		if len(raw) == 0 || string(raw) == "null" {
			return nil
		}
		if err := json.Unmarshal(raw, v); err != nil {
			return toolErr("arguments do not match the tool's schema: %v", err)
		}
		return nil
	}
	switch name {
	case "search_places":
		var a SearchPlacesArgs
		if err := decode(&a); err != nil {
			return nil, err
		}
		return t.SearchPlaces(ctx, a)
	case "get_place":
		var a struct {
			ID string `json:"id"`
		}
		if err := decode(&a); err != nil {
			return nil, err
		}
		return t.GetPlace(ctx, a.ID)
	case "search_knowledge":
		var a KnowledgeArgs
		if err := decode(&a); err != nil {
			return nil, err
		}
		return t.SearchKnowledge(ctx, a)
	case "list_experiences":
		var a struct {
			City string `json:"city"`
		}
		if err := decode(&a); err != nil {
			return nil, err
		}
		return t.ListExperiences(ctx, a.City)
	case "find_buddies":
		var a FindBuddiesArgs
		if err := decode(&a); err != nil {
			return nil, err
		}
		return t.FindBuddies(ctx, userID, a)
	case "estimate_fare":
		var a FareArgs
		if err := decode(&a); err != nil {
			return nil, err
		}
		return t.EstimateFare(ctx, a)
	case "plan_day":
		var a PlanArgs
		if err := decode(&a); err != nil {
			return nil, err
		}
		return t.PlanDay(ctx, a)
	case "add_to_wishlist":
		var a TargetArgs
		if err := decode(&a); err != nil {
			return nil, err
		}
		return t.AddToWishlist(ctx, userID, a)
	case "add_to_trip":
		var a TargetArgs
		if err := decode(&a); err != nil {
			return nil, err
		}
		return t.AddToTrip(ctx, userID, a)
	}
	return nil, toolErr("there is no tool called %q", name)
}

// --- places ------------------------------------------------------------------------

// PlaceResult is a place as tools return it.
type PlaceResult struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Category    string         `json:"category"`
	Tagline     string         `json:"tagline"`
	Description string         `json:"description"`
	PriceFrom   *catalog.Money `json:"priceFrom"` // entry or activity price; null when free or unknown
	PriceNote   string         `json:"priceNote"`
	Location    catalog.LatLng `json:"location"`
	DistanceKm  *float64       `json:"distanceKmFromCentre"`
	Rating      *float64       `json:"rating"`
	ImageURL    *string        `json:"imageUrl"`
	ImageAsset  *string        `json:"imageAsset"`
}

func (t *Tools) placeResult(p catalog.Place, centre catalog.LatLng) PlaceResult {
	d := round1(haversineKm(centre, p.Location))
	desc := p.ShortDescription
	if p.Description != nil && *p.Description != "" {
		desc = *p.Description
	}
	return PlaceResult{ID: p.ID, Name: p.Name, Category: p.Category.Slug, Tagline: p.Tagline, Description: desc,
		PriceFrom: p.PriceFrom, PriceNote: p.PriceNote, Location: p.Location, DistanceKm: &d, Rating: p.Rating,
		ImageURL: p.Image.ThumbURL, ImageAsset: p.Image.Asset}
}

// SearchPlacesArgs filters places.
type SearchPlacesArgs struct {
	City     string `json:"city"`
	Category string `json:"category"` // beach, hills, viewpoint, heritage, culture, nature, adventure, food
	Query    string `json:"query"`
	Limit    int    `json:"limit"`
}

// SearchPlaces lists places in a city by category or words, best first.
func (t *Tools) SearchPlaces(ctx context.Context, a SearchPlacesArgs) (any, error) {
	city, err := t.city(ctx, a.City)
	if err != nil {
		return nil, err
	}
	if a.Limit <= 0 || a.Limit > 10 {
		a.Limit = 6
	}
	var places []catalog.Place
	if q := strings.TrimSpace(a.Query); len([]rune(q)) >= 2 {
		res, err := t.catalog.Search(ctx, city.Slug, q, nil)
		if err != nil {
			return nil, err
		}
		for _, p := range res.Places {
			if a.Category == "" || p.Category.Slug == a.Category {
				places = append(places, p)
			}
		}
	} else {
		places, _, err = t.catalog.ListPlaces(ctx, catalog.PlaceQuery{CitySlug: city.Slug, Category: a.Category, Limit: a.Limit})
		if err != nil {
			return nil, err
		}
	}
	if len(places) > a.Limit {
		places = places[:a.Limit]
	}
	out := []PlaceResult{}
	ids := make([]string, 0, len(places))
	for _, p := range places {
		ids = append(ids, p.ID)
	}
	full, err := t.catalog.PlacesByID(ctx, ids) // with descriptions
	if err != nil {
		return nil, err
	}
	for _, p := range places {
		if f, ok := full[p.ID]; ok {
			p = f
		}
		out = append(out, t.placeResult(p, city.Center))
	}
	return map[string]any{"city": city.Name, "places": out,
		"note": "Prices are 'from' prices for entry or activities, in paise. No price means free or not listed."}, nil
}

// GetPlace returns one place in full.
func (t *Tools) GetPlace(ctx context.Context, id string) (any, error) {
	if !httpx.ValidUUID(id) {
		return nil, toolErr("id must be a place ID from search_places")
	}
	p, err := t.catalog.Place(ctx, id, nil, false)
	if err != nil {
		return nil, toolErr("no such place")
	}
	city, err := t.city(ctx, p.CitySlug)
	if err != nil {
		return nil, err
	}
	return t.placeResult(p, city.Center), nil
}

// ListExperiences returns the curated multi-day packages.
func (t *Tools) ListExperiences(ctx context.Context, citySlug string) (any, error) {
	city, err := t.city(ctx, citySlug)
	if err != nil {
		return nil, err
	}
	list, err := t.catalog.ListExperiences(ctx, city.Slug, false)
	if err != nil {
		return nil, err
	}
	type exp struct {
		ID        string        `json:"id"`
		Title     string        `json:"title"`
		Summary   string        `json:"summary"`
		Days      int           `json:"durationDays"`
		Tags      []string      `json:"tags"`
		PriceFrom catalog.Money `json:"priceFrom"`
		Stops     []string      `json:"stops"`
	}
	out := []exp{}
	for _, e := range list {
		full, err := t.catalog.Experience(ctx, e.ID, false)
		if err == nil {
			e = full
		}
		x := exp{ID: e.ID, Title: e.Title, Summary: e.Summary, Days: e.DurationDays, Tags: e.Tags, PriceFrom: e.PriceFrom, Stops: []string{}}
		for _, s := range e.Stops {
			x.Stops = append(x.Stops, s.Name)
		}
		out = append(out, x)
	}
	return map[string]any{"city": city.Name, "experiences": out}, nil
}

func (t *Tools) city(ctx context.Context, slug string) (catalog.City, error) {
	if slug == "" {
		slug = t.catalog.DefaultCity
	}
	c, err := t.catalog.City(ctx, strings.ToLower(slug))
	if err != nil {
		return c, toolErr("unknown city %q; TravelBuddy covers %s", slug, t.catalog.ActiveCityNames(ctx))
	}
	return c, nil
}

// --- retrieval ---------------------------------------------------------------------

// KnowledgeArgs is a semantic search; the AI service embeds the question.
type KnowledgeArgs struct {
	City      string    `json:"city"`
	Embedding []float32 `json:"embedding"`
	Model     string    `json:"model"`
	Types     []string  `json:"types"` // place, experience, buddy
	Limit     int       `json:"limit"`
}

// Passage is one retrieved document.
type Passage struct {
	Type    string  `json:"type"`
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Content string  `json:"content"`
	Score   float64 `json:"score"` // cosine similarity, 1 is identical
}

// SearchKnowledge returns the passages closest to the question.
func (t *Tools) SearchKnowledge(ctx context.Context, a KnowledgeArgs) (any, error) {
	if len(a.Embedding) != Dims {
		return nil, toolErr("embedding must have %d dimensions", Dims)
	}
	city, err := t.city(ctx, a.City)
	if err != nil {
		return nil, err
	}
	if a.Limit <= 0 || a.Limit > 8 {
		a.Limit = 5
	}
	types := a.Types
	if len(types) == 0 {
		types = []string{"place", "experience", "buddy"}
	}
	tj, _ := json.Marshal(types)
	rows, err := t.pool.QueryContext(ctx, `
		SELECT source_type, source_id::text, title, content, 1 - (embedding <=> $1::vector)
		FROM assistant.embeddings
		WHERE city_id = $2::uuid AND model = $3 AND source_type IN (SELECT json_array_elements_text($4::json))
		ORDER BY embedding <=> $1::vector LIMIT $5`, vectorLiteral(a.Embedding), city.ID, a.Model, string(tj), a.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Passage{}
	for rows.Next() {
		var p Passage
		if err := rows.Scan(&p.Type, &p.ID, &p.Title, &p.Content, &p.Score); err != nil {
			return nil, err
		}
		p.Score = math.Round(p.Score*1000) / 1000
		out = append(out, p)
	}
	return map[string]any{"passages": out}, rows.Err()
}

func vectorLiteral(v []float32) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, x := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%g", x)
	}
	b.WriteByte(']')
	return b.String()
}

// --- buddies -----------------------------------------------------------------------

// FindBuddiesArgs narrows the buddy search; blanks come from the user's
// saved preferences.
type FindBuddiesArgs struct {
	City         string   `json:"city"`
	Date         string   `json:"date"` // YYYY-MM-DD
	TripDuration string   `json:"tripDuration"`
	Languages    []string `json:"languages"`
	Interests    []string `json:"interests"`
	Limit        int      `json:"limit"`
}

// BuddyResult is a verified buddy, without contact details.
type BuddyResult struct {
	ID          string          `json:"id"`
	DisplayName string          `json:"displayName"`
	About       string          `json:"about"`
	Languages   []string        `json:"languages"`
	Interests   []string        `json:"interests"`
	Areas       []string        `json:"areas"`
	HourlyRate  matching.Money  `json:"hourlyRate"`
	Estimate    *matching.Money `json:"estimatedPrice"`
	Rating      *float64        `json:"rating"`
	ReviewCount int             `json:"reviewCount"`
	MatchScore  int             `json:"matchScore"`
	Reasons     []string        `json:"matchReasons"`
	Verified    bool            `json:"verified"`
}

// FindBuddies returns verified buddies ranked for this user.
func (t *Tools) FindBuddies(ctx context.Context, userID string, a FindBuddiesArgs) (any, error) {
	city, err := t.city(ctx, a.City)
	if err != nil {
		return nil, err
	}
	if a.Limit <= 0 || a.Limit > 5 {
		a.Limit = 3
	}
	list, _, err := t.matching.Find(ctx, userID, matching.Query{CitySlug: city.Slug, Date: a.Date, TripDuration: a.TripDuration,
		Languages: a.Languages, Interests: a.Interests, Limit: a.Limit})
	if err != nil {
		return nil, err
	}
	out := []BuddyResult{}
	for _, b := range list {
		r := BuddyResult{ID: b.ID, DisplayName: b.DisplayName, About: b.About, Languages: b.Languages, Interests: b.Interests,
			Areas: b.Areas, HourlyRate: b.HourlyRate, Estimate: b.EstimatedPrice, Rating: b.Rating, ReviewCount: b.ReviewCount, Verified: b.Verified}
		if b.Match != nil {
			r.MatchScore, r.Reasons = b.Match.Score, b.Match.Reasons
		}
		out = append(out, r)
	}
	return map[string]any{"city": city.Name, "buddies": out,
		"note": "All are identity-verified. Rates are per hour in paise; contact details appear only after a booking is confirmed."}, nil
}

// --- fares -------------------------------------------------------------------------

// Endpoint is a fare endpoint: a place ID, the city centre, or a position.
type Endpoint struct {
	PlaceID string   `json:"placeId"`
	Name    string   `json:"name"` // a place name, matched against the catalog
	Lat     *float64 `json:"lat"`
	Lng     *float64 `json:"lng"`
}

// FareArgs asks for fares between two points.
type FareArgs struct {
	City string   `json:"city"`
	From Endpoint `json:"from"` // empty: the city centre
	To   Endpoint `json:"to"`
	At   string   `json:"at"` // RFC 3339, for night rates; default now
}

// FareOption is one vehicle's estimate.
type FareOption struct {
	Vehicle string        `json:"vehicle"`
	Label   string        `json:"label"`
	Seats   int           `json:"seats"`
	Low     catalog.Money `json:"low"`
	High    catalog.Money `json:"high"`
}

// RoadFactor turns straight-line distance into a typical road distance.
const RoadFactor = 1.35

// EstimateFare estimates fares from the city's typical rates.
func (t *Tools) EstimateFare(ctx context.Context, a FareArgs) (any, error) {
	city, err := t.city(ctx, a.City)
	if err != nil {
		return nil, err
	}
	from, fromName, err := t.resolve(ctx, city, a.From, true)
	if err != nil {
		return nil, err
	}
	to, toName, err := t.resolve(ctx, city, a.To, false)
	if err != nil {
		return nil, err
	}
	at := t.now()
	if a.At != "" {
		if p, err := time.Parse(time.RFC3339, a.At); err == nil {
			at = p
		}
	}
	res, err := t.Fares(ctx, city.ID, from, to, at)
	if err != nil {
		return nil, err
	}
	if len(res.Options) == 0 {
		return nil, toolErr("no fare rates for %s yet", city.Name)
	}
	km, night, opts := res.DistanceKm, res.Night, res.Options
	return map[string]any{"from": fromName, "to": toName, "distanceKm": round1(km), "night": night, "options": opts,
		"note": "Estimates from typical local rates, not quotes. Amounts in paise. Meter and app fares vary with traffic, waiting and surge."}, nil
}

// FareResult is a fare estimate between two points.
type FareResult struct {
	DistanceKm float64      // road distance, estimated
	Night      bool         // night rates apply (22:00 to 06:00 IST)
	Options    []FareOption // cheapest first; empty when the city has no rates
}

// Fares estimates fares from a city's typical rates. The partners module
// (Phase 10) shows the same numbers on the Transport screen.
func (t *Tools) Fares(ctx context.Context, cityID string, from, to catalog.LatLng, at time.Time) (FareResult, error) {
	ist := at.In(time.FixedZone("IST", 19800))
	res := FareResult{Night: ist.Hour() >= 22 || ist.Hour() < 6, Options: []FareOption{}}
	res.DistanceKm = math.Max(haversineKm(from, to)*RoadFactor, 0.5)
	rows, err := t.pool.QueryContext(ctx, `
		SELECT vehicle, label, seats, base_paise, base_km::float8, per_km_paise, min_paise, night_percent
		FROM assistant.fare_rates WHERE city_id = $1::uuid ORDER BY base_paise`, cityID)
	if err != nil {
		return res, err
	}
	defer rows.Close()
	for rows.Next() {
		var o FareOption
		var base, perKm, min, nightPct int64
		var baseKm float64
		if err := rows.Scan(&o.Vehicle, &o.Label, &o.Seats, &base, &baseKm, &perKm, &min, &nightPct); err != nil {
			return res, err
		}
		fare := float64(base) + math.Max(res.DistanceKm-baseKm, 0)*float64(perKm)
		fare = math.Max(fare, float64(min))
		if res.Night {
			fare *= 1 + float64(nightPct)/100
		}
		// A range: traffic, waiting and app surge move real fares around.
		low, high := roundTo(fare*0.9, 1000), roundTo(fare*1.2, 1000)
		o.Low, o.High = catalog.Money{AmountMinor: low, Currency: "INR"}, catalog.Money{AmountMinor: high, Currency: "INR"}
		res.Options = append(res.Options, o)
	}
	return res, rows.Err()
}

func (t *Tools) resolve(ctx context.Context, city catalog.City, e Endpoint, defaultCentre bool) (catalog.LatLng, string, error) {
	switch {
	case e.PlaceID != "":
		if !httpx.ValidUUID(e.PlaceID) {
			return catalog.LatLng{}, "", toolErr("placeId must be an ID from search_places")
		}
		p, err := t.catalog.Place(ctx, e.PlaceID, nil, false)
		if err != nil {
			return catalog.LatLng{}, "", toolErr("no such place")
		}
		return p.Location, p.Name, nil
	case e.Lat != nil && e.Lng != nil:
		if math.Abs(*e.Lat) > 90 || math.Abs(*e.Lng) > 180 {
			return catalog.LatLng{}, "", toolErr("lat/lng out of range")
		}
		p := catalog.LatLng{Lat: *e.Lat, Lng: *e.Lng}
		if haversineKm(p, city.Center) > 200 {
			return catalog.LatLng{}, "", toolErr("that point is too far from %s to estimate", city.Name)
		}
		return p, "your location", nil
	case strings.TrimSpace(e.Name) != "":
		name := strings.TrimSpace(e.Name)
		if l := strings.ToLower(name); strings.Contains(l, "centre") || strings.Contains(l, "center") || l == city.Slug || l == strings.ToLower(city.Name) {
			return city.Center, city.Name + " city centre", nil
		}
		res, err := t.catalog.Search(ctx, city.Slug, name, nil)
		if err != nil || len(res.Places) == 0 {
			return catalog.LatLng{}, "", toolErr("no place called %q; use search_places first", name)
		}
		return res.Places[0].Location, res.Places[0].Name, nil
	case defaultCentre:
		return city.Center, city.Name + " city centre", nil
	}
	return catalog.LatLng{}, "", toolErr("say where to: a placeId, a place name, or lat/lng")
}

// --- itinerary ---------------------------------------------------------------------

// PlanArgs asks for a one-day plan.
type PlanArgs struct {
	City      string   `json:"city"`
	Hours     int      `json:"hours"`     // 4 to 12, default 8
	Interests []string `json:"interests"` // categories to favour, e.g. beach, heritage
	StartAt   string   `json:"startAt"`   // HH:MM, default 09:00
}

// Stop is one stop of a plan.
type Stop struct {
	Arrive       string        `json:"arrive"` // HH:MM
	Leave        string        `json:"leave"`
	Place        PlaceResult   `json:"place"`
	TravelMins   int           `json:"travelMinutesFromPrevious"`
	TravelKm     float64       `json:"travelKmFromPrevious"`
	CabEstimate  catalog.Money `json:"cabEstimate"` // mini cab, typical
	SuggestedFor string        `json:"suggestedFor"`
}

// visit minutes by category.
var visitMins = map[string]int{"beach": 90, "hills": 180, "viewpoint": 75, "heritage": 60, "culture": 60, "nature": 90, "adventure": 120, "food": 60}

// AvgCitySpeedKmh is a typical in-city road speed with stops.
const AvgCitySpeedKmh = 25.0

// PlanDay builds a one-day route from catalog places: favoured categories
// first, then trending, ordered by a nearest-next walk from the centre, and
// cut to fit the hours. Places too far for a day in town (over 60 km) are
// left to the multi-day experiences.
func (t *Tools) PlanDay(ctx context.Context, a PlanArgs) (any, error) {
	city, err := t.city(ctx, a.City)
	if err != nil {
		return nil, err
	}
	if a.Hours == 0 {
		a.Hours = 8
	}
	if a.Hours < 4 || a.Hours > 12 {
		return nil, toolErr("hours must be 4 to 12")
	}
	start, err := time.Parse("15:04", firstNonEmpty(a.StartAt, "09:00"))
	if err != nil {
		return nil, toolErr("startAt must be HH:MM")
	}
	all, _, err := t.catalog.ListPlaces(ctx, catalog.PlaceQuery{CitySlug: city.Slug, Limit: 50})
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, i := range a.Interests {
		want[strings.ToLower(i)] = true
	}
	var pool []catalog.Place
	for _, p := range all {
		if haversineKm(city.Center, p.Location) <= 60 {
			pool = append(pool, p)
		}
	}
	// Favoured categories first; ListPlaces is already trending order.
	sort.SliceStable(pool, func(i, j int) bool { return want[pool[i].Category.Slug] && !want[pool[j].Category.Slug] })
	var mini *fareRate
	if r, err := t.rate(ctx, city.ID, "mini_cab"); err == nil {
		mini = &r
	}
	budget := a.Hours * 60
	used := 0
	here := city.Center
	clock := start
	var stops []Stop
	picked := map[string]bool{}
	candidates := pool
	if len(candidates) > 8 {
		candidates = candidates[:8] // the best few, then route them
	}
	for {
		best, bestKm := -1, math.MaxFloat64
		for i, p := range candidates {
			if picked[p.ID] {
				continue
			}
			if km := haversineKm(here, p.Location); km < bestKm {
				best, bestKm = i, km
			}
		}
		if best < 0 {
			break
		}
		p := candidates[best]
		road := math.Max(bestKm*RoadFactor, 0.5)
		travel := int(math.Ceil(road / AvgCitySpeedKmh * 60))
		stay := visitMins[p.Category.Slug]
		if stay == 0 {
			stay = 60
		}
		if used+travel+stay > budget {
			picked[p.ID] = true // doesn't fit; try the next nearest
			continue
		}
		picked[p.ID] = true
		clock = clock.Add(time.Duration(travel) * time.Minute)
		s := Stop{Arrive: clock.Format("15:04"), Place: t.placeResult(p, city.Center), TravelMins: travel, TravelKm: round1(road),
			SuggestedFor: suggest(p.Category.Slug, clock)}
		if mini != nil {
			s.CabEstimate = catalog.Money{AmountMinor: roundTo(mini.fare(road), 1000), Currency: "INR"}
		}
		clock = clock.Add(time.Duration(stay) * time.Minute)
		s.Leave = clock.Format("15:04")
		used += travel + stay
		here = p.Location
		stops = append(stops, s)
	}
	if len(stops) == 0 {
		return nil, toolErr("nothing fits in %d hours", a.Hours)
	}
	ids := make([]string, len(stops))
	for i, s := range stops {
		ids[i] = s.Place.ID
	}
	if full, err := t.catalog.PlacesByID(ctx, ids); err == nil {
		for i := range stops {
			if f, ok := full[stops[i].Place.ID]; ok {
				stops[i].Place = t.placeResult(f, city.Center)
			}
		}
	}
	return map[string]any{"city": city.Name, "start": start.Format("15:04"), "end": clock.Format("15:04"), "stops": stops,
		"note": "Travel times assume about 25 km/h in town. Cab amounts are typical mini-cab fares in paise, not quotes. Check opening hours locally."}, nil
}

func suggest(category string, at time.Time) string {
	h := at.Hour()
	switch {
	case category == "beach" && h >= 16:
		return "sunset"
	case category == "beach" && h < 9:
		return "sunrise"
	case category == "viewpoint":
		return "views"
	case category == "heritage" || category == "culture":
		return "history and culture"
	}
	return ""
}

type fareRate struct {
	base, perKm, min int64
	baseKm           float64
}

func (r fareRate) fare(km float64) float64 {
	return math.Max(float64(r.base)+math.Max(km-r.baseKm, 0)*float64(r.perKm), float64(r.min))
}

func (t *Tools) rate(ctx context.Context, cityID, vehicle string) (fareRate, error) {
	var r fareRate
	err := t.pool.QueryRowContext(ctx, `
		SELECT base_paise, base_km::float8, per_km_paise, min_paise FROM assistant.fare_rates WHERE city_id = $1::uuid AND vehicle = $2`,
		cityID, vehicle).Scan(&r.base, &r.baseKm, &r.perKm, &r.min)
	return r, err
}

// --- actions -----------------------------------------------------------------------

// TargetArgs names what to save.
type TargetArgs struct {
	PlaceID      string `json:"placeId"`
	ExperienceID string `json:"experienceId"`
	BuddyID      string `json:"buddyId"`
}

// AddToWishlist saves a place or experience for the user.
func (t *Tools) AddToWishlist(ctx context.Context, userID string, a TargetArgs) (any, error) {
	kind, id := "place", a.PlaceID
	if a.ExperienceID != "" {
		kind, id = "experience", a.ExperienceID
	}
	if !httpx.ValidUUID(id) {
		return nil, toolErr("give a placeId or experienceId from a search")
	}
	if err := t.trips.Save(ctx, userID, kind, id); err != nil {
		return nil, err
	}
	return map[string]any{"saved": true, "kind": kind, "id": id, "name": t.nameOf(ctx, kind, id)}, nil
}

// AddToTrip puts a place, experience or buddy in the user's trip cart.
func (t *Tools) AddToTrip(ctx context.Context, userID string, a TargetArgs) (any, error) {
	for _, v := range []string{a.PlaceID, a.ExperienceID, a.BuddyID} {
		if v != "" && !httpx.ValidUUID(v) {
			return nil, toolErr("IDs must come from a search")
		}
	}
	if a.PlaceID == "" && a.ExperienceID == "" && a.BuddyID == "" {
		return nil, toolErr("give a placeId, experienceId or buddyId")
	}
	cart, err := t.trips.AddToCart(ctx, userID, booking.CartInput{PlaceID: a.PlaceID, ExperienceID: a.ExperienceID, BuddyID: a.BuddyID})
	if err != nil {
		return nil, err
	}
	kind, id := "place", a.PlaceID
	switch {
	case a.ExperienceID != "":
		kind, id = "experience", a.ExperienceID
	case a.BuddyID != "" && a.PlaceID == "":
		kind, id = "buddy", a.BuddyID
	}
	return map[string]any{"added": true, "kind": kind, "id": id, "name": t.nameOf(ctx, kind, id), "itemsInTrip": len(cart.Items)}, nil
}

func (t *Tools) nameOf(ctx context.Context, kind, id string) string {
	switch kind {
	case "place":
		if p, err := t.catalog.Place(ctx, id, nil, false); err == nil {
			return p.Name
		}
	case "experience":
		if e, err := t.catalog.Experience(ctx, id, false); err == nil {
			return e.Title
		}
	case "buddy":
		if b, err := t.matching.Profile(ctx, id); err == nil {
			return b.DisplayName
		}
	}
	return ""
}

// --- geometry ----------------------------------------------------------------------

func haversineKm(a, b catalog.LatLng) float64 {
	const r = 6371.0
	rad := math.Pi / 180
	dLat, dLng := (b.Lat-a.Lat)*rad, (b.Lng-a.Lng)*rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(a.Lat*rad)*math.Cos(b.Lat*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * r * math.Asin(math.Sqrt(h))
}

func round1(x float64) float64 { return math.Round(x*10) / 10 }

// roundTo rounds paise to a multiple of step (₹10 = 1000 paise).
func roundTo(paise float64, step int64) int64 {
	return int64(math.Round(paise/float64(step))) * step
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
