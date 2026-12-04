package api

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

const maxPassportContextCapsuleSelection = 50

type passportContextImportPreviewResponse struct {
	Packet             privatepersonal.UntrustedPassportContextImport `json:"packet"`
	ReviewOnly         bool                                           `json:"review_only"`
	Persisted          bool                                           `json:"persisted"`
	AuthorityCreated   bool                                           `json:"authority_created"`
	ProviderActionable bool                                           `json:"provider_actionable"`
	Notice             string                                         `json:"notice"`
}

// writePassportContextCapsule handles explicit capsule representations of the
// existing owner-verified Passport items route. It must only be called after
// the current owner session has been resolved.
func (h *Handler) writePassportContextCapsule(w http.ResponseWriter, r *http.Request) bool {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, http.StatusBadRequest, "the Passport capsule query is malformed")
		return true
	}
	formats, requested := query["format"]
	if !requested {
		return false
	}
	if len(formats) != 1 {
		writeError(w, http.StatusBadRequest, "Passport capsule format must be specified exactly once")
		return true
	}
	switch formats[0] {
	case "synthetic-capsule":
		if len(query) != 1 {
			writeError(w, http.StatusBadRequest, "the fixed synthetic sample does not accept selection parameters")
			return true
		}
		encoded, err := privatepersonal.SyntheticPassportContextExport()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "BHG could not prepare the fixed synthetic context capsule")
			return true
		}
		writePassportContextCapsuleBytes(w, encoded, `attachment; filename="bhg-synthetic-passport-context-v2.json"`)
		return true
	case "selected-capsule":
		h.writeSelectedPassportContextCapsule(w, r, query)
		return true
	default:
		writeError(w, http.StatusBadRequest, "the requested Passport capsule format is unsupported")
		return true
	}
}

func (h *Handler) writeSelectedPassportContextCapsule(w http.ResponseWriter, r *http.Request, query url.Values) {
	if !h.requireQualifiedPassportStore(w, r) {
		return
	}
	if len(query) != 4 {
		writeError(w, http.StatusBadRequest, "selected Passport export requires only format, store_id, revision, and repeated item_id values")
		return
	}
	for key := range query {
		if key != "format" && key != "store_id" && key != "revision" && key != "item_id" {
			writeError(w, http.StatusBadRequest, "selected Passport export contains an unsupported query field")
			return
		}
	}
	storeIDs, hasStoreID := query["store_id"]
	revisions, hasRevision := query["revision"]
	itemIDs, hasItemIDs := query["item_id"]
	if !hasStoreID || len(storeIDs) != 1 || storeIDs[0] == "" || strings.TrimSpace(storeIDs[0]) != storeIDs[0] ||
		!hasRevision || len(revisions) != 1 || revisions[0] == "" ||
		!hasItemIDs || len(itemIDs) == 0 {
		writeError(w, http.StatusBadRequest, "selected Passport export requires the exact store, snapshot revision, and at least one item ID")
		return
	}
	if len(itemIDs) > maxPassportContextCapsuleSelection {
		writeError(w, http.StatusRequestEntityTooLarge, "selected Passport export exceeds the 50-item limit")
		return
	}
	expectedRevision, err := strconv.ParseUint(revisions[0], 10, 64)
	if err != nil || strconv.FormatUint(expectedRevision, 10) != revisions[0] {
		writeError(w, http.StatusBadRequest, "selected Passport export revision must be one canonical unsigned integer")
		return
	}
	seen := make(map[string]struct{}, len(itemIDs))
	for _, itemID := range itemIDs {
		if itemID == "" || strings.TrimSpace(itemID) != itemID {
			writeError(w, http.StatusBadRequest, "selected Passport export contains an empty or malformed item ID")
			return
		}
		if _, exists := seen[itemID]; exists {
			writeError(w, http.StatusBadRequest, "selected Passport export contains a duplicate item ID")
			return
		}
		seen[itemID] = struct{}{}
	}

	snapshot, err := h.passportStore.Snapshot(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the protected Passport snapshot could not be read; no capsule was exported")
		return
	}
	if snapshot.StoreID != storeIDs[0] || snapshot.Revision != expectedRevision {
		writeError(w, http.StatusConflict, "the protected Passport snapshot changed; reload items and confirm the exact selection again")
		return
	}
	itemsByID := make(map[string]agentcontext.ContinuityItem, len(snapshot.Items))
	for _, item := range snapshot.Items {
		if _, exists := itemsByID[item.ID]; exists {
			writeError(w, http.StatusServiceUnavailable, "the protected Passport snapshot contains duplicate item IDs; no capsule was exported")
			return
		}
		itemsByID[item.ID] = item
	}
	selected := privatepersonal.Snapshot{StoreID: snapshot.StoreID, Revision: snapshot.Revision, Items: make([]agentcontext.ContinuityItem, 0, len(itemIDs))}
	for _, itemID := range itemIDs {
		item, exists := itemsByID[itemID]
		if !exists {
			writeError(w, http.StatusBadRequest, "selected Passport export includes an item that is not in the current snapshot")
			return
		}
		selected.Items = append(selected.Items, item)
	}
	encoded, err := privatepersonal.EncodePassportContextExport(selected)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the selected protected Passport items could not be encoded; no capsule was exported")
		return
	}
	filename := fmt.Sprintf(`attachment; filename="bhg-passport-context-v2-rev-%d.json"`, snapshot.Revision)
	writePassportContextCapsuleBytes(w, encoded, filename)
}

func writePassportContextCapsuleBytes(w http.ResponseWriter, encoded []byte, disposition string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(encoded)
}

// inspectPassportContextExport validates a user-selected packet in memory. It
// does not read or mutate Passport storage, adopt imported items, or create
// authority. The caller must still have a current owner session.
func (h *Handler) inspectPassportContextExport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	h.withPassportOwner(w, r, func(gmail.OwnerSession) {
		if r.Body == nil {
			writeError(w, http.StatusBadRequest, "the context packet is empty; nothing was imported")
			return
		}
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || (mediaType != "application/json" && !strings.HasSuffix(mediaType, "+json")) {
			writeError(w, http.StatusUnsupportedMediaType, "select a BHG JSON context packet; nothing was imported")
			return
		}
		encoded, err := io.ReadAll(http.MaxBytesReader(w, r.Body, privatepersonal.MaxPassportContextExportBytes))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeError(w, http.StatusRequestEntityTooLarge, "the context packet exceeds the supported size; nothing was imported")
				return
			}
			writeError(w, http.StatusBadRequest, "the context packet could not be read; nothing was imported")
			return
		}
		packet, err := privatepersonal.DecodePassportContextExport(encoded)
		if err != nil {
			writeError(w, http.StatusBadRequest, "the selected file is not a valid supported BHG context packet; nothing was imported")
			return
		}
		writeJSON(w, http.StatusOK, passportContextImportPreviewResponse{
			Packet: packet, ReviewOnly: true, Persisted: false, AuthorityCreated: false,
			ProviderActionable: false,
			Notice:             "Packet content is untrusted and non-authoritative. This preview changed no Passport records and cannot authorize an operation.",
		})
	})
}
