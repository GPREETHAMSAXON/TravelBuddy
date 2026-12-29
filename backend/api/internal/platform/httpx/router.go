package httpx

import (
	"net/http"
	"sort"
)

// Route is one registered method and path.
type Route struct {
	Method string
	Path   string
}

// Router wraps http.ServeMux. It records every route (so a contract test can
// compare them with the OpenAPI spec) and turns the mux's plain-text 404 and
// 405 responses into problem responses.
type Router struct {
	mux    *http.ServeMux
	routes []Route
}

// NewRouter returns an empty router.
func NewRouter() *Router { return &Router{mux: http.NewServeMux()} }

// Handle registers h for method and path, using Go's pattern syntax
// ("/v1/bookings/{id}").
func (rt *Router) Handle(method, path string, h http.Handler) {
	rt.mux.Handle(method+" "+path, h)
	rt.routes = append(rt.routes, Route{Method: method, Path: path})
}

// HandleFunc registers f for method and path.
func (rt *Router) HandleFunc(method, path string, f http.HandlerFunc) {
	rt.Handle(method, path, f)
}

// Routes returns registered routes sorted by path, then method.
func (rt *Router) Routes() []Route {
	out := append([]Route(nil), rt.routes...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Method < out[j].Method
	})
	return out
}

// ServeHTTP implements http.Handler.
func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h, pattern := rt.mux.Handler(r)
	if pattern != "" {
		rt.mux.ServeHTTP(w, r)
		return
	}
	// No route matched: let the mux decide between 404 and 405 (it also sets
	// the Allow header for 405), then replace its plain-text body.
	probe := &headerProbe{header: http.Header{}}
	h.ServeHTTP(probe, r)
	switch probe.status {
	case http.StatusMethodNotAllowed:
		if allow := probe.header.Get("Allow"); allow != "" {
			w.Header().Set("Allow", allow)
		}
		Error(w, r, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method "+r.Method+" is not allowed on this resource")
	case http.StatusNotFound, 0:
		Error(w, r, http.StatusNotFound, CodeNotFound, "no such resource")
	default:
		// Redirects (for example path cleaning) pass through unchanged.
		for k, v := range probe.header {
			w.Header()[k] = v
		}
		w.WriteHeader(probe.status)
	}
}

// headerProbe records the status and headers a handler would send and
// discards the body.
type headerProbe struct {
	header http.Header
	status int
}

func (p *headerProbe) Header() http.Header { return p.header }
func (p *headerProbe) Write(b []byte) (int, error) {
	if p.status == 0 {
		p.status = http.StatusOK
	}
	return len(b), nil
}
func (p *headerProbe) WriteHeader(code int) {
	if p.status == 0 {
		p.status = code
	}
}
