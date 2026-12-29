package panel

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Ops is what the panel's people actions do in the rest of the backend:
// accounts (identity), trips (booking) and SOS (safety). Each goes through
// that module's own rules and audit log, the same as the backend console.
type Ops interface {
	SetSuspended(ctx context.Context, r *http.Request, adminID, userID string, suspend bool, reason string) error
	DeleteAccount(ctx context.Context, r *http.Request, adminID, userID, reason string) error
	AcceptTrip(ctx context.Context, adminID, bookingID, note string) error
	DeclineTrip(ctx context.Context, adminID, bookingID, note string) error
	CancelTrip(ctx context.Context, adminID, bookingID, note string) error
	CompleteTrip(ctx context.Context, adminID, bookingID, note string) error
	AcknowledgeSOS(ctx context.Context, adminID, incidentID string) error
	ResolveSOS(ctx context.Context, adminID, incidentID, note string) error
}

// UseOps connects the people actions. Without it they answer 409.
func (m *Module) UseOps(o Ops) { m.ops = o }

func (m *Module) registerPeopleActions(h func(method, path string, f http.HandlerFunc)) {
	h(http.MethodPost, "/travellers/{id}/status", m.accountStatus("travellers", "uid"))
	h(http.MethodPost, "/buddies/{id}/status", m.accountStatus("buddies", "id"))
	h(http.MethodDelete, "/travellers/{id}", m.deleteAccount("travellers", "uid"))
	h(http.MethodDelete, "/buddies/{id}", m.deleteAccount("buddies", "id"))
	h(http.MethodPatch, "/travellers/{id}", m.editTraveller)
	h(http.MethodPatch, "/buddies/{id}", m.editBuddy)
	h(http.MethodPost, "/requests/{id}/status", m.tripStatus)
	h(http.MethodPost, "/sos/{id}/status", m.sosStatus)

	// Accounts and trips start in the app, where people agree to the terms
	// and verify their phone; the panel does not make them.
	h(http.MethodPost, "/buddies", explain("Buddies sign up in the TravelBuddy app (Become a local buddy), then show here to approve once they upload their ID."))
	h(http.MethodPost, "/requests", explain("Trips are requested by travellers in the app, so that they agree to the price and pay. Ask the traveller to book the buddy there."))
	h(http.MethodPost, "/app-users/{id}/role", explain("An account's type can't be reset here. A person can be both a traveller and a buddy by signing up for both in the app."))
}

func explain(msg string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fail(w, r, errf(409, "not_supported", msg)) }
}

func (m *Module) needOps(w http.ResponseWriter, r *http.Request) bool {
	if m.ops == nil {
		notYet(w, r)
		return false
	}
	return true
}

// person checks the ID is someone in panel.<view> and returns their name.
func (m *Module) person(ctx context.Context, view, idCol, id string) (string, error) {
	var name string
	err := m.pool.QueryRowContext(ctx, `SELECT full_name FROM panel.`+view+` WHERE `+idCol+` = $1`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", notFound("This person")
	}
	return name, err
}

// reasonOr returns the reason given, or a default that meets the
// backend's minimum length when the panel left it optional.
func reasonOr(body map[string]any, key, fallback string) string {
	v, _ := body[key].(string)
	v = strings.TrimSpace(v)
	if v == "" {
		return fallback
	}
	return v
}

// accountStatus: POST /<view>/{id}/status {status: active|suspended|deactivated, reason}.
func (m *Module) accountStatus(view, idCol string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !m.needOps(w, r) {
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
		status, _ := body["status"].(string)
		if status != "active" && status != "suspended" && status != "deactivated" {
			fail(w, r, invalid("status", "Choose active, suspended or deactivated."))
			return
		}
		name, err := m.person(r.Context(), view, idCol, id)
		if err != nil {
			fail(w, r, err)
			return
		}
		reason := reasonOr(body, "reason", "Changed by an admin in the panel ("+status+")")
		if err := m.ops.SetSuspended(r.Context(), r, m.adminID(r), id, status != "active", reason); err != nil {
			fail(w, r, err)
			return
		}
		m.audit(r, "account."+status, view, id, map[string]any{"name": name, "reason": reason})
		row, err := m.row(r.Context(), `SELECT to_jsonb(p.*) FROM panel.`+view+` p WHERE p.`+idCol+` = $1`, id)
		m.reply(w, r, row, err)
	}
}

// deleteAccount: DELETE /<view>/{id}. Same erasure as the person deleting
// their own account; refused while they have trips open.
func (m *Module) deleteAccount(view, idCol string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !m.needOps(w, r) {
			return
		}
		id, err := pathUUID(r)
		if err != nil {
			fail(w, r, err)
			return
		}
		name, err := m.person(r.Context(), view, idCol, id)
		if err != nil {
			fail(w, r, err)
			return
		}
		if err := m.ops.DeleteAccount(r.Context(), r, m.adminID(r), id, "Deleted by an admin in the panel"); err != nil {
			fail(w, r, err)
			return
		}
		m.audit(r, "account.deleted", view, id, map[string]any{"name": name})
		w.WriteHeader(http.StatusNoContent)
	}
}

var genders = []string{"male", "female", "other", "prefer_not_to_say"}

// editTraveller: PATCH /travellers/{id}: name, nationality, gender, date of
// birth. Email and phone are the person's sign-in, so they change them in
// the app, where they are verified.
func (m *Module) editTraveller(w http.ResponseWriter, r *http.Request) {
	id, body, ok := m.editStart(w, r, "travellers", "uid")
	if !ok {
		return
	}
	var sets []string
	var args []any
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, col+" = $"+itoa(len(args)+1))
	}
	if v, ok := body["nationality"]; ok {
		s, msg := optText(80)(v)
		if msg != "" {
			fail(w, r, invalid("nationality", msg))
			return
		}
		add("nationality", s)
	}
	if v, ok := body["gender"]; ok {
		s, _ := v.(string)
		if s != "" && !contains(genders, s) {
			fail(w, r, invalid("gender", "Choose a gender from the list."))
			return
		}
		add("gender", nullIfEmpty(s))
	}
	if v, ok := body["date_of_birth"]; ok {
		d, msg := birthDate(v)
		if msg != "" {
			fail(w, r, invalid("date_of_birth", msg))
			return
		}
		add("date_of_birth", d)
	}
	if !m.editFinish(w, r, id, body, "profile.travellers", sets, args, "travellers", "uid") {
		return
	}
}

// editBuddy: PATCH /buddies/{id}: name, about, languages, interests, areas,
// experience, gender and date of birth.
func (m *Module) editBuddy(w http.ResponseWriter, r *http.Request) {
	id, body, ok := m.editStart(w, r, "buddies", "id")
	if !ok {
		return
	}
	var sets []string
	var args []any
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, col+" = $"+itoa(len(args)+1))
	}
	if v, ok := body["about"]; ok {
		s, msg := optText(1000)(v)
		if msg != "" {
			fail(w, r, invalid("about", msg))
			return
		}
		if s == nil {
			s = ""
		}
		add("about", s)
	}
	for field, col := range map[string]string{"languages": "languages", "interests": "interests", "areas_covered": "areas"} {
		if v, ok := body[field]; ok {
			list, msg := texts(field, 40, 20)(v)
			if msg != "" {
				fail(w, r, invalid(field, msg))
				return
			}
			add(col, pgTextArray(list))
			sets[len(sets)-1] += "::text[]"
		}
	}
	if v, ok := body["guide_experience"]; ok {
		s, msg := optText(60)(v)
		if msg != "" {
			fail(w, r, invalid("guide_experience", msg))
			return
		}
		add("experience", s)
	}
	if v, ok := body["gender"]; ok {
		s, _ := v.(string)
		if s != "" && !contains(genders, s) {
			fail(w, r, invalid("gender", "Choose a gender from the list."))
			return
		}
		add("gender", nullIfEmpty(s))
	}
	if v, ok := body["date_of_birth"]; ok {
		d, msg := birthDate(v)
		if msg != "" {
			fail(w, r, invalid("date_of_birth", msg))
			return
		}
		add("date_of_birth", d)
	}
	m.editFinish(w, r, id, body, "profile.buddies", sets, args, "buddies", "id")
}

func (m *Module) editStart(w http.ResponseWriter, r *http.Request, view, idCol string) (string, map[string]any, bool) {
	id, err := pathUUID(r)
	if err != nil {
		fail(w, r, err)
		return "", nil, false
	}
	body, err := readJSON(r)
	if err != nil {
		fail(w, r, err)
		return "", nil, false
	}
	if _, err := m.person(r.Context(), view, idCol, id); err != nil {
		fail(w, r, err)
		return "", nil, false
	}
	return id, body, true
}

// editFinish saves the name and the profile fields in one transaction.
func (m *Module) editFinish(w http.ResponseWriter, r *http.Request, id string, body map[string]any, table string, sets []string, args []any, view, idCol string) bool {
	ctx := r.Context()
	var name any
	if v, ok := body["full_name"]; ok {
		n, msg := reqText("Full name", 120)(v)
		if msg != "" {
			fail(w, r, invalid("full_name", msg))
			return false
		}
		name = n
	}
	tx, err := m.pool.BeginTx(ctx, nil)
	if err != nil {
		fail(w, r, err)
		return false
	}
	defer tx.Rollback()
	if name != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE identity.users SET display_name = $2, updated_at = now() WHERE id = $1::uuid`, id, name); err != nil {
			fail(w, r, err)
			return false
		}
	}
	if len(sets) > 0 {
		// The profile row exists once onboarding started; create it if not.
		if _, err := tx.ExecContext(ctx, `INSERT INTO `+table+` (user_id) VALUES ($1::uuid) ON CONFLICT DO NOTHING`, id); err != nil {
			fail(w, r, err)
			return false
		}
		q := `UPDATE ` + table + ` SET ` + strings.Join(sets, ", ") + ` WHERE user_id = $1::uuid`
		if _, err := tx.ExecContext(ctx, q, append([]any{id}, args...)...); err != nil {
			fail(w, r, err)
			return false
		}
	}
	if err := tx.Commit(); err != nil {
		fail(w, r, err)
		return false
	}
	m.audit(r, "profile.edited", view, id, map[string]any{"fields": keys(body)})
	row, err := m.row(ctx, `SELECT to_jsonb(p.*) FROM panel.`+view+` p WHERE p.`+idCol+` = $1`, id)
	m.reply(w, r, row, err)
	return true
}

// tripStatus: POST /requests/{id}/status {status: accepted|rejected|cancelled|completed, note}.
func (m *Module) tripStatus(w http.ResponseWriter, r *http.Request) {
	if !m.needOps(w, r) {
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
	status, _ := body["status"].(string)
	note, _ := body["note"].(string)
	note = strings.TrimSpace(note)
	ctx, admin := r.Context(), m.adminID(r)
	switch status {
	case "accepted":
		err = m.ops.AcceptTrip(ctx, admin, id, note)
	case "rejected":
		err = m.ops.DeclineTrip(ctx, admin, id, note)
	case "cancelled":
		err = m.ops.CancelTrip(ctx, admin, id, note)
	case "completed":
		err = m.ops.CompleteTrip(ctx, admin, id, note)
	default:
		err = invalid("status", "Choose accept, reject, cancel or complete.")
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	m.audit(r, "trip."+status, "booking", id, map[string]any{"note": note})
	row, err := m.row(ctx, `SELECT to_jsonb(q.*) FROM panel.requests q WHERE q.id = $1`, id)
	m.reply(w, r, row, err)
}

// sosStatus: POST /sos/{id}/status {status: acknowledged|resolved, note}.
func (m *Module) sosStatus(w http.ResponseWriter, r *http.Request) {
	if !m.needOps(w, r) {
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
	status, _ := body["status"].(string)
	ctx, admin := r.Context(), m.adminID(r)
	switch status {
	case "acknowledged":
		err = m.ops.AcknowledgeSOS(ctx, admin, id)
	case "resolved":
		err = m.ops.ResolveSOS(ctx, admin, id, reasonOr(body, "note", "Resolved by an admin in the panel"))
	default:
		err = invalid("status", "Choose acknowledge or resolve.")
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	m.audit(r, "sos."+status, "sos", id, nil)
	row, err := m.row(ctx, `SELECT to_jsonb(s.*) FROM panel.sos_alerts s WHERE s.id = $1`, id)
	m.reply(w, r, row, err)
}

// birthDate accepts "" (clear) or YYYY-MM-DD for someone 18 to 100.
func birthDate(v any) (any, string) {
	s, _ := v.(string)
	if s == "" {
		return nil, ""
	}
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		return nil, "Use a date like 1998-04-21."
	}
	age := time.Since(d).Hours() / 24 / 365.25
	if age < 18 || age > 100 {
		return nil, "People on TravelBuddy are 18 or older."
	}
	return s, ""
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}

// pgTextArray writes a text[] literal with every element quoted.
func pgTextArray(v any) string {
	var items []string
	switch t := v.(type) {
	case []string:
		items = t
	case []any:
		for _, x := range t {
			if s, ok := x.(string); ok {
				items = append(items, s)
			}
		}
	}
	q := make([]string, len(items))
	for i, s := range items {
		s = strings.ReplaceAll(s, `\`, `\\`)
		q[i] = `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return "{" + strings.Join(q, ",") + "}"
}
