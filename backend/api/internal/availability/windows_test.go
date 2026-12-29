package availability

import (
	"slices"
	"testing"
)

func TestWindowsFor(t *testing.T) {
	weekly := []span{{540, 720}, {840, 1020}} // 09:00-12:00, 14:00-17:00
	cases := map[string]struct {
		extra, blocked []span
		dayOff         bool
		want           []Window
	}{
		"weekly only":        {want: []Window{{540, 720}, {840, 1020}}},
		"day off":            {dayOff: true},
		"extra joins a gap":  {extra: []span{{720, 840}}, want: []Window{{540, 1020}}},
		"extra evening":      {extra: []span{{1140, 1260}}, want: []Window{{540, 720}, {840, 1020}, {1140, 1260}}},
		"block middle":       {blocked: []span{{600, 660}}, want: []Window{{540, 600}, {660, 720}, {840, 1020}}},
		"block whole slot":   {blocked: []span{{500, 730}}, want: []Window{{840, 1020}}},
		"block across slots": {blocked: []span{{700, 900}}, want: []Window{{540, 700}, {900, 1020}}},
		"extra then blocked": {extra: []span{{1140, 1260}}, blocked: []span{{1140, 1200}}, want: []Window{{540, 720}, {840, 1020}, {1200, 1260}}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := windowsFor(weekly, c.extra, c.blocked, c.dayOff)
			if len(got) == 0 && len(c.want) == 0 {
				return
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
	if w := (Window{540, 720}); !w.Fits(600, 120) || w.Fits(660, 120) || !w.Fits(-1, 180) || w.Fits(-1, 181) {
		t.Fatal("Fits is wrong")
	}
}
