package panel

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"travelbuddy/api/internal/media"
	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Storage is the public content bucket.
type Storage interface {
	Put(ctx context.Context, key string, body []byte, contentType, cacheControl string) error
	Delete(ctx context.Context, key string) error
	PresignPut(ctx context.Context, key, contentType string, size int64, ttl time.Duration) (media.PresignedRequest, error)
	GetPrefix(ctx context.Context, key string, n int) ([]byte, error)
}

// Module serves /v1/panel/* (the admin panel) and /v1/content/* (what the
// app shows).
type Module struct {
	pool       *sql.DB
	verifier   *auth.Verifier
	store      Storage
	publicBase string // URL of the content bucket; objects are <publicBase>/<path>
	engage     Engager
	ops        Ops
	kyc        KYC
}

// NewModule returns the panel module. publicBase has no trailing slash.
func NewModule(pool *sql.DB, v *auth.Verifier, store Storage, publicBase string) *Module {
	return &Module{pool: pool, verifier: v, store: store, publicBase: strings.TrimRight(publicBase, "/")}
}

const (
	maxImageBytes = 5 << 20
	maxVideoBytes = 30 << 20
)

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	admin := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleAdmin)(h))
	}
	h := func(method, path string, f http.HandlerFunc) { rt.Handle(method, "/v1/panel"+path, admin(f)) }

	h(http.MethodGet, "/me", m.me)
	m.registerEngage(h)

	dest := crud{t: destinationsTable, decorate: m.withImages, files: imageFiles}
	hotel := crud{t: hotelsTable, decorate: m.withImages, files: imageFiles}
	reel := crud{t: reelsTable, decorate: m.withReelURLs, files: reelFiles, check: checkSchedule}
	item := crud{t: itemsTable, files: itemFiles, check: checkItem}
	tag := crud{t: tagsTable}

	h(http.MethodGet, "/destinations", m.listDestinations)
	h(http.MethodPost, "/destinations", m.create(dest, nil))
	h(http.MethodPost, "/destinations/images", m.uploadImage)
	h(http.MethodGet, "/destinations/{id}", m.get(dest))
	h(http.MethodPatch, "/destinations/{id}", m.patch(dest))
	h(http.MethodDelete, "/destinations/{id}", m.del(dest))

	h(http.MethodGet, "/place-tags", m.listTags)
	h(http.MethodPost, "/place-tags", m.createTag)
	h(http.MethodPost, "/place-tags/order", m.reorder("place_tags", "place_tag", false))
	h(http.MethodPatch, "/place-tags/{id}", m.patch(tag))
	h(http.MethodDelete, "/place-tags/{id}", m.del(tag))

	h(http.MethodGet, "/hotels", m.listHotels)
	h(http.MethodPost, "/hotels", m.create(hotel, nil))
	h(http.MethodPost, "/hotels/images", m.uploadImage)
	h(http.MethodGet, "/hotels/{id}", m.get(hotel))
	h(http.MethodPatch, "/hotels/{id}", m.patch(hotel))
	h(http.MethodDelete, "/hotels/{id}", m.del(hotel))

	h(http.MethodGet, "/reels", m.listReels)
	h(http.MethodPost, "/reels", m.create(reel, m.reelExtra))
	h(http.MethodPost, "/reels/order", m.reorder("reels", "reel", false))
	h(http.MethodPost, "/reels/images", m.uploadImage)
	h(http.MethodPost, "/reels/videos", m.startVideoUpload)
	h(http.MethodPatch, "/reels/{id}", m.patch(reel))
	h(http.MethodDelete, "/reels/{id}", m.del(reel))

	h(http.MethodGet, "/content", m.getContent)
	h(http.MethodPost, "/content", m.create(item, m.itemExtra))
	h(http.MethodPost, "/content/images", m.uploadImage)
	h(http.MethodPost, "/content/order", m.reorder("app_media_items", "app_content", true))
	h(http.MethodPatch, "/content/sections", m.updateSection)
	h(http.MethodPatch, "/content/{id}", m.patch(item, "placement"))
	h(http.MethodDelete, "/content/{id}", m.del(item))

	m.registerPeople(h)

	// What the app shows: public, the same for everyone.
	rt.HandleFunc(http.MethodGet, "/v1/content/{feed}", m.feed)
}

func (m *Module) adminID(r *http.Request) string { return auth.MustPrincipal(r.Context()).UserID }

func (m *Module) me(w http.ResponseWriter, r *http.Request) {
	id := m.adminID(r)
	var email sql.NullString
	err := m.pool.QueryRowContext(r.Context(), `SELECT email::text FROM identity.users WHERE id = $1`, id).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		err = errf(401, "unauthenticated", "Sign in to continue.")
	}
	var e any
	if email.Valid {
		e = email.String
	}
	m.reply(w, r, map[string]any{"id": id, "email": e}, err)
}

// audit records an admin action. The change is already saved, so a failed
// write is logged, not reported.
func (m *Module) audit(r *http.Request, action, entity, id string, details map[string]any) {
	meta, _ := json.Marshal(details)
	if details == nil {
		meta = []byte("{}")
	}
	ip := httpx.ClientIPFrom(r.Context())
	var ipArg any
	if ip != "" {
		ipArg = ip
	}
	_, err := m.pool.ExecContext(r.Context(), `
		INSERT INTO platform.audit_log (actor_user_id, actor_role, action, target_type, target_id, request_id, ip, metadata)
		VALUES ($1, 'admin', $2, $3, $4, $5, $6::inet, $7::jsonb)`,
		m.adminID(r), "panel."+action, entity, id, httpx.RequestIDFrom(r.Context()), ipArg, string(meta))
	if err != nil {
		logging.FromContext(r.Context()).Warn("panel audit write failed", "action", action, "entity", entity, "id", id, "error", err)
	}
}

// newName returns a random object name (32 hex characters).
func newName(ext string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b) + "." + ext
}

// ---- uploads

// sniffImage identifies an image by its first bytes, not by what the
// browser claims.
func sniffImage(b []byte) (ext, contentType string, ok bool) {
	switch {
	case bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}):
		return "jpg", "image/jpeg", true
	case bytes.HasPrefix(b, []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}):
		return "png", "image/png", true
	case len(b) >= 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "webp", "image/webp", true
	}
	return "", "", false
}

// uploadImage takes one image (multipart field "file", up to 5 MB) and
// returns {path, url}.
func (m *Module) uploadImage(w http.ResponseWriter, r *http.Request) {
	tooLarge := errf(413, "too_large", "Images can be up to 5 MB.")
	r.Body = http.MaxBytesReader(w, r.Body, maxImageBytes+64<<10)
	file, header, err := r.FormFile("file")
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			fail(w, r, tooLarge)
			return
		}
		fail(w, r, errf(400, "no_file", "Choose an image to upload."))
		return
	}
	defer file.Close()
	if header.Size > maxImageBytes {
		fail(w, r, tooLarge)
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, maxImageBytes+1))
	if err != nil || len(data) > maxImageBytes {
		fail(w, r, tooLarge)
		return
	}
	ext, ct, ok := sniffImage(data)
	if !ok {
		fail(w, r, errf(422, "invalid", "Use a JPG, PNG or WebP image."))
		return
	}
	path := newName(ext)
	if err := m.store.Put(r.Context(), path, data, ct, "public, max-age=31536000, immutable"); err != nil {
		fail(w, r, errf(502, "storage_error", "The image could not be uploaded. Try again."))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": path, "url": m.url(path)})
}

// startVideoUpload returns a one-time link the browser PUTs one MP4 to:
// {path, url, method, headers}. Body: {"size": bytes}.
func (m *Module) startVideoUpload(w http.ResponseWriter, r *http.Request) {
	body, err := readJSON(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	size, ok := number(body["size"])
	if !ok || size <= 0 {
		fail(w, r, invalid("size", "Choose a video to upload."))
		return
	}
	if size > maxVideoBytes {
		fail(w, r, errf(413, "too_large", "Videos can be up to 30 MB."))
		return
	}
	path := newName("mp4")
	link, err := m.store.PresignPut(r.Context(), path, "video/mp4", int64(size), 30*time.Minute)
	if err != nil {
		fail(w, r, errf(502, "storage_error", "The upload could not be started. Try again."))
		return
	}
	headers := map[string]string{}
	for k, v := range link.Headers {
		if !strings.EqualFold(k, "Content-Length") { // browsers set it themselves
			headers[k] = v
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": path, "url": link.URL, "method": link.Method, "headers": headers})
}

// checkVideo makes sure an MP4 really arrived before a reel uses it.
func (m *Module) checkVideo(ctx context.Context, path string) error {
	start, err := m.store.GetPrefix(ctx, path, 12)
	if err != nil || len(start) < 8 {
		return invalid("video_path", "The video did not upload. Try again.")
	}
	if string(start[4:8]) != "ftyp" {
		_ = m.store.Delete(ctx, path)
		return invalid("video_path", "Use an MP4 video.")
	}
	return nil
}

// ---- the app's feeds

// feed serves GET /v1/content/{home|map|reels}: {"base": URL of stored
// files, "tables": [[rows], ...]}, the rows the app used to read from
// Supabase, live ones only (switched on and inside their dates).
func (m *Module) feed(w http.ResponseWriter, r *http.Request) {
	live := `t.is_active AND (t.starts_at IS NULL OR t.starts_at <= now()) AND (t.ends_at IS NULL OR t.ends_at > now())`
	var queries []string
	switch r.PathValue("feed") {
	case "home":
		queries = []string{`SELECT jsonb_build_object('key', s.key, 'title', s.title, 'is_visible', s.is_visible,
			'items', coalesce((SELECT jsonb_agg(jsonb_build_object(
				'title', t.title, 'subtitle', t.subtitle, 'badge_text', t.badge_text, 'caption', t.caption,
				'slogan', t.slogan, 'distance_label', t.distance_label, 'rating_label', t.rating_label,
				'duration_label', t.duration_label, 'adult_price', t.adult_price, 'child_price', t.child_price,
				'tags', t.tags, 'image_url', t.image_url, 'ends_at', t.ends_at, 'icon', t.icon,
				'color', t.color, 'link', t.link) ORDER BY t.sort_order, t.created_at)
				FROM content.app_media_items t WHERE t.placement = s.key AND ` + live + `), '[]'::jsonb))
			FROM content.app_content_sections s WHERE s.screen = 'home' ORDER BY s.sort_order`}
	case "map":
		queries = []string{
			`SELECT jsonb_build_object('id', t.id, 'name', t.name) FROM content.place_tags t
				WHERE t.is_active ORDER BY t.sort_order`,
			`SELECT jsonb_build_object('id', t.id, 'name', t.name, 'description', t.description, 'city', t.city,
				'latitude', t.latitude, 'longitude', t.longitude, 'category', t.category, 'subtitle', t.subtitle,
				'rating_label', t.rating_label, 'duration_label', t.duration_label,
				'distance_label', t.distance_label, 'adult_price', t.adult_price, 'child_price', t.child_price,
				'best_season', t.best_season, 'image_paths', t.image_paths)
				FROM content.destinations t WHERE t.is_active ORDER BY t.is_featured DESC, t.created_at`,
			`SELECT jsonb_build_object('id', t.id, 'name', t.name, 'address', t.address, 'city', t.city,
				'latitude', t.latitude, 'longitude', t.longitude, 'description', t.description, 'phone', t.phone,
				'website', t.website, 'price_per_night', t.price_per_night, 'rating_label', t.rating_label,
				'amenities', t.amenities, 'image_paths', t.image_paths)
				FROM content.hotels t WHERE t.is_active ORDER BY t.created_at`,
		}
	case "reels":
		queries = []string{`SELECT jsonb_build_object('title', t.title, 'location', t.location,
				'description', t.description, 'image_path', t.image_path, 'video_path', t.video_path,
				'tags', t.tags, 'facts', t.facts, 'highlights', t.highlights, 'tips', t.tips, 'ends_at', t.ends_at)
				FROM content.reels t WHERE ` + live + ` ORDER BY t.sort_order, t.created_at`}
	default:
		httpx.Error(w, r, http.StatusNotFound, httpx.CodeNotFound, "no such content feed")
		return
	}
	tables := make([][]map[string]any, len(queries))
	for i, q := range queries {
		rows, err := m.rows(r.Context(), q)
		if err != nil {
			httpx.Fail(w, r, err, func(string, ...any) {})
			return
		}
		tables[i] = rows
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"base": m.publicBase + "/", "tables": tables})
}
