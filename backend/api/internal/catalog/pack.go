package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"travelbuddy/api/internal/platform/db"
	"travelbuddy/api/internal/platform/i18n"
)

// A Pack is a whole city in one JSON file: the city, its places, experiences
// and fare rates, in English with optional Hindi and Telugu. `admin
// import-city <file>` loads it, matching rows by slug, so a pack can be
// edited and imported again. Importing never switches a city on, and never
// removes anything; photos are added afterwards in the admin console.
// The format is documented in cities/README.md.
type Pack struct {
	City        CityInput      `json:"city"`
	Places      []PackPlace    `json:"places"`
	Experiences []PackExp      `json:"experiences"`
	FareRates   []PackFareRate `json:"fareRates"`
}

// PackPlace is a place in a pack. Published unless isPublished is false.
type PackPlace struct {
	PlaceInput
}

// PackExp is an experience in a pack; stops name places of the same pack
// (or already in the city) by slug.
type PackExp struct {
	ExperienceInput
	Stops []string `json:"stops"`
}

// PackFareRate is one vehicle's fare for the assistant's estimates, in paise.
type PackFareRate struct {
	Vehicle      string  `json:"vehicle"`
	Label        string  `json:"label"`
	BaseMinor    int     `json:"baseMinor"`
	BaseKm       float64 `json:"baseKm"`
	PerKmMinor   int     `json:"perKmMinor"`
	MinMinor     int     `json:"minMinor"`
	NightPercent int     `json:"nightPercent"`
	Seats        int     `json:"seats"`
}

// PackReport says what an import did.
type PackReport struct {
	City             string   `json:"city"`
	CityCreated      bool     `json:"cityCreated"`
	PlacesCreated    int      `json:"placesCreated"`
	PlacesUpdated    int      `json:"placesUpdated"`
	ExpCreated       int      `json:"experiencesCreated"`
	ExpUpdated       int      `json:"experiencesUpdated"`
	FareRates        int      `json:"fareRates"`
	StillMissing     []string `json:"stillMissingToGoLive"`
	IsActive         bool     `json:"isActive"`
	NeedsTranslation []string `json:"needsTranslation"` // slugs without Hindi or Telugu names
}

var fareVehicles = []string{"bike_taxi", "auto", "mini_cab", "sedan", "suv"}

// ReadPack decodes a pack, refusing unknown fields (a typo would otherwise
// be silently ignored).
func ReadPack(r io.Reader) (Pack, error) {
	var p Pack
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return Pack{}, fmt.Errorf("reading the pack: %w", err)
	}
	return p, p.check()
}

func (p *Pack) check() error {
	if p.City.Slug == nil {
		return errors.New("city.slug is required")
	}
	slug := strings.ToLower(*p.City.Slug)
	if p.City.IsActive != nil {
		return errors.New("city.isActive is not allowed in a pack: switch the city on in the admin console once it is ready")
	}
	seen := map[string]bool{}
	for i := range p.Places {
		pl := &p.Places[i]
		if pl.Slug == nil {
			return fmt.Errorf("places[%d]: slug is required", i)
		}
		if seen[*pl.Slug] {
			return fmt.Errorf("places[%d]: slug %q appears twice", i, *pl.Slug)
		}
		seen[*pl.Slug] = true
		if pl.CitySlug != nil && strings.ToLower(*pl.CitySlug) != slug {
			return fmt.Errorf("places[%d]: citySlug must be %q or left out", i, slug)
		}
		if pl.ImageUploadID != nil {
			return fmt.Errorf("places[%d]: add photos in the admin console, not in a pack", i)
		}
	}
	for i, e := range p.Experiences {
		if e.Slug == nil {
			return fmt.Errorf("experiences[%d]: slug is required", i)
		}
		if e.StopPlaceIDs != nil || e.ImageUploadID != nil {
			return fmt.Errorf("experiences[%d]: use stops (place slugs); photos go in the admin console", i)
		}
	}
	for i, f := range p.FareRates {
		if !slices.Contains(fareVehicles, f.Vehicle) {
			return fmt.Errorf("fareRates[%d]: vehicle must be one of %s", i, strings.Join(fareVehicles, ", "))
		}
		if f.Label == "" || f.BaseMinor < 0 || f.PerKmMinor < 0 || f.MinMinor < 0 || f.BaseKm < 0 || f.BaseKm > 99 ||
			f.NightPercent < 0 || f.NightPercent > 100 || f.Seats < 1 || f.Seats > 20 {
			return fmt.Errorf("fareRates[%d]: label, non-negative amounts, baseKm 0-99, nightPercent 0-100 and seats 1-20 are required", i)
		}
	}
	return nil
}

// ImportPack loads a pack. With dryRun everything is checked and then rolled
// back, so a pack can be validated against the real database.
func (s *Service) ImportPack(ctx context.Context, p Pack, dryRun bool) (PackReport, error) {
	slug := strings.ToLower(*p.City.Slug)
	rep := PackReport{City: slug, StillMissing: []string{}, NeedsTranslation: []string{}}
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		cityID, created, err := importCity(ctx, tx, s, p.City)
		if err != nil {
			return fmt.Errorf("city: %w", err)
		}
		rep.CityCreated = created
		placeIDs := map[string]string{}
		for i, pl := range p.Places {
			in := pl.PlaceInput
			in.CitySlug = nil
			id, made, err := s.importPlace(ctx, tx, cityID, in)
			if err != nil {
				return fmt.Errorf("places[%d] %s: %w", i, *pl.Slug, err)
			}
			placeIDs[strings.ToLower(*pl.Slug)] = id
			if made {
				rep.PlacesCreated++
			} else {
				rep.PlacesUpdated++
			}
			if !hasBothLanguages(in.Translations) {
				rep.NeedsTranslation = append(rep.NeedsTranslation, *pl.Slug)
			}
		}
		for i, e := range p.Experiences {
			in := e.ExperienceInput
			in.CitySlug = nil
			var stops []string
			for _, st := range e.Stops {
				id, ok := placeIDs[strings.ToLower(st)]
				if !ok {
					if err := tx.QueryRowContext(ctx, `SELECT id::text FROM catalog.places WHERE city_id = $1::uuid AND slug = $2`,
						cityID, strings.ToLower(st)).Scan(&id); err != nil {
						return fmt.Errorf("experiences[%d] %s: stop %q is not a place in this city", i, *e.Slug, st)
					}
				}
				stops = append(stops, id)
			}
			if e.Stops != nil {
				in.StopPlaceIDs = &stops
			}
			made, err := s.importExperience(ctx, tx, cityID, in)
			if err != nil {
				return fmt.Errorf("experiences[%d] %s: %w", i, *e.Slug, err)
			}
			if made {
				rep.ExpCreated++
			} else {
				rep.ExpUpdated++
			}
			if !hasBothLanguages(in.Translations) {
				rep.NeedsTranslation = append(rep.NeedsTranslation, *e.Slug)
			}
		}
		for _, f := range p.FareRates {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO assistant.fare_rates (city_id, vehicle, label, base_paise, base_km, per_km_paise, min_paise, night_percent, seats)
				VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9)
				ON CONFLICT (city_id, vehicle) DO UPDATE SET label = EXCLUDED.label, base_paise = EXCLUDED.base_paise,
				    base_km = EXCLUDED.base_km, per_km_paise = EXCLUDED.per_km_paise, min_paise = EXCLUDED.min_paise,
				    night_percent = EXCLUDED.night_percent, seats = EXCLUDED.seats, updated_at = now()`,
				cityID, f.Vehicle, f.Label, f.BaseMinor, f.BaseKm, f.PerKmMinor, f.MinMinor, f.NightPercent, f.Seats); err != nil {
				return fmt.Errorf("fare rate %s: %w", f.Vehicle, err)
			}
			rep.FareRates++
		}
		if err := s.audit(ctx, tx, "", "city.pack_imported", "city", cityID); err != nil {
			return err
		}
		if dryRun {
			return errDryRun
		}
		return nil
	})
	if err != nil && !errors.Is(err, errDryRun) {
		return PackReport{}, err
	}
	if dryRun {
		rep.StillMissing = append(rep.StillMissing, "(dry run: nothing was saved)")
		return rep, nil
	}
	a, err := s.AdminCity(ctx, slug)
	if err != nil {
		return PackReport{}, err
	}
	rep.StillMissing, rep.IsActive = a.Missing, a.IsActive
	return rep, nil
}

var errDryRun = errors.New("dry run")

func importCity(ctx context.Context, tx *sql.Tx, s *Service, in CityInput) (string, bool, error) {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id::text FROM catalog.cities WHERE slug = $1`, strings.ToLower(*in.Slug)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if err := in.validate(true); err != nil {
			return "", false, err
		}
		tz := "Asia/Kolkata"
		if in.Timezone != nil {
			tz = *in.Timezone
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO catalog.cities (slug, name, state, timezone, center, is_active)
			VALUES ($1, $2, $3, $4, ST_SetSRID(ST_MakePoint($6, $5), 4326)::geography, false) RETURNING id::text`,
			*in.Slug, *in.Name, *in.State, tz, in.Center.Lat, in.Center.Lng).Scan(&id); err != nil {
			return "", false, err
		}
		in.Center, in.Timezone, in.Name, in.State = nil, nil, nil, nil
		return id, true, s.applyCity(ctx, tx, "", id, in, "city.created")
	}
	if err != nil {
		return "", false, err
	}
	in.Slug = nil
	if err := in.validate(false); err != nil {
		return "", false, err
	}
	return id, false, s.applyCity(ctx, tx, "", id, in, "city.updated")
}

func (s *Service) importPlace(ctx context.Context, tx *sql.Tx, cityID string, in PlaceInput) (string, bool, error) {
	if in.IsPublished == nil {
		published := true
		in.IsPublished = &published
	}
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id::text FROM catalog.places WHERE city_id = $1::uuid AND slug = $2`,
		cityID, strings.ToLower(*in.Slug)).Scan(&id)
	created := errors.Is(err, sql.ErrNoRows)
	if err != nil && !created {
		return "", false, err
	}
	if created {
		slug := "pack"
		in.CitySlug = &slug // only to pass the "required" check
		if err := in.validate(true); err != nil {
			return "", false, err
		}
		if err := s.checkCategory(ctx, tx, in.Category); err != nil {
			return "", false, err
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO catalog.places (city_id, slug, name, category_slug, location, is_published)
			VALUES ($1::uuid, $2, $3, $4, ST_SetSRID(ST_MakePoint($6, $5), 4326)::geography, false)
			RETURNING id::text`, cityID, *in.Slug, *in.Name, *in.Category, in.Location.Lat, in.Location.Lng).Scan(&id); err != nil {
			return "", false, err
		}
		in.CitySlug, in.Slug, in.Name, in.Category, in.Location = nil, nil, nil, nil, nil
		return id, true, s.applyPlace(ctx, tx, "", id, in, "catalog.place_created")
	}
	in.Slug = nil
	if err := in.validate(false); err != nil {
		return "", false, err
	}
	if err := s.checkCategory(ctx, tx, in.Category); err != nil {
		return "", false, err
	}
	return id, false, s.applyPlace(ctx, tx, "", id, in, "catalog.place_updated")
}

func (s *Service) importExperience(ctx context.Context, tx *sql.Tx, cityID string, in ExperienceInput) (bool, error) {
	if in.IsPublished == nil {
		published := true
		in.IsPublished = &published
	}
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id::text FROM catalog.experiences WHERE city_id = $1::uuid AND slug = $2`,
		cityID, strings.ToLower(*in.Slug)).Scan(&id)
	created := errors.Is(err, sql.ErrNoRows)
	if err != nil && !created {
		return false, err
	}
	if created {
		slug := "pack"
		in.CitySlug = &slug
		if err := in.validate(true); err != nil {
			return false, err
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO catalog.experiences (city_id, slug, title, duration_days, price_from_paise, is_published)
			VALUES ($1::uuid, $2, $3, $4, $5, false) RETURNING id::text`,
			cityID, *in.Slug, *in.Title, *in.DurationDays, in.PriceFrom.AmountMinor).Scan(&id); err != nil {
			return false, err
		}
		in.CitySlug, in.Slug, in.Title, in.DurationDays, in.PriceFrom = nil, nil, nil, nil, nil
		return true, s.applyExperience(ctx, tx, "", id, cityID, in, "catalog.experience_created")
	}
	in.Slug = nil
	if err := in.validate(false); err != nil {
		return false, err
	}
	return false, s.applyExperience(ctx, tx, "", id, cityID, in, "catalog.experience_updated")
}

// hasBothLanguages reports whether t has both Hindi and Telugu (for reports).
func hasBothLanguages(t *i18n.Texts) bool {
	return t != nil && len((*t)["hi"]) > 0 && len((*t)["te"]) > 0
}
