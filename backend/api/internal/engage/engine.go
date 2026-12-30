package engage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"strings"
	"time"

	"travelbuddy/api/internal/notification"
)

// IST is India Standard Time (no daylight saving).
var IST = time.FixedZone("IST", 5*3600+1800)

// Sender stores a notification in the user's inbox and pushes it.
type Sender interface {
	Send(ctx context.Context, userID, kind string, m notification.PushMessage) (string, error)
}

// Engine runs the timed notifications. Several API instances may run it:
// campaigns are claimed with SKIP LOCKED and every delivery is unique per
// user and key, so nobody gets the same message twice.
type Engine struct {
	pool   *sql.DB
	send   Sender
	base   string // public content bucket URL, no trailing slash
	log    *slog.Logger
	now    func() time.Time
	kick   chan struct{}
	batch  int
	window time.Duration // how long after a meal slot starts it may still be sent
}

// NewEngine returns the engine. contentBase is the public URL of the
// content bucket (for offer and destination pictures).
func NewEngine(pool *sql.DB, send Sender, contentBase string, log *slog.Logger) *Engine {
	return &Engine{pool: pool, send: send, base: strings.TrimRight(contentBase, "/"), log: log,
		now: time.Now, kick: make(chan struct{}, 1), batch: 200, window: 30 * time.Minute}
}

// Kick asks for a run soon (a campaign was scheduled for now).
func (e *Engine) Kick() {
	select {
	case e.kick <- struct{}{}:
	default:
	}
}

// Run works every minute and when kicked, until ctx ends.
func (e *Engine) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		// A run that hangs (a lock, a slow push service) must not stop
		// meal ideas and reminders for good: give each run a deadline.
		runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		if err := e.RunOnce(runCtx); err != nil && ctx.Err() == nil {
			e.log.Error("engage worker failed", "error", err)
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-e.kick:
		}
	}
}

// RunOnce sends whatever is due now.
func (e *Engine) RunOnce(ctx context.Context) error {
	var errs []error
	if err := e.campaigns(ctx); err != nil {
		errs = append(errs, fmt.Errorf("campaigns: %w", err))
	}
	if err := e.meals(ctx); err != nil {
		errs = append(errs, fmt.Errorf("meal ideas: %w", err))
	}
	if err := e.reminders(ctx); err != nil {
		errs = append(errs, fmt.Errorf("reminders: %w", err))
	}
	return errors.Join(errs...)
}

// Settings is the one row of engage.settings.
type Settings struct {
	MealIdeas bool              `json:"meal_ideas"`
	Slots     map[string]string `json:"slots"` // breakfast: "08:30"
	DailyCap  int               `json:"daily_cap"`
}

// Slots in the order of the day.
var Slots = []string{"breakfast", "lunch", "snacks", "dinner"}

func (e *Engine) settings(ctx context.Context) (Settings, error) {
	var s Settings
	var slots []byte
	err := e.pool.QueryRowContext(ctx, `SELECT meal_ideas, slots, daily_cap FROM engage.settings`).Scan(&s.MealIdeas, &slots, &s.DailyCap)
	if errors.Is(err, sql.ErrNoRows) {
		return Settings{}, nil
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(slots, &s.Slots)
}

// eligible is the SQL shared by marketing sends: an active user with a
// phone registered, outside their quiet hours, under today's cap. Users
// without a preferences row get the defaults. Placeholders: $1 minute of
// the day (IST), $2 today (IST), $3 daily cap.
const eligible = `
	u.status = 'active'
	AND EXISTS (SELECT 1 FROM identity.devices d WHERE d.user_id = u.id)
	AND NOT (CASE
		WHEN coalesce(p.quiet_start, 1320) = coalesce(p.quiet_end, 480) THEN false
		WHEN coalesce(p.quiet_start, 1320) < coalesce(p.quiet_end, 480)
			THEN $1::int >= coalesce(p.quiet_start, 1320) AND $1::int < coalesce(p.quiet_end, 480)
		ELSE $1::int >= coalesce(p.quiet_start, 1320) OR $1::int < coalesce(p.quiet_end, 480) END)
	AND (SELECT count(*) FROM engage.deliveries x
		WHERE x.user_id = u.id AND x.sent_on = $2::date AND x.kind IN ('meal', 'campaign')) < $3::int`

func minuteOfDay(t time.Time) int { return t.Hour()*60 + t.Minute() }

// record claims a delivery before sending, so a crash never sends twice.
// It reports false when the user already had this one.
func (e *Engine) record(ctx context.Context, userID, kind, key string, campaignID, offerID *string, today string) (string, bool, error) {
	var id string
	err := e.pool.QueryRowContext(ctx, `
		INSERT INTO engage.deliveries (user_id, kind, dedupe_key, campaign_id, offer_id, sent_on)
		VALUES ($1::uuid, $2, $3, $4::uuid, $5::uuid, $6::date)
		ON CONFLICT (user_id, dedupe_key) DO NOTHING RETURNING id::text`,
		userID, kind, key, campaignID, offerID, today).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return id, err == nil, err
}

func (e *Engine) deliver(ctx context.Context, deliveryID, userID, kind string, m notification.PushMessage) error {
	nid, err := e.send.Send(ctx, userID, kind, m)
	if err != nil {
		return err
	}
	_, err = e.pool.ExecContext(ctx, `UPDATE engage.deliveries SET notification_id = $2::uuid WHERE id = $1::uuid`, deliveryID, nid)
	return err
}

// --- campaigns ---------------------------------------------------------------

type campaign struct {
	ID, Title, Body, Category string
	ImagePath, Link, OfferID  sql.NullString
	Actions                   []notification.PushAction
	Audience                  Audience
}

func (e *Engine) loadCampaign(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, where string, args ...any) (campaign, error) {
	var c campaign
	var actions, audience []byte
	err := q.QueryRowContext(ctx, `
		SELECT id::text, title, body, category, image_path, link, offer_id::text, actions, audience
		FROM engage.campaigns WHERE `+where, args...).
		Scan(&c.ID, &c.Title, &c.Body, &c.Category, &c.ImagePath, &c.Link, &c.OfferID, &actions, &audience)
	if err != nil {
		return c, err
	}
	_ = json.Unmarshal(actions, &c.Actions)
	c.Audience, err = ParseAudience(audience)
	return c, err
}

func (e *Engine) message(c campaign) notification.PushMessage {
	m := notification.PushMessage{Title: c.Title, Body: c.Body, Channel: "offers", Actions: c.Actions,
		Data: map[string]string{"campaignId": c.ID}}
	if c.Link.Valid {
		m.Link = c.Link.String
	}
	if c.ImagePath.Valid && c.ImagePath.String != "" {
		m.Image = e.base + "/" + c.ImagePath.String
	}
	if c.Category == "announcement" {
		m.Channel = "reminders"
	}
	return m
}

// campaigns starts due campaigns and sends one batch of each.
func (e *Engine) campaigns(ctx context.Context) error {
	if _, err := e.pool.ExecContext(ctx, `
		UPDATE engage.campaigns SET status = 'sending'
		WHERE status = 'scheduled' AND send_at <= now()`); err != nil {
		return err
	}
	rows, err := e.pool.QueryContext(ctx, `SELECT id::text FROM engage.campaigns WHERE status = 'sending' ORDER BY send_at`)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := e.sendCampaign(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) sendCampaign(ctx context.Context, id string) error {
	tx, err := e.pool.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Lock it, so two instances don't send the same batch at once. NO KEY
	// UPDATE, not UPDATE: each delivery row references this campaign, and
	// its foreign-key check (FOR KEY SHARE, from another connection) would
	// wait on a FOR UPDATE lock for ever.
	c, err := e.loadCampaign(ctx, tx, `id = $1::uuid AND status = 'sending' FOR NO KEY UPDATE SKIP LOCKED`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	s, err := e.settings(ctx)
	if err != nil {
		return err
	}
	now := e.now().In(IST)
	today := now.Format("2006-01-02")
	cond, args := c.Audience.where(5)
	pref := "coalesce(p.offers, true)"
	if c.Category == "announcement" {
		pref = "true"
	}
	q := `SELECT u.id::text FROM identity.users u LEFT JOIN engage.preferences p ON p.user_id = u.id
		WHERE ` + eligible + ` AND ` + pref + ` AND ` + cond + `
		AND NOT EXISTS (SELECT 1 FROM engage.deliveries x WHERE x.user_id = u.id AND x.dedupe_key = $4)
		ORDER BY u.id LIMIT ` + fmt.Sprint(e.batch)
	all := append([]any{minuteOfDay(now), today, max(s.DailyCap, 1), "campaign:" + c.ID}, args...)
	users, err := queryIDs(ctx, tx, q, all...)
	if err != nil {
		return err
	}
	m := e.message(c)
	var offer *string
	if c.OfferID.Valid {
		offer = &c.OfferID.String
	}
	for _, u := range users {
		did, ok, err := e.record(ctx, u, "campaign", "campaign:"+c.ID, &c.ID, offer, today)
		if err != nil {
			return err
		}
		if ok {
			if err := e.deliver(ctx, did, u, "campaign", m); err != nil {
				e.log.Warn("campaign delivery failed", "campaign", c.ID, "error", err)
			}
		}
	}
	if len(users) < e.batch {
		if _, err := tx.ExecContext(ctx, `
			UPDATE engage.campaigns SET status = 'sent', sent_at = now(),
				targeted = (SELECT count(*) FROM engage.deliveries WHERE campaign_id = $1::uuid)
			WHERE id = $1::uuid`, c.ID); err != nil {
			return err
		}
		e.log.Info("campaign sent", "campaign", c.ID)
	}
	return tx.Commit()
}

// SendTest sends a campaign to one user (the admin writing it) now,
// outside its audience and caps.
func (e *Engine) SendTest(ctx context.Context, userID, campaignID string) error {
	c, err := e.loadCampaign(ctx, e.pool, `id = $1::uuid`, campaignID)
	if err != nil {
		return err
	}
	m := e.message(c)
	m.Title = "[Test] " + m.Title
	_, err = e.send.Send(ctx, userID, "campaign.test", m)
	return err
}

// AudienceSize counts who a campaign would reach now (ignoring caps).
func (e *Engine) AudienceSize(ctx context.Context, a Audience, category string) (int, error) {
	cond, args := a.where(1)
	pref := "coalesce(p.offers, true)"
	if category == "announcement" {
		pref = "true"
	}
	var n int
	err := e.pool.QueryRowContext(ctx, `
		SELECT count(*) FROM identity.users u LEFT JOIN engage.preferences p ON p.user_id = u.id
		WHERE u.status = 'active' AND EXISTS (SELECT 1 FROM identity.devices d WHERE d.user_id = u.id)
		AND `+pref+` AND `+cond, args...).Scan(&n)
	return n, err
}

func queryIDs(ctx context.Context, tx *sql.Tx, q string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// --- meal-time ideas ----------------------------------------------------------

// activeSlot returns the meal slot that started within the window, if any.
func activeSlot(s Settings, now time.Time, window time.Duration) string {
	for _, slot := range Slots {
		hm, ok := s.Slots[slot]
		if !ok {
			continue
		}
		t, err := time.ParseInLocation("15:04", hm, IST)
		if err != nil {
			continue
		}
		start := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, IST)
		if !now.Before(start) && now.Before(start.Add(window)) {
			return slot
		}
	}
	return ""
}

// Offer is a live engage.offers row.
type Offer struct {
	ID, Title, Body       string
	Discount, Code, Image string
	Link                  string
}

// Pick is a place to suggest when there is no offer.
type Pick struct {
	ID, Name, Subtitle, Image, Link string
}

type mealUser struct {
	ID, Name, Locale string
	Wish             *Pick
}

func (e *Engine) meals(ctx context.Context) error {
	s, err := e.settings(ctx)
	if err != nil || !s.MealIdeas || s.DailyCap == 0 {
		return err
	}
	now := e.now().In(IST)
	slot := activeSlot(s, now, e.window)
	if slot == "" {
		return nil
	}
	today := now.Format("2006-01-02")
	offers, err := e.liveOffers(ctx, slot)
	if err != nil {
		return err
	}
	picks, err := e.destinations(ctx)
	if err != nil {
		return err
	}
	key := "meal:" + slot + ":" + today
	rows, err := e.pool.QueryContext(ctx, `
		SELECT u.id::text, u.display_name, u.locale, w.id::text, w.name, w.tagline
		FROM identity.users u
		LEFT JOIN engage.preferences p ON p.user_id = u.id
		LEFT JOIN LATERAL (
			SELECT pl.id, pl.name, pl.tagline FROM booking.wishlist_items wi
			JOIN catalog.places pl ON pl.id = wi.place_id
			WHERE wi.user_id = u.id ORDER BY wi.created_at DESC LIMIT 1) w ON true
		WHERE `+eligible+` AND coalesce(p.meal_ideas, true) AND 'traveller' = ANY(u.roles)
		AND NOT EXISTS (SELECT 1 FROM engage.deliveries x WHERE x.user_id = u.id AND x.dedupe_key = $4)
		ORDER BY u.id LIMIT $5`, minuteOfDay(now), today, s.DailyCap, key, e.batch)
	if err != nil {
		return err
	}
	var users []mealUser
	for rows.Next() {
		var u mealUser
		var wid, wname, wtag sql.NullString
		if err := rows.Scan(&u.ID, &u.Name, &u.Locale, &wid, &wname, &wtag); err != nil {
			rows.Close()
			return err
		}
		if wid.Valid {
			u.Wish = &Pick{ID: wid.String, Name: wname.String, Subtitle: wtag.String, Link: "tb://places/" + wid.String}
		}
		users = append(users, u)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	sent := 0
	for _, u := range users {
		m, offerID, ok := composeMeal(slot, u, offers, picks, today)
		if !ok {
			continue
		}
		did, fresh, err := e.record(ctx, u.ID, "meal", key, nil, offerID, today)
		if err != nil {
			return err
		}
		if !fresh {
			continue
		}
		if err := e.deliver(ctx, did, u.ID, "meal."+slot, m); err != nil {
			e.log.Warn("meal idea delivery failed", "user", u.ID, "error", err)
			continue
		}
		sent++
	}
	if sent > 0 {
		e.log.Info("meal ideas sent", "slot", slot, "count", sent)
	}
	return nil
}

func (e *Engine) liveOffers(ctx context.Context, slot string) ([]Offer, error) {
	rows, err := e.pool.QueryContext(ctx, `
		SELECT id::text, title, body, coalesce(discount_label, ''), coalesce(code, ''), coalesce(image_path, ''), coalesce(link, '')
		FROM engage.offers
		WHERE is_active AND (starts_at IS NULL OR starts_at <= now()) AND (ends_at IS NULL OR ends_at > now())
		  AND (cardinality(slots) = 0 OR $1 = ANY(slots))
		ORDER BY created_at DESC LIMIT 20`, slot)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Offer
	for rows.Next() {
		var o Offer
		if err := rows.Scan(&o.ID, &o.Title, &o.Body, &o.Discount, &o.Code, &o.Image, &o.Link); err != nil {
			return nil, err
		}
		if o.Image != "" {
			o.Image = e.base + "/" + o.Image
		}
		if o.Link == "" {
			o.Link = "tb://offers/" + o.ID
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (e *Engine) destinations(ctx context.Context) ([]Pick, error) {
	rows, err := e.pool.QueryContext(ctx, `
		SELECT id::text, name, coalesce(subtitle, ''), coalesce(image_paths[1], '')
		FROM content.destinations WHERE is_active
		ORDER BY is_featured DESC, created_at DESC LIMIT 30`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pick
	for rows.Next() {
		var p Pick
		if err := rows.Scan(&p.ID, &p.Name, &p.Subtitle, &p.Image); err != nil {
			return nil, err
		}
		if p.Image != "" {
			p.Image = e.base + "/" + p.Image
		}
		p.Link = "tb://destinations/" + p.ID
		out = append(out, p)
	}
	return out, rows.Err()
}

// spread picks the same item for a user all day and different items for
// different users.
func spread(userID, day string, n int) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(userID + day))
	return int(h.Sum32() % uint32(n))
}

// --- trip reminders -----------------------------------------------------------

func (e *Engine) reminders(ctx context.Context) error {
	type due struct {
		key, label, window, lower string
	}
	for _, d := range []due{
		{"trip24", "tomorrow", "24 hours", "1 hour"},
		{"trip1h", "in an hour", "1 hour", "0 minutes"},
	} {
		rows, err := e.pool.QueryContext(ctx, `
			SELECT b.id::text, b.reference, side.user_id::text, side.other_name, u.locale,
			       to_char(b.start_at AT TIME ZONE 'Asia/Kolkata', 'FMHH12:MI AM')
			FROM booking.bookings b
			CROSS JOIN LATERAL (VALUES
				(b.traveller_id, (SELECT display_name FROM identity.users WHERE id = b.buddy_id)),
				(b.buddy_id, (SELECT display_name FROM identity.users WHERE id = b.traveller_id))
			) AS side(user_id, other_name)
			JOIN identity.users u ON u.id = side.user_id
			LEFT JOIN engage.preferences p ON p.user_id = side.user_id
			WHERE b.status = 'confirmed'
			  AND b.start_at > now() + $1::interval AND b.start_at <= now() + $2::interval
			  AND coalesce(p.reminders, true) AND u.status = 'active'
			  AND NOT EXISTS (SELECT 1 FROM engage.deliveries x WHERE x.user_id = side.user_id
			                  AND x.dedupe_key = $3 || ':' || b.id::text)
			LIMIT 200`, d.lower, d.window, d.key)
		if err != nil {
			return err
		}
		type item struct{ booking, ref, user, other, locale, at string }
		var items []item
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.booking, &it.ref, &it.user, &it.other, &it.locale, &it.at); err != nil {
				rows.Close()
				return err
			}
			items = append(items, it)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		today := e.now().In(IST).Format("2006-01-02")
		for _, it := range items {
			did, fresh, err := e.record(ctx, it.user, "reminder", d.key+":"+it.booking, nil, nil, today)
			if err != nil {
				return err
			}
			if !fresh {
				continue
			}
			title, body := reminderText(it.locale, d.key, firstName(it.other), it.at)
			trip := "tb://bookings/" + it.booking
			m := notification.PushMessage{Title: title, Body: body, Channel: "reminders", Link: trip,
				Data: map[string]string{"bookingId": it.booking},
				Actions: []notification.PushAction{{ID: "view", Title: "View trip", Link: trip},
					{ID: "chat", Title: "Message", Link: trip + "/chat"}}}
			if err := e.deliver(ctx, did, it.user, "reminder."+d.key, m); err != nil {
				e.log.Warn("trip reminder failed", "booking", it.booking, "error", err)
			}
		}
	}
	return nil
}

func firstName(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return s
}
