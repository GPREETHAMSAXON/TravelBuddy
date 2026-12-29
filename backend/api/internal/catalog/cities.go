package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"travelbuddy/api/internal/platform/db"
	"travelbuddy/api/internal/platform/i18n"
)

// Cities are configuration, not code (Phase 10): an admin creates one, fills
// its catalog (in the admin console, or by importing a city pack with
// `admin import-city`), and switches it on once it is ready. Nothing in the
// app or the API names a city.

// Readiness thresholds: a city goes live only with enough to show.
const (
	minPlacesToLaunch     = 3
	minFareRatesToLaunch  = 1
	cityTranslatableNames = "name,state"
)

// AdminCity is a city as admins manage it, with what it still lacks.
type AdminCity struct {
	City
	IsActive         bool       `json:"isActive"`
	Places           int        `json:"publishedPlaces"`
	Experiences      int        `json:"publishedExperiences"`
	VerifiedBuddies  int        `json:"verifiedBuddies"`
	FareRates        int        `json:"fareRates"`
	Missing          []string   `json:"missing"` // empty when it can go live
	Translations     i18n.Texts `json:"translations"`
	translationsJSON string
}

// CityInput creates or updates a city. On update, nil fields are unchanged.
type CityInput struct {
	Slug              *string     `json:"slug"`
	Name              *string     `json:"name"`
	State             *string     `json:"state"`
	Timezone          *string     `json:"timezone"`
	Center            *LatLng     `json:"center"`
	EmergencyNumber   *string     `json:"emergencyNumber"`
	PoliceControlRoom *string     `json:"policeControlRoom"`
	Translations      *i18n.Texts `json:"translations"`
	IsActive          *bool       `json:"isActive"`
}

var (
	errCityNotReady = &Error{Status: 409, Code: "city-not-ready", Detail: "the city is not ready to go live"}
	phoneDigitsRE   = regexp.MustCompile(`^[0-9]{3,15}$`)
	controlRoomRE   = regexp.MustCompile(`^[0-9 +-]{0,20}$`)
)

func (in *CityInput) validate(create bool) error {
	if create {
		switch {
		case in.Slug == nil:
			return invalid("slug", "is required")
		case in.Name == nil:
			return invalid("name", "is required")
		case in.State == nil:
			return invalid("state", "is required")
		case in.Center == nil:
			return invalid("center", "is required")
		}
		if in.IsActive != nil && *in.IsActive {
			return invalid("isActive", "a new city starts inactive; switch it on once its catalog is ready")
		}
	} else if in.Slug != nil {
		return invalid("slug", "cannot be changed")
	}
	if in.Slug != nil {
		*in.Slug = strings.ToLower(strings.TrimSpace(*in.Slug))
		if !slugRE.MatchString(*in.Slug) || len(*in.Slug) > 60 {
			return invalid("slug", "must be lower-case letters, digits and single hyphens")
		}
	}
	if err := textField("name", in.Name, 2, 80); err != nil {
		return err
	}
	if err := textField("state", in.State, 2, 80); err != nil {
		return err
	}
	if in.Timezone != nil {
		if _, err := time.LoadLocation(*in.Timezone); err != nil || *in.Timezone == "" || *in.Timezone == "Local" {
			return invalid("timezone", "must be an IANA time zone such as Asia/Kolkata")
		}
	}
	if c := in.Center; c != nil && (c.Lat < -90 || c.Lat > 90 || c.Lng < -180 || c.Lng > 180) {
		return invalid("center", "must be a valid latitude and longitude")
	}
	if in.EmergencyNumber != nil && !phoneDigitsRE.MatchString(*in.EmergencyNumber) {
		return invalid("emergencyNumber", "must be 3 to 15 digits")
	}
	if in.PoliceControlRoom != nil && !controlRoomRE.MatchString(*in.PoliceControlRoom) {
		return invalid("policeControlRoom", "must be a phone number")
	}
	return checkTranslations(in.Translations, strings.Split(cityTranslatableNames, ","))
}

const adminCityQuery = `
	SELECT ` + cityColumns + `, is_active,
	       (SELECT count(*) FROM catalog.places p WHERE p.city_id = c.id AND p.is_published),
	       (SELECT count(*) FROM catalog.experiences e WHERE e.city_id = c.id AND e.is_published),
	       (SELECT count(*) FROM profile.buddies b
	          JOIN verification.badges vb ON vb.user_id = b.user_id AND vb.badge = 'verified_buddy' AND vb.revoked_at IS NULL
	          WHERE b.city_id = c.id),
	       (SELECT count(*) FROM assistant.fare_rates f WHERE f.city_id = c.id)
	FROM catalog.cities c`

func (s *Service) scanAdminCities(ctx context.Context, rows *sql.Rows) ([]AdminCity, error) {
	defer rows.Close()
	out := []AdminCity{}
	for rows.Next() {
		var a AdminCity
		if err := rows.Scan(&a.ID, &a.Slug, &a.Name, &a.State, &a.Timezone, &a.Center.Lat, &a.Center.Lng,
			&a.EmergencyNumber, &a.PoliceControlRoom, &a.translationsJSON,
			&a.IsActive, &a.Places, &a.Experiences, &a.VerifiedBuddies, &a.FareRates); err != nil {
			return nil, err
		}
		a.Translations = i18n.Parse(a.translationsJSON)
		if a.Translations == nil {
			a.Translations = i18n.Texts{}
		}
		a.Missing = missing(a)
		out = append(out, a)
	}
	return out, rows.Err()
}

// missing lists what a city needs before it can go live. Buddies are not
// required: travellers can browse and use the assistant first, and the
// first buddies are onboarded once the city is visible.
func missing(a AdminCity) []string {
	out := []string{}
	if a.Places < minPlacesToLaunch {
		out = append(out, "at least 3 published places")
	}
	if a.FareRates < minFareRatesToLaunch {
		out = append(out, "fare rates for the assistant's fare estimates")
	}
	return out
}

// AdminCities lists every city, live or not, with its readiness.
func (s *Service) AdminCities(ctx context.Context) ([]AdminCity, error) {
	rows, err := s.pool.QueryContext(ctx, adminCityQuery+` ORDER BY c.is_active DESC, c.name`)
	if err != nil {
		return nil, err
	}
	return s.scanAdminCities(ctx, rows)
}

// AdminCity returns one city by slug, live or not.
func (s *Service) AdminCity(ctx context.Context, slug string) (AdminCity, error) {
	rows, err := s.pool.QueryContext(ctx, adminCityQuery+` WHERE c.slug = $1`, strings.ToLower(slug))
	if err != nil {
		return AdminCity{}, err
	}
	list, err := s.scanAdminCities(ctx, rows)
	if err != nil {
		return AdminCity{}, err
	}
	if len(list) == 0 {
		return AdminCity{}, errCityNotFound
	}
	return list[0], nil
}

// CreateCity adds an inactive city.
func (s *Service) CreateCity(ctx context.Context, adminID string, in CityInput) (AdminCity, error) {
	if err := in.validate(true); err != nil {
		return AdminCity{}, err
	}
	tz := "Asia/Kolkata"
	if in.Timezone != nil {
		tz = *in.Timezone
	}
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var id string
		err := tx.QueryRowContext(ctx, `
			INSERT INTO catalog.cities (slug, name, state, timezone, center, is_active)
			VALUES ($1, $2, $3, $4, ST_SetSRID(ST_MakePoint($6, $5), 4326)::geography, false)
			RETURNING id::text`, *in.Slug, *in.Name, *in.State, tz, in.Center.Lat, in.Center.Lng).Scan(&id)
		if err != nil {
			if strings.Contains(err.Error(), "duplicate key") {
				return &Error{Status: 409, Code: "slug-taken", Field: "slug", Detail: "a city with this slug already exists"}
			}
			return err
		}
		in.Center, in.Timezone, in.Name, in.State = nil, nil, nil, nil
		return s.applyCity(ctx, tx, adminID, id, in, "city.created")
	})
	if err != nil {
		return AdminCity{}, err
	}
	return s.AdminCity(ctx, *in.Slug)
}

// UpdateCity edits a city. Switching it on checks readiness first.
func (s *Service) UpdateCity(ctx context.Context, adminID, slug string, in CityInput) (AdminCity, error) {
	if err := in.validate(false); err != nil {
		return AdminCity{}, err
	}
	current, err := s.AdminCity(ctx, slug)
	if err != nil {
		return AdminCity{}, err
	}
	if in.IsActive != nil && *in.IsActive && !current.IsActive && len(current.Missing) > 0 {
		e := *errCityNotReady
		e.Detail = "the city is not ready to go live; it still needs: " + strings.Join(current.Missing, "; ")
		return AdminCity{}, &e
	}
	if in.IsActive != nil && !*in.IsActive && current.Slug == s.DefaultCity {
		return AdminCity{}, &Error{Status: 409, Code: "default-city", Detail: "the default city (DEFAULT_CITY) can't be switched off"}
	}
	if err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		return s.applyCity(ctx, tx, adminID, current.ID, in, "city.updated")
	}); err != nil {
		return AdminCity{}, err
	}
	return s.AdminCity(ctx, slug)
}

func (s *Service) applyCity(ctx context.Context, tx *sql.Tx, adminID, id string, in CityInput, action string) error {
	for col, v := range map[string]*string{
		"name": in.Name, "state": in.State, "timezone": in.Timezone,
		"emergency_number": in.EmergencyNumber, "police_control_room": in.PoliceControlRoom,
	} {
		if v != nil {
			if _, err := tx.ExecContext(ctx, `UPDATE catalog.cities SET `+col+` = $2 WHERE id = $1::uuid`, id, *v); err != nil {
				return err
			}
		}
	}
	if in.Center != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE catalog.cities SET center = ST_SetSRID(ST_MakePoint($3, $2), 4326)::geography WHERE id = $1::uuid`,
			id, in.Center.Lat, in.Center.Lng); err != nil {
			return err
		}
	}
	if in.Translations != nil {
		b, _ := json.Marshal(*in.Translations)
		if _, err := tx.ExecContext(ctx, `UPDATE catalog.cities SET i18n = $2::jsonb WHERE id = $1::uuid`, id, string(b)); err != nil {
			return err
		}
	}
	if in.IsActive != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE catalog.cities SET is_active = $2 WHERE id = $1::uuid`, id, *in.IsActive); err != nil {
			return err
		}
		if *in.IsActive {
			action = "city.activated"
		} else {
			action = "city.deactivated"
		}
	}
	return s.audit(ctx, tx, adminID, action, "city", id)
}

// AdminPlaces lists every place in a city, published or not, by name.
func (s *Service) AdminPlaces(ctx context.Context, citySlug string) ([]Place, error) {
	rows, err := s.pool.QueryContext(ctx, `SELECT `+placeColumns+placeFrom+`
		WHERE c.slug = $3 ORDER BY p.name LIMIT 500`, nil, nil, strings.ToLower(citySlug))
	if err != nil {
		return nil, err
	}
	return s.scanPlaces(ctx, rows, false)
}

// AdminExperiences lists every experience in a city, published or not.
func (s *Service) AdminExperiences(ctx context.Context, citySlug string) ([]Experience, error) {
	rows, err := s.pool.QueryContext(ctx, `SELECT `+experienceColumns+experienceFrom+`
		WHERE c.slug = $1 ORDER BY e.sort_order, e.title LIMIT 500`, strings.ToLower(citySlug))
	if err != nil {
		return nil, err
	}
	return s.scanExperiences(ctx, rows, false)
}
