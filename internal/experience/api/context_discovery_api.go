package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const syntheticContextDiscoveryDefaultLimit = 10

// registerContextDiscoveryRoutes exposes ranked search over fixed synthetic
// passages only. It never reads the session evidence store or provider data.
func (h *Handler) registerContextDiscoveryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/context/discovery/synthetic", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h.requireSensitiveAuthorizationFor(h.searchSyntheticContextFixtures)(w, r)
	})
}

func (h *Handler) searchSyntheticContextFixtures(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, http.StatusBadRequest, "query string is malformed")
		return
	}
	for key := range query {
		if key != "q" && key != "limit" {
			writeError(w, http.StatusBadRequest, "use only q and optional limit")
			return
		}
	}
	queries := query["q"]
	if len(queries) != 1 {
		writeError(w, http.StatusBadRequest, "q must appear exactly once")
		return
	}
	limit := syntheticContextDiscoveryDefaultLimit
	if limits, exists := query["limit"]; exists {
		if len(limits) != 1 {
			writeError(w, http.StatusBadRequest, "limit must appear at most once")
			return
		}
		parsed, err := strconv.Atoi(limits[0])
		if err != nil || parsed < 1 || parsed > agentcontext.ContextDiscoveryMaxResults {
			writeError(w, http.StatusBadRequest, "limit must be an integer from 1 through 20")
			return
		}
		limit = parsed
	}

	result, err := agentcontext.RankContextDiscovery(queries[0], syntheticContextDiscoveryFixtures(), limit)
	if err != nil {
		switch {
		case errors.Is(err, agentcontext.ErrContextDiscoveryInvalid):
			writeError(w, http.StatusBadRequest, "q must be a trimmed phrase of one through eight words")
		case errors.Is(err, agentcontext.ErrContextDiscoveryTooLarge):
			writeError(w, http.StatusRequestEntityTooLarge, "synthetic discovery exceeds its scan bound")
		default:
			writeError(w, http.StatusInternalServerError, "synthetic discovery could not be completed")
		}
		return
	}
	result.ExcludedUnextractedSources = 1
	writeJSON(w, http.StatusOK, result)
}

func syntheticContextDiscoveryFixtures() []agentcontext.ContextDiscoverySource {
	return []agentcontext.ContextDiscoverySource{
		newSyntheticContextDiscoverySource(
			"synthetic-context-agreement-a",
			"synthetic-agreement-a.txt",
			"Synthetic agreement A states the monthly cap is USD 400; the cap needs review.",
		),
		newSyntheticContextDiscoverySource(
			"synthetic-context-agreement-b",
			"synthetic-agreement-b.txt",
			"Synthetic agreement B states the monthly cap is USD 500; the cap needs review.",
		),
	}
}

func newSyntheticContextDiscoverySource(id, filename, text string) agentcontext.ContextDiscoverySource {
	digest := sha256.Sum256([]byte(text))
	return agentcontext.ContextDiscoverySource{
		Reference: agentcontext.ContextSourceReference{
			ID: id, Filename: filename, ContentType: "text/plain", ByteLength: len(text), SHA256: hex.EncodeToString(digest[:]),
		},
		Text: text,
	}
}
