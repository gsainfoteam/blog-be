package httpapi

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/gsainfoteam/blog-be/internal/reaction"
)

// ViewStore is the persistence the views handlers need.
type ViewStore interface {
	// Views returns the stored view count (0 if never viewed).
	Views(ctx context.Context, articleID string) (int64, error)
	// AddView atomically increments the counter and returns the new count.
	AddView(ctx context.Context, articleID string) (int64, error)
}

type viewHandlers struct {
	store ViewStore
	log   *slog.Logger
}

func (h viewHandlers) get(w http.ResponseWriter, r *http.Request) {
	id, err := reaction.NormalizeArticleID(r.PathValue("pageId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid page id")
		return
	}
	n, err := h.store.Views(r.Context(), id)
	if err != nil {
		h.internalError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "public, s-maxage=30, stale-while-revalidate=60")
	writeJSON(w, http.StatusOK, map[string]int64{"views": n})
}

func (h viewHandlers) post(w http.ResponseWriter, r *http.Request) {
	id, err := reaction.NormalizeArticleID(r.PathValue("pageId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid page id")
		return
	}
	n, err := h.store.AddView(r.Context(), id)
	if err != nil {
		h.internalError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]int64{"views": n})
}

func (h viewHandlers) internalError(w http.ResponseWriter, err error) {
	h.log.Error("views store error", "err", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}
