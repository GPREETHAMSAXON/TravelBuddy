package recommend

import (
	"fmt"
	"math/rand"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func TestWeight(t *testing.T) {
	cases := []struct {
		in   Interaction
		want float64
	}{
		{Interaction{Kind: SignalSaved, At: now}, 1},
		{Interaction{Kind: SignalCompleted, Rating: 5, At: now}, 7},
		{Interaction{Kind: SignalCompleted, Rating: 1, At: now}, -1},
		{Interaction{Kind: SignalCompleted, At: now}, 3},
		{Interaction{Kind: SignalSaved, At: now.Add(-HalfLife)}, 0.5},
	}
	for _, c := range cases {
		if got := weight(c.in, now); got < c.want-1e-9 || got > c.want+1e-9 {
			t.Errorf("%+v: weight %v, want %v", c.in, got, c.want)
		}
	}
}

func TestSimilarItemsComeFirst(t *testing.T) {
	var ins []Interaction
	add := func(u string, items ...string) {
		for _, it := range items {
			ins = append(ins, Interaction{User: u, Item: it, Kind: SignalSaved, At: now})
		}
	}
	// Beach lovers save beaches; temple lovers save temples. "p:famous"
	// is saved by everyone.
	for i := 0; i < 6; i++ {
		add(fmt.Sprint("b", i), "p:beach1", "p:beach2", "p:famous")
		add(fmt.Sprint("t", i), "p:temple1", "p:temple2", "p:famous")
	}
	add("t9", "p:temple3", "p:temple1")
	m := Train(ins, now)

	// A new traveller who saved one beach is shown the other beach first,
	// with the reason, ahead of the popular place and the temples.
	got := Rank(m, map[string]float64{"p:beach1": 1}, []string{"p:beach1", "p:beach2", "p:famous", "p:temple1", "p:temple2"}, map[string]bool{"p:beach1": true})
	if got[0].Item != "p:beach2" || got[0].Because != "p:beach1" {
		t.Fatalf("first = %+v, want beach2 because of beach1 (all: %+v)", got[0], got)
	}
	for _, s := range got {
		if s.Item == "p:beach1" {
			t.Fatal("an item the traveller already has was recommended")
		}
	}

	// No history: popularity order, no reason.
	cold := Rank(m, nil, []string{"p:temple3", "p:famous", "p:beach1"}, nil)
	if cold[0].Item != "p:famous" || cold[0].Because != "" {
		t.Fatalf("cold start first = %+v, want the popular place", cold[0])
	}
}

func TestDislikeIsNotSimilarity(t *testing.T) {
	ins := []Interaction{}
	for i := 0; i < 5; i++ {
		u := fmt.Sprint("u", i)
		ins = append(ins,
			Interaction{User: u, Item: "p:a", Kind: SignalCompleted, Rating: 5, At: now},
			Interaction{User: u, Item: "p:bad", Kind: SignalCompleted, Rating: 1, At: now})
	}
	m := Train(ins, now)
	for _, n := range m.Neighbours["p:a"] {
		if n.Item == "p:bad" {
			t.Fatal("a place everyone disliked became a neighbour")
		}
	}
	if m.Popularity["p:bad"] != 0 {
		t.Fatalf("disliked place has popularity %v", m.Popularity["p:bad"])
	}
}

// On data with real taste clusters the model must beat popularity offline.
func TestEvaluateBeatsPopularity(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	clusters := [][]string{}
	for c := 0; c < 6; c++ {
		var items []string
		for i := 0; i < 8; i++ {
			items = append(items, fmt.Sprintf("p:c%d-%d", c, i))
		}
		clusters = append(clusters, items)
	}
	var ins []Interaction
	for u := 0; u < 300; u++ {
		user := fmt.Sprint("u", u)
		c := clusters[u%len(clusters)]
		n := 3 + rng.Intn(4)
		for _, i := range rng.Perm(len(c))[:n] {
			ins = append(ins, Interaction{User: user, Item: c[i], Kind: SignalSaved, At: now.Add(-time.Duration(rng.Intn(1000)) * time.Hour)})
		}
		if rng.Intn(3) == 0 { // some noise outside the cluster
			ins = append(ins, Interaction{User: user, Item: clusters[rng.Intn(len(clusters))][0], Kind: SignalSaved, At: now.Add(-2000 * time.Hour)})
		}
	}
	ev := Evaluate(ins, 10, now)
	t.Logf("%+v", ev)
	if ev.Travellers < 250 {
		t.Fatalf("evaluated %d travellers", ev.Travellers)
	}
	if ev.Model.HitRate < 0.6 || ev.Model.HitRate < 2*ev.Popularity.HitRate {
		t.Fatalf("model hit rate %.2f vs popularity %.2f: the model should be far better", ev.Model.HitRate, ev.Popularity.HitRate)
	}
	if ev.Model.MRR <= ev.Popularity.MRR {
		t.Fatalf("model MRR %.3f not above popularity %.3f", ev.Model.MRR, ev.Popularity.MRR)
	}
}

func TestEvaluateNoData(t *testing.T) {
	ev := Evaluate(nil, 10, now)
	if ev.Travellers != 0 || ev.Model.HitRate != 0 {
		t.Fatalf("%+v", ev)
	}
}
