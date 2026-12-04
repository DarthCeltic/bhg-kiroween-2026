package api

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const lifePulseContinuityBodyRuneLimit = 4000

type lifePulseContinuityIndexResponse struct {
	StoreID   string                         `json:"store_id"`
	Revision  uint64                         `json:"revision"`
	Items     []lifePulseContinuityIndexItem `json:"items"`
	Retention string                         `json:"retention"`
	Recovery  string                         `json:"recovery"`
	Vault     string                         `json:"vault_qualification"`
}

type lifePulseContinuityIndexItem struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Version    int    `json:"version"`
	Title      string `json:"title"`
	Topic      string `json:"topic,omitempty"`
	ValidFrom  string `json:"valid_from,omitempty"`
	ValidUntil string `json:"valid_until,omitempty"`
	SavedAt    string `json:"saved_at"`
	BodySHA256 string `json:"body_sha256"`
}

type lifePulseContinuityContextItemResponse struct {
	StoreID    string `json:"store_id"`
	Revision   uint64 `json:"revision"`
	ItemID     string `json:"item_id"`
	Kind       string `json:"kind"`
	Version    int    `json:"version"`
	Title      string `json:"title"`
	Topic      string `json:"topic,omitempty"`
	ValidFrom  string `json:"valid_from,omitempty"`
	ValidUntil string `json:"valid_until,omitempty"`
	SavedAt    string `json:"saved_at"`
	Body       string `json:"body_text"`
	BodySHA256 string `json:"body_sha256"`
	Truncated  bool   `json:"truncated"`
}

func (h *Handler) lifePulseContinuityIndex(w http.ResponseWriter, r *http.Request) {
	items, storeID, revision, err := h.continuitySnapshot(r.Context())
	if err != nil {
		writeContinuityRepositoryError(w, err)
		return
	}
	etag := continuityItemsETag(storeID, revision)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("ETag", etag)
	if matchesEntityTag(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	index := make([]lifePulseContinuityIndexItem, 0, len(items))
	for _, item := range items {
		if len(item.Versions) == 0 {
			continue
		}
		version := item.Versions[len(item.Versions)-1]
		index = append(index, lifePulseContinuityIndexItem{
			ID: item.ID, Kind: item.Kind, Version: version.Number, Title: version.Title,
			Topic: version.Topic, ValidFrom: version.ValidFrom, ValidUntil: version.ValidUntil,
			SavedAt: version.SavedAt.UTC().Format(time.RFC3339Nano), BodySHA256: lifePulseContinuityBodySHA256(version.Body),
		})
	}
	retention := agentcontext.ContinuityRetentionSessionOnly
	recovery := agentcontext.ContinuityRecoverySessionOnly
	if h.continuityRepository != nil {
		retention = agentcontext.ContinuityRetentionPersistentCandidate
		recovery = agentcontext.ContinuityRecoveryPersistentCandidate
	}
	writeJSON(w, http.StatusOK, lifePulseContinuityIndexResponse{
		StoreID: storeID, Revision: revision, Items: index, Retention: retention, Recovery: recovery,
		Vault: agentcontext.ContinuityVaultUnqualified,
	})
}

func (h *Handler) readLifePulseContinuityContextItem(w http.ResponseWriter, r *http.Request) {
	ifMatches := r.Header.Values("If-Match")
	if len(ifMatches) != 1 || strings.TrimSpace(ifMatches[0]) == "" {
		writeError(w, http.StatusPreconditionRequired, "load the current text-free Continuity index and confirm its ETag before opening an item")
		return
	}
	versionValues := r.Header.Values("X-BHG-Continuity-Version")
	digestValues := r.Header.Values("X-BHG-Continuity-Body-SHA256")
	if len(versionValues) != 1 || len(digestValues) != 1 {
		writeError(w, http.StatusBadRequest, "the exact indexed Continuity item version and digest are required")
		return
	}
	versionNumber, err := strconv.Atoi(versionValues[0])
	if err != nil || versionNumber < 1 || strconv.Itoa(versionNumber) != versionValues[0] || !lifePulseContinuityDigestValid(digestValues[0]) {
		writeError(w, http.StatusBadRequest, "the exact indexed Continuity item version and digest are invalid")
		return
	}
	items, storeID, revision, err := h.continuitySnapshot(r.Context())
	if err != nil {
		writeContinuityRepositoryError(w, err)
		return
	}
	etag := continuityItemsETag(storeID, revision)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("ETag", etag)
	if ifMatches[0] != etag {
		writeError(w, http.StatusPreconditionFailed, "the Continuity source changed; reload its text-free index before opening an item")
		return
	}
	itemID := r.PathValue("itemID")
	item, found := findContinuityItem(items, itemID)
	if !found || len(item.Versions) == 0 {
		writeError(w, http.StatusPreconditionFailed, "the indexed Continuity item is no longer current")
		return
	}
	current := item.Versions[len(item.Versions)-1]
	if current.Number != versionNumber || lifePulseContinuityBodySHA256(current.Body) != digestValues[0] {
		writeError(w, http.StatusPreconditionFailed, "the indexed Continuity version changed; reload the index and review the item")
		return
	}
	bodyRunes := []rune(current.Body)
	truncated := len(bodyRunes) > lifePulseContinuityBodyRuneLimit
	if truncated {
		bodyRunes = bodyRunes[:lifePulseContinuityBodyRuneLimit]
	}
	writeJSON(w, http.StatusOK, lifePulseContinuityContextItemResponse{
		StoreID: storeID, Revision: revision, ItemID: item.ID, Kind: item.Kind, Version: current.Number,
		Title: current.Title, Topic: current.Topic, ValidFrom: current.ValidFrom, ValidUntil: current.ValidUntil,
		SavedAt: current.SavedAt.UTC().Format(time.RFC3339Nano), Body: string(bodyRunes),
		BodySHA256: lifePulseContinuityBodySHA256(current.Body), Truncated: truncated,
	})
}

func lifePulseContinuityBodySHA256(body string) string {
	digest := sha256.Sum256([]byte(body))
	return hex.EncodeToString(digest[:])
}

func lifePulseContinuityDigestValid(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size && strings.ToLower(value) == value && utf8.ValidString(value)
}
