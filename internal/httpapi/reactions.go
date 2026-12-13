package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/gsainfoteam/blog-be/internal/reaction"
)

// ReactionStore is the persistence the reactions handlers need.
type ReactionStore interface {
	// Reactions returns stored counts (types never used may be absent).
	Reactions(ctx context.Context, articleID string) (reaction.Counts, error)
	// AddReaction atomically applies delta (floored at 0) and returns all counts.
	AddReaction(ctx context.Context, articleID, typ string, delta int) (reaction.Counts, error)
}

type reactionHandlers struct {
	store ReactionStore
	log   *slog.Logger
}

const maxBodyBytes = 1 << 10

func (h reactionHandlers) get(w http.ResponseWriter, r *http.Request) {
	id, err := reaction.NormalizeArticleID(r.PathValue("pageId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid page id")
		return
	}
	counts, err := h.store.Reactions(r.Context(), id)
	if err != nil {
		h.internalError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "public, s-maxage=30, stale-while-revalidate=60")
	writeJSON(w, http.StatusOK, reaction.Complete(counts))
}

type postBody struct {
	Type  string `json:"type"`
	Delta int    `json:"delta"`
}

func (h reactionHandlers) post(w http.ResponseWriter, r *http.Request) {
	id, err := reaction.NormalizeArticleID(r.PathValue("pageId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid page id")
		return
	}
	var body postBody
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if !reaction.ValidType(body.Type) {
		writeError(w, http.StatusBadRequest, "type must be one of like, love, fire, clap")
		return
	}
	if !reaction.ValidDelta(body.Delta) {
		writeError(w, http.StatusBadRequest, "delta must be 1 or -1")
		return
	}
	counts, err := h.store.AddReaction(r.Context(), id, body.Type, body.Delta)
	if err != nil {
		h.internalError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, reaction.Complete(counts))
}

func (h reactionHandlers) internalError(w http.ResponseWriter, err error) {
	h.log.Error("reactions store error", "err", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, map[string]string{"error": msg})
}
