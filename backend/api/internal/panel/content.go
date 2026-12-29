package panel

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// table describes a content table the panel edits.
type table struct {
	in     string // schema; "" = content
	name   string // <schema>.<name>
	what   string // "This destination", for not-found replies
	entity string // audit target type
	schema schema
}

// ref is the table's qualified name (from the definitions, never a request).
func (t table) ref() string {
	if t.in == "" {
		return "content." + t.name
	}
	return t.in + "." + t.name
}

var (
	tagNameRule = func(v any) (any, string) {
		s, msg := reqText("Category", 24)(v)
		if msg != "" {
			return nil, msg
		}
		if n := strings.ToLower(s.(string)); n == "all" || n == "hotels" {
			return nil, "The map already has a button with this name."
		}
		return s, ""
	}

	tagsTable = table{name: "place_tags", what: "This category", entity: "place_tag", schema: schema{
		order:    []string{"name", "is_active"},
		rules:    map[string]rule{"name": tagNameRule, "is_active": boolean},
		required: map[string]string{"name": "Category is required."},
	}}

	destinationsTable = table{name: "destinations", what: "This destination", entity: "destination", schema: schema{
		order: []string{"name", "description", "state", "city", "country", "latitude", "longitude", "category",
			"subtitle", "rating_label", "duration_label", "distance_label", "adult_price", "child_price",
			"best_season", "estimated_budget", "is_featured", "is_active", "image_paths"},
		rules: map[string]rule{
			"name": reqText("Destination name", 120), "description": reqText("Description", 4000),
			"state": reqText("State", 120), "city": reqText("City", 120), "country": reqText("Country", 120),
			"latitude": coordinate("Latitude", 90), "longitude": coordinate("Longitude", 180),
			"category": reqText("Category", 24), "subtitle": optText(60), "rating_label": optText(15),
			"duration_label": optText(30), "distance_label": optText(20), "adult_price": price,
			"child_price": price, "best_season": optText(120), "estimated_budget": budget,
			"is_featured": boolean, "is_active": boolean, "image_paths": imagePaths,
		},
		required: map[string]string{
			"name": "Destination name is required.", "description": "Description is required.",
			"state": "State is required.", "city": "City is required.", "country": "Country is required.",
			"latitude": "Latitude is required.", "longitude": "Longitude is required.",
			"category": "Category is required.",
		},
	}}

	hotelsTable = table{name: "hotels", what: "This hotel", entity: "hotel", schema: schema{
		order: []string{"name", "address", "city", "latitude", "longitude", "description", "phone", "website",
			"price_per_night", "rating_label", "amenities", "image_paths", "is_active"},
		rules: map[string]rule{
			"name": reqText("Hotel name", 120), "address": optText(200), "city": reqText("City", 120),
			"latitude": coordinate("Latitude", 90), "longitude": coordinate("Longitude", 180),
			"description": optText(4000), "phone": phone, "website": httpsURL, "price_per_night": price,
			"rating_label": optText(15), "amenities": texts("Amenity", 30, 20), "image_paths": imagePaths,
			"is_active": boolean,
		},
		required: map[string]string{
			"name": "Hotel name is required.", "city": "City is required.",
			"latitude": "Latitude is required.", "longitude": "Longitude is required.",
		},
	}}

	factIcon = regexp.MustCompile(`^[a-z_]{1,30}$`)

	reelsTable = table{name: "reels", what: "This reel", entity: "reel", schema: schema{
		order: []string{"title", "location", "description", "image_path", "video_path", "tags", "facts",
			"highlights", "tips", "is_active", "starts_at", "ends_at"},
		rules: map[string]rule{
			"title": reqText("Title", 60), "location": reqText("Location", 100),
			"description": reqText("Description", 600),
			"image_path":  matching(imageName, "Upload the cover image again.", false),
			"video_path":  matching(videoName, "Upload the video again.", true),
			"tags":        texts("Tag", 24, 8), "facts": facts,
			"highlights": texts("Highlight", 250, 10), "tips": texts("Tip", 250, 10),
			"is_active": boolean, "starts_at": dateTime, "ends_at": dateTime,
		},
		required: map[string]string{
			"title": "Title is required.", "location": "Location is required.",
			"description": "Description is required.", "image_path": "Add a cover image.",
		},
	}}

	sectionKey = regexp.MustCompile(`^[a-z_]{1,40}$`)
	linkRe     = regexp.MustCompile(`^(explore|hotels|plan_trip|my_plans|coming_soon|tag:[0-9a-f-]{36})$`)
	colorRe    = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

	itemRules = map[string]rule{
		"placement": matching(sectionKey, "Choose a section.", false),
		"title":     reqText("Title", 60), "subtitle": optText(100), "badge_text": optText(30),
		"caption": optText(80), "slogan": optText(50), "distance_label": optText(15),
		"rating_label": optText(15), "duration_label": optText(30), "adult_price": price,
		"child_price": price, "tags": texts("Tag", 20, 6),
		"storage_path": matching(imageName, "Upload the image again.", true),
		"icon":         matching(factIcon, "Choose an icon.", true),
		"color":        matching(colorRe, "Choose a colour.", true),
		"link":         matching(linkRe, "Choose what it opens.", true),
		"is_active":    boolean, "starts_at": dateTime, "ends_at": dateTime,
	}
	itemOrder = []string{"placement", "title", "subtitle", "badge_text", "caption", "slogan", "distance_label",
		"rating_label", "duration_label", "adult_price", "child_price", "tags", "storage_path", "icon", "color",
		"link", "is_active", "starts_at", "ends_at"}

	itemsTable = table{name: "app_media_items", what: "This item", entity: "app_content", schema: schema{
		order: itemOrder, rules: itemRules,
		required: map[string]string{"placement": "Choose a section.", "title": "Title is required."},
	}}
)

func facts(v any) (any, string) {
	list, ok := v.([]any)
	if !ok {
		return nil, "Enter a list."
	}
	if len(list) > 6 {
		return nil, "Use at most 6 facts."
	}
	out := make([]map[string]string, 0, len(list))
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok || len(m) != 3 {
			return nil, "Each fact needs an icon, a name and a value."
		}
		icon, _ := m["icon"].(string)
		if !factIcon.MatchString(icon) {
			return nil, "Choose an icon."
		}
		label, msg := reqText("Fact name", 30)(m["label"])
		if msg != "" {
			return nil, msg
		}
		value, msg := reqText("Fact", 60)(m["value"])
		if msg != "" {
			return nil, msg
		}
		out = append(out, map[string]string{"icon": icon, "label": label.(string), "value": value.(string)})
	}
	return out, ""
}

// ---- generic row access. Rows travel as JSON (to_jsonb), so replies keep
// the column names the panel expects. Column names in SQL come only from
// the schemas above, never from the request.

func (m *Module) insert(ctx context.Context, t table, vals map[string]any) (map[string]any, error) {
	cols := make([]string, 0, len(vals))
	for _, k := range t.schema.order {
		if _, ok := vals[k]; ok {
			cols = append(cols, k)
		}
	}
	for k := range vals { // extra server-set columns (sort_order, image_url, created_by)
		if !contains(cols, k) {
			cols = append(cols, k)
		}
	}
	body, err := json.Marshal(vals)
	if err != nil {
		return nil, err
	}
	list := strings.Join(cols, ", ")
	q := fmt.Sprintf(`INSERT INTO %[1]s AS t (%[2]s)
		SELECT %[2]s FROM jsonb_populate_record(NULL::%[1]s, $1::jsonb)
		RETURNING to_jsonb(t.*)`, t.ref(), list)
	return m.row(ctx, q, string(body))
}

func (m *Module) update(ctx context.Context, t table, id string, vals map[string]any) (map[string]any, error) {
	sets := make([]string, 0, len(vals))
	for k := range vals {
		sets = append(sets, fmt.Sprintf("%[1]s = r.%[1]s", k))
	}
	body, err := json.Marshal(vals)
	if err != nil {
		return nil, err
	}
	q := fmt.Sprintf(`UPDATE %[1]s t SET %[2]s
		FROM jsonb_populate_record(NULL::%[1]s, $1::jsonb) r
		WHERE t.id = $2 RETURNING to_jsonb(t.*)`, t.ref(), strings.Join(sets, ", "))
	row, err := m.row(ctx, q, string(body), id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFound(t.what)
	}
	return row, err
}

func (m *Module) find(ctx context.Context, t table, id string) (map[string]any, error) {
	row, err := m.row(ctx, fmt.Sprintf(`SELECT to_jsonb(t.*) FROM %s t WHERE t.id = $1`, t.ref()), id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFound(t.what)
	}
	return row, err
}

func (m *Module) remove(ctx context.Context, t table, id string) (map[string]any, error) {
	row, err := m.row(ctx, fmt.Sprintf(`DELETE FROM %s t WHERE t.id = $1 RETURNING to_jsonb(t.*)`, t.ref()), id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFound(t.what)
	}
	return row, err
}

func (m *Module) row(ctx context.Context, q string, args ...any) (map[string]any, error) {
	var raw []byte
	if err := m.pool.QueryRowContext(ctx, q, args...).Scan(&raw); err != nil {
		return nil, err
	}
	var out map[string]any
	return out, json.Unmarshal(raw, &out)
}

func (m *Module) rows(ctx context.Context, q string, args ...any) ([]map[string]any, error) {
	rs, err := m.pool.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	out := []map[string]any{}
	for rs.Next() {
		var raw []byte
		if err := rs.Scan(&raw); err != nil {
			return nil, err
		}
		var row map[string]any
		if err := json.Unmarshal(raw, &row); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rs.Err()
}

// list pages through a table the way the original listRows did: search
// (ILIKE on searchCols), equality filters, newest first.
func (m *Module) list(ctx context.Context, r *http.Request, from string, searchCols []string,
	filters map[string]filter, decorate func(map[string]any)) (any, error) {
	p, err := readList(r)
	if err != nil {
		return nil, err
	}
	where, args := []string{"true"}, []any{}
	if p.search != "" {
		args = append(args, likePattern(p.search))
		ors := make([]string, len(searchCols))
		for i, c := range searchCols {
			ors[i] = fmt.Sprintf("%s::text ILIKE $%d", c, len(args))
		}
		where = append(where, "("+strings.Join(ors, " OR ")+")")
	}
	q := r.URL.Query()
	for name, f := range filters {
		v := q.Get(name)
		if v == "" {
			continue
		}
		if len(f.values) > 0 && !contains(f.values, v) {
			return nil, errf(422, "invalid", "Unknown "+name+" filter.")
		}
		args = append(args, v)
		where = append(where, fmt.Sprintf("%s::text = $%d", f.column, len(args)))
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := m.pool.QueryRowContext(ctx, fmt.Sprintf(`SELECT count(*) FROM %s t WHERE %s`, from, cond), args...).Scan(&total); err != nil {
		return nil, err
	}
	args = append(args, p.pageSize, (p.page-1)*p.pageSize)
	rows, err := m.rows(ctx, fmt.Sprintf(`SELECT to_jsonb(t.*) FROM %s t WHERE %s
		ORDER BY t.created_at DESC NULLS LAST LIMIT $%d OFFSET $%d`, from, cond, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, err
	}
	if decorate != nil {
		for _, row := range rows {
			decorate(row)
		}
	}
	return map[string]any{"rows": rows, "total": total, "page": p.page, "pageSize": p.pageSize}, nil
}

type filter struct {
	column string
	values []string
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func stringsOf(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// ---- tags

func (m *Module) listTags(w http.ResponseWriter, r *http.Request) {
	rows, err := m.rows(r.Context(), `SELECT to_jsonb(t.*) || jsonb_build_object('places',
			(SELECT count(*) FROM content.destinations d WHERE d.category = t.name))
		FROM content.place_tags t ORDER BY t.sort_order, t.name`)
	m.reply(w, r, rows, err)
}

func (m *Module) createTag(w http.ResponseWriter, r *http.Request) {
	vals, err := m.body(r, tagsTable, false)
	if err != nil {
		fail(w, r, err)
		return
	}
	vals["sort_order"] = m.nextOrder(r.Context(), "place_tags", "")
	row, err := m.insert(r.Context(), tagsTable, vals)
	if err == nil {
		m.audit(r, "create", tagsTable.entity, fmt.Sprint(row["id"]), map[string]any{"name": row["name"]})
	}
	m.reply(w, r, row, err)
}

func (m *Module) reorder(tableName, entity string, placement bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := readJSON(r)
		if err != nil {
			fail(w, r, err)
			return
		}
		ids := stringsOf(body["ids"])
		if len(ids) == 0 || len(ids) > 500 {
			fail(w, r, invalid("ids", "Send the new order."))
			return
		}
		for _, id := range ids {
			if !uuidRe.MatchString(id) {
				fail(w, r, invalid("ids", "Invalid ID."))
				return
			}
		}
		idsJSON, _ := json.Marshal(ids)
		scope, args := "true", []any{string(idsJSON)}
		if placement {
			p, _ := body["placement"].(string)
			if !sectionKey.MatchString(p) {
				fail(w, r, invalid("placement", "Choose a section."))
				return
			}
			scope, args = "placement = $2", []any{string(idsJSON), p}
		}
		err = m.reorderRows(r.Context(), tableName, scope, args)
		if err == nil {
			m.audit(r, "reorder", entity, "all", nil)
		}
		m.reply(w, r, map[string]any{"saved": true}, err)
	}
}

// reorderRows saves a new order for every row in scope at once, refusing
// if the list the admin saw is out of date.
func (m *Module) reorderRows(ctx context.Context, tableName, scope string, args []any) error {
	tx, err := m.pool.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`SELECT 1 FROM content.%s WHERE %s AND $1::jsonb IS NOT NULL FOR UPDATE`,
		tableName, scope), args...); err != nil {
		return err
	}
	var same bool
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT
			(SELECT coalesce(array_agg(id ORDER BY id), '{}') FROM content.%s WHERE %s)
			IS NOT DISTINCT FROM
			(SELECT coalesce(array_agg(e::uuid ORDER BY e::uuid), '{}') FROM jsonb_array_elements_text($1::jsonb) AS e)`,
		tableName, scope), args...).Scan(&same); err != nil {
		return err
	}
	if !same {
		return errf(409, "conflict", "This list has changed. Refresh and try again.")
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE content.%s t SET sort_order = given.position
		FROM jsonb_array_elements_text($1::jsonb) WITH ORDINALITY AS given(id, position)
		WHERE t.id = given.id::uuid AND t.sort_order <> given.position`, tableName), args[0]); err != nil {
		return err
	}
	return tx.Commit()
}

func (m *Module) nextOrder(ctx context.Context, tableName, placement string) int {
	var n int
	q := fmt.Sprintf(`SELECT coalesce(max(sort_order), 0) + 1 FROM content.%s`, tableName)
	args := []any{}
	if placement != "" {
		q += ` WHERE placement = $1`
		args = append(args, placement)
	}
	_ = m.pool.QueryRowContext(ctx, q, args...).Scan(&n)
	return n
}

// ---- destinations and hotels (photos in image_paths)

func (m *Module) withImages(row map[string]any) {
	paths := stringsOf(row["image_paths"])
	imgs := make([]map[string]string, len(paths))
	for i, p := range paths {
		imgs[i] = map[string]string{"path": p, "url": m.url(p)}
	}
	row["images"] = imgs
}

func (m *Module) listDestinations(w http.ResponseWriter, r *http.Request) {
	out, err := m.list(r.Context(), r, "content.destinations", []string{"name", "city", "state", "country"},
		map[string]filter{
			"category": {column: "category"},
			"active":   {column: "is_active", values: []string{"true", "false"}},
			"featured": {column: "is_featured", values: []string{"true", "false"}},
		}, m.withImages)
	m.reply(w, r, out, err)
}

func (m *Module) listHotels(w http.ResponseWriter, r *http.Request) {
	out, err := m.list(r.Context(), r, "content.hotels", []string{"name", "address", "city"},
		map[string]filter{"active": {column: "is_active", values: []string{"true", "false"}}}, m.withImages)
	m.reply(w, r, out, err)
}

// crud serves get, create, update and delete for a content table.
// decorate adds computed fields (image URLs) to replies; files lists the
// stored objects a row owns, deleted when the row stops using them.
type crud struct {
	t        table
	decorate func(map[string]any)
	files    func(map[string]any) []string
	check    func(merged map[string]any) error
}

func (m *Module) get(c crud) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathUUID(r)
		if err != nil {
			fail(w, r, err)
			return
		}
		row, err := m.find(r.Context(), c.t, id)
		if err == nil && c.decorate != nil {
			c.decorate(row)
		}
		m.reply(w, r, row, err)
	}
}

func (m *Module) create(c crud, extra func(r *http.Request, vals map[string]any) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vals, err := m.body(r, c.t, false)
		if err == nil && c.check != nil {
			err = c.check(vals)
		}
		if err == nil && extra != nil {
			err = extra(r, vals)
		}
		if err != nil {
			fail(w, r, err)
			return
		}
		row, err := m.insert(r.Context(), c.t, vals)
		if err == nil {
			m.audit(r, "create", c.t.entity, fmt.Sprint(row["id"]), nil)
			if c.decorate != nil {
				c.decorate(row)
			}
		}
		m.reply(w, r, row, err)
	}
}

func (m *Module) patch(c crud, immutable ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		for _, k := range immutable {
			if _, ok := body[k]; ok {
				fail(w, r, invalid(k, "This can't be changed."))
				return
			}
		}
		vals, err := c.t.schema.check(body, true)
		if err != nil {
			fail(w, r, err)
			return
		}
		before, err := m.find(r.Context(), c.t, id)
		if err != nil {
			fail(w, r, err)
			return
		}
		if c.check != nil {
			merged := map[string]any{}
			for k, v := range before {
				merged[k] = v
			}
			for k, v := range vals {
				merged[k] = v
			}
			if err := c.check(merged); err != nil {
				fail(w, r, err)
				return
			}
		}
		if p, ok := vals["video_path"].(string); ok && p != before["video_path"] {
			if err := m.checkVideo(r.Context(), p); err != nil {
				fail(w, r, err)
				return
			}
		}
		if c.t.name == "app_media_items" {
			if _, ok := vals["storage_path"]; ok {
				vals["image_url"] = m.itemImageURL(vals["storage_path"])
			}
		}
		row, err := m.update(r.Context(), c.t, id, vals)
		if err != nil {
			fail(w, r, err)
			return
		}
		if c.files != nil {
			m.removeUnused(r.Context(), c.t, c.files(before), c.files(row))
		}
		keys := make([]string, 0, len(vals))
		for k := range vals {
			keys = append(keys, k)
		}
		m.audit(r, "update", c.t.entity, id, map[string]any{"fields": keys})
		if c.decorate != nil {
			c.decorate(row)
		}
		writeJSON(w, http.StatusOK, row)
	}
}

func (m *Module) del(c crud) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathUUID(r)
		if err != nil {
			fail(w, r, err)
			return
		}
		row, err := m.remove(r.Context(), c.t, id)
		if err != nil {
			fail(w, r, err)
			return
		}
		if c.files != nil {
			m.removeUnused(r.Context(), c.t, c.files(row), nil)
		}
		m.audit(r, "delete", c.t.entity, id, nil)
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
	}
}

// removeUnused deletes stored files that a row no longer uses. Home items
// can share an image, so for them a file goes only when no item has it.
func (m *Module) removeUnused(ctx context.Context, t table, before, after []string) {
	for _, p := range before {
		if p == "" || contains(after, p) {
			continue
		}
		if t.name == "app_media_items" {
			var n int
			if err := m.pool.QueryRowContext(ctx, `SELECT count(*) FROM content.app_media_items WHERE storage_path = $1`, p).Scan(&n); err != nil || n > 0 {
				continue
			}
		}
		_ = m.store.Delete(ctx, p) // leftover files are harmless
	}
}

func imageFiles(row map[string]any) []string { return stringsOf(row["image_paths"]) }

// ---- reels

func (m *Module) withReelURLs(row map[string]any) {
	img, _ := row["image_path"].(string)
	row["image_url"] = m.url(img)
	if v, ok := row["video_path"].(string); ok && v != "" {
		row["video_url"] = m.url(v)
	} else {
		row["video_url"] = nil
	}
}

func reelFiles(row map[string]any) []string {
	out := []string{}
	for _, k := range []string{"image_path", "video_path"} {
		if s, ok := row[k].(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func checkSchedule(row map[string]any) error {
	s, _ := row["starts_at"].(string)
	e, _ := row["ends_at"].(string)
	if s == "" || e == "" {
		return nil
	}
	st, err1 := time.Parse(time.RFC3339Nano, s)
	en, err2 := time.Parse(time.RFC3339Nano, e)
	if err1 == nil && err2 == nil && !en.After(st) {
		return invalid("ends_at", "The end must be after the start.")
	}
	return nil
}

func (m *Module) listReels(w http.ResponseWriter, r *http.Request) {
	rows, err := m.rows(r.Context(), `SELECT to_jsonb(t.*) FROM content.reels t ORDER BY t.sort_order, t.created_at`)
	if err == nil {
		for _, row := range rows {
			m.withReelURLs(row)
		}
	}
	m.reply(w, r, rows, err)
}

func (m *Module) reelExtra(r *http.Request, vals map[string]any) error {
	if p, ok := vals["video_path"].(string); ok && p != "" {
		if err := m.checkVideo(r.Context(), p); err != nil {
			return err
		}
	}
	vals["sort_order"] = m.nextOrder(r.Context(), "reels", "")
	return nil
}

// ---- home content

func (m *Module) itemImageURL(path any) string {
	if s, ok := path.(string); ok && s != "" {
		return m.url(s)
	}
	return ""
}

func checkItem(row map[string]any) error {
	placement, _ := row["placement"].(string)
	if placement == "category" {
		title, _ := row["title"].(string)
		if len([]rune(title)) > 14 {
			return invalid("title", "Use at most 14 characters.")
		}
		if row["icon"] == nil {
			return invalid("icon", "Choose an icon.")
		}
		if row["link"] == nil {
			return invalid("link", "Choose what it opens.")
		}
	} else if s, _ := row["storage_path"].(string); s == "" {
		return invalid("storage_path", "Add an image.")
	}
	return checkSchedule(row)
}

func itemFiles(row map[string]any) []string {
	if s, ok := row["storage_path"].(string); ok && s != "" {
		return []string{s}
	}
	return nil
}

func (m *Module) getContent(w http.ResponseWriter, r *http.Request) {
	sections, err := m.rows(r.Context(), `SELECT to_jsonb(t.*) FROM content.app_content_sections t ORDER BY t.screen, t.sort_order`)
	if err != nil {
		fail(w, r, err)
		return
	}
	items, err := m.rows(r.Context(), `SELECT to_jsonb(t.*) FROM content.app_media_items t ORDER BY t.sort_order, t.created_at`)
	m.reply(w, r, map[string]any{"sections": sections, "items": items}, err)
}

func (m *Module) itemExtra(r *http.Request, vals map[string]any) error {
	placement := vals["placement"].(string)
	var exists bool
	if err := m.pool.QueryRowContext(r.Context(),
		`SELECT EXISTS (SELECT 1 FROM content.app_content_sections WHERE key = $1)`, placement).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return notFound("This section")
	}
	vals["image_url"] = m.itemImageURL(vals["storage_path"])
	vals["sort_order"] = m.nextOrder(r.Context(), "app_media_items", placement)
	vals["created_by"] = m.adminID(r)
	return nil
}

func (m *Module) updateSection(w http.ResponseWriter, r *http.Request) {
	body, err := readJSON(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	key, _ := body["key"].(string)
	if !sectionKey.MatchString(key) {
		fail(w, r, invalid("key", "Choose a section."))
		return
	}
	delete(body, "key")
	s := schema{
		order: []string{"title", "is_visible"},
		rules: map[string]rule{"title": reqText("Heading", 40), "is_visible": boolean},
	}
	vals, err := s.check(body, true)
	if err != nil {
		fail(w, r, err)
		return
	}
	sets := []string{}
	args := []any{key}
	for _, k := range s.order {
		if v, ok := vals[k]; ok {
			args = append(args, v)
			sets = append(sets, fmt.Sprintf("%s = $%d", k, len(args)))
		}
	}
	row, err := m.row(r.Context(), fmt.Sprintf(`UPDATE content.app_content_sections t SET %s WHERE t.key = $1
		RETURNING to_jsonb(t.*)`, strings.Join(sets, ", ")), args...)
	if errors.Is(err, sql.ErrNoRows) {
		err = notFound("This section")
	}
	if err == nil {
		m.audit(r, "update", "app_content_section", key, vals)
	}
	m.reply(w, r, row, err)
}

// ---- shared

func (m *Module) body(r *http.Request, t table, partial bool) (map[string]any, error) {
	body, err := readJSON(r)
	if err != nil {
		return nil, err
	}
	return t.schema.check(body, partial)
}

func (m *Module) reply(w http.ResponseWriter, r *http.Request, v any, err error) {
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (m *Module) url(path string) string {
	if path == "" {
		return ""
	}
	return m.publicBase + "/" + path
}
