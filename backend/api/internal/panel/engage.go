package panel

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"travelbuddy/api/internal/engage"
)

// Campaigns and offers (the panel's Notifications page). The engine sends
// them; the panel only edits, schedules and reports.

// Engager is the part of the engage engine the panel uses.
type Engager interface {
	Kick()
	SendTest(ctx context.Context, userID, campaignID string) error
	AudienceSize(ctx context.Context, a engage.Audience, category string) (int, error)
}

// UseEngage connects the notification engine (scheduling, test sends,
// audience counts). Without it those routes answer 409.
func (m *Module) UseEngage(e Engager) { m.engage = e }

var (
	codeRe     = regexp.MustCompile(`^[A-Z0-9]{3,20}$`)
	deepLinkRe = regexp.MustCompile(`^(tb://[a-z0-9_/-]{1,120}|https://\S{1,500})$`)
	actionIDRe = regexp.MustCompile(`^[a-z_]{1,24}$`)
	categoryRe = regexp.MustCompile(`^(offers|announcement)$`)
	hhmmRe     = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	slotNames  = []string{"breakfast", "lunch", "snacks", "dinner"}

	slotsRule = func(v any) (any, string) {
		list, ok := v.([]any)
		if !ok {
			return nil, "Choose meal times."
		}
		out := []string{}
		for _, x := range list {
			s, ok := x.(string)
			if !ok || !contains(slotNames, s) {
				return nil, "Choose breakfast, lunch, snacks or dinner."
			}
			if !contains(out, s) {
				out = append(out, s)
			}
		}
		return out, ""
	}

	actionsRule = func(v any) (any, string) {
		list, ok := v.([]any)
		if !ok || len(list) > 3 {
			return nil, "Use up to 3 buttons."
		}
		out := []map[string]string{}
		for _, x := range list {
			a, ok := x.(map[string]any)
			if !ok {
				return nil, "Each button needs a label."
			}
			id, _ := a["id"].(string)
			title, _ := a["title"].(string)
			link, _ := a["link"].(string)
			title = strings.TrimSpace(title)
			if !actionIDRe.MatchString(id) || title == "" || len([]rune(title)) > 24 {
				return nil, "Each button needs a label of up to 24 characters."
			}
			if link != "" && !deepLinkRe.MatchString(link) {
				return nil, "A button opens a screen (tb://…) or a web page (https://…)."
			}
			b := map[string]string{"id": id, "title": title}
			if link != "" {
				b["link"] = link
			}
			out = append(out, b)
		}
		return out, ""
	}

	audienceRule = func(v any) (any, string) {
		if v == nil {
			return map[string]any{}, ""
		}
		raw, _ := json.Marshal(v)
		if _, err := engage.ParseAudience(raw); err != nil {
			return nil, "Check the audience: " + strings.TrimPrefix(err.Error(), "audience: ") + "."
		}
		return v, ""
	}

	uuidRule = func(v any) (any, string) {
		if v == nil {
			return nil, ""
		}
		s, ok := v.(string)
		if !ok || !uuidRe.MatchString(s) {
			return nil, "Choose an offer."
		}
		return s, ""
	}

	offersTable = table{in: "engage", name: "offers", what: "This offer", entity: "offer", schema: schema{
		order: []string{"title", "body", "discount_label", "code", "image_path", "link", "city", "slots",
			"starts_at", "ends_at", "is_active"},
		rules: map[string]rule{
			"title": reqText("Title", 80), "body": reqText("Message", 240), "discount_label": optText(24),
			"code":       matching(codeRe, "Codes use 3 to 20 capital letters and digits.", true),
			"image_path": matching(imageName, "Upload the image again.", true),
			"link":       matching(deepLinkRe, "Open a screen (tb://…) or a web page (https://…).", true),
			"city":       optText(120), "slots": slotsRule,
			"starts_at": dateTime, "ends_at": dateTime, "is_active": boolean,
		},
		required: map[string]string{"title": "Title is required.", "body": "Message is required."},
	}}

	campaignsTable = table{in: "engage", name: "campaigns", what: "This campaign", entity: "campaign", schema: schema{
		order: []string{"title", "body", "category", "image_path", "link", "actions", "audience", "offer_id"},
		rules: map[string]rule{
			"title": reqText("Title", 80), "body": reqText("Message", 240),
			"category":   matching(categoryRe, "Choose offers or announcement.", false),
			"image_path": matching(imageName, "Upload the image again.", true),
			"link":       matching(deepLinkRe, "Open a screen (tb://…) or a web page (https://…).", true),
			"actions":    actionsRule, "audience": audienceRule, "offer_id": uuidRule,
		},
		required: map[string]string{"title": "Title is required.", "body": "Message is required."},
	}}
)

func (m *Module) registerEngage(h func(method, path string, f http.HandlerFunc)) {
	offer := crud{t: offersTable, decorate: m.withPicture, files: pictureFiles, check: checkSchedule}
	camp := crud{t: campaignsTable, decorate: m.withPicture, files: pictureFiles, check: editable}
	setCreator := func(r *http.Request, vals map[string]any) error {
		vals["created_by"] = m.adminID(r)
		return nil
	}

	h(http.MethodGet, "/offers", m.listOffers)
	h(http.MethodPost, "/offers", m.create(offer, setCreator))
	h(http.MethodPost, "/offers/images", m.uploadImage)
	h(http.MethodGet, "/offers/{id}", m.get(offer))
	h(http.MethodPatch, "/offers/{id}", m.patch(offer))
	h(http.MethodDelete, "/offers/{id}", m.del(offer))

	h(http.MethodGet, "/campaigns", m.listCampaigns)
	h(http.MethodPost, "/campaigns", m.create(camp, setCreator))
	h(http.MethodPost, "/campaigns/images", m.uploadImage)
	h(http.MethodPost, "/campaigns/audience", m.audienceSize)
	h(http.MethodGet, "/campaigns/{id}", m.get(camp))
	h(http.MethodPatch, "/campaigns/{id}", m.patch(camp, "status", "send_at", "sent_at", "targeted"))
	h(http.MethodDelete, "/campaigns/{id}", m.del(camp))
	h(http.MethodPost, "/campaigns/{id}/schedule", m.scheduleCampaign)
	h(http.MethodPost, "/campaigns/{id}/cancel", m.cancelCampaign)
	h(http.MethodPost, "/campaigns/{id}/test", m.testCampaign)

	h(http.MethodGet, "/engagement", m.getEngagement)
	h(http.MethodPatch, "/engagement", m.patchEngagement)
}

// withPicture adds image_url for an image_path.
func (m *Module) withPicture(row map[string]any) {
	if p, ok := row["image_path"].(string); ok && p != "" {
		row["image_url"] = m.url(p)
	} else {
		row["image_url"] = nil
	}
}

func pictureFiles(row map[string]any) []string {
	if p, ok := row["image_path"].(string); ok && p != "" {
		return []string{p}
	}
	return nil
}

// editable: a campaign can change until it starts sending.
func editable(row map[string]any) error {
	if s, _ := row["status"].(string); s == "sending" || s == "sent" || s == "cancelled" {
		return errf(409, "not_editable", "This campaign was already sent or cancelled. Make a copy to send again.")
	}
	return nil
}

func (m *Module) listOffers(w http.ResponseWriter, r *http.Request) {
	out, err := m.list(r.Context(), r, "engage.offers", []string{"title", "body", "code", "city"},
		map[string]filter{"active": {column: "is_active", values: []string{"true", "false"}}}, m.withPicture)
	m.reply(w, r, out, err)
}

// campaignStats are the results of a campaign so far.
const campaignStatsSQL = `
	SELECT count(*), count(opened_at), count(action) FILTER (WHERE action <> 'later')
	FROM engage.deliveries WHERE campaign_id = $1`

func (m *Module) listCampaigns(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out, err := m.list(ctx, r, "engage.campaigns", []string{"title", "body"},
		map[string]filter{"status": {column: "status", values: []string{"draft", "scheduled", "sending", "sent", "cancelled"}}},
		func(row map[string]any) {
			m.withPicture(row)
			var sent, opened, tapped int
			if err := m.pool.QueryRowContext(ctx, campaignStatsSQL, row["id"]).Scan(&sent, &opened, &tapped); err == nil {
				row["stats"] = map[string]int{"sent": sent, "opened": opened, "tapped": tapped}
			}
		})
	m.reply(w, r, out, err)
}

func (m *Module) needEngine(w http.ResponseWriter, r *http.Request) bool {
	if m.engage == nil {
		fail(w, r, errf(409, "not_available", "Sending notifications is not set up on this server."))
		return false
	}
	return true
}

func (m *Module) scheduleCampaign(w http.ResponseWriter, r *http.Request) {
	if !m.needEngine(w, r) {
		return
	}
	id, err := pathUUID(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	body, err := readJSON(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	at, msg := dateTime(body["send_at"])
	if msg != "" {
		fail(w, r, invalid("send_at", msg))
		return
	}
	if s, ok := at.(string); ok {
		if t, _ := time.Parse(time.RFC3339Nano, s); t.After(time.Now().AddDate(0, 3, 0)) {
			fail(w, r, invalid("send_at", "Schedule at most 3 months ahead."))
			return
		}
	}
	row, err := m.row(r.Context(), `
		UPDATE engage.campaigns SET status = 'scheduled', send_at = coalesce($2::timestamptz, now())
		WHERE id = $1 AND status IN ('draft', 'scheduled') RETURNING to_jsonb(campaigns.*)`, id, at)
	if err != nil {
		if _, ferr := m.find(r.Context(), campaignsTable, id); ferr != nil {
			fail(w, r, ferr)
			return
		}
		fail(w, r, errf(409, "not_editable", "This campaign was already sent or cancelled."))
		return
	}
	m.engage.Kick()
	m.audit(r, "schedule", "campaign", id, map[string]any{"send_at": row["send_at"]})
	m.withPicture(row)
	writeJSON(w, http.StatusOK, row)
}

func (m *Module) cancelCampaign(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	row, err := m.row(r.Context(), `
		UPDATE engage.campaigns SET status = 'cancelled'
		WHERE id = $1 AND status IN ('draft', 'scheduled', 'sending') RETURNING to_jsonb(campaigns.*)`, id)
	if err != nil {
		if _, ferr := m.find(r.Context(), campaignsTable, id); ferr != nil {
			fail(w, r, ferr)
			return
		}
		fail(w, r, errf(409, "not_editable", "This campaign was already sent."))
		return
	}
	m.audit(r, "cancel", "campaign", id, nil)
	m.withPicture(row)
	writeJSON(w, http.StatusOK, row)
}

func (m *Module) testCampaign(w http.ResponseWriter, r *http.Request) {
	if !m.needEngine(w, r) {
		return
	}
	id, err := pathUUID(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if _, err := m.find(r.Context(), campaignsTable, id); err != nil {
		fail(w, r, err)
		return
	}
	if err := m.engage.SendTest(r.Context(), m.adminID(r), id); err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sent": true})
}

func (m *Module) audienceSize(w http.ResponseWriter, r *http.Request) {
	if !m.needEngine(w, r) {
		return
	}
	body, err := readJSON(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	raw, _ := json.Marshal(body["audience"])
	a, err := engage.ParseAudience(raw)
	if err != nil {
		fail(w, r, invalid("audience", "Check the audience."))
		return
	}
	cat, _ := body["category"].(string)
	n, err := m.engage.AudienceSize(r.Context(), a, cat)
	m.reply(w, r, map[string]any{"count": n}, err)
}

func (m *Module) getEngagement(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	row, err := m.row(ctx, `SELECT to_jsonb(s.*) - 'id' FROM engage.settings s`)
	if err != nil {
		fail(w, r, err)
		return
	}
	today, err := m.rows(ctx, `
		SELECT jsonb_build_object('kind', kind, 'sent', count(*), 'opened', count(opened_at),
			'tapped', count(action) FILTER (WHERE action <> 'later'))
		FROM engage.deliveries WHERE sent_on = (now() AT TIME ZONE 'Asia/Kolkata')::date GROUP BY kind`)
	if err != nil {
		fail(w, r, err)
		return
	}
	var devices, optedOut int
	if err := m.pool.QueryRowContext(ctx, `
		SELECT (SELECT count(DISTINCT user_id) FROM identity.devices),
		       (SELECT count(*) FROM engage.preferences WHERE NOT offers OR NOT meal_ideas)`).Scan(&devices, &optedOut); err != nil {
		fail(w, r, err)
		return
	}
	row["today"] = today
	row["users_with_phones"] = devices
	row["opted_out"] = optedOut
	writeJSON(w, http.StatusOK, row)
}

func (m *Module) patchEngagement(w http.ResponseWriter, r *http.Request) {
	body, err := readJSON(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	sets, args := []string{}, []any{}
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, col+" = $"+string(rune('0'+len(args))))
	}
	if v, ok := body["meal_ideas"]; ok {
		b, msg := boolean(v)
		if msg != "" {
			fail(w, r, invalid("meal_ideas", msg))
			return
		}
		add("meal_ideas", b)
	}
	if v, ok := body["daily_cap"]; ok {
		n, isNum := number(v)
		if !isNum || n < 0 || n > 6 || n != float64(int(n)) {
			fail(w, r, invalid("daily_cap", "Send between 0 and 6 a day."))
			return
		}
		add("daily_cap", int(n))
	}
	if v, ok := body["slots"]; ok {
		slots, isMap := v.(map[string]any)
		if !isMap {
			fail(w, r, invalid("slots", "Set a time for each meal."))
			return
		}
		clean := map[string]string{}
		for k, t := range slots {
			s, _ := t.(string)
			if !contains(slotNames, k) || !hhmmRe.MatchString(s) {
				fail(w, r, invalid("slots", "Times look like 08:30, for breakfast, lunch, snacks and dinner."))
				return
			}
			clean[k] = s
		}
		raw, _ := json.Marshal(clean)
		add("slots", string(raw))
		sets[len(sets)-1] = "slots = slots || $" + string(rune('0'+len(args))) + "::jsonb" // change only the times sent
	}
	if len(sets) == 0 {
		fail(w, r, errf(422, "invalid", "Nothing to change."))
		return
	}
	row, err := m.row(r.Context(), `UPDATE engage.settings SET `+strings.Join(sets, ", ")+` RETURNING to_jsonb(settings.*) - 'id'`, args...)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		fail(w, r, err)
		return
	}
	m.audit(r, "update", "notification_settings", "settings", body)
	writeJSON(w, http.StatusOK, row)
}
