package profile

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"sync"
	"time"
	"travelbuddy/api/internal/platform/i18n"
)

// Option is one entry of a reference list.
type Option struct {
	Code      string   `json:"code"`
	Label     string   `json:"label"`
	Audiences []string `json:"audiences"`

	tr i18n.Texts
}

// City is a city a buddy can pick.
type City struct {
	ID       string `json:"id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	State    string `json:"state"`
	Timezone string `json:"timezone"`
	IsActive bool   `json:"isActive"`

	tr i18n.Texts
}

// Reference is every list the onboarding screens show.
type Reference struct {
	Languages     []Option `json:"languages"`
	Interests     []Option `json:"interests"`
	Backgrounds   []Option `json:"backgrounds"`
	Purposes      []Option `json:"purposes"`
	StayDurations []Option `json:"stayDurations"`
	Experience    []Option `json:"experience"`
	Genders       []Option `json:"genders"`
	Countries     []Option `json:"countries"`
	TripDurations []Option `json:"tripDurations"`
	Cities        []City   `json:"cities"`
}

// refCache loads reference lists from the database and keeps them for a
// few minutes; they change rarely (by migration or admin).
type refCache struct {
	pool *sql.DB
	ttl  time.Duration

	mu      sync.Mutex
	loaded  time.Time
	ref     Reference
	byKind  map[string]map[string]Option
	cityIdx map[string]City // by slug
}

func newRefCache(pool *sql.DB) *refCache { return &refCache{pool: pool, ttl: 5 * time.Minute} }

func (c *refCache) get(ctx context.Context) (Reference, map[string]map[string]Option, map[string]City, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byKind != nil && time.Since(c.loaded) < c.ttl {
		return c.ref, c.byKind, c.cityIdx, nil
	}
	rows, err := c.pool.QueryContext(ctx, `
		SELECT kind, code, label, array_to_json(audiences)::text, i18n::text
		FROM profile.reference_items WHERE is_active ORDER BY kind, sort_order, code`)
	if err != nil {
		return Reference{}, nil, nil, err
	}
	defer rows.Close()
	byKind := map[string]map[string]Option{}
	lists := map[string][]Option{}
	for rows.Next() {
		var kind, aud, tr string
		var o Option
		if err := rows.Scan(&kind, &o.Code, &o.Label, &aud, &tr); err != nil {
			return Reference{}, nil, nil, err
		}
		o.tr = i18n.Parse(tr)
		if err := json.Unmarshal([]byte(aud), &o.Audiences); err != nil {
			return Reference{}, nil, nil, err
		}
		if byKind[kind] == nil {
			byKind[kind] = map[string]Option{}
		}
		byKind[kind][o.Code] = o
		lists[kind] = append(lists[kind], o)
	}
	if err := rows.Err(); err != nil {
		return Reference{}, nil, nil, err
	}

	crow, err := c.pool.QueryContext(ctx, `
		SELECT id::text, slug::text, name, state, timezone, is_active, i18n::text
		FROM catalog.cities ORDER BY is_active DESC, name`)
	if err != nil {
		return Reference{}, nil, nil, err
	}
	defer crow.Close()
	var cities []City
	cityIdx := map[string]City{}
	for crow.Next() {
		var ci City
		var tr string
		if err := crow.Scan(&ci.ID, &ci.Slug, &ci.Name, &ci.State, &ci.Timezone, &ci.IsActive, &tr); err != nil {
			return Reference{}, nil, nil, err
		}
		ci.tr = i18n.Parse(tr)
		cities = append(cities, ci)
		cityIdx[ci.Slug] = ci
	}
	if err := crow.Err(); err != nil {
		return Reference{}, nil, nil, err
	}

	orEmpty := func(o []Option) []Option {
		if o == nil {
			return []Option{}
		}
		return o
	}
	c.ref = Reference{
		Languages: orEmpty(lists["language"]), Interests: orEmpty(lists["interest"]),
		Backgrounds: orEmpty(lists["background"]), Purposes: orEmpty(lists["purpose"]),
		StayDurations: orEmpty(lists["stay_duration"]), Experience: orEmpty(lists["experience"]),
		Genders: orEmpty(lists["gender"]), Countries: orEmpty(lists["country"]),
		TripDurations: orEmpty(lists["trip_duration"]), Cities: cities,
	}
	c.byKind, c.cityIdx, c.loaded = byKind, cityIdx, time.Now()
	return c.ref, c.byKind, c.cityIdx, nil
}

// localized returns a copy of r in locale (English when no translation).
func (r Reference) localized(locale string) Reference {
	if locale == i18n.Default {
		return r
	}
	opts := func(in []Option) []Option {
		out := make([]Option, len(in))
		for i, o := range in {
			o.tr.Apply(locale, "label", &o.Label)
			out[i] = o
		}
		return out
	}
	cities := make([]City, len(r.Cities))
	for i, c := range r.Cities {
		c.tr.Apply(locale, "name", &c.Name)
		c.tr.Apply(locale, "state", &c.State)
		cities[i] = c
	}
	return Reference{
		Languages: opts(r.Languages), Interests: opts(r.Interests), Backgrounds: opts(r.Backgrounds),
		Purposes: opts(r.Purposes), StayDurations: opts(r.StayDurations), Experience: opts(r.Experience),
		Genders: opts(r.Genders), Countries: opts(r.Countries), TripDurations: opts(r.TripDurations), Cities: cities,
	}
}

// localizedCity returns c in locale.
func localizedCity(c City, locale string) City {
	c.tr.Apply(locale, "name", &c.Name)
	c.tr.Apply(locale, "state", &c.State)
	return c
}

// validator checks codes against the reference lists for one audience.
type validator struct {
	byKind   map[string]map[string]Option
	audience string
	err      *Error
}

func (v *validator) one(field, kind, code string, optional bool) {
	if v.err != nil {
		return
	}
	if code == "" {
		if !optional {
			v.err = invalid(field, "is required")
		}
		return
	}
	o, ok := v.byKind[kind][code]
	if !ok || !slices.Contains(o.Audiences, v.audience) {
		v.err = invalid(field, "has an unknown value "+quote(code)+"; see GET /v1/reference/onboarding")
	}
}

func (v *validator) many(field, kind string, codes []string, maxItems int) []string {
	if v.err != nil {
		return nil
	}
	if len(codes) > maxItems {
		v.err = invalid(field, "may have at most "+itoa(maxItems)+" items")
		return nil
	}
	out := make([]string, 0, len(codes))
	for _, c := range codes {
		if slices.Contains(out, c) {
			continue
		}
		v.one(field, kind, c, false)
		out = append(out, c)
	}
	return out
}
