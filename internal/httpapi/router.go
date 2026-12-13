// Package httpapi wires HTTP handlers and middleware. Each feature registers
// its own routes (see registerReactions), so comments can be added later as
// another register* function sharing the same middleware stack.
package httpapi

import (
	"log/slog"
	"net/http"
	"time"
)

// Options configures NewRouter.
type Options struct {
	Reactions          ReactionStore
	AllowedOrigins     []string
	RateLimitPerMinute int // 0 disables rate limiting
	IPs                IPResolver
	Logger             *slog.Logger
}

// NewRouter builds the full handler: CORS → rate limit (POST) → routes.
func NewRouter(o Options) http.Handler {
	log := o.Logger
	if log == nil {
		log = slog.Default()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	registerReactions(mux, reactionHandlers{store: o.Reactions, log: log})

	var h http.Handler = mux
	if o.RateLimitPerMinute > 0 {
		h = NewRateLimiter(o.RateLimitPerMinute, time.Minute).Middleware(o.IPs)(h)
	}
	return CORS(o.AllowedOrigins)(h)
}

func registerReactions(mux *http.ServeMux, h reactionHandlers) {
	mux.HandleFunc("GET /articles/{pageId}/reactions", h.get)
	mux.HandleFunc("POST /articles/{pageId}/reactions", h.post)
}
