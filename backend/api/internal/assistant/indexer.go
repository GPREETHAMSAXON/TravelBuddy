package assistant

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"

	"travelbuddy/api/internal/catalog"
	"travelbuddy/api/internal/matching"
	"travelbuddy/api/internal/platform/db"
)

// Indexer keeps assistant.embeddings in step with the catalog and with
// verified buddies' bios. Only changed documents are re-embedded.
type Indexer struct {
	pool     *sql.DB
	catalog  *catalog.Service
	matching *matching.Service
	ai       *AIClient
}

// NewIndexer returns the indexer.
func NewIndexer(pool *sql.DB, c *catalog.Service, m *matching.Service, ai *AIClient) *Indexer {
	return &Indexer{pool: pool, catalog: c, matching: m, ai: ai}
}

type doc struct {
	kind, id, cityID, title, content string
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// IndexStats says what an index run did.
type IndexStats struct {
	Documents, Embedded, Removed int
	Model                        string
}

// Run indexes every active city.
func (ix *Indexer) Run(ctx context.Context) (IndexStats, error) {
	var st IndexStats
	probe, err := ix.ai.Embed(ctx, []string{})
	if err != nil {
		return st, err
	}
	st.Model = probe.Model
	cities, err := ix.catalog.Cities(ctx)
	if err != nil {
		return st, err
	}
	for _, c := range cities {
		docs, err := ix.collect(ctx, c)
		if err != nil {
			return st, err
		}
		st.Documents += len(docs)
		n, removed, err := ix.sync(ctx, c.ID, st.Model, docs)
		st.Embedded += n
		st.Removed += removed
		if err != nil {
			return st, err
		}
	}
	return st, nil
}

func (ix *Indexer) collect(ctx context.Context, c catalog.City) ([]doc, error) {
	var docs []doc
	cursor := ""
	for {
		page, pi, err := ix.catalog.ListPlaces(ctx, catalog.PlaceQuery{CitySlug: c.Slug, Limit: 50, Cursor: cursor})
		if err != nil {
			return nil, err
		}
		ids := make([]string, len(page))
		for i, p := range page {
			ids[i] = p.ID
		}
		full, err := ix.catalog.PlacesByID(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, p := range page {
			if f, ok := full[p.ID]; ok {
				p = f
			}
			var b strings.Builder
			fmt.Fprintf(&b, "%s (%s, %s). %s. %s.", p.Name, p.Category.Name, c.Name, p.Tagline, p.ShortDescription)
			if p.Description != nil {
				fmt.Fprintf(&b, " %s", *p.Description)
			}
			// No prices here: they change, and answers take them from the
			// tools, never from retrieved text.
			if p.Address != "" {
				fmt.Fprintf(&b, " Address: %s.", p.Address)
			}
			docs = append(docs, doc{"place", p.ID, c.ID, p.Name, b.String()})
		}
		if pi.NextCursor == nil || *pi.NextCursor == "" {
			break
		}
		cursor = *pi.NextCursor
	}
	exps, err := ix.catalog.ListExperiences(ctx, c.Slug, false)
	if err != nil {
		return nil, err
	}
	for _, e := range exps {
		if full, err := ix.catalog.Experience(ctx, e.ID, false); err == nil {
			e = full
		}
		var stops []string
		for _, s := range e.Stops {
			stops = append(stops, s.Name)
		}
		content := fmt.Sprintf("%s: %d-day experience in %s. %s Tags: %s. Stops: %s.",
			e.Title, e.DurationDays, c.Name, e.Summary, strings.Join(e.Tags, ", "), strings.Join(stops, ", "))
		if e.Description != nil {
			content += " " + *e.Description
		}
		docs = append(docs, doc{"experience", e.ID, c.ID, e.Title, content})
	}
	// Verified buddies (the only ones search shows) with a bio.
	bcursor := ""
	for {
		list, pi, err := ix.matching.Find(ctx, "", matching.Query{CitySlug: c.Slug, Limit: 50, Cursor: bcursor})
		if err != nil {
			return nil, err
		}
		for _, b := range list {
			if strings.TrimSpace(b.About) == "" {
				continue
			}
			content := fmt.Sprintf("%s, a verified local buddy in %s. Speaks %s. Interests: %s. Knows: %s. About: %s",
				b.DisplayName, c.Name, strings.Join(b.Languages, ", "), strings.Join(b.Interests, ", "), strings.Join(b.Areas, ", "), b.About)
			docs = append(docs, doc{"buddy", b.ID, c.ID, b.DisplayName, content})
		}
		if pi.NextCursor == nil || *pi.NextCursor == "" {
			break
		}
		bcursor = *pi.NextCursor
	}
	return docs, nil
}

func (ix *Indexer) sync(ctx context.Context, cityID, model string, docs []doc) (int, int, error) {
	have := map[string]string{} // kind/id -> hash for this model
	rows, err := ix.pool.QueryContext(ctx, `
		SELECT source_type || '/' || source_id::text, content_hash, model FROM assistant.embeddings WHERE city_id = $1::uuid`, cityID)
	if err != nil {
		return 0, 0, err
	}
	for rows.Next() {
		var k, h, m string
		if err := rows.Scan(&k, &h, &m); err != nil {
			rows.Close()
			return 0, 0, err
		}
		if m == model {
			have[k] = h
		}
	}
	rows.Close()
	var todo []doc
	keep := map[string]bool{}
	for _, d := range docs {
		k := d.kind + "/" + d.id
		keep[k] = true
		if have[k] != hash(d.content) {
			todo = append(todo, d)
		}
	}
	embedded := 0
	for i := 0; i < len(todo); i += 32 {
		batch := todo[i:min(i+32, len(todo))]
		texts := make([]string, len(batch))
		for j, d := range batch {
			texts[j] = d.content
		}
		emb, err := ix.ai.Embed(ctx, texts)
		if err != nil {
			return embedded, 0, err
		}
		err = db.InTx(ctx, ix.pool, func(tx *sql.Tx) error {
			for j, d := range batch {
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO assistant.embeddings (source_type, source_id, city_id, title, content, content_hash, model, embedding, updated_at)
					VALUES ($1, $2::uuid, $3::uuid, $4, $5, $6, $7, $8::vector, now())
					ON CONFLICT (source_type, source_id) DO UPDATE SET city_id = EXCLUDED.city_id, title = EXCLUDED.title,
					    content = EXCLUDED.content, content_hash = EXCLUDED.content_hash, model = EXCLUDED.model,
					    embedding = EXCLUDED.embedding, updated_at = now()`,
					d.kind, d.id, d.cityID, d.title, d.content, hash(d.content), emb.Model, vectorLiteral(emb.Vectors[j])); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return embedded, 0, err
		}
		embedded += len(batch)
	}
	// Remove what is gone (unpublished places, buddies no longer verified).
	removed := 0
	rows, err = ix.pool.QueryContext(ctx, `SELECT source_type, source_id::text FROM assistant.embeddings WHERE city_id = $1::uuid`, cityID)
	if err != nil {
		return embedded, 0, err
	}
	var gone [][2]string
	for rows.Next() {
		var k, id string
		if err := rows.Scan(&k, &id); err != nil {
			rows.Close()
			return embedded, 0, err
		}
		if !keep[k+"/"+id] {
			gone = append(gone, [2]string{k, id})
		}
	}
	rows.Close()
	for _, g := range gone {
		if _, err := ix.pool.ExecContext(ctx, `DELETE FROM assistant.embeddings WHERE source_type = $1 AND source_id = $2::uuid`, g[0], g[1]); err != nil {
			return embedded, removed, err
		}
		removed++
	}
	return embedded, removed, nil
}
