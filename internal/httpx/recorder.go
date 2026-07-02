package httpx

import (
	"net/http"

	"github.com/gorilla/mux"
)

// statusRecorder wraps an http.ResponseWriter to capture the response status
// code. It defaults to 200 so handlers that write a body without an explicit
// WriteHeader are recorded correctly.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func newStatusRecorder(w http.ResponseWriter) *statusRecorder {
	return &statusRecorder{ResponseWriter: w, status: http.StatusOK}
}

func (r *statusRecorder) WriteHeader(status int) {
	if !r.wroteHeader {
		r.status = status
		r.wroteHeader = true
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	r.wroteHeader = true
	return r.ResponseWriter.Write(b)
}

// routeTemplate returns the matched gorilla/mux route template (e.g.
// "/twirp/") rather than the raw request path. Using the template keeps metric
// and span label cardinality bounded — a raw path like "/users/42" would
// otherwise create a new time series per id. It falls back to "unmatched" when
// no route matched (e.g. a 404).
func routeTemplate(r *http.Request) string {
	if route := mux.CurrentRoute(r); route != nil {
		if tmpl, err := route.GetPathTemplate(); err == nil {
			return tmpl
		}
	}
	return "unmatched"
}
