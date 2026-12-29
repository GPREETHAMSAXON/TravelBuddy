package booking

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"travelbuddy/api/internal/catalog"
	"travelbuddy/api/internal/matching"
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

// Buddies looks up bookable buddies (matching module).
type Buddies interface {
	Profile(ctx context.Context, buddyID string) (*matching.Buddy, error)
}

// Trips manages wishlists and trip carts.
type Trips struct {
	pool    *sql.DB
	catalog *catalog.Service
	buddies Buddies
	now     func() time.Time
}

// NewTrips wires wishlists and carts.
func NewTrips(pool *sql.DB, c *catalog.Service, b Buddies) *Trips {
	return &Trips{pool: pool, catalog: c, buddies: b, now: time.Now}
}

// --- wishlist ---------------------------------------------------------------------

// WishlistItem is one saved place or experience.
type WishlistItem struct {
	ID         string              `json:"id"`
	Kind       string              `json:"kind"` // place | experience
	Place      *catalog.Place      `json:"place,omitempty"`
	Experience *catalog.Experience `json:"experience,omitempty"`
	SavedAt    time.Time           `json:"savedAt"`
}

const maxWishlist = 200

// Wishlist lists saved items, newest first. Items that were unpublished
// since are left out.
func (t *Trips) Wishlist(ctx context.Context, userID string) ([]WishlistItem, error) {
	rows, err := t.pool.QueryContext(ctx, `
		SELECT id::text, coalesce(place_id::text, ''), coalesce(experience_id::text, ''), created_at
		FROM booking.wishlist_items WHERE user_id = $1::uuid ORDER BY created_at DESC, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	var items []WishlistItem
	var placeIDs, expIDs []string
	ref := map[int]string{}
	for rows.Next() {
		var it WishlistItem
		var pid, eid string
		if err := rows.Scan(&it.ID, &pid, &eid, &it.SavedAt); err != nil {
			rows.Close()
			return nil, err
		}
		if pid != "" {
			it.Kind = "place"
			placeIDs = append(placeIDs, pid)
			ref[len(items)] = pid
		} else {
			it.Kind = "experience"
			expIDs = append(expIDs, eid)
			ref[len(items)] = eid
		}
		items = append(items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	places, err := t.catalog.PlacesByID(ctx, placeIDs)
	if err != nil {
		return nil, err
	}
	exps, err := t.catalog.ExperiencesByID(ctx, expIDs)
	if err != nil {
		return nil, err
	}
	out := []WishlistItem{}
	for i, it := range items {
		if it.Kind == "place" {
			if p, ok := places[ref[i]]; ok && p.Published {
				it.Place = &p
				out = append(out, it)
			}
		} else if e, ok := exps[ref[i]]; ok && e.Published {
			it.Experience = &e
			out = append(out, it)
		}
	}
	return out, nil
}

// Save adds a place or experience to the wishlist. Saving twice is fine.
func (t *Trips) Save(ctx context.Context, userID, kind, id string) error {
	var exists bool
	table := map[string]string{"place": "catalog.places", "experience": "catalog.experiences"}[kind]
	if err := t.pool.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE id = $1::uuid AND is_published)`, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return &Error{Status: 404, Code: "not-found", Detail: kind + " not found"}
	}
	var n int
	if err := t.pool.QueryRowContext(ctx, `SELECT count(*) FROM booking.wishlist_items WHERE user_id = $1::uuid`, userID).Scan(&n); err != nil {
		return err
	}
	if n >= maxWishlist {
		return &Error{Status: 409, Code: "wishlist-full", Detail: "the wishlist holds at most 200 items"}
	}
	col := kind + "_id"
	_, err := t.pool.ExecContext(ctx, `
		INSERT INTO booking.wishlist_items (user_id, `+col+`) VALUES ($1::uuid, $2::uuid)
		ON CONFLICT DO NOTHING`, userID, id)
	return err
}

// Unsave removes an item. Removing something not saved is fine.
func (t *Trips) Unsave(ctx context.Context, userID, kind, id string) error {
	col := map[string]string{"place": "place_id", "experience": "experience_id"}[kind]
	_, err := t.pool.ExecContext(ctx, `DELETE FROM booking.wishlist_items WHERE user_id = $1::uuid AND `+col+` = $2::uuid`, userID, id)
	return err
}

// --- cart ---------------------------------------------------------------------------

// CartBuddy is the buddy chosen for an item.
type CartBuddy struct {
	ID          string           `json:"id"`
	DisplayName string           `json:"displayName"`
	Avatar      *matching.Avatar `json:"avatar"`
	HourlyRate  catalog.Money    `json:"hourlyRate"`
}

// CartItem is one planned outing.
type CartItem struct {
	ID             string              `json:"id"`
	Kind           string              `json:"kind"`
	Place          *catalog.Place      `json:"place,omitempty"`
	Experience     *catalog.Experience `json:"experience,omitempty"`
	Buddy          *CartBuddy          `json:"buddy"`
	Date           string              `json:"date"`
	Start          *string             `json:"start"`
	TripDuration   string              `json:"tripDuration"`
	Travellers     int                 `json:"travellers"`
	Note           string              `json:"note"`
	EstimatedPrice catalog.Money       `json:"estimatedPrice"`
	Unavailable    bool                `json:"unavailable"` // the place, experience or buddy can no longer be booked
}

// Cart is the whole trip cart.
type Cart struct {
	Items          []CartItem    `json:"items"`
	EstimatedTotal catalog.Money `json:"estimatedTotal"`
}

// CartInput adds an item.
type CartInput struct {
	PlaceID      string `json:"placeId"`
	ExperienceID string `json:"experienceId"`
	BuddyID      string `json:"buddyId"`
	Date         string `json:"date"`
	Start        string `json:"start"`
	TripDuration string `json:"tripDuration"`
	Travellers   int    `json:"travellers"`
	Note         string `json:"note"`
}

const maxCartItems = 20

var clockRE = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d)$`)

func istToday(now time.Time) time.Time {
	n := now.In(time.FixedZone("IST", 5*3600+1800))
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// estimate prices an item: the buddy's time plus the per-person price.
func estimate(it CartItem) int64 {
	var total int64
	if it.Buddy != nil {
		total += it.Buddy.HourlyRate.AmountMinor * int64(matching.TripMinutes[it.TripDuration]) / 60
	}
	switch {
	case it.Experience != nil:
		total += it.Experience.PriceFrom.AmountMinor * int64(it.Travellers)
	case it.Place != nil && it.Place.PriceFrom != nil:
		total += it.Place.PriceFrom.AmountMinor * int64(it.Travellers)
	}
	return total
}

// AddToCart validates and adds an item, returning the cart.
func (t *Trips) AddToCart(ctx context.Context, userID string, in CartInput) (Cart, error) {
	switch {
	case (in.PlaceID == "") == (in.ExperienceID == ""):
		return Cart{}, invalid("placeId", "or experienceId is required (exactly one)")
	case in.TripDuration == "":
		return Cart{}, invalid("tripDuration", "is required")
	}
	if _, ok := matching.TripMinutes[in.TripDuration]; !ok {
		return Cart{}, invalid("tripDuration", "must be one_to_three_hours, three_to_five_hours, half_day or full_day")
	}
	d, err := time.Parse("2006-01-02", in.Date)
	if err != nil {
		return Cart{}, invalid("date", "must be YYYY-MM-DD")
	}
	today := istToday(t.now())
	if d.Before(today) || d.After(today.AddDate(0, 6, 0)) {
		return Cart{}, invalid("date", "must be between today and six months ahead")
	}
	var start any
	if in.Start != "" {
		m := clockRE.FindStringSubmatch(in.Start)
		if m == nil {
			return Cart{}, invalid("start", "must be HH:MM")
		}
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		start = h*60 + mi
	}
	if in.Travellers == 0 {
		in.Travellers = 1
	}
	if in.Travellers < 1 || in.Travellers > 10 {
		return Cart{}, invalid("travellers", "must be 1 to 10")
	}
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 500 {
		return Cart{}, invalid("note", "must be at most 500 characters")
	}

	// The place or experience must be published; its city decides which
	// buddies can be chosen.
	var city string
	notFound := func(what string) error { return &Error{Status: 404, Code: "not-found", Detail: what + " not found"} }
	if in.PlaceID != "" {
		err = t.pool.QueryRowContext(ctx, `
			SELECT c.slug::text FROM catalog.places p JOIN catalog.cities c ON c.id = p.city_id
			WHERE p.id = platform.as_uuid($1) AND p.is_published`, in.PlaceID).Scan(&city)
		if errors.Is(err, sql.ErrNoRows) {
			return Cart{}, notFound("place")
		}
	} else {
		err = t.pool.QueryRowContext(ctx, `
			SELECT c.slug::text FROM catalog.experiences e JOIN catalog.cities c ON c.id = e.city_id
			WHERE e.id = platform.as_uuid($1) AND e.is_published`, in.ExperienceID).Scan(&city)
		if errors.Is(err, sql.ErrNoRows) {
			return Cart{}, notFound("experience")
		}
	}
	if err != nil {
		return Cart{}, err
	}
	if in.BuddyID != "" {
		b, err := t.buddies.Profile(ctx, in.BuddyID)
		if err != nil {
			var me *matching.Error
			if errors.As(err, &me) && me.Status == 404 {
				return Cart{}, invalid("buddyId", "is not a verified buddy who can be booked")
			}
			return Cart{}, err
		}
		if b.City != city {
			return Cart{}, invalid("buddyId", "is a buddy in another city")
		}
	}

	var n int
	if err := t.pool.QueryRowContext(ctx, `SELECT count(*) FROM booking.cart_items WHERE user_id = $1::uuid`, userID).Scan(&n); err != nil {
		return Cart{}, err
	}
	if n >= maxCartItems {
		return Cart{}, &Error{Status: 409, Code: "cart-full", Detail: "the trip cart holds at most 20 items"}
	}
	if _, err := t.pool.ExecContext(ctx, `
		INSERT INTO booking.cart_items (user_id, place_id, experience_id, buddy_id, on_date, start_minute, trip_duration, travellers, note)
		VALUES ($1::uuid, NULLIF($2, '')::uuid, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid, $5, $6, $7, $8, $9)`,
		userID, in.PlaceID, in.ExperienceID, in.BuddyID, in.Date, start, in.TripDuration, in.Travellers, in.Note); err != nil {
		return Cart{}, err
	}
	return t.Cart(ctx, userID)
}

// RemoveFromCart deletes one item.
func (t *Trips) RemoveFromCart(ctx context.Context, userID, itemID string) (Cart, error) {
	res, err := t.pool.ExecContext(ctx, `DELETE FROM booking.cart_items WHERE id = $1::uuid AND user_id = $2::uuid`, itemID, userID)
	if err != nil {
		return Cart{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Cart{}, &Error{Status: 404, Code: "not-found", Detail: "cart item not found"}
	}
	return t.Cart(ctx, userID)
}

// ClearCart empties the cart.
func (t *Trips) ClearCart(ctx context.Context, userID string) error {
	_, err := t.pool.ExecContext(ctx, `DELETE FROM booking.cart_items WHERE user_id = $1::uuid`, userID)
	return err
}

// Cart returns the cart with current prices. Items for dates that have
// passed are removed.
func (t *Trips) Cart(ctx context.Context, userID string) (Cart, error) {
	if _, err := t.pool.ExecContext(ctx, `DELETE FROM booking.cart_items WHERE user_id = $1::uuid AND on_date < $2`,
		userID, istToday(t.now())); err != nil {
		return Cart{}, err
	}
	rows, err := t.pool.QueryContext(ctx, `
		SELECT id::text, coalesce(place_id::text, ''), coalesce(experience_id::text, ''), coalesce(buddy_id::text, ''),
		       on_date, start_minute, trip_duration, travellers, note
		FROM booking.cart_items WHERE user_id = $1::uuid ORDER BY on_date, created_at`, userID)
	if err != nil {
		return Cart{}, err
	}
	type raw struct {
		item              CartItem
		place, exp, buddy string
	}
	var list []raw
	var placeIDs, expIDs []string
	for rows.Next() {
		var r raw
		var d time.Time
		var st sql.NullInt32
		if err := rows.Scan(&r.item.ID, &r.place, &r.exp, &r.buddy, &d, &st, &r.item.TripDuration, &r.item.Travellers, &r.item.Note); err != nil {
			rows.Close()
			return Cart{}, err
		}
		r.item.Date = d.Format("2006-01-02")
		if st.Valid {
			s := fmt.Sprintf("%02d:%02d", st.Int32/60, st.Int32%60)
			r.item.Start = &s
		}
		if r.place != "" {
			placeIDs = append(placeIDs, r.place)
		} else {
			expIDs = append(expIDs, r.exp)
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Cart{}, err
	}
	places, err := t.catalog.PlacesByID(ctx, placeIDs)
	if err != nil {
		return Cart{}, err
	}
	exps, err := t.catalog.ExperiencesByID(ctx, expIDs)
	if err != nil {
		return Cart{}, err
	}
	cart := Cart{Items: []CartItem{}, EstimatedTotal: catalog.Money{Currency: "INR"}}
	buddyCache := map[string]*matching.Buddy{}
	for _, r := range list {
		it := r.item
		if r.place != "" {
			it.Kind = "place"
			if p, ok := places[r.place]; ok {
				it.Place = &p
				it.Unavailable = !p.Published
			}
		} else {
			it.Kind = "experience"
			if e, ok := exps[r.exp]; ok {
				it.Experience = &e
				it.Unavailable = !e.Published
			}
		}
		if r.buddy != "" {
			b, ok := buddyCache[r.buddy]
			if !ok {
				b, err = t.buddies.Profile(ctx, r.buddy)
				if err != nil {
					var me *matching.Error
					if !errors.As(err, &me) {
						return Cart{}, err
					}
					b = nil
				}
				buddyCache[r.buddy] = b
			}
			if b == nil {
				it.Unavailable = true // the buddy lost their badge or left
			} else {
				it.Buddy = &CartBuddy{ID: b.ID, DisplayName: b.DisplayName, Avatar: b.Avatar,
					HourlyRate: catalog.Money{AmountMinor: b.HourlyRate.AmountMinor, Currency: "INR"}}
			}
		}
		it.EstimatedPrice = catalog.Money{AmountMinor: estimate(it), Currency: "INR"}
		if !it.Unavailable {
			cart.EstimatedTotal.AmountMinor += it.EstimatedPrice.AmountMinor
		}
		cart.Items = append(cart.Items, it)
	}
	return cart, nil
}
