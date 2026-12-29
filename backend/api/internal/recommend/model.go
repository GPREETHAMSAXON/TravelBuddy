package recommend

import (
	"math"
	"sort"
	"time"
)

// Signal kinds and their weights.
const (
	SignalSaved     = "saved"
	SignalCart      = "cart"
	SignalRequested = "requested"
	SignalCompleted = "completed"
)

// Weights of each signal. A completed trip rated r adds RatingWeight*(r-3),
// so 5 stars adds 2, 1 star takes 4 away (with the completion: -1).
var Weights = map[string]float64{
	SignalSaved:     1,
	SignalCart:      1.5,
	SignalRequested: 2,
	SignalCompleted: 3,
}

// RatingWeight scales a rating's distance from 3 stars.
const RatingWeight = 2.0

// Tunables.
const (
	HalfLife   = 180 * 24 * time.Hour // a signal's weight halves in this time
	Neighbours = 30                   // kept per item
	Shrinkage  = 3.0                  // co-occurrences needed for half trust
	PopWeight  = 0.05                 // popularity's share of a score
)

// Interaction is one signal from a traveller about an item. Item keys are
// "p:<placeId>" or "e:<experienceId>".
type Interaction struct {
	User   string
	Item   string
	Kind   string
	Rating int // completed trips only; 0 when not rated
	At     time.Time
}

// Neighbour is a similar item.
type Neighbour struct {
	Item  string
	Score float64
}

// Model is what training produces.
type Model struct {
	Neighbours map[string][]Neighbour
	Popularity map[string]float64 // 0..1, the most popular item is 1
}

// weight of one interaction at time now.
func weight(in Interaction, now time.Time) float64 {
	w := Weights[in.Kind]
	if in.Kind == SignalCompleted && in.Rating > 0 {
		w += RatingWeight * float64(in.Rating-3)
	}
	if age := now.Sub(in.At); age > 0 {
		w *= math.Pow(0.5, float64(age)/float64(HalfLife))
	}
	return w
}

// Profiles sums each traveller's signals per item.
func Profiles(ins []Interaction, now time.Time) map[string]map[string]float64 {
	out := map[string]map[string]float64{}
	for _, in := range ins {
		u := out[in.User]
		if u == nil {
			u = map[string]float64{}
			out[in.User] = u
		}
		u[in.Item] += weight(in, now)
	}
	return out
}

// Train builds the model from all interactions.
func Train(ins []Interaction, now time.Time) Model {
	users := Profiles(ins, now)
	norm := map[string]float64{}
	dot := map[[2]string]float64{}
	co := map[[2]string]int{}
	pop := map[string]float64{}
	for _, items := range users {
		liked := make([]string, 0, len(items))
		for it, w := range items {
			if w <= 0 {
				continue // disliked or faded to nothing: not a vote for similarity
			}
			liked = append(liked, it)
			norm[it] += w * w
			pop[it] += w
		}
		sort.Strings(liked)
		for i := 0; i < len(liked); i++ {
			for j := i + 1; j < len(liked); j++ {
				k := [2]string{liked[i], liked[j]}
				dot[k] += items[liked[i]] * items[liked[j]]
				co[k]++
			}
		}
	}

	m := Model{Neighbours: map[string][]Neighbour{}, Popularity: map[string]float64{}}
	for k, d := range dot {
		n := float64(co[k])
		s := d / math.Sqrt(norm[k[0]]*norm[k[1]]) * n / (n + Shrinkage)
		m.Neighbours[k[0]] = append(m.Neighbours[k[0]], Neighbour{k[1], s})
		m.Neighbours[k[1]] = append(m.Neighbours[k[1]], Neighbour{k[0], s})
	}
	for it, list := range m.Neighbours {
		sort.Slice(list, func(a, b int) bool {
			if list[a].Score != list[b].Score {
				return list[a].Score > list[b].Score
			}
			return list[a].Item < list[b].Item
		})
		if len(list) > Neighbours {
			list = list[:Neighbours]
		}
		m.Neighbours[it] = list
	}
	maxPop := 0.0
	for _, p := range pop {
		maxPop = math.Max(maxPop, p)
	}
	for it, p := range pop {
		m.Popularity[it] = p / maxPop
	}
	return m
}

// Scored is a ranked item, with the liked item that most explains it.
type Scored struct {
	Item    string
	Score   float64
	Because string // empty when only popularity ranked it
}

// Rank scores candidates for a traveller with the given history. Items in
// exclude are left out. With no history the order is by popularity, then
// the candidates' own order.
func Rank(m Model, history map[string]float64, candidates []string, exclude map[string]bool) []Scored {
	type acc struct {
		sim, best float64
		because   string
	}
	sims := map[string]*acc{}
	for liked, w := range history {
		if w <= 0 {
			continue
		}
		for _, n := range m.Neighbours[liked] {
			a := sims[n.Item]
			if a == nil {
				a = &acc{}
				sims[n.Item] = a
			}
			c := w * n.Score
			a.sim += c
			if c > a.best || (c == a.best && liked < a.because) {
				a.best, a.because = c, liked
			}
		}
	}
	out := make([]Scored, 0, len(candidates))
	for _, c := range candidates {
		if exclude[c] {
			continue
		}
		s := Scored{Item: c, Score: PopWeight * m.Popularity[c]}
		if a := sims[c]; a != nil && a.sim > 0 {
			s.Score += a.sim
			s.Because = a.because
		}
		out = append(out, s)
	}
	// Ties (often: no signal at all) keep the candidates' order, which is
	// the editors' trending order.
	sort.SliceStable(out, func(a, b int) bool { return out[a].Score > out[b].Score })
	return out
}
