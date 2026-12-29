// Package partner shows hotels, transport and car rentals from partner
// companies (Phase 10): the Hotels, Transport and Car Rentals tiles on the
// traveller home screen.
//
// TravelBuddy does not sell these itself. Each vertical has a provider
// interface (HotelProvider, TransportProvider, RentalProvider); an adapter
// per partner turns the partner's API into offers. The service asks every
// configured provider at once, each with a deadline, and returns what came
// back, naming providers that failed, so one slow partner never blanks the
// screen. Results are cached briefly per query.
//
// Booking happens on the partner's site or app. Offers carry a bookUrl on
// our API (/v1/partners/go/{token}); the token is the partner's link signed
// with PARTNER_LINK_SECRET, so the redirect can't be pointed anywhere else.
// Following it logs a click (provider, vertical, time, and the user when
// signed in) for commission reconciliation, then redirects.
//
// Adapters:
//
//   - "fares" (transport): our own typical-fare table (assistant.fare_rates),
//     the same numbers the assistant quotes. Estimates, labelled as such.
//   - "stub" (hotels, rentals; local and staging only): clearly marked
//     sample offers, so the app can be built before contracts are signed.
//     Production refuses it: sample offers must never reach real travellers.
//
// Adding a partner: implement the interface in a new file, register its
// name in Providers, add its keys to config and Secrets Manager, and list
// it in PARTNER_HOTEL_PROVIDERS / PARTNER_RENTAL_PROVIDERS /
// PARTNER_TRANSPORT_PROVIDERS. See README.md in this folder.
package partner
