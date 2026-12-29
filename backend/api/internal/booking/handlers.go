package booking

import (
	"net/http"
	"strconv"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Module serves bookings, the wishlist and the trip cart.
type Module struct {
	trips    *Trips
	engine   *Engine
	views    *Views
	verifier *auth.Verifier
	// Kick, when set, wakes the notification dispatcher after a change so
	// the other side hears at once.
	Kick func()
}

// NewModule returns the booking HTTP module.
func NewModule(t *Trips, e *Engine, views *Views, v *auth.Verifier) *Module {
	return &Module{trips: t, engine: e, views: views, verifier: v}
}

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	traveller := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleTraveller)(h))
	}
	rt.Handle(http.MethodGet, "/v1/wishlist", traveller(m.wishlist))
	rt.Handle(http.MethodPut, "/v1/wishlist/places/{id}", traveller(m.save("place")))
	rt.Handle(http.MethodDelete, "/v1/wishlist/places/{id}", traveller(m.unsave("place")))
	rt.Handle(http.MethodPut, "/v1/wishlist/experiences/{id}", traveller(m.save("experience")))
	rt.Handle(http.MethodDelete, "/v1/wishlist/experiences/{id}", traveller(m.unsave("experience")))

	rt.Handle(http.MethodGet, "/v1/travellers/me/cart", traveller(m.cart))
	rt.Handle(http.MethodDelete, "/v1/travellers/me/cart", traveller(m.clearCart))
	rt.Handle(http.MethodPost, "/v1/travellers/me/cart/items", traveller(m.addItem))
	rt.Handle(http.MethodDelete, "/v1/travellers/me/cart/items/{itemId}", traveller(m.removeItem))

	user := func(h http.HandlerFunc) http.Handler { return auth.RequireAuth(m.verifier)(h) }
	buddy := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleBuddy)(h))
	}
	admin := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleAdmin)(h))
	}
	rt.Handle(http.MethodPost, "/v1/bookings/quote", user(m.quote))
	rt.Handle(http.MethodPost, "/v1/bookings", traveller(m.request))
	rt.Handle(http.MethodGet, "/v1/bookings/{id}", user(m.get))
	rt.Handle(http.MethodPatch, "/v1/bookings/{id}", buddy(m.patch))
	rt.Handle(http.MethodPost, "/v1/bookings/{id}/accept", buddy(m.accept))
	rt.Handle(http.MethodPost, "/v1/bookings/{id}/decline", buddy(m.decline))
	rt.Handle(http.MethodPost, "/v1/bookings/{id}/cancel", user(m.cancel))
	rt.Handle(http.MethodPost, "/v1/bookings/{id}/start", buddy(m.start))
	rt.Handle(http.MethodPost, "/v1/bookings/{id}/complete", buddy(m.complete))
	rt.Handle(http.MethodPost, "/v1/bookings/{id}/dispute", user(m.dispute))
	rt.Handle(http.MethodGet, "/v1/travellers/me/bookings", traveller(m.list("traveller")))
	rt.Handle(http.MethodGet, "/v1/buddies/me/bookings", buddy(m.list("buddy")))
	rt.Handle(http.MethodGet, "/v1/admin/bookings", admin(m.list("admin")))
}

func bookingID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !httpx.ValidUUID(id) {
		httpx.Error(w, r, http.StatusNotFound, httpx.CodeNotFound, "booking not found")
		return "", false
	}
	return id, true
}

func isAdmin(r *http.Request) bool { return auth.MustPrincipal(r.Context()).HasRole(auth.RoleAdmin) }

// respond writes the booking as the caller now sees it.
func (m *Module) respond(w http.ResponseWriter, r *http.Request, id string, status int) {
	b, err := m.views.Get(r.Context(), me(r), id, isAdmin(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, status, b)
}

func (m *Module) quote(w http.ResponseWriter, r *http.Request) {
	var b struct {
		BuddyID      string `json:"buddyId"`
		TripDuration string `json:"tripDuration"`
		PartySize    int    `json:"partySize"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	if !httpx.ValidUUID(b.BuddyID) {
		fail(w, r, invalid("buddyId", "must be a buddy ID"))
		return
	}
	if b.PartySize == 0 {
		b.PartySize = 1
	}
	q, err := m.engine.Quote(r.Context(), b.BuddyID, b.TripDuration, b.PartySize)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, q)
}

func (m *Module) request(w http.ResponseWriter, r *http.Request) {
	var in RequestInput
	if p := httpx.DecodeJSON(r, &in); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	for f, v := range map[string]string{"buddyId": in.BuddyID, "placeId": in.PlaceID, "experienceId": in.ExperienceID, "cartItemId": in.CartItemID} {
		if v != "" && !httpx.ValidUUID(v) {
			fail(w, r, invalid(f, "must be a UUID"))
			return
		}
	}
	id, created, err := m.engine.Request(r.Context(), me(r), r.Header.Get("Idempotency-Key"), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	m.kick()
	status := http.StatusCreated
	if !created {
		status = http.StatusOK // a retry of a request already made
	}
	m.respond(w, r, id, status)
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	if id, ok := bookingID(w, r); ok {
		m.respond(w, r, id, http.StatusOK)
	}
}

// action runs a transition and answers with the updated booking.
func (m *Module) action(body any, run func(r *http.Request, id string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := bookingID(w, r)
		if !ok {
			return
		}
		if body != nil && r.ContentLength != 0 {
			if p := httpx.DecodeJSON(r, body); p != nil {
				httpx.WriteProblem(w, r, *p)
				return
			}
		}
		if err := run(r, id); err != nil {
			fail(w, r, err)
			return
		}
		m.kick()
		m.respond(w, r, id, http.StatusOK)
	}
}

type noteBody struct {
	Note string `json:"note"`
}

type reasonBody struct {
	Reason string `json:"reason"`
	Note   string `json:"note"`
}

func (m *Module) accept(w http.ResponseWriter, r *http.Request) {
	var b noteBody
	m.action(&b, func(r *http.Request, id string) error { return m.engine.Accept(r.Context(), me(r), id, b.Note) })(w, r)
}

func (m *Module) decline(w http.ResponseWriter, r *http.Request) {
	var b reasonBody
	m.action(&b, func(r *http.Request, id string) error {
		return m.engine.Decline(r.Context(), me(r), id, b.Reason, b.Note)
	})(w, r)
}

func (m *Module) cancel(w http.ResponseWriter, r *http.Request) {
	var b reasonBody
	m.action(&b, func(r *http.Request, id string) error {
		return m.engine.Cancel(r.Context(), me(r), id, b.Reason, b.Note)
	})(w, r)
}

func (m *Module) start(w http.ResponseWriter, r *http.Request) {
	m.action(nil, func(r *http.Request, id string) error { return m.engine.Start(r.Context(), me(r), id) })(w, r)
}

func (m *Module) complete(w http.ResponseWriter, r *http.Request) {
	m.action(nil, func(r *http.Request, id string) error { return m.engine.Complete(r.Context(), me(r), id) })(w, r)
}

func (m *Module) dispute(w http.ResponseWriter, r *http.Request) {
	var b reasonBody
	m.action(&b, func(r *http.Request, id string) error { return m.engine.Dispute(r.Context(), me(r), id, b.Reason) })(w, r)
}

func (m *Module) patch(w http.ResponseWriter, r *http.Request) {
	var b struct {
		BuddyNote string `json:"buddyNote"`
	}
	m.action(&b, func(r *http.Request, id string) error {
		return m.engine.SetBuddyNote(r.Context(), me(r), id, b.BuddyNote)
	})(w, r)
}

func (m *Module) list(side string) http.HandlerFunc {
	def := map[string]string{"traveller": "upcoming", "buddy": "requests", "admin": "all"}[side]
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		status := q.Get("status")
		if status == "" {
			status = def
		}
		limit, _ := strconv.Atoi(q.Get("limit"))
		items, pi, err := m.views.List(r.Context(), me(r), side, status, q.Get("cursor"), limit)
		if err != nil {
			fail(w, r, err)
			return
		}
		private(w, http.StatusOK, map[string]any{"items": items, "page": pi})
	}
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
}

func me(r *http.Request) string { return auth.MustPrincipal(r.Context()).UserID }

func private(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, status, v)
}

func (m *Module) wishlist(w http.ResponseWriter, r *http.Request) {
	items, err := m.trips.Wishlist(r.Context(), me(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, map[string]any{"items": items})
}

func (m *Module) save(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !httpx.ValidUUID(id) {
			httpx.Error(w, r, http.StatusNotFound, httpx.CodeNotFound, kind+" not found")
			return
		}
		if err := m.trips.Save(r.Context(), me(r), kind, id); err != nil {
			fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (m *Module) unsave(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if httpx.ValidUUID(id) {
			if err := m.trips.Unsave(r.Context(), me(r), kind, id); err != nil {
				fail(w, r, err)
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (m *Module) cart(w http.ResponseWriter, r *http.Request) {
	c, err := m.trips.Cart(r.Context(), me(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, c)
}

func (m *Module) clearCart(w http.ResponseWriter, r *http.Request) {
	if err := m.trips.ClearCart(r.Context(), me(r)); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) addItem(w http.ResponseWriter, r *http.Request) {
	var in CartInput
	if p := httpx.DecodeJSON(r, &in); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	for f, v := range map[string]string{"placeId": in.PlaceID, "experienceId": in.ExperienceID, "buddyId": in.BuddyID} {
		if v != "" && !httpx.ValidUUID(v) {
			fail(w, r, invalid(f, "must be a UUID"))
			return
		}
	}
	c, err := m.trips.AddToCart(r.Context(), me(r), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusCreated, c)
}

func (m *Module) removeItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("itemId")
	if !httpx.ValidUUID(id) {
		httpx.Error(w, r, http.StatusNotFound, httpx.CodeNotFound, "cart item not found")
		return
	}
	c, err := m.trips.RemoveFromCart(r.Context(), me(r), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, c)
}

func (m *Module) kick() {
	if m.Kick != nil {
		m.Kick()
	}
}

// Respond writes a booking as the caller sees it; other modules use it to
// answer with the booking after acting on it.
func (m *Module) Respond(w http.ResponseWriter, r *http.Request, id string) {
	m.respond(w, r, id, http.StatusOK)
}
