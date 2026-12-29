package media

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Storage is the object store. *S3 implements it.
type Storage interface {
	PresignPut(ctx context.Context, key, contentType string, size int64, ttl time.Duration) (PresignedRequest, error)
	PresignGet(ctx context.Context, key string, ttl time.Duration) (PresignedRequest, error)
	Get(ctx context.Context, key string, maxBytes int64) ([]byte, string, error)
	Put(ctx context.Context, key string, body []byte, contentType, cacheControl string) error
	Delete(ctx context.Context, key string) error
}

// Purpose rules. Identity documents go to a separate private bucket that is
// never served publicly and is purged after review.
type purposeRule struct {
	maxBytes     int64
	contentTypes []string
	private      bool
}

var imageTypes = []string{"image/jpeg", "image/png", "image/webp"}

var purposes = map[string]purposeRule{
	"avatar":        {maxBytes: MaxImageBytes, contentTypes: imageTypes},
	"kyc_document":  {maxBytes: MaxImageBytes, contentTypes: imageTypes, private: true},
	"kyc_selfie":    {maxBytes: MaxImageBytes, contentTypes: imageTypes, private: true},
	"passport_page": {maxBytes: MaxImageBytes, contentTypes: imageTypes, private: true},
	"catalog_image": {maxBytes: MaxImageBytes, contentTypes: imageTypes},
}

func purposeNames() string {
	return "avatar, kyc_document, kyc_selfie, passport_page or catalog_image"
}

const (
	uploadTTL         = 15 * time.Minute
	maxUploadsPerHour = 30
)

// Error is a client-facing failure.
type Error struct {
	Status int
	Code   string
	Detail string
	Field  string
}

func (e *Error) Error() string { return e.Code + ": " + e.Detail }

// HTTPProblem implements httpx.ClientError.
func (e *Error) HTTPProblem() (int, string, string, string) {
	return e.Status, e.Code, e.Detail, e.Field
}

// Media owns uploads and URLs for stored objects.
type Media struct {
	pool    *sql.DB
	store   Storage // photos (avatars)
	private Storage // identity documents
	baseURL string  // public base for photos (CloudFront); empty = presigned GET
	now     func() time.Time
}

// New returns a Media. publicBaseURL is the CDN origin for processed photos,
// e.g. https://media.travelbuddy.app; leave it empty to serve presigned links.
func New(pool *sql.DB, store, private Storage, publicBaseURL string) *Media {
	return &Media{pool: pool, store: store, private: private, baseURL: strings.TrimRight(publicBaseURL, "/"), now: time.Now}
}

func (m *Media) storeFor(purpose string) Storage {
	if purposes[purpose].private {
		return m.private
	}
	return m.store
}

// Upload is a pending direct upload.
type Upload struct {
	ID      string
	Request PresignedRequest
}

// CreateUpload validates the declared file and returns a presigned PUT.
func (m *Media) CreateUpload(ctx context.Context, userID, purpose, contentType string, size int64) (Upload, error) {
	rule, ok := purposes[purpose]
	if !ok {
		return Upload{}, &Error{422, "validation-failed", "purpose must be " + purposeNames(), "purpose"}
	}
	contentType = strings.ToLower(strings.TrimSpace(contentType))
	if !slices.Contains(rule.contentTypes, contentType) {
		return Upload{}, &Error{422, "validation-failed", "contentType must be one of " + strings.Join(rule.contentTypes, ", "), "contentType"}
	}
	if size <= 0 || size > rule.maxBytes {
		return Upload{}, &Error{422, "validation-failed", fmt.Sprintf("sizeBytes must be between 1 and %d", rule.maxBytes), "sizeBytes"}
	}
	var recent int
	if err := m.pool.QueryRowContext(ctx,
		`SELECT count(*) FROM platform.uploads WHERE user_id = $1::uuid AND created_at > $2`,
		userID, m.now().Add(-time.Hour)).Scan(&recent); err != nil {
		return Upload{}, err
	}
	if recent >= maxUploadsPerHour {
		return Upload{}, &Error{429, "rate-limited", "too many uploads; try again later", ""}
	}

	var rnd [16]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return Upload{}, err
	}
	key := "uploads/" + userID + "/" + hex.EncodeToString(rnd[:])
	req, err := m.storeFor(purpose).PresignPut(ctx, key, contentType, size, uploadTTL)
	if err != nil {
		return Upload{}, err
	}
	var id string
	err = m.pool.QueryRowContext(ctx, `
		INSERT INTO platform.uploads (user_id, purpose, object_key, content_type, size_bytes, expires_at)
		VALUES ($1::uuid, $2, $3, $4, $5, $6) RETURNING id::text`,
		userID, purpose, key, contentType, size, req.ExpiresAt).Scan(&id)
	if err != nil {
		return Upload{}, err
	}
	return Upload{ID: id, Request: req}, nil
}

// ErrUploadNotFound means the upload does not exist, belongs to someone
// else, has the wrong purpose, was already used, or expired long ago.
var ErrUploadNotFound = &Error{404, "upload-not-found", "no usable upload with this ID; upload the file again", "uploadId"}

// Consume fetches an uploaded file once and deletes the raw object. The app
// must have finished its PUT first.
func (m *Media) Consume(ctx context.Context, userID, uploadID, purpose string) ([]byte, error) {
	var key string
	var size int64
	// Claim the upload atomically so two concurrent calls cannot both use it.
	err := m.pool.QueryRowContext(ctx, `
		UPDATE platform.uploads SET status = 'consumed', consumed_at = now()
		WHERE id = $1::uuid AND user_id = $2::uuid AND purpose = $3 AND status = 'pending'
		  AND expires_at > $4
		RETURNING object_key, size_bytes`,
		uploadID, userID, purpose, m.now().Add(-time.Hour)).Scan(&key, &size)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUploadNotFound
	}
	if err != nil {
		return nil, err
	}
	data, _, err := m.storeFor(purpose).Get(ctx, key, size)
	switch {
	case errors.Is(err, ErrNotFound):
		m.release(ctx, uploadID)
		return nil, &Error{409, "upload-incomplete", "the file has not been uploaded yet; finish the PUT first", "uploadId"}
	case errors.Is(err, ErrTooLarge):
		_ = m.storeFor(purpose).Delete(ctx, key)
		return nil, &Error{422, "validation-failed", "the uploaded file is larger than declared", "uploadId"}
	case err != nil:
		m.release(ctx, uploadID)
		return nil, err
	}
	_ = m.storeFor(purpose).Delete(ctx, key) // the raw upload is not kept
	return data, nil
}

// Claimed is a private upload taken over by another module (a KYC case).
type Claimed struct {
	Key         string
	ContentType string
	Size        int64
}

// Claim marks a private upload as used, checks the file arrived and is a
// readable image, and moves it to documents/. Unlike Consume it keeps the
// file: the claiming module now owns Claimed.Key and must delete it (see
// DeletePrivate).
func (m *Media) Claim(ctx context.Context, userID, uploadID, purpose string) (Claimed, error) {
	if !purposes[purpose].private {
		return Claimed{}, errors.New("Claim is only for private purposes")
	}
	var c Claimed
	err := m.pool.QueryRowContext(ctx, `
		UPDATE platform.uploads SET status = 'consumed', consumed_at = now()
		WHERE id = $1::uuid AND user_id = $2::uuid AND purpose = $3 AND status = 'pending'
		  AND expires_at > $4
		RETURNING object_key, content_type, size_bytes`,
		uploadID, userID, purpose, m.now().Add(-time.Hour)).Scan(&c.Key, &c.ContentType, &c.Size)
	if errors.Is(err, sql.ErrNoRows) {
		return Claimed{}, ErrUploadNotFound
	}
	if err != nil {
		return Claimed{}, err
	}
	data, _, err := m.private.Get(ctx, c.Key, c.Size)
	switch {
	case errors.Is(err, ErrNotFound):
		m.release(ctx, uploadID)
		return Claimed{}, &Error{409, "upload-incomplete", "the file has not been uploaded yet; finish the PUT first", "uploadId"}
	case errors.Is(err, ErrTooLarge):
		_ = m.private.Delete(ctx, c.Key)
		return Claimed{}, &Error{422, "validation-failed", "the uploaded file is larger than declared", "uploadId"}
	case err != nil:
		m.release(ctx, uploadID)
		return Claimed{}, err
	}
	if _, err := decode(data); err != nil {
		_ = m.private.Delete(ctx, c.Key)
		return Claimed{}, &Error{422, "invalid-image", "the file is not a readable photo (JPEG, PNG or WebP, at least 64 x 64)", "uploadId"}
	}
	// Move it out of uploads/, which the bucket expires after a day, into
	// documents/, which the owning module deletes (with a lifecycle backstop).
	kept := "documents/" + strings.TrimPrefix(c.Key, "uploads/")
	if err := m.private.Put(ctx, kept, data, c.ContentType, "private, no-store"); err != nil {
		m.release(ctx, uploadID)
		return Claimed{}, err
	}
	_ = m.private.Delete(ctx, c.Key)
	c.Key = kept
	return c, nil
}

// PrivateURL returns a short-lived link to a private object, for the KYC
// provider or a reviewer. Every call should be audited by the caller.
func (m *Media) PrivateURL(ctx context.Context, key string, ttl time.Duration) (string, error) {
	p, err := m.private.PresignGet(ctx, key, ttl)
	return p.URL, err
}

// DeletePrivate removes a private object.
func (m *Media) DeletePrivate(ctx context.Context, key string) error {
	return m.private.Delete(ctx, key)
}

// release returns an upload to pending after a transient failure.
func (m *Media) release(ctx context.Context, uploadID string) {
	_, _ = m.pool.ExecContext(ctx,
		`UPDATE platform.uploads SET status = 'pending', consumed_at = NULL WHERE id = $1::uuid`, uploadID)
}

// PutPublic stores a processed file that may be served publicly (behind the
// CDN). Keys are unique per version, so they can be cached forever.
func (m *Media) PutPublic(ctx context.Context, key string, body []byte, contentType string) error {
	return m.store.Put(ctx, key, body, contentType, "public, max-age=31536000, immutable")
}

// Delete removes an object, ignoring errors (orphans are harmless and can
// be swept later).
func (m *Media) Delete(ctx context.Context, key string) { _ = m.store.Delete(ctx, key) }

// URL returns where the app can fetch key.
func (m *Media) URL(ctx context.Context, key string) string {
	if key == "" {
		return ""
	}
	if m.baseURL != "" {
		return m.baseURL + "/" + key
	}
	p, err := m.store.PresignGet(ctx, key, 24*time.Hour)
	if err != nil {
		return ""
	}
	return p.URL
}

// NewKey returns a unique object key under prefix, e.g.
// "avatars/<user>/<random>".
func NewKey(prefix string) (string, error) {
	var rnd [12]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", err
	}
	return strings.TrimRight(prefix, "/") + "/" + hex.EncodeToString(rnd[:]), nil
}
