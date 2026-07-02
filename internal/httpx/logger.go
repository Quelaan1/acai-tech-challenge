package httpx

import (
	"log/slog"
	"net/http"
)

func Logger() func(handler http.Handler) http.Handler {
	return func(handler http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rec := newStatusRecorder(w)

			defer func() {
				if rec.status/100 == 5 {
					slog.ErrorContext(r.Context(), "HTTP request failed", "http_method", r.Method, "http_path", r.URL.Path, "http_status", rec.status)
				} else {
					slog.InfoContext(r.Context(), "HTTP request complete", "http_method", r.Method, "http_path", r.URL.Path, "http_status", rec.status)
				}
			}()

			handler.ServeHTTP(rec, r)
		})
	}
}
