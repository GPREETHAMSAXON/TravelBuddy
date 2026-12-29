package profile

import (
	"net/http"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Module serves profile endpoints.
type Module struct {
	svc      *Service
	verifier *auth.Verifier
}

// NewModule returns the profile HTTP module.
func NewModule(svc *Service, v *auth.Verifier) *Module { return &Module{svc: svc, verifier: v} }

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	signedIn := auth.RequireAuth(m.verifier)
	traveller := func(h http.HandlerFunc) http.Handler { return signedIn(auth.RequireRole(auth.RoleTraveller)(h)) }
	buddy := func(h http.HandlerFunc) http.Handler { return signedIn(auth.RequireRole(auth.RoleBuddy)(h)) }

	rt.HandleFunc(http.MethodGet, "/v1/reference/onboarding", m.reference)

	rt.Handle(http.MethodPut, "/v1/me/avatar", signedIn(http.HandlerFunc(m.setAvatar)))
	rt.Handle(http.MethodDelete, "/v1/me/avatar", signedIn(http.HandlerFunc(m.deleteAvatar)))

	rt.Handle(http.MethodGet, "/v1/travellers/me", traveller(m.getTraveller))
	rt.Handle(http.MethodPut, "/v1/travellers/me", traveller(m.putTraveller))
	rt.Handle(http.MethodPut, "/v1/travellers/me/preferences", traveller(m.putPreferences))
	rt.Handle(http.MethodPut, "/v1/travellers/me/trip-intent", traveller(m.putTripIntent))

	rt.Handle(http.MethodGet, "/v1/buddies/me", buddy(m.getBuddy))
	rt.Handle(http.MethodPut, "/v1/buddies/me", buddy(m.putBuddy))
	rt.Handle(http.MethodPut, "/v1/buddies/me/languages", buddy(m.putList("languages")))
	rt.Handle(http.MethodPut, "/v1/buddies/me/interests", buddy(m.putList("interests")))
	rt.Handle(http.MethodPut, "/v1/buddies/me/areas", buddy(m.putList("areas")))
	rt.Handle(http.MethodPut, "/v1/buddies/me/rate", buddy(m.putRate))
}

func (m *Module) putRate(w http.ResponseWriter, r *http.Request) {
	var b Money
	if !decode(w, r, &b) {
		return
	}
	if err := m.svc.SaveBuddyRate(r.Context(), userID(r), b); err != nil {
		fail(w, r, err)
		return
	}
	m.getBuddy(w, r)
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if p := httpx.DecodeJSON(r, dst); p != nil {
		httpx.WriteProblem(w, r, *p)
		return false
	}
	return true
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
}

func userID(r *http.Request) string { return auth.MustPrincipal(r.Context()).UserID }

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (m *Module) reference(w http.ResponseWriter, r *http.Request) {
	ref, err := m.svc.Reference(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	httpx.WriteJSON(w, http.StatusOK, ref)
}

func (m *Module) setAvatar(w http.ResponseWriter, r *http.Request) {
	var b struct {
		UploadID string `json:"uploadId"`
	}
	if !decode(w, r, &b) {
		return
	}
	if !httpx.ValidUUID(b.UploadID) {
		fail(w, r, invalid("uploadId", "must be the uploadId returned by POST /v1/uploads"))
		return
	}
	urls, err := m.svc.SetAvatar(r.Context(), userID(r), b.UploadID)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"avatar": urls})
}

func (m *Module) deleteAvatar(w http.ResponseWriter, r *http.Request) {
	if err := m.svc.DeleteAvatar(r.Context(), userID(r)); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) getTraveller(w http.ResponseWriter, r *http.Request) {
	p, err := m.svc.Traveller(r.Context(), userID(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, p)
}

// Every PUT answers with the whole profile, so the app can refresh its
// state and completeness in one round trip.
func (m *Module) writeTraveller(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		fail(w, r, err)
		return
	}
	m.getTraveller(w, r)
}

func (m *Module) putTraveller(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Nationality string  `json:"nationality"`
		DateOfBirth string  `json:"dateOfBirth"`
		Gender      *string `json:"gender"`
	}
	if !decode(w, r, &b) {
		return
	}
	m.writeTraveller(w, r, m.svc.SaveTravellerBasics(r.Context(), userID(r), TravellerBasics{
		Nationality: b.Nationality, DateOfBirth: b.DateOfBirth, Gender: str(b.Gender),
	}))
}

func (m *Module) putPreferences(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Languages  []string `json:"languages"`
		AgeMin     int      `json:"ageMin"`
		AgeMax     int      `json:"ageMax"`
		Gender     *string  `json:"gender"`
		Background *string  `json:"background"`
		Interests  []string `json:"interests"`
	}
	if !decode(w, r, &b) {
		return
	}
	m.writeTraveller(w, r, m.svc.SaveTravellerPrefs(r.Context(), userID(r), PrefsInput{
		Languages: b.Languages, AgeMin: b.AgeMin, AgeMax: b.AgeMax,
		Gender: str(b.Gender), Background: str(b.Background), Interests: b.Interests,
	}))
}

func (m *Module) putTripIntent(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Purpose      *string `json:"purpose"`
		StayDuration *string `json:"stayDuration"`
	}
	if !decode(w, r, &b) {
		return
	}
	m.writeTraveller(w, r, m.svc.SaveTripIntent(r.Context(), userID(r), str(b.Purpose), str(b.StayDuration)))
}

func (m *Module) getBuddy(w http.ResponseWriter, r *http.Request) {
	p, err := m.svc.Buddy(r.Context(), userID(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, p)
}

func (m *Module) putBuddy(w http.ResponseWriter, r *http.Request) {
	var b struct {
		CitySlug    string  `json:"citySlug"`
		DateOfBirth string  `json:"dateOfBirth"`
		Gender      *string `json:"gender"`
		Background  *string `json:"background"`
		Experience  string  `json:"experience"`
		About       string  `json:"about"`
	}
	if !decode(w, r, &b) {
		return
	}
	err := m.svc.SaveBuddyBasics(r.Context(), userID(r), BuddyBasics{
		CitySlug: b.CitySlug, DateOfBirth: b.DateOfBirth, Gender: str(b.Gender),
		Background: str(b.Background), Experience: b.Experience, About: b.About,
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	m.getBuddy(w, r)
}

func (m *Module) putList(list string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var b map[string][]string
		if !decode(w, r, &b) {
			return
		}
		items, ok := b[list]
		if !ok || len(b) != 1 {
			fail(w, r, invalid(list, "is required (send {\""+list+"\": [...]})"))
			return
		}
		if _, err := m.svc.SaveBuddyList(r.Context(), userID(r), list, items); err != nil {
			fail(w, r, err)
			return
		}
		m.getBuddy(w, r)
	}
}
