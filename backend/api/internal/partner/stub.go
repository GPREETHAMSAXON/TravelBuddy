package partner

import (
	"context"
	"fmt"
	"hash/fnv"
	"math"
	"net/url"
	"time"

	"travelbuddy/api/internal/catalog"
)

// Stub returns sample offers, marked Sample, with links to example.com.
// Local and staging only: config refuses it in production.
type Stub struct{}

// Name implements the provider interfaces.
func (Stub) Name() string { return "stub" }

func seed(parts ...string) uint32 {
	h := fnv.New32a()
	for _, p := range parts {
		_, _ = h.Write([]byte(p))
	}
	return h.Sum32()
}

func nights(in, out time.Time) int {
	return max(1, int(math.Round(out.Sub(in).Hours()/24)))
}

func inr(paise int64) catalog.Money { return catalog.Money{AmountMinor: paise, Currency: "INR"} }

func sampleLink(kind, ref string) string {
	return "https://example.com/sample/" + kind + "?ref=" + url.QueryEscape(ref)
}

// SearchHotels implements HotelProvider.
func (Stub) SearchHotels(_ context.Context, q HotelQuery) ([]HotelOffer, error) {
	n := nights(q.CheckIn, q.CheckOut)
	tiers := []struct {
		name  string
		stars int
		price int64
	}{
		{"Sample Budget Stay", 2, 1_400_00}, {"Sample Seaview Hotel", 3, 3_200_00},
		{"Sample Business Hotel", 4, 5_600_00}, {"Sample Beach Resort", 5, 11_500_00},
	}
	out := make([]HotelOffer, 0, len(tiers))
	for i, t := range tiers {
		s := seed(q.City.Slug, t.name, q.CheckIn.Format(time.DateOnly))
		price := t.price + int64(s%40)*1000 // a little variety by date
		price *= int64(max(1, q.Rooms))
		rating := 3.6 + float64(s%14)/10
		ref := fmt.Sprintf("%s-%d", q.City.Slug, i)
		loc := catalog.LatLng{Lat: q.City.Center.Lat + float64(int(s%200)-100)/10000, Lng: q.City.Center.Lng + float64(int(s/7%200)-100)/10000}
		out = append(out, HotelOffer{
			Provider: "stub", Ref: ref, Name: t.name + " (test data)", Stars: t.stars, GuestRating: &rating,
			Address: q.City.Name + ", " + q.City.State, Location: &loc,
			PricePerNight: inr(price), TotalPrice: inr(price * int64(n)), TaxesIncluded: true,
			FreeCancel: i%2 == 0, Sample: true, Link: sampleLink("hotel", ref),
		})
	}
	return out, nil
}

// SearchRentals implements RentalProvider.
func (Stub) SearchRentals(_ context.Context, q RentalQuery) ([]RentalOffer, error) {
	days := int64(nights(q.PickupAt, q.DropoffAt))
	cars := []struct {
		vehicle, class, trans, fuel string
		seats                       int
		perDay                      int64
	}{
		{"Sample hatchback (test data)", "hatchback", "manual", "petrol", 4, 1_600_00},
		{"Sample sedan (test data)", "sedan", "manual", "cng", 4, 2_200_00},
		{"Sample SUV (test data)", "suv", "automatic", "diesel", 6, 3_400_00},
		{"Sample tempo traveller (test data)", "tempo_traveller", "manual", "diesel", 12, 5_500_00},
	}
	out := make([]RentalOffer, 0, len(cars))
	for i, c := range cars {
		if !q.WithDriver && c.class == "tempo_traveller" {
			continue // only rented with a driver
		}
		perDay := c.perDay
		if q.WithDriver {
			perDay += 900_00 // driver's day charge
		}
		km := 250 * int(days)
		extra := inr(12_00 + int64(i)*4_00)
		dep := inr(5_000_00)
		ref := fmt.Sprintf("%s-%s-%d", q.City.Slug, c.class, i)
		o := RentalOffer{Provider: "stub", Ref: ref, Vehicle: c.vehicle, Class: c.class, Seats: c.seats,
			Transmission: c.trans, Fuel: c.fuel, WithDriver: q.WithDriver, Price: inr(perDay * days),
			IncludedKm: &km, ExtraKm: &extra, Sample: true, Link: sampleLink("rental", ref)}
		if !q.WithDriver {
			o.Deposit = &dep
		}
		out = append(out, o)
	}
	return out, nil
}
