package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/acai-travel/tech-challenge/internal/chat"
	"github.com/acai-travel/tech-challenge/internal/chat/assistant"
	"github.com/acai-travel/tech-challenge/internal/chat/model"
	"github.com/acai-travel/tech-challenge/internal/httpx"
	"github.com/acai-travel/tech-challenge/internal/mongox"
	"github.com/acai-travel/tech-challenge/internal/pb"
	"github.com/acai-travel/tech-challenge/internal/telemetry"
	"github.com/gorilla/mux"
	"github.com/twitchtv/twirp"
	"go.opentelemetry.io/otel"
)

// instrumentationScope names the meter and tracer used by the HTTP middleware.
const instrumentationScope = "github.com/acai-travel/tech-challenge"

func main() {
	// Configure OpenTelemetry (Prometheus metrics + stdout tracing).
	tel, err := telemetry.Setup()
	if err != nil {
		panic(err)
	}
	defer func() { _ = tel.Shutdown(context.Background()) }()

	mongo := mongox.MustConnect()

	repo := model.New(mongo)
	assist := assistant.New()

	server := chat.NewServer(repo, assist)

	// Configure handler
	handler := mux.NewRouter()

	metrics, err := httpx.Metrics(otel.Meter(instrumentationScope))
	if err != nil {
		panic(err)
	}

	// Order matters: middleware listed first is outermost. Recovery is placed
	// innermost (closest to the handler) so a handler panic is converted to a
	// 500 response before it unwinds through the metrics and tracing layers —
	// otherwise those layers would miss the request entirely. Logger stays
	// outermost so every request, including recovered panics, is logged.
	handler.Use(
		httpx.Logger(),
		metrics,
		httpx.Tracing(otel.Tracer(instrumentationScope)),
		httpx.Recovery(),
	)

	// Expose collected metrics for scraping.
	handler.Handle("/metrics", tel.MetricsHandler)

	handler.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "Hi, my name is Clippy!")
	})

	handler.PathPrefix("/twirp/").Handler(pb.NewChatServiceServer(server, twirp.WithServerJSONSkipDefaults(true)))

	// Start the server
	slog.Info("Starting the server...")
	if err := http.ListenAndServe(":8080", handler); err != nil {
		panic(err)
	}
}
