package recommend

import (
	"sort"
	"time"
)

// Metrics of one ranking method.
type Metrics struct {
	HitRate  float64 `json:"hitRate"`  // share of travellers whose hidden item was in the top k
	MRR      float64 `json:"mrr"`      // mean reciprocal rank of the hidden item (0 when outside the top k)
	Coverage float64 `json:"coverage"` // share of items that appeared in some top k
}

// Evaluation compares the model with a popularity-only baseline.
type Evaluation struct {
	K          int     `json:"k"`
	Travellers int     `json:"travellers"` // evaluated (they had two or more items)
	Items      int     `json:"items"`
	Model      Metrics `json:"model"`
	Popularity Metrics `json:"popularity"`
}

// Evaluate hides each traveller's most recent positive item (leave-last-out),
// trains on everything else and ranks all items for them. Travellers with
// fewer than two liked items are skipped: there is nothing to learn from.
func Evaluate(ins []Interaction, k int, now time.Time) Evaluation {
	type last struct {
		item string
		at   time.Time
	}
	liked := map[string]map[string]bool{}
	latest := map[string]last{}
	all := map[string]bool{}
	for _, in := range ins {
		all[in.Item] = true
		if weight(in, now) <= 0 {
			continue
		}
		if liked[in.User] == nil {
			liked[in.User] = map[string]bool{}
		}
		liked[in.User][in.Item] = true
		if l, ok := latest[in.User]; !ok || in.At.After(l.at) || (in.At.Equal(l.at) && in.Item > l.item) {
			latest[in.User] = last{in.Item, in.At}
		}
	}
	held := map[string]string{}
	for u, l := range latest {
		if len(liked[u]) >= 2 {
			held[u] = l.item
		}
	}
	train := make([]Interaction, 0, len(ins))
	for _, in := range ins {
		if h, ok := held[in.User]; ok && in.Item == h {
			continue
		}
		train = append(train, in)
	}
	m := Train(train, now)
	profiles := Profiles(train, now)
	items := make([]string, 0, len(all))
	for it := range all {
		items = append(items, it)
	}
	sort.Strings(items)
	empty := Model{Popularity: m.Popularity}

	ev := Evaluation{K: k, Travellers: len(held), Items: len(items)}
	if len(held) == 0 {
		return ev
	}
	score := func(model Model) Metrics {
		var hits, rr float64
		shown := map[string]bool{}
		for u, h := range held {
			exclude := map[string]bool{}
			for it := range profiles[u] {
				exclude[it] = true
			}
			ranked := Rank(model, profiles[u], items, exclude)
			for i := 0; i < len(ranked) && i < k; i++ {
				shown[ranked[i].Item] = true
				if ranked[i].Item == h {
					hits++
					rr += 1 / float64(i+1)
				}
			}
		}
		n := float64(len(held))
		return Metrics{HitRate: hits / n, MRR: rr / n, Coverage: float64(len(shown)) / float64(len(items))}
	}
	ev.Model = score(m)
	ev.Popularity = score(empty)
	return ev
}
