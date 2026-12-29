package partner

import (
	"context"
	"time"

	"travelbuddy/api/internal/assistant"
	"travelbuddy/api/internal/catalog"
)

// FareEstimator is the assistant's fare table.
type FareEstimator interface {
	Fares(ctx context.Context, cityID string, from, to catalog.LatLng, at time.Time) (assistant.FareResult, error)
}

// Fares turns our typical-fare table into ride options, marked estimates.
type Fares struct{ Table FareEstimator }

// Name implements TransportProvider.
func (Fares) Name() string { return "fares" }

// Rides implements TransportProvider.
func (f Fares) Rides(ctx context.Context, q TransportQuery) ([]RideOption, error) {
	res, err := f.Table.Fares(ctx, q.City.ID, q.From, q.To, q.At)
	if err != nil {
		return nil, err
	}
	out := make([]RideOption, 0, len(res.Options))
	for _, o := range res.Options {
		out = append(out, RideOption{Provider: "fares", Mode: o.Vehicle, Label: o.Label, Seats: o.Seats,
			Low: o.Low, High: o.High, Estimate: true})
	}
	return out, nil
}
