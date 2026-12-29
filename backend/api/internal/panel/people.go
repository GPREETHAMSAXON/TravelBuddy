package panel

import (
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strconv"
)

var uidRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func pathUID(r *http.Request) (string, error) {
	id := r.PathValue("id")
	if !uidRe.MatchString(id) {
		return "", errf(422, "invalid", "Invalid ID.")
	}
	return id, nil
}

// notYet answers actions this backend does not take from the panel yet.
func notYet(w http.ResponseWriter, r *http.Request) {
	fail(w, r, errf(409, "not_available",
		"This action isn't connected to the TravelBuddy backend yet. Use the backend console (admin.<server>) for now."))
}

func (m *Module) registerPeople(h func(method, path string, f http.HandlerFunc)) {
	h(http.MethodGet, "/stats", m.stats)
	h(http.MethodGet, "/dashboard", m.dashboard)
	h(http.MethodGet, "/travel-plans", m.emptyPage)
	h(http.MethodGet, "/bookings", m.listBookings)
	h(http.MethodGet, "/live-trips", m.liveTrips)

	// Accounts are created by signing up in the app, so there is nothing to
	// sync and no unassigned users.
	h(http.MethodPost, "/app-users/sync", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"synced": 0, "created": 0, "updated": 0})
	})
	h(http.MethodGet, "/app-users/unassigned", m.emptyPage)
	h(http.MethodPost, "/app-users/{id}/role", notYet)

	h(http.MethodGet, "/travellers", m.listTravellers)
	h(http.MethodGet, "/travellers/{id}", m.getTraveller)
	h(http.MethodPatch, "/travellers/{id}", notYet)
	h(http.MethodPost, "/travellers/{id}/status", notYet)
	h(http.MethodDelete, "/travellers/{id}", notYet)

	h(http.MethodGet, "/buddies", m.listBuddies)
	h(http.MethodPost, "/buddies", notYet)
	h(http.MethodGet, "/buddies/{id}", m.getBuddy)
	h(http.MethodPatch, "/buddies/{id}", notYet)
	h(http.MethodPost, "/buddies/{id}/status", notYet)
	h(http.MethodPost, "/buddies/{id}/verification", m.verifyBuddy)
	h(http.MethodDelete, "/buddies/{id}", notYet)

	h(http.MethodGet, "/requests", m.listRequests)
	h(http.MethodPost, "/requests", notYet)
	h(http.MethodGet, "/requests/{id}", m.getRequest)
	h(http.MethodPost, "/requests/{id}/status", notYet)

	h(http.MethodGet, "/sos", m.listSos)
	h(http.MethodGet, "/sos/{id}", m.getSos)
	h(http.MethodPost, "/sos/{id}/status", notYet)
}

func (m *Module) emptyPage(w http.ResponseWriter, r *http.Request) {
	p, err := readList(r)
	m.reply(w, r, map[string]any{"rows": []any{}, "total": 0, "page": p.page, "pageSize": p.pageSize}, err)
}

var accountStatuses = []string{"active", "inactive", "suspended"}

func (m *Module) listTravellers(w http.ResponseWriter, r *http.Request) {
	out, err := m.list(r.Context(), r, "panel.travellers", []string{"full_name", "email", "phone_number"},
		map[string]filter{"status": {column: "account_status", values: accountStatuses}}, nil)
	m.reply(w, r, out, err)
}

func (m *Module) listBuddies(w http.ResponseWriter, r *http.Request) {
	out, err := m.list(r.Context(), r, "panel.buddies", []string{"full_name", "email", "phone_number", "city"},
		map[string]filter{
			"status":       {column: "account_status", values: accountStatuses},
			"verification": {column: "verification_status", values: []string{"pending", "verified", "rejected"}},
		}, nil)
	m.reply(w, r, out, err)
}

func (m *Module) listRequests(w http.ResponseWriter, r *http.Request) {
	out, err := m.list(r.Context(), r, "panel.requests",
		[]string{"request_code", "traveller_name", "buddy_name", "destination_name", "destination_city"},
		map[string]filter{"status": {column: "status", values: []string{"pending", "accepted", "rejected", "cancelled", "completed"}}}, nil)
	m.reply(w, r, out, err)
}

func (m *Module) listBookings(w http.ResponseWriter, r *http.Request) {
	out, err := m.list(r.Context(), r, "panel.trip_bookings",
		[]string{"booking_code", "title", "contact_name", "contact_email", "contact_phone"},
		map[string]filter{"timing": {column: "timing", values: []string{"upcoming", "past", "undated"}}}, nil)
	m.reply(w, r, out, err)
}

func (m *Module) listSos(w http.ResponseWriter, r *http.Request) {
	out, err := m.list(r.Context(), r, "panel.sos_alerts", []string{"alert_code", "person_name", "person_email", "person_phone"},
		map[string]filter{"status": {column: "status", values: []string{"active", "acknowledged", "resolved", "cancelled"}}}, nil)
	m.reply(w, r, out, err)
}

func (m *Module) one(r *http.Request, q, what string, arg any) (map[string]any, error) {
	row, err := m.row(r.Context(), q, arg)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFound(what)
	}
	return row, err
}

func (m *Module) getTraveller(w http.ResponseWriter, r *http.Request) {
	id, err := pathUID(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	profile, err := m.one(r, `SELECT to_jsonb(t.*) FROM panel.travellers t WHERE t.uid = $1`, "This traveller", id)
	if err != nil {
		fail(w, r, err)
		return
	}
	reqs, err := m.rows(r.Context(), `SELECT to_jsonb(t.*) FROM panel.requests t WHERE t.traveller_id = $1
		ORDER BY t.created_at DESC LIMIT 100`, id)
	m.reply(w, r, map[string]any{"profile": profile, "preference": nil, "travelPlans": []any{}, "requests": reqs}, err)
}

func (m *Module) getBuddy(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	profile, err := m.one(r, `SELECT to_jsonb(t.*) FROM panel.buddies t WHERE t.id = $1`, "This buddy", id)
	if err != nil {
		fail(w, r, err)
		return
	}
	reqs, err := m.rows(r.Context(), `SELECT to_jsonb(t.*) FROM panel.requests t WHERE t.buddy_id = $1
		ORDER BY t.created_at DESC LIMIT 100`, id)
	m.reply(w, r, map[string]any{"profile": profile, "requests": reqs}, err)
}

func (m *Module) getRequest(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	req, err := m.one(r, `SELECT to_jsonb(t.*) FROM panel.requests t WHERE t.id = $1`, "This request", id)
	m.reply(w, r, map[string]any{"request": req, "history": []any{}}, err)
}

func (m *Module) getSos(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	row, err := m.one(r, `SELECT to_jsonb(t.*) FROM panel.sos_alerts t WHERE t.id = $1`, "This alert", id)
	m.reply(w, r, row, err)
}

// liveTrips: accepted requests whose dates include today (India time).
func (m *Module) liveTrips(w http.ResponseWriter, r *http.Request) {
	rows, err := m.rows(r.Context(), `SELECT to_jsonb(t.*) FROM panel.requests t
		WHERE t.status = 'accepted'
		  AND t.start_date <= (now() AT TIME ZONE 'Asia/Kolkata')::date
		  AND t.end_date   >= (now() AT TIME ZONE 'Asia/Kolkata')::date
		ORDER BY t.end_date LIMIT 200`)
	m.reply(w, r, map[string]any{"rows": rows}, err)
}

const statsSQL = `SELECT jsonb_build_object(
	'travellers',           (SELECT count(*) FROM panel.travellers),
	'activeTravellers',     (SELECT count(*) FROM panel.travellers WHERE account_status = 'active'),
	'newTravellers',        (SELECT count(*) FROM panel.travellers WHERE created_at > now() - interval '30 days'),
	'buddies',              (SELECT count(*) FROM panel.buddies),
	'verifiedBuddies',      (SELECT count(*) FROM panel.buddies WHERE verification_status = 'verified'),
	'pendingBuddies',       (SELECT count(*) FROM panel.buddies WHERE verification_status = 'pending'),
	'requests',             (SELECT count(*) FROM panel.requests),
	'pendingRequests',      (SELECT count(*) FROM panel.requests WHERE status = 'pending'),
	'acceptedRequests',     (SELECT count(*) FROM panel.requests WHERE status = 'accepted'),
	'completedRequests',    (SELECT count(*) FROM panel.requests WHERE status = 'completed'),
	'destinations',         (SELECT count(*) FROM content.destinations),
	'activeDestinations',   (SELECT count(*) FROM content.destinations WHERE is_active),
	'featuredDestinations', (SELECT count(*) FROM content.destinations WHERE is_featured),
	'plans',                0,
	'planTravellers',       0,
	'flexiblePlans',        0,
	'activeUsers',          (SELECT count(*) FROM identity.users WHERE status = 'active'),
	'unassignedUsers',      0,
	'sosAlerts',            (SELECT count(*) FROM panel.sos_alerts),
	'activeSos',            (SELECT count(*) FROM panel.sos_alerts WHERE status = 'active'),
	'acknowledgedSos',      (SELECT count(*) FROM panel.sos_alerts WHERE status = 'acknowledged'),
	'bookings',             (SELECT count(*) FROM panel.trip_bookings),
	'upcomingBookings',     (SELECT count(*) FROM panel.trip_bookings WHERE timing = 'upcoming'),
	'bookingTravellers',    (SELECT coalesce(sum(adults), 0) FROM panel.trip_bookings))`

func (m *Module) stats(w http.ResponseWriter, r *http.Request) {
	row, err := m.row(r.Context(), statsSQL)
	m.reply(w, r, row, err)
}

func (m *Module) dashboard(w http.ResponseWriter, r *http.Request) {
	days := 30
	if s := r.URL.Query().Get("days"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || (n != 30 && n != 90) {
			fail(w, r, invalid("days", "Choose 30 or 90 days."))
			return
		}
		days = n
	}
	stats, err := m.row(r.Context(), statsSQL)
	if err != nil {
		fail(w, r, err)
		return
	}
	// Weekly buckets over the period.
	series, err := m.rows(r.Context(), `SELECT jsonb_build_object(
			'from', w.f, 'to', w.f + interval '7 days',
			'requests',   (SELECT count(*) FROM panel.requests   t WHERE t.created_at >= w.f AND t.created_at < w.f + interval '7 days'),
			'travellers', (SELECT count(*) FROM panel.travellers t WHERE t.created_at >= w.f AND t.created_at < w.f + interval '7 days'),
			'buddies',    (SELECT count(*) FROM panel.buddies    t WHERE t.created_at >= w.f AND t.created_at < w.f + interval '7 days'))
		FROM generate_series(now() - make_interval(days => $1), now() - interval '7 days', interval '7 days') AS w(f)
		ORDER BY w.f`, days)
	if err != nil {
		fail(w, r, err)
		return
	}
	prefs, err := m.rows(r.Context(), `
		SELECT jsonb_build_object('dimension', 'gender', 'label', coalesce(gender, 'Not given'), 'count', count(*))
		FROM panel.travellers GROUP BY gender
		UNION ALL
		SELECT jsonb_build_object('dimension', 'interests', 'label', i, 'count', count(*))
		FROM panel.travellers, unnest(coalesce(interests, '{}')) AS i GROUP BY i
		UNION ALL
		SELECT jsonb_build_object('dimension', 'languages', 'label', l, 'count', count(*))
		FROM panel.travellers, unnest(coalesce(languages, '{}')) AS l GROUP BY l`)
	if err != nil {
		fail(w, r, err)
		return
	}
	activity, err := m.rows(r.Context(), `SELECT a FROM (
		SELECT jsonb_build_object('kind', 'traveller', 'title', full_name, 'status', account_status, 'at', created_at) a, created_at
		FROM panel.travellers
		UNION ALL
		SELECT jsonb_build_object('kind', 'buddy', 'title', full_name, 'status', verification_status, 'at', created_at), created_at
		FROM panel.buddies
		UNION ALL
		SELECT jsonb_build_object('kind', 'request', 'title', request_code || ' · ' || destination_name, 'status', status, 'at', created_at), created_at
		FROM panel.requests
	) x ORDER BY created_at DESC LIMIT 10`)
	if err != nil {
		fail(w, r, err)
		return
	}
	top, err := m.rows(r.Context(), `SELECT jsonb_build_object('id', d.id, 'name', d.name,
			'image_path', d.image_paths[1], 'requests', 0)
		FROM content.destinations d WHERE d.is_active
		ORDER BY d.is_featured DESC, d.created_at LIMIT 5`)
	if err != nil {
		fail(w, r, err)
		return
	}
	for _, t := range top {
		p, _ := t["image_path"].(string)
		if p != "" {
			t["image_url"] = m.url(p)
		} else {
			t["image_url"] = nil
		}
		delete(t, "image_path")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"stats": stats, "series": series, "preferences": prefs, "activity": activity, "topDestinations": top,
	})
}
