// Package recommend ranks places and trips for each traveller (Phase 10).
//
// The model is item-to-item collaborative filtering, which suits a young
// catalogue with few travellers and few repeat visits:
//
//   - Signals. Saving to the wishlist, adding to the trip cart, requesting a
//     trip, completing it, and the rating given afterwards each count as a
//     weighted vote of a traveller for a place or trip (see Weights). The
//     rating is the traveller's review of the trip (it rates the buddy, so
//     it is a proxy for the place). A low rating counts against the item.
//     Old signals fade (half-life 180 days).
//   - Training (nightly, or POST /v1/admin/recommendations/retrain): for each
//     pair of items, the cosine similarity of their travellers, shrunk
//     towards zero when few travellers share them, keeping the 30 nearest
//     neighbours of each item; and each item's popularity.
//   - Ranking (per request, from the stored model and the traveller's live
//     history, so a new save counts at once): an item scores the sum of its
//     similarity to what the traveller liked, plus a little popularity to
//     break ties. Items already saved or visited are left out.
//   - Fallback: travellers with no history, a city with no model yet, or
//     too few results are filled from popularity, then from the editors'
//     trending order. The response says which.
//   - Evaluation: Evaluate hides each traveller's latest signal, trains on
//     the rest and checks whether the hidden item is in the top k (hit
//     rate, MRR), next to a popularity-only baseline. Training stores the
//     result with the model; `admin eval-recs` prints it.
//
// No personal data leaves the database: the model stores item pairs and
// counts only, never who did what.
package recommend
