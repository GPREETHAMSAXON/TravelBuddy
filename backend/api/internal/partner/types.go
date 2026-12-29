package partner

import (
	"context"
	"time"

	"travelbuddy/api/internal/catalog"
)

// Verticals.
const (
	Hotels    = "hotels"
	Transport = "transport"
	Rentals   = "rentals"
)

// HotelQuery asks for stays in a city.
type HotelQuery struct {
	City     catalog.City
	CheckIn  time.Time // date, in the city's time zone
	CheckOut time.Time
	Guests   int
	Rooms    int
}

// HotelOffer is one stay.
type HotelOffer struct {
	Provider      string          `json:"provider"`
	Ref           string          `json:"-"` // the partner's ID for the offer
	Name          string          `json:"name"`
	Stars         int             `json:"stars"`       // 0 when unrated
	GuestRating   *float64        `json:"guestRating"` // out of 5, when the partner has one
	Address       string          `json:"address"`
	Location      *catalog.LatLng `json:"location"`
	ImageURL      string          `json:"imageUrl"`
	PricePerNight catalog.Money   `json:"pricePerNight"`
	TotalPrice    catalog.Money   `json:"totalPrice"` // all nights, taxes included when the partner says so
	TaxesIncluded bool            `json:"taxesIncluded"`
	FreeCancel    bool            `json:"freeCancellation"`
	Sample        bool            `json:"sample"`  // test data: never bookable
	Link          string          `json:"-"`       // the partner's booking page
	BookURL       string          `json:"bookUrl"` // our signed redirect to Link
}

// TransportQuery asks for rides between two points.
type TransportQuery struct {
	City catalog.City
	From catalog.LatLng
	To   catalog.LatLng
	At   time.Time
}

// RideOption is one way to make the trip.
type RideOption struct {
	Provider   string        `json:"provider"`
	Mode       string        `json:"mode"` // bike_taxi, auto, mini_cab, sedan, suv, bus
	Label      string        `json:"label"`
	Seats      int           `json:"seats"`
	Low        catalog.Money `json:"low"`
	High       catalog.Money `json:"high"`
	Estimate   bool          `json:"estimate"`   // a typical fare, not a quote
	ETAMinutes *int          `json:"etaMinutes"` // pickup time, when the partner gives one
	Link       string        `json:"-"`
	BookURL    string        `json:"bookUrl"` // empty for estimates: there is nothing to book
}

// RentalQuery asks for cars in a city.
type RentalQuery struct {
	City       catalog.City
	PickupAt   time.Time
	DropoffAt  time.Time
	WithDriver bool
}

// RentalOffer is one car.
type RentalOffer struct {
	Provider     string         `json:"provider"`
	Ref          string         `json:"-"`
	Vehicle      string         `json:"vehicle"` // e.g. "Maruti Dzire or similar"
	Class        string         `json:"class"`   // hatchback, sedan, suv, mpv, tempo_traveller
	Seats        int            `json:"seats"`
	Transmission string         `json:"transmission"` // manual, automatic
	Fuel         string         `json:"fuel"`         // petrol, diesel, cng, electric
	WithDriver   bool           `json:"withDriver"`
	Price        catalog.Money  `json:"price"` // for the whole period
	IncludedKm   *int           `json:"includedKm"`
	ExtraKm      *catalog.Money `json:"extraKmPrice"`
	Deposit      *catalog.Money `json:"deposit"`
	Sample       bool           `json:"sample"`
	Link         string         `json:"-"`
	BookURL      string         `json:"bookUrl"`
}

// HotelProvider is a partner selling stays.
type HotelProvider interface {
	Name() string
	SearchHotels(ctx context.Context, q HotelQuery) ([]HotelOffer, error)
}

// TransportProvider is a partner (or our fare table) offering rides.
type TransportProvider interface {
	Name() string
	Rides(ctx context.Context, q TransportQuery) ([]RideOption, error)
}

// RentalProvider is a partner renting cars.
type RentalProvider interface {
	Name() string
	SearchRentals(ctx context.Context, q RentalQuery) ([]RentalOffer, error)
}
