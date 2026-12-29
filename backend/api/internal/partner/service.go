package partner

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"travelbuddy/api/internal/catalog"
)

// Error is a problem the client can fix.
type Error struct {
	Status       int
	Code, Detail string
}

func (e *Error) Error() string { return e.Code + ": " + e.Detail }

// HTTPProblem implements httpx's problem mapping.
func (e *Error) HTTPProblem() (int, string, string, string) { return e.Status, e.Code, e.Detail, "" }

func invalid(detail string) *Error { return &Error{422, "validation-failed", detail} }

// ProviderStatus says whether a provider answered.
type ProviderStatus struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
}

// Result is what a search returns.
type Result[T any] struct {
	// Available is false when no partner is set up for this vertical yet;
	// the app shows "coming soon".
	Available bool             `json:"available"`
	Items     []T              `json:"items"`
	Providers []ProviderStatus `json:"providers"`
	Note      string           `json:"note"`
}

// Config holds the providers of each vertical and the link secret.
type Config struct {
	Hotels     []HotelProvider
	Transport  []TransportProvider
	Rentals    []RentalProvider
	LinkSecret []byte
	Timeout    time.Duration // per provider; default 4 s
	CacheTTL   time.Duration // default 10 min
}

// Service runs searches across providers.
type Service struct {
	pool    *sql.DB
	catalog *catalog.Service
	cfg     Config
	log     *slog.Logger
	now     func() time.Time

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	until time.Time
	value any
}

// NewService returns the partner service.
func NewService(pool *sql.DB, c *catalog.Service, cfg Config, log *slog.Logger) *Service {
	if cfg.Timeout == 0 {
		cfg.Timeout = 4 * time.Second
	}
	if cfg.CacheTTL == 0 {
		cfg.CacheTTL = 10 * time.Minute
	}
	return &Service{pool: pool, catalog: c, cfg: cfg, log: log, now: time.Now, cache: map[string]cached{}}
}

func (s *Service) cacheGet(key string) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.cache[key]
	if !ok || s.now().After(c.until) {
		return nil, false
	}
	return c.value, true
}

func (s *Service) cachePut(key string, v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cache) > 2000 { // small and bounded: start again rather than track age
		s.cache = map[string]cached{}
	}
	s.cache[key] = cached{until: s.now().Add(s.cfg.CacheTTL), value: v}
}

// gather calls every provider at once, each with the deadline, and keeps
// what came back. A failed provider is logged and reported, not fatal.
func gather[T any](ctx context.Context, s *Service, vertical string, names []string, call func(ctx context.Context, i int) ([]T, error)) ([]T, []ProviderStatus) {
	type answer struct {
		items []T
		err   error
	}
	answers := make([]answer, len(names))
	var wg sync.WaitGroup
	for i := range names {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, s.cfg.Timeout)
			defer cancel()
			defer func() {
				if r := recover(); r != nil {
					answers[i].err = fmt.Errorf("panic: %v", r)
				}
			}()
			answers[i].items, answers[i].err = call(cctx, i)
		}(i)
	}
	wg.Wait()
	var items []T
	status := make([]ProviderStatus, len(names))
	for i, a := range answers {
		status[i] = ProviderStatus{Name: names[i], OK: a.err == nil}
		if a.err != nil {
			s.log.Warn("partner provider failed", "vertical", vertical, "provider", names[i], "error", a.err)
			continue
		}
		items = append(items, a.items...)
	}
	if items == nil {
		items = []T{}
	}
	return items, status
}

func parseDate(field, v string, loc *time.Location) (time.Time, error) {
	t, err := time.ParseInLocation(time.DateOnly, v, loc)
	if err != nil {
		return t, invalid(field + " must be a date (YYYY-MM-DD)")
	}
	return t, nil
}

func (s *Service) city(ctx context.Context, slug string) (catalog.City, *time.Location, error) {
	if slug == "" {
		slug = s.catalog.DefaultCity
	}
	c, err := s.catalog.City(ctx, slug)
	if err != nil {
		return c, nil, err
	}
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		loc = time.FixedZone("IST", 19800)
	}
	return c, loc, nil
}

// Hotels searches stays.
func (s *Service) Hotels(ctx context.Context, citySlug, checkIn, checkOut string, guests, rooms int) (Result[HotelOffer], error) {
	city, loc, err := s.city(ctx, citySlug)
	if err != nil {
		return Result[HotelOffer]{}, err
	}
	in, err := parseDate("checkIn", checkIn, loc)
	if err != nil {
		return Result[HotelOffer]{}, err
	}
	out, err := parseDate("checkOut", checkOut, loc)
	if err != nil {
		return Result[HotelOffer]{}, err
	}
	y, m, d := s.now().In(loc).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, loc)
	switch {
	case in.Before(today):
		return Result[HotelOffer]{}, invalid("checkIn is in the past")
	case !out.After(in):
		return Result[HotelOffer]{}, invalid("checkOut must be after checkIn")
	case out.Sub(in) > 30*24*time.Hour:
		return Result[HotelOffer]{}, invalid("stays are limited to 30 nights")
	case in.After(today.AddDate(1, 0, 0)):
		return Result[HotelOffer]{}, invalid("checkIn must be within a year")
	case guests < 1 || guests > 20:
		return Result[HotelOffer]{}, invalid("guests must be 1 to 20")
	case rooms < 1 || rooms > 10 || rooms > guests:
		return Result[HotelOffer]{}, invalid("rooms must be 1 to 10, and no more than guests")
	}
	res := Result[HotelOffer]{Available: len(s.cfg.Hotels) > 0, Items: []HotelOffer{}, Providers: []ProviderStatus{},
		Note: "Prices and availability come from our partners and may change; you book and pay on the partner's site."}
	if !res.Available {
		return res, nil
	}
	key := fmt.Sprintf("h|%s|%s|%s|%d|%d", city.Slug, checkIn, checkOut, guests, rooms)
	if v, ok := s.cacheGet(key); ok {
		return v.(Result[HotelOffer]), nil
	}
	names := make([]string, len(s.cfg.Hotels))
	for i, p := range s.cfg.Hotels {
		names[i] = p.Name()
	}
	q := HotelQuery{City: city, CheckIn: in, CheckOut: out, Guests: guests, Rooms: rooms}
	res.Items, res.Providers = gather(ctx, s, Hotels, names, func(ctx context.Context, i int) ([]HotelOffer, error) {
		return s.cfg.Hotels[i].SearchHotels(ctx, q)
	})
	for i := range res.Items {
		o := &res.Items[i]
		o.BookURL = s.sign(Hotels, o.Provider, o.Ref, o.Link)
	}
	sortBy(res.Items, func(o HotelOffer) int64 { return o.TotalPrice.AmountMinor })
	s.cachePut(key, res)
	return res, nil
}

// Rentals searches cars.
func (s *Service) Rentals(ctx context.Context, citySlug, pickup, dropoff string, withDriver bool) (Result[RentalOffer], error) {
	city, loc, err := s.city(ctx, citySlug)
	if err != nil {
		return Result[RentalOffer]{}, err
	}
	from, err1 := time.Parse(time.RFC3339, pickup)
	to, err2 := time.Parse(time.RFC3339, dropoff)
	switch {
	case err1 != nil || err2 != nil:
		return Result[RentalOffer]{}, invalid("pickupAt and dropoffAt must be RFC 3339 times, e.g. 2026-12-20T09:00:00+05:30")
	case from.Before(s.now().Add(-5 * time.Minute)):
		return Result[RentalOffer]{}, invalid("pickupAt is in the past")
	case to.Sub(from) < 4*time.Hour:
		return Result[RentalOffer]{}, invalid("rentals are at least 4 hours")
	case to.Sub(from) > 30*24*time.Hour:
		return Result[RentalOffer]{}, invalid("rentals are limited to 30 days")
	case from.After(s.now().AddDate(1, 0, 0)):
		return Result[RentalOffer]{}, invalid("pickupAt must be within a year")
	}
	res := Result[RentalOffer]{Available: len(s.cfg.Rentals) > 0, Items: []RentalOffer{}, Providers: []ProviderStatus{},
		Note: "Prices come from our partners and may change; you book and pay on the partner's site. Check fuel, toll and km terms there."}
	if !res.Available {
		return res, nil
	}
	key := fmt.Sprintf("r|%s|%s|%s|%t", city.Slug, from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339), withDriver)
	if v, ok := s.cacheGet(key); ok {
		return v.(Result[RentalOffer]), nil
	}
	names := make([]string, len(s.cfg.Rentals))
	for i, p := range s.cfg.Rentals {
		names[i] = p.Name()
	}
	q := RentalQuery{City: city, PickupAt: from.In(loc), DropoffAt: to.In(loc), WithDriver: withDriver}
	res.Items, res.Providers = gather(ctx, s, Rentals, names, func(ctx context.Context, i int) ([]RentalOffer, error) {
		return s.cfg.Rentals[i].SearchRentals(ctx, q)
	})
	for i := range res.Items {
		o := &res.Items[i]
		o.BookURL = s.sign(Rentals, o.Provider, o.Ref, o.Link)
	}
	sortBy(res.Items, func(o RentalOffer) int64 { return o.Price.AmountMinor })
	s.cachePut(key, res)
	return res, nil
}

// Transport lists ways to get from one point to another.
func (s *Service) Transport(ctx context.Context, citySlug string, from, to catalog.LatLng, at time.Time) (Result[RideOption], error) {
	city, _, err := s.city(ctx, citySlug)
	if err != nil {
		return Result[RideOption]{}, err
	}
	res := Result[RideOption]{Available: len(s.cfg.Transport) > 0, Items: []RideOption{}, Providers: []ProviderStatus{},
		Note: "Estimates are typical local fares, not quotes: meter and app fares vary with traffic, waiting and surge."}
	if !res.Available {
		return res, nil
	}
	names := make([]string, len(s.cfg.Transport))
	for i, p := range s.cfg.Transport {
		names[i] = p.Name()
	}
	q := TransportQuery{City: city, From: from, To: to, At: at}
	res.Items, res.Providers = gather(ctx, s, Transport, names, func(ctx context.Context, i int) ([]RideOption, error) {
		return s.cfg.Transport[i].Rides(ctx, q)
	})
	for i := range res.Items {
		o := &res.Items[i]
		if o.Link != "" {
			o.BookURL = s.sign(Transport, o.Provider, o.Mode, o.Link)
		}
	}
	sortBy(res.Items, func(o RideOption) int64 { return o.Low.AmountMinor })
	return res, nil
}

func sortBy[T any](xs []T, key func(T) int64) {
	// insertion sort keeps equal prices in provider order; lists are short
	for i := 1; i < len(xs); i++ {
		for j := i; j > 0 && key(xs[j]) < key(xs[j-1]); j-- {
			xs[j], xs[j-1] = xs[j-1], xs[j]
		}
	}
}

// --- outbound links ----------------------------------------------------------------

type link struct {
	Vertical string `json:"v"`
	Provider string `json:"p"`
	Ref      string `json:"r"`
	URL      string `json:"u"`
	Expires  int64  `json:"e"`
}

// LinkTTL is how long a bookUrl works.
const LinkTTL = 24 * time.Hour

func (s *Service) sign(vertical, provider, ref, target string) string {
	if target == "" {
		return ""
	}
	b, _ := json.Marshal(link{vertical, provider, ref, target, s.now().Add(LinkTTL).Unix()})
	payload := base64.RawURLEncoding.EncodeToString(b)
	mac := hmac.New(sha256.New, s.cfg.LinkSecret)
	mac.Write([]byte(payload))
	return "/v1/partners/go/" + payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// ErrBadLink means the token is forged, damaged or expired.
var ErrBadLink = errors.New("partner: bad or expired link")

// Follow checks a bookUrl token, logs the click and returns the partner URL.
func (s *Service) Follow(ctx context.Context, token, userID string) (string, error) {
	payload, sig, ok := strings.Cut(token, ".")
	if !ok {
		return "", ErrBadLink
	}
	mac := hmac.New(sha256.New, s.cfg.LinkSecret)
	mac.Write([]byte(payload))
	want := mac.Sum(nil)
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, want) {
		return "", ErrBadLink
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return "", ErrBadLink
	}
	var l link
	if json.Unmarshal(raw, &l) != nil || s.now().Unix() > l.Expires {
		return "", ErrBadLink
	}
	u, err := url.Parse(l.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", ErrBadLink
	}
	var uid any
	if userID != "" {
		uid = userID
	}
	if _, err := s.pool.ExecContext(ctx, `INSERT INTO partner.clicks (user_id, vertical, provider, ref) VALUES ($1::uuid, $2, $3, $4)`,
		uid, l.Vertical, l.Provider, truncate(l.Ref, 200)); err != nil {
		// Never block the traveller over bookkeeping.
		s.log.Error("partner click not logged", "error", err)
	}
	return u.String(), nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// ClickDay is one row of click statistics.
type ClickDay struct {
	Day      string `json:"day"`
	Vertical string `json:"vertical"`
	Provider string `json:"provider"`
	Clicks   int    `json:"clicks"`
	Users    int    `json:"users"`
}

// Clicks counts clicks per day, vertical and provider (IST days).
func (s *Service) Clicks(ctx context.Context, days int) ([]ClickDay, error) {
	rows, err := s.pool.QueryContext(ctx, `
		SELECT (created_at AT TIME ZONE 'Asia/Kolkata')::date::text AS day, vertical, provider,
		       count(*), count(DISTINCT user_id)
		  FROM partner.clicks WHERE created_at > now() - make_interval(days => $1)
		 GROUP BY 1, 2, 3 ORDER BY 1 DESC, 2, 3`, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ClickDay{}
	for rows.Next() {
		var c ClickDay
		if err := rows.Scan(&c.Day, &c.Vertical, &c.Provider, &c.Clicks, &c.Users); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
