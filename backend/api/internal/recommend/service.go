package recommend

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"travelbuddy/api/internal/catalog"
	"travelbuddy/api/internal/platform/i18n"
)

// EvalK is the list length offline evaluation checks (the app shows 10).
const EvalK = 10

// Service trains the model and serves recommendations.
type Service struct {
	pool    *sql.DB
	catalog *catalog.Service
	log     *slog.Logger
	now     func() time.Time
}

// NewService returns the recommendation service.
func NewService(pool *sql.DB, c *catalog.Service, log *slog.Logger) *Service {
	return &Service{pool: pool, catalog: c, log: log, now: time.Now}
}

// The signals, newest last. Ratings are the traveller's review of the trip.
const interactionsSQL = `
	SELECT user_id::text, 'p:' || place_id::text, 'saved', 0, created_at
	  FROM booking.wishlist_items WHERE place_id IS NOT NULL %[1]s
	UNION ALL
	SELECT user_id::text, 'e:' || experience_id::text, 'saved', 0, created_at
	  FROM booking.wishlist_items WHERE experience_id IS NOT NULL %[1]s
	UNION ALL
	SELECT user_id::text, coalesce('p:' || place_id::text, 'e:' || experience_id::text), 'cart', 0, created_at
	  FROM booking.cart_items WHERE true %[1]s
	UNION ALL
	SELECT b.traveller_id::text, coalesce('p:' || b.place_id::text, 'e:' || b.experience_id::text),
	       CASE WHEN b.status = 'completed' THEN 'completed' ELSE 'requested' END,
	       coalesce(r.rating, 0), coalesce(b.completed_at, b.created_at)
	  FROM booking.bookings b
	  LEFT JOIN review.reviews r ON r.booking_id = b.id AND r.author_role = 'traveller' AND NOT r.hidden
	 WHERE (b.place_id IS NOT NULL OR b.experience_id IS NOT NULL)
	   AND b.status NOT IN ('declined', 'expired') %[2]s`

func (s *Service) interactions(ctx context.Context, userID string) ([]Interaction, error) {
	var q string
	var args []any
	if userID == "" {
		q = fmt.Sprintf(interactionsSQL, "", "")
	} else {
		q = fmt.Sprintf(interactionsSQL, "AND user_id = $1::uuid", "AND b.traveller_id = $1::uuid")
		args = []any{userID}
	}
	rows, err := s.pool.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Interaction
	for rows.Next() {
		var in Interaction
		if err := rows.Scan(&in.User, &in.Item, &in.Kind, &in.Rating, &in.At); err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

// ModelInfo describes one training run.
type ModelInfo struct {
	ID           string     `json:"id"`
	TrainedAt    time.Time  `json:"trainedAt"`
	Interactions int        `json:"interactions"`
	Travellers   int        `json:"travellers"`
	Items        int        `json:"items"`
	Pairs        int        `json:"pairs"`
	DurationMs   int        `json:"durationMs"`
	Evaluation   Evaluation `json:"evaluation"`
}

// ErrBusy means another instance is training right now.
var ErrBusy = errors.New("recommend: training already running")

// Evaluate runs the offline evaluation on today's data without storing anything.
func (s *Service) Evaluate(ctx context.Context, k int) (Evaluation, error) {
	ins, err := s.interactions(ctx, "")
	if err != nil {
		return Evaluation{}, err
	}
	return Evaluate(ins, k, s.now()), nil
}

// Retrain trains on all signals, evaluates, and replaces the stored model
// in one transaction (readers see the old model or the new one).
func (s *Service) Retrain(ctx context.Context) (ModelInfo, error) {
	start := s.now()
	tx, err := s.pool.BeginTx(ctx, nil)
	if err != nil {
		return ModelInfo{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var got bool
	if err := tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('recommend.retrain'))`).Scan(&got); err != nil {
		return ModelInfo{}, err
	}
	if !got {
		return ModelInfo{}, ErrBusy
	}
	ins, err := s.interactions(ctx, "")
	if err != nil {
		return ModelInfo{}, err
	}
	now := s.now()
	m := Train(ins, now)
	ev := Evaluate(ins, EvalK, now)

	if _, err := tx.ExecContext(ctx, `DELETE FROM recommend.neighbours`); err != nil {
		return ModelInfo{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM recommend.popularity`); err != nil {
		return ModelInfo{}, err
	}
	type row struct {
		I string  `json:"i"`
		N string  `json:"n"`
		S float64 `json:"s"`
	}
	var pairs []row
	for it, list := range m.Neighbours {
		for _, n := range list {
			if n.Score > 0 {
				pairs = append(pairs, row{it, n.Item, n.Score})
			}
		}
	}
	// Batches keep each statement's JSON small.
	for i := 0; i < len(pairs); i += 5000 {
		b, _ := json.Marshal(pairs[i:min(i+5000, len(pairs))])
		if _, err := tx.ExecContext(ctx, `INSERT INTO recommend.neighbours (item, neighbour, score)
			SELECT x->>'i', x->>'n', (x->>'s')::real FROM json_array_elements($1::json) x`, string(b)); err != nil {
			return ModelInfo{}, err
		}
	}
	pop := make([]row, 0, len(m.Popularity))
	for it, p := range m.Popularity {
		pop = append(pop, row{I: it, S: p})
	}
	b, _ := json.Marshal(pop)
	if _, err := tx.ExecContext(ctx, `INSERT INTO recommend.popularity (item, score)
		SELECT x->>'i', least(1, (x->>'s')::real) FROM json_array_elements($1::json) x`, string(b)); err != nil {
		return ModelInfo{}, err
	}

	users := map[string]bool{}
	for _, in := range ins {
		users[in.User] = true
	}
	info := ModelInfo{Interactions: len(ins), Travellers: len(users), Items: ev.Items, Pairs: len(pairs),
		DurationMs: int(s.now().Sub(start).Milliseconds()), Evaluation: ev}
	evJSON, _ := json.Marshal(ev)
	if err := tx.QueryRowContext(ctx, `INSERT INTO recommend.models (interactions, travellers, items, pairs, duration_ms, evaluation)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb) RETURNING id::text, trained_at`,
		info.Interactions, info.Travellers, info.Items, info.Pairs, info.DurationMs, string(evJSON)).Scan(&info.ID, &info.TrainedAt); err != nil {
		return ModelInfo{}, err
	}
	if err := tx.Commit(); err != nil {
		return ModelInfo{}, err
	}
	s.log.Info("recommendation model trained", "interactions", info.Interactions, "items", info.Items, "pairs", info.Pairs,
		"hitRate", ev.Model.HitRate, "popularityHitRate", ev.Popularity.HitRate)
	return info, nil
}

// Models lists the latest training runs, newest first.
func (s *Service) Models(ctx context.Context, limit int) ([]ModelInfo, error) {
	rows, err := s.pool.QueryContext(ctx, `SELECT id::text, trained_at, interactions, travellers, items, pairs, duration_ms, evaluation::text
		FROM recommend.models ORDER BY trained_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ModelInfo{}
	for rows.Next() {
		var m ModelInfo
		var ev string
		if err := rows.Scan(&m.ID, &m.TrainedAt, &m.Interactions, &m.Travellers, &m.Items, &m.Pairs, &m.DurationMs, &ev); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(ev), &m.Evaluation)
		out = append(out, m)
	}
	return out, rows.Err()
}

// RetrainIfStale trains when the newest model is older than maxAge.
func (s *Service) RetrainIfStale(ctx context.Context, maxAge time.Duration) error {
	var last sql.NullTime
	if err := s.pool.QueryRowContext(ctx, `SELECT max(trained_at) FROM recommend.models`).Scan(&last); err != nil {
		return err
	}
	if last.Valid && s.now().Sub(last.Time) < maxAge {
		return nil
	}
	_, err := s.Retrain(ctx)
	if errors.Is(err, ErrBusy) {
		return nil
	}
	return err
}

// --- serving -------------------------------------------------------------------

// Reason says why an item is shown.
type Reason struct {
	Code string `json:"code"` // "similar", "popular" or "editors"
	Text string `json:"text"` // in the request's language
	// Because is the place or trip the traveller liked that this one is
	// similar to ("similar" only).
	Because *ItemRef `json:"because,omitempty"`
}

// ItemRef names an item.
type ItemRef struct {
	Kind string `json:"kind"` // "place" or "experience"
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Item is one recommendation: a place or an experience.
type Item struct {
	Kind       string              `json:"kind"`
	Place      *catalog.Place      `json:"place,omitempty"`
	Experience *catalog.Experience `json:"experience,omitempty"`
	Reason     Reason              `json:"reason"`
}

// Recommendations is the "For you" list.
type Recommendations struct {
	City  catalog.City `json:"city"`
	Items []Item       `json:"items"`
	// Basis: "personal" when at least one item came from the traveller's
	// own history, "popular" when from popularity only, "editors" when
	// there is no model data yet.
	Basis          string     `json:"basis"`
	ModelTrainedAt *time.Time `json:"modelTrainedAt"`
}

func split(item string) (kind, id string) {
	k, id, _ := strings.Cut(item, ":")
	if k == "e" {
		return "experience", id
	}
	return "place", id
}

// Recommend ranks a city's published places and trips for a traveller.
// userID may be empty (signed out): popularity, then the editors' order.
func (s *Service) Recommend(ctx context.Context, userID, citySlug string, limit int) (Recommendations, error) {
	if citySlug == "" {
		citySlug = s.catalog.DefaultCity
	}
	city, err := s.catalog.City(ctx, citySlug)
	if err != nil {
		return Recommendations{}, err
	}
	out := Recommendations{City: city, Items: []Item{}, Basis: "editors"}

	cands, err := s.candidates(ctx, city.ID)
	if err != nil {
		return out, err
	}

	history := map[string]float64{}
	exclude := map[string]bool{}
	if userID != "" {
		ins, err := s.interactions(ctx, userID)
		if err != nil {
			return out, err
		}
		history = Profiles(ins, s.now())[userID]
		for it := range history {
			exclude[it] = true
		}
	}
	m, trained, err := s.model(ctx, history, cands)
	if err != nil {
		return out, err
	}
	out.ModelTrainedAt = trained

	ranked := Rank(m, history, cands, exclude)
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}

	// Load what is shown, plus the liked items named in reasons.
	var placeIDs, expIDs []string
	for _, r := range ranked {
		for _, it := range []string{r.Item, r.Because} {
			if it == "" {
				continue
			}
			if k, id := split(it); k == "place" {
				placeIDs = append(placeIDs, id)
			} else {
				expIDs = append(expIDs, id)
			}
		}
	}
	places, err := s.catalog.PlacesByID(ctx, placeIDs)
	if err != nil {
		return out, err
	}
	exps, err := s.catalog.ExperiencesByID(ctx, expIDs)
	if err != nil {
		return out, err
	}
	name := func(it string) (ItemRef, bool) {
		k, id := split(it)
		if k == "place" {
			p, ok := places[id]
			return ItemRef{Kind: k, ID: id, Name: p.Name}, ok
		}
		e, ok := exps[id]
		return ItemRef{Kind: k, ID: id, Name: e.Title}, ok
	}

	locale := i18n.From(ctx)
	personal, popular := false, false
	for _, r := range ranked {
		kind, id := split(r.Item)
		item := Item{Kind: kind}
		if kind == "place" {
			p, ok := places[id]
			if !ok {
				continue
			}
			item.Place = &p
		} else {
			e, ok := exps[id]
			if !ok {
				continue
			}
			item.Experience = &e
		}
		switch {
		case r.Because != "":
			ref, ok := name(r.Because)
			if !ok {
				ref.Name = ""
			}
			item.Reason = Reason{Code: "similar", Text: i18n.T(locale, "recommend.similar", ref.Name), Because: &ref}
			personal = true
		case m.Popularity[r.Item] > 0:
			item.Reason = Reason{Code: "popular", Text: i18n.T(locale, "recommend.popular")}
			popular = true
		default:
			item.Reason = Reason{Code: "editors", Text: i18n.T(locale, "recommend.editors", city.Name)}
		}
		out.Items = append(out.Items, item)
	}
	switch {
	case personal:
		out.Basis = "personal"
	case popular:
		out.Basis = "popular"
	}
	return out, nil
}

// candidates lists a city's published places and trips, featured first,
// then by the editors' trending score.
func (s *Service) candidates(ctx context.Context, cityID string) ([]string, error) {
	rows, err := s.pool.QueryContext(ctx, `
		SELECT item FROM (
			SELECT 'p:' || id::text AS item, is_featured, trending_score AS rank, name AS label
			  FROM catalog.places WHERE city_id = $1::uuid AND is_published
			UNION ALL
			SELECT 'e:' || id::text, is_featured, 500 - sort_order, title
			  FROM catalog.experiences WHERE city_id = $1::uuid AND is_published) x
		ORDER BY is_featured DESC, rank DESC, label`, cityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var it string
		if err := rows.Scan(&it); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// model loads the part of the stored model a request needs: the
// neighbours of the traveller's items, and the candidates' popularity.
func (s *Service) model(ctx context.Context, history map[string]float64, cands []string) (Model, *time.Time, error) {
	m := Model{Neighbours: map[string][]Neighbour{}, Popularity: map[string]float64{}}
	var trained sql.NullTime
	if err := s.pool.QueryRowContext(ctx, `SELECT max(trained_at) FROM recommend.models`).Scan(&trained); err != nil {
		return m, nil, err
	}
	liked := make([]string, 0, len(history))
	for it, w := range history {
		if w > 0 {
			liked = append(liked, it)
		}
	}
	lb, _ := json.Marshal(liked)
	rows, err := s.pool.QueryContext(ctx, `SELECT item, neighbour, score FROM recommend.neighbours
		WHERE item IN (SELECT json_array_elements_text($1::json))`, string(lb))
	if err != nil {
		return m, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it string
		var n Neighbour
		if err := rows.Scan(&it, &n.Item, &n.Score); err != nil {
			return m, nil, err
		}
		m.Neighbours[it] = append(m.Neighbours[it], n)
	}
	if err := rows.Err(); err != nil {
		return m, nil, err
	}
	cb, _ := json.Marshal(cands)
	prow, err := s.pool.QueryContext(ctx, `SELECT item, score FROM recommend.popularity
		WHERE item IN (SELECT json_array_elements_text($1::json))`, string(cb))
	if err != nil {
		return m, nil, err
	}
	defer prow.Close()
	for prow.Next() {
		var it string
		var p float64
		if err := prow.Scan(&it, &p); err != nil {
			return m, nil, err
		}
		m.Popularity[it] = p
	}
	if !trained.Valid {
		return m, nil, prow.Err()
	}
	return m, &trained.Time, prow.Err()
}
