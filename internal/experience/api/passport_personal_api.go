package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

// PassportPersonalStore is the product-owned persistence contract consumed by
// the Passport API. The host supplies it only from the service-owned storage
// boundary; the API never opens database files or falls back to session state.
type PassportPersonalStore interface {
	Status(context.Context) (privatepersonal.Status, error)
	Snapshot(context.Context) (privatepersonal.Snapshot, error)
	CreateBound(context.Context, string, uint64, agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error)
	CreateGmailContextOnce(context.Context, string, uint64, string, string, agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, bool, error)
	ReplayGmailContextCreate(context.Context, string, string, string) (agentcontext.ContinuityItem, uint64, bool, error)
	Revise(context.Context, string, uint64, string, agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error)
	Forget(context.Context, string, uint64, string, int) (privatepersonal.ForgetResult, error)
	ForgetCapturedGmailSource(context.Context, string, uint64, string, string, string) (privatepersonal.GmailSourceForgetResult, error)
}

type passportPersonalStatusResponse struct {
	Storage              privatepersonal.Status `json:"storage"`
	Configured           bool                   `json:"configured"`
	ContextAvailable     bool                   `json:"context_available"`
	RestartRecovery      string                 `json:"restart_recovery"`
	SourceBackupsManaged bool                   `json:"source_backups_managed"`
	RealMailboxConnected bool                   `json:"real_mailbox_connected"`
}

type passportPersonalItemsResponse struct {
	StoreID  string                        `json:"store_id"`
	Revision uint64                        `json:"revision"`
	Items    []agentcontext.ContinuityItem `json:"items"`
}

type gmailContextSaveRequest struct {
	Title               string `json:"title"`
	Body                string `json:"body"`
	StartByte           int    `json:"start_byte"`
	EndByte             int    `json:"end_byte"`
	Quote               string `json:"quote"`
	ConfirmExactPassage bool   `json:"confirm_exact_passage"`
	CaptureMode         string `json:"capture_mode,omitempty"`
	ModelGrantID        string `json:"model_grant_id,omitempty"`
	ModelName           string `json:"model_name,omitempty"`
	ModelDigest         string `json:"model_digest,omitempty"`
	ModelProposedTitle  string `json:"model_proposed_title,omitempty"`
	ModelProposedBody   string `json:"model_proposed_body,omitempty"`
}

type passportContextEditRequest struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type passportContextForgetRequest struct {
	ExpectedVersion  int  `json:"expected_version"`
	ConfirmExactItem bool `json:"confirm_exact_item"`
}

type passportGmailSourceForgetRequest struct {
	SourceSHA256           string   `json:"source_sha256"`
	ExpectedContextItemIDs []string `json:"expected_context_item_ids"`
	ConfirmExactDeletion   bool     `json:"confirm_exact_deletion"`
}

type passportGmailContextSummary struct {
	ItemID       string `json:"item_id"`
	Title        string `json:"title"`
	Body         string `json:"body"`
	VersionCount int    `json:"version_count"`
}

type passportGmailSourceForgetPreview struct {
	SourceRef              string                        `json:"source_ref"`
	SourceSHA256           string                        `json:"source_sha256"`
	RetrievedAt            string                        `json:"retrieved_at"`
	MessageCount           int                           `json:"message_count"`
	Contexts               []passportGmailContextSummary `json:"derived_context"`
	BlockingContextItemIDs []string                      `json:"blocking_context_item_ids"`
	SafeToForget           bool                          `json:"safe_to_forget"`
	ProviderMessageDeleted bool                          `json:"provider_message_deleted"`
	BackupClaim            string                        `json:"backup_claim"`
	ErasureClaim           string                        `json:"erasure_claim"`
}

type passportGmailSourceForgetResponse struct {
	Result           privatepersonal.GmailSourceForgetResult `json:"result"`
	ReadbackVerified bool                                    `json:"readback_verified"`
	RemovedContext   []passportGmailContextSummary           `json:"removed_context"`
}

type passportContextMutationResponse struct {
	Item             agentcontext.ContinuityItem `json:"item"`
	StoreID          string                      `json:"store_id"`
	Revision         uint64                      `json:"revision"`
	ReadbackVerified bool                        `json:"readback_verified"`
	Replayed         bool                        `json:"replayed,omitempty"`
}

// ConfigurePassportAPI binds the service-owned personal store to the fixed
// owner identity and trusted service session resolver. Gmail is an independent
// capability and need not be configured for local Passport access. This
// configures a consumer; it does not mark the storage engine or Windows
// isolation boundary qualified.
func ConfigurePassportAPI(handler http.Handler, store PassportPersonalStore, ownerID string) error {
	wrapped, ok := handler.(*closeableHandler)
	if !ok || wrapped.api == nil || store == nil || wrapped.api.gmailSessions == nil ||
		strings.TrimSpace(ownerID) == "" || ownerID != strings.TrimSpace(ownerID) {
		return errors.New("BHG Passport requires a protected personal store, trusted service owner sessions, and fixed owner identity")
	}
	wrapped.api.passportStore = store
	wrapped.api.passportOwnerID = ownerID
	return nil
}

func (h *Handler) withPassportOwner(w http.ResponseWriter, r *http.Request, next func(gmail.OwnerSession)) {
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "no-store")
	}
	if h.gmailSessions == nil {
		writeError(w, http.StatusServiceUnavailable, "service-owned owner sessions are unavailable; no personal data was accessed")
		return
	}
	owner, err := h.gmailSessions.ResolveGmailOwnerSession(r.Context(), r)
	if err != nil || strings.TrimSpace(owner.OwnerID) == "" || strings.TrimSpace(owner.SessionID) == "" {
		writeError(w, http.StatusUnauthorized, "verify the BHG owner session before opening Passport data")
		return
	}
	if h.passportOwnerID != "" && owner.OwnerID != h.passportOwnerID {
		writeError(w, http.StatusForbidden, "this private Passport store belongs to a different BHG owner")
		return
	}
	next(owner)
}

func (h *Handler) passportPersonalStatus(w http.ResponseWriter, r *http.Request) {
	h.withPassportOwner(w, r, func(owner gmail.OwnerSession) {
		response := passportPersonalStatusResponse{
			Storage: privatepersonal.Status{
				State: "unavailable", Locked: true, RealDataImportAllowed: false,
				Reason: "the service-owned protected Passport store is not configured; BHG did not save personal context",
			},
			Configured:           h.passportStore != nil,
			ContextAvailable:     false,
			RestartRecovery:      "unavailable",
			SourceBackupsManaged: false,
			RealMailboxConnected: false,
		}
		if h.passportStore != nil {
			status, err := h.passportStore.Status(r.Context())
			if err != nil {
				response.Storage = privatepersonal.Status{
					State: "unavailable", Locked: true, RealDataImportAllowed: false,
					Reason: "the protected Passport store could not report a verified state; BHG did not read or save personal context",
				}
			} else {
				response.Storage = status
				response.ContextAvailable = status.RealDataImportAllowed
				if status.RealDataImportAllowed {
					response.RestartRecovery = "service store available; verify by readback after each write"
				} else {
					response.RestartRecovery = "not qualified; no real personal context may be saved"
				}
			}
		}
		if h.gmail != nil {
			_, err := h.gmail.Account(r.Context(), owner)
			response.RealMailboxConnected = err == nil
		}
		writeJSON(w, http.StatusOK, response)
	})
}

func (h *Handler) listPassportPersonalItems(w http.ResponseWriter, r *http.Request) {
	h.withPassportOwner(w, r, func(owner gmail.OwnerSession) {
		if h.writePassportContextCapsule(w, r) {
			return
		}
		if !h.requireQualifiedPassportStore(w, r) {
			return
		}
		snapshot, err := h.passportStore.Snapshot(r.Context())
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "the protected Passport snapshot could not be read; no memory fallback was used")
			return
		}
		etag := passportItemsETag(snapshot.StoreID, snapshot.Revision)
		w.Header().Set("ETag", etag)
		if matchesEntityTag(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		writeJSON(w, http.StatusOK, passportPersonalItemsResponse{StoreID: snapshot.StoreID, Revision: snapshot.Revision, Items: snapshot.Items})
	})
}

func (h *Handler) saveGmailContextToPassport(w http.ResponseWriter, r *http.Request) {
	h.withPassportOwner(w, r, func(owner gmail.OwnerSession) {
		if !h.requireQualifiedPassportStore(w, r) {
			return
		}
		var request gmailContextSaveRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if !request.ConfirmExactPassage {
			writeError(w, http.StatusBadRequest, "review the exact Gmail passage and confirm before saving it to Passport")
			return
		}
		captureMode := request.CaptureMode
		if captureMode == "" {
			captureMode = "owner_selected"
		}
		if captureMode != "owner_selected" && captureMode != "model_reviewed" {
			writeError(w, http.StatusBadRequest, "Passport capture mode must be owner-selected or model-reviewed")
			return
		}
		if captureMode == "owner_selected" && (request.ModelGrantID != "" || request.ModelName != "" || request.ModelDigest != "" || request.ModelProposedTitle != "" || request.ModelProposedBody != "") {
			writeError(w, http.StatusBadRequest, "manual Passport context cannot include local-model metadata")
			return
		}
		if captureMode == "model_reviewed" && (strings.TrimSpace(request.ModelGrantID) == "" || strings.TrimSpace(request.ModelName) == "" ||
			request.ModelName != strings.TrimSpace(request.ModelName) || len(request.ModelName) > 128 ||
			!isSHA256Text(request.ModelDigest) || strings.TrimSpace(request.ModelProposedTitle) == "" || strings.TrimSpace(request.ModelProposedBody) == "") {
			writeError(w, http.StatusBadRequest, "model-assisted context must retain its active grant, exact model digest, and original proposal")
			return
		}
		expected, ok := parsePassportItemsETag(strings.TrimSpace(r.Header.Get("If-Match")))
		if !ok {
			writeError(w, http.StatusPreconditionRequired, "reload Passport and submit its current store revision in If-Match")
			return
		}
		sourceRef := r.PathValue("sourceRef")
		messageRef := r.PathValue("messageRef")
		if sourceRef == "" || messageRef == "" {
			writeError(w, http.StatusBadRequest, "select a current Gmail source and message before saving context")
			return
		}
		source, thread, err := h.loadGmailStoredSource(r.Context(), owner, sourceRef)
		if err != nil {
			writeGmailSourceReadError(w, err)
			return
		}
		modelName, modelDigest, modelProposedTitle, modelProposedBody := "", "", "", ""
		if captureMode == "model_reviewed" {
			modelName, modelDigest = request.ModelName, request.ModelDigest
			modelProposedTitle, modelProposedBody = strings.TrimSpace(request.ModelProposedTitle), strings.TrimSpace(request.ModelProposedBody)
		}
		var message *gmail.MessageView
		for index := range thread.Messages {
			if thread.Messages[index].MessageRef == messageRef {
				message = &thread.Messages[index]
				break
			}
		}
		if message == nil || !utf8.ValidString(message.BodyText) {
			writeError(w, http.StatusConflict, "the selected Gmail message changed; reopen the current source before saving")
			return
		}
		bodyBytes := []byte(message.BodyText)
		if request.StartByte < 0 || request.EndByte <= request.StartByte || request.EndByte > len(bodyBytes) ||
			!validUTF8Boundary(message.BodyText, request.StartByte) || !validUTF8Boundary(message.BodyText, request.EndByte) {
			writeError(w, http.StatusBadRequest, "select one complete UTF-8 passage from the current message")
			return
		}
		quote := string(bodyBytes[request.StartByte:request.EndByte])
		if quote == "" || request.Quote != quote {
			writeError(w, http.StatusConflict, "the selected passage no longer matches the current Gmail message")
			return
		}
		messageDigest := sha256.Sum256(bodyBytes)
		quoteDigest := sha256.Sum256([]byte(quote))
		reviewState := "owner_reviewed"
		if captureMode == "model_reviewed" && (strings.TrimSpace(request.Title) != modelProposedTitle || strings.TrimSpace(request.Body) != modelProposedBody) {
			reviewState = "owner_corrected"
		}
		provenance := &agentcontext.ContinuityProvenance{
			SourceID: source.SourceRef, SourceKind: "gmail", SourceRef: source.SourceRef,
			MessageRef: message.MessageRef, SourceSHA256: source.SHA256,
			MessageSHA256: hex.EncodeToString(messageDigest[:]),
			StartByte:     request.StartByte, EndByte: request.EndByte, QuoteSHA256: hex.EncodeToString(quoteDigest[:]),
			CaptureMode: captureMode, ReviewState: reviewState,
			ModelName: modelName, ModelDigest: modelDigest,
		}
		if captureMode == "model_reviewed" {
			provenance.ModelQualificationStatus = "not_qualified"
		}
		input := agentcontext.ContinuityInput{Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: request.Title, Body: request.Body, Provenance: provenance,
		}}
		requestSHA := gmailPassportCreateRequestSHA(expected.StoreID, owner.OwnerID, source.AccountFingerprint,
			source.SourceRef, source.SHA256, message.MessageRef, hex.EncodeToString(messageDigest[:]), request)
		key := requestSHA
		if values := r.Header.Values("Idempotency-Key"); len(values) > 0 {
			if len(values) != 1 || !isSHA256Text(values[0]) {
				writeError(w, http.StatusBadRequest, "Passport create key must be one lowercase SHA-256 value")
				return
			}
			key = values[0]
		}
		var item agentcontext.ContinuityItem
		var revision uint64
		var replayed bool
		if captureMode == "model_reviewed" {
			item, revision, replayed, err = h.passportStore.ReplayGmailContextCreate(r.Context(), expected.StoreID, key, requestSHA)
			if err != nil {
				writePassportStoreError(w, err)
				return
			}
		}
		if !replayed {
			if captureMode == "model_reviewed" {
				snapshot, currentExpected, ok := passportMutationPrecondition(w, r, h.passportStore, r.Context())
				if !ok {
					return
				}
				if expected != currentExpected || expected.StoreID != snapshot.StoreID || expected.Revision != snapshot.Revision {
					writeError(w, http.StatusConflict, "Passport changed since you reviewed it; reload the saved context before continuing")
					return
				}
				if h.grants == nil || h.models == nil {
					writeError(w, http.StatusServiceUnavailable, "the local-model grant or runtime is unavailable; no model-assisted Passport context was saved")
					return
				}
				grant, active := h.grants.Active(request.ModelGrantID)
				modelInput, inputErr := gmailModelInput(thread)
				catalog, scanErr := h.models.Scan(r.Context())
				model, modelFound := findModel(catalog, request.ModelName, request.ModelDigest)
				expectedSourceID := gmailModelSourceID(sourceRef, thread.SHA256)
				if !active || inputErr != nil || scanErr != nil || !modelFound ||
					grant.Purpose != authority.LocalModelPurpose || grant.SourceID != expectedSourceID ||
					grant.SourceSHA256 != digestGmailModelInput(modelInput) || grant.ModelName != model.Name || grant.ModelDigest != model.Digest {
					writeError(w, http.StatusConflict, "the exact Gmail source or local-model consent changed; review the current proposal again before saving")
					return
				}
				if err := h.grants.ConsumeActive(grant); err != nil {
					writeError(w, http.StatusConflict, "this exact local-model consent was already used, expired, or revoked; review the current passage and obtain a fresh grant before saving")
					return
				}
			}
			item, revision, replayed, err = h.passportStore.CreateGmailContextOnce(r.Context(), expected.StoreID, expected.Revision, key, requestSHA, input)
		}
		if err != nil {
			writePassportStoreError(w, err)
			return
		}
		readback, err := h.passportStore.Snapshot(r.Context())
		if err != nil || readback.StoreID != expected.StoreID || readback.Revision < revision || !replayed && readback.Revision != revision {
			writeError(w, http.StatusServiceUnavailable, "Passport save may have completed, but readback failed; refresh Passport before retrying")
			return
		}
		recovered, ok := findPassportItem(readback.Items, item.ID)
		if !ok || !samePassportVersion(recovered, item) {
			writeError(w, http.StatusServiceUnavailable, "Passport save readback did not match the exact approved content; refresh Passport before retrying")
			return
		}
		w.Header().Set("ETag", passportItemsETag(readback.StoreID, readback.Revision))
		status := http.StatusCreated
		if replayed {
			status = http.StatusOK
		}
		writeJSON(w, status, passportContextMutationResponse{Item: recovered, StoreID: readback.StoreID, Revision: revision, ReadbackVerified: true, Replayed: replayed})
	})
}

func gmailPassportCreateRequestSHA(storeID, ownerID, accountFingerprint, sourceRef, sourceSHA, messageRef, messageSHA string, request gmailContextSaveRequest) string {
	// This canonical request contains the reviewed text only in local memory;
	// the journal retains its SHA-256, never the quote or owner wording.
	fields := []any{
		"bhg/passport/gmail-create/v1", storeID, ownerID, accountFingerprint, sourceRef, sourceSHA, messageRef, messageSHA,
		request.Title, request.Body, request.StartByte, request.EndByte, request.Quote, "owner_selected",
	}
	if request.CaptureMode == "model_reviewed" {
		fields = []any{
			"bhg/passport/gmail-model-reviewed-create/v1", storeID, ownerID, accountFingerprint, sourceRef, sourceSHA, messageRef, messageSHA,
			request.Title, request.Body, request.StartByte, request.EndByte, request.Quote, "model_reviewed",
			request.ModelGrantID, request.ModelName, request.ModelDigest, request.ModelProposedTitle, request.ModelProposedBody,
		}
	}
	encoded, _ := json.Marshal(fields)
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func (h *Handler) correctPassportContext(w http.ResponseWriter, r *http.Request) {
	h.withPassportOwner(w, r, func(owner gmail.OwnerSession) {
		if !h.requireQualifiedPassportStore(w, r) {
			return
		}
		var request passportContextEditRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		snapshot, expected, ok := passportMutationPrecondition(w, r, h.passportStore, r.Context())
		if !ok {
			return
		}
		if expected.StoreID != snapshot.StoreID || expected.Revision != snapshot.Revision {
			writeError(w, http.StatusConflict, "Passport changed since you reviewed this context; reload before correcting it")
			return
		}
		item, found := findPassportItem(snapshot.Items, r.PathValue("itemID"))
		if !found || len(item.Versions) == 0 {
			writeError(w, http.StatusNotFound, "saved Passport context item was not found")
			return
		}
		previous := item.Versions[len(item.Versions)-1]
		if previous.Provenance != nil && previous.Provenance.SourceKind == "gmail" {
			if err := h.verifyGmailContextProvenance(r.Context(), owner, previous.Provenance); err != nil {
				writeError(w, http.StatusConflict, "the saved Gmail source is no longer current; reopen or forget this context before editing")
				return
			}
		}
		updated, revision, err := h.passportStore.Revise(r.Context(), snapshot.StoreID, snapshot.Revision, item.ID, agentcontext.ContinuityVersionInput{
			Title: request.Title, Body: request.Body, Topic: previous.Topic, ValidFrom: previous.ValidFrom, ValidUntil: previous.ValidUntil,
		})
		if err != nil {
			writePassportStoreError(w, err)
			return
		}
		readback, err := h.passportStore.Snapshot(r.Context())
		if err != nil || readback.StoreID != snapshot.StoreID || readback.Revision != revision {
			writeError(w, http.StatusServiceUnavailable, "Passport correction may have completed, but readback failed; refresh before retrying")
			return
		}
		recovered, found := findPassportItem(readback.Items, item.ID)
		if !found || !samePassportVersion(recovered, updated) {
			writeError(w, http.StatusServiceUnavailable, "Passport correction readback did not match; refresh before retrying")
			return
		}
		w.Header().Set("ETag", passportItemsETag(readback.StoreID, readback.Revision))
		writeJSON(w, http.StatusOK, passportContextMutationResponse{Item: recovered, StoreID: readback.StoreID, Revision: readback.Revision, ReadbackVerified: true})
	})
}

func (h *Handler) forgetPassportContext(w http.ResponseWriter, r *http.Request) {
	h.withPassportOwner(w, r, func(_ gmail.OwnerSession) {
		if !h.requireQualifiedPassportStore(w, r) {
			return
		}
		var request passportContextForgetRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if !request.ConfirmExactItem {
			writeError(w, http.StatusBadRequest, "review the exact saved Passport item and confirm before forgetting it")
			return
		}
		snapshot, expected, ok := passportMutationPrecondition(w, r, h.passportStore, r.Context())
		if !ok {
			return
		}
		if expected.StoreID != snapshot.StoreID || expected.Revision != snapshot.Revision {
			writeError(w, http.StatusConflict, "Passport changed since you reviewed this item; reload before forgetting it")
			return
		}
		outcome, err := h.passportStore.Forget(r.Context(), snapshot.StoreID, snapshot.Revision, r.PathValue("itemID"), request.ExpectedVersion)
		if err != nil {
			writePassportStoreError(w, err)
			return
		}
		readback, err := h.passportStore.Snapshot(r.Context())
		if err != nil || readback.StoreID != snapshot.StoreID || readback.Revision != outcome.Revision {
			writeError(w, http.StatusServiceUnavailable, "forget may have completed, but readback failed; refresh Passport to confirm the active-store result")
			return
		}
		if _, exists := findPassportItem(readback.Items, r.PathValue("itemID")); exists {
			writeError(w, http.StatusServiceUnavailable, "the item remains in the active Passport store; BHG did not report it forgotten")
			return
		}
		w.Header().Set("ETag", passportItemsETag(readback.StoreID, readback.Revision))
		writeJSON(w, http.StatusOK, outcome)
	})
}

func (h *Handler) previewPassportGmailSourceForget(w http.ResponseWriter, r *http.Request) {
	h.withPassportOwner(w, r, func(owner gmail.OwnerSession) {
		if !h.requireQualifiedPassportStore(w, r) {
			return
		}
		source, thread, err := h.loadGmailStoredSource(r.Context(), owner, r.PathValue("sourceRef"))
		if err != nil {
			writeGmailSourceReadError(w, err)
			return
		}
		snapshot, err := h.passportStore.Snapshot(r.Context())
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "the protected Passport snapshot could not be read; no source data was removed")
			return
		}
		w.Header().Set("ETag", passportItemsETag(snapshot.StoreID, snapshot.Revision))
		preview := collectPassportGmailSourceForgetPreview(source, snapshot.Items, len(thread.Messages))
		writeJSON(w, http.StatusOK, preview)
	})
}

func (h *Handler) forgetPassportGmailSource(w http.ResponseWriter, r *http.Request) {
	h.withPassportOwner(w, r, func(owner gmail.OwnerSession) {
		if !h.requireQualifiedPassportStore(w, r) {
			return
		}
		var request passportGmailSourceForgetRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if !request.ConfirmExactDeletion {
			writeError(w, http.StatusBadRequest, "review the exact source and derived Passport context before confirming deletion")
			return
		}
		snapshot, expected, ok := passportMutationPrecondition(w, r, h.passportStore, r.Context())
		if !ok {
			return
		}
		if expected.StoreID != snapshot.StoreID || expected.Revision != snapshot.Revision {
			writeError(w, http.StatusConflict, "Passport changed since you reviewed this deletion; reopen the deletion preview")
			return
		}
		source, thread, err := h.loadGmailStoredSource(r.Context(), owner, r.PathValue("sourceRef"))
		if err != nil {
			writeGmailSourceReadError(w, err)
			return
		}
		if request.SourceSHA256 != source.SHA256 {
			writeError(w, http.StatusConflict, "the Gmail source changed after its deletion preview; reopen the source before confirming")
			return
		}
		preview := collectPassportGmailSourceForgetPreview(source, snapshot.Items, len(thread.Messages))
		if !preview.SafeToForget {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":   "one or more saved context items mix this Gmail source with other provenance; review and separate those items before deleting the source",
				"preview": preview,
			})
			return
		}
		if !sameStringSet(request.ExpectedContextItemIDs, passportGmailContextIDs(preview.Contexts)) {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":   "the derived context list changed after your preview; reopen it and review the exact affected items",
				"preview": preview,
			})
			return
		}
		sources, err := h.gmail.ListSources(r.Context(), owner, gmail.MaxSelection)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "the protected Gmail source index could not be read; nothing was removed")
			return
		}
		var accountFingerprint string
		for _, candidate := range sources {
			if candidate.SourceRef == source.SourceRef && candidate.SHA256 == source.SHA256 {
				accountFingerprint = candidate.AccountFingerprint
				break
			}
		}
		if accountFingerprint == "" {
			writeError(w, http.StatusConflict, "the Gmail source is no longer in the current owner store; refresh Passport before deleting")
			return
		}
		result, err := h.passportStore.ForgetCapturedGmailSource(
			r.Context(), snapshot.StoreID, snapshot.Revision, owner.OwnerID, accountFingerprint, source.SourceRef,
		)
		if errors.Is(err, privatepersonal.ErrGmailSourceForgetConflict) {
			writeError(w, http.StatusConflict, "the source is attached to mixed-provenance context; no data was removed")
			return
		}
		if err != nil {
			writePassportStoreError(w, err)
			return
		}
		readback, err := h.passportStore.Snapshot(r.Context())
		if err != nil || readback.StoreID != snapshot.StoreID || readback.Revision != result.Revision {
			writeError(w, http.StatusServiceUnavailable, "source-forget outcome is UNKNOWN because Passport readback failed; refresh Passport state read-only and do not resend the deletion")
			return
		}
		stillPresent, err := h.gmailSourceStillPresent(r.Context(), owner, source.SourceRef)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "source-forget outcome is UNKNOWN because protected Gmail source readback is unavailable or capped; refresh source status read-only and do not resend the deletion")
			return
		}
		if stillPresent {
			writeError(w, http.StatusServiceUnavailable, "source-forget outcome is UNKNOWN because the source remains in the active Gmail source index; refresh read-only state and do not resend the deletion")
			return
		}
		for _, contextItem := range preview.Contexts {
			if _, stillPresent := findPassportItem(readback.Items, contextItem.ItemID); stillPresent {
				writeError(w, http.StatusServiceUnavailable, "source-forget outcome is UNKNOWN because derived context remains in the active Passport store; refresh read-only state and do not resend the deletion")
				return
			}
		}
		writeJSON(w, http.StatusOK, passportGmailSourceForgetResponse{Result: result, ReadbackVerified: true, RemovedContext: preview.Contexts})
	})
}

func (h *Handler) gmailSourceStillPresent(ctx context.Context, owner gmail.OwnerSession, sourceRef string) (bool, error) {
	sources, err := h.gmail.ListSources(ctx, owner, gmail.MaxSelection)
	if err != nil {
		return false, err
	}
	if len(sources) >= gmail.MaxSelection {
		return false, gmail.ErrProtectedMailboxUnavailable
	}
	for _, source := range sources {
		if source.SourceRef == sourceRef {
			return true, nil
		}
	}
	return false, nil
}

func collectPassportGmailSourceForgetPreview(source gmail.StoredSourceSummary, items []agentcontext.ContinuityItem, messageCount int) passportGmailSourceForgetPreview {
	preview := passportGmailSourceForgetPreview{
		SourceRef: source.SourceRef, SourceSHA256: source.SHA256, RetrievedAt: source.RetrievedAt.UTC().Format("2006-01-02T15:04:05.999999999Z"),
		MessageCount: messageCount, Contexts: make([]passportGmailContextSummary, 0), BlockingContextItemIDs: make([]string, 0),
		SafeToForget: true, ProviderMessageDeleted: false, BackupClaim: "not_managed_or_verified", ErasureClaim: "not_securely_erased",
	}
	for _, item := range items {
		matched := 0
		for _, version := range item.Versions {
			if version.Provenance != nil && version.Provenance.SourceKind == "gmail" && version.Provenance.SourceRef == source.SourceRef {
				matched++
			}
		}
		if matched == 0 {
			continue
		}
		current := currentPassportVersion(item)
		summary := passportGmailContextSummary{ItemID: item.ID, VersionCount: len(item.Versions)}
		if current != nil {
			summary.Title = current.Title
			summary.Body = current.Body
		}
		preview.Contexts = append(preview.Contexts, summary)
		if matched != len(item.Versions) {
			preview.SafeToForget = false
			preview.BlockingContextItemIDs = append(preview.BlockingContextItemIDs, item.ID)
		}
	}
	sort.Slice(preview.Contexts, func(i, j int) bool { return preview.Contexts[i].ItemID < preview.Contexts[j].ItemID })
	sort.Strings(preview.BlockingContextItemIDs)
	return preview
}

func currentPassportVersion(item agentcontext.ContinuityItem) *agentcontext.ContinuityVersion {
	if len(item.Versions) == 0 {
		return nil
	}
	return &item.Versions[len(item.Versions)-1]
}

func passportGmailContextIDs(items []passportGmailContextSummary) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ItemID)
	}
	sort.Strings(ids)
	return ids
}

func sameStringSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	leftCopy := append([]string(nil), left...)
	rightCopy := append([]string(nil), right...)
	sort.Strings(leftCopy)
	sort.Strings(rightCopy)
	for index := range leftCopy {
		if leftCopy[index] != rightCopy[index] {
			return false
		}
	}
	return true
}

type passportStoreETag struct {
	StoreID  string
	Revision uint64
}

func passportMutationPrecondition(w http.ResponseWriter, r *http.Request, store PassportPersonalStore, ctx context.Context) (privatepersonal.Snapshot, passportStoreETag, bool) {
	ifMatch := strings.TrimSpace(r.Header.Get("If-Match"))
	expected, ok := parsePassportItemsETag(ifMatch)
	if !ok {
		writeError(w, http.StatusPreconditionRequired, "reload Passport and submit its current store revision in If-Match")
		return privatepersonal.Snapshot{}, passportStoreETag{}, false
	}
	snapshot, err := store.Snapshot(ctx)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the protected Passport snapshot could not be read; no memory fallback was used")
		return privatepersonal.Snapshot{}, passportStoreETag{}, false
	}
	return snapshot, expected, true
}

func (h *Handler) requireQualifiedPassportStore(w http.ResponseWriter, r *http.Request) bool {
	if h.passportStore == nil {
		writeError(w, http.StatusServiceUnavailable, "the service-owned protected Passport store is not configured; BHG did not use in-memory or plaintext fallback")
		return false
	}
	status, err := h.passportStore.Status(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the protected Passport state is unknown; BHG did not read or save personal context")
		return false
	}
	if !status.RealDataImportAllowed {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error":   "protected personal storage is not qualified; BHG did not read or save Gmail context",
			"storage": status,
		})
		return false
	}
	return true
}

func (h *Handler) verifyGmailContextProvenance(ctx context.Context, owner gmail.OwnerSession, provenance *agentcontext.ContinuityProvenance) error {
	if provenance == nil || provenance.SourceKind != "gmail" || provenance.SourceRef == "" || provenance.MessageRef == "" {
		return agentcontext.ErrContinuityInvalid
	}
	source, thread, err := h.loadGmailStoredSource(ctx, owner, provenance.SourceRef)
	if err != nil {
		return err
	}
	for _, message := range thread.Messages {
		if message.MessageRef != provenance.MessageRef {
			continue
		}
		body := []byte(message.BodyText)
		if !utf8.Valid(body) || sha256Hex(body) != provenance.MessageSHA256 || source.SHA256 != provenance.SourceSHA256 ||
			provenance.StartByte < 0 || provenance.EndByte <= provenance.StartByte || provenance.EndByte > len(body) ||
			!validUTF8Boundary(message.BodyText, provenance.StartByte) || !validUTF8Boundary(message.BodyText, provenance.EndByte) {
			return errContinuitySourceChanged
		}
		quoteDigest := sha256.Sum256(body[provenance.StartByte:provenance.EndByte])
		if hex.EncodeToString(quoteDigest[:]) != provenance.QuoteSHA256 {
			return errContinuitySourceChanged
		}
		return nil
	}
	return errContinuitySourceChanged
}

func sha256Hex(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}

func findPassportItem(items []agentcontext.ContinuityItem, itemID string) (agentcontext.ContinuityItem, bool) {
	for _, item := range items {
		if item.ID == itemID {
			return item, true
		}
	}
	return agentcontext.ContinuityItem{}, false
}

func samePassportVersion(left, right agentcontext.ContinuityItem) bool {
	if left.ID != right.ID || left.Kind != right.Kind || len(left.Versions) == 0 || len(right.Versions) == 0 {
		return false
	}
	a := left.Versions[len(left.Versions)-1]
	b := right.Versions[len(right.Versions)-1]
	if a.Number != b.Number || a.Title != b.Title || a.Body != b.Body || a.Topic != b.Topic || a.ValidFrom != b.ValidFrom || a.ValidUntil != b.ValidUntil {
		return false
	}
	if a.Provenance == nil || b.Provenance == nil {
		return a.Provenance == nil && b.Provenance == nil
	}
	return *a.Provenance == *b.Provenance
}

func passportItemsETag(storeID string, revision uint64) string {
	return `"passport-` + storeID + `-` + strconv.FormatUint(revision, 10) + `"`
}

func parsePassportItemsETag(value string) (passportStoreETag, bool) {
	value = strings.TrimSpace(value)
	if len(value) < len(`"passport-x-0"`) || value[0] != '"' || value[len(value)-1] != '"' {
		return passportStoreETag{}, false
	}
	value = strings.Trim(value, `"`)
	if !strings.HasPrefix(value, "passport-") {
		return passportStoreETag{}, false
	}
	value = strings.TrimPrefix(value, "passport-")
	separator := strings.LastIndex(value, "-")
	if separator <= 0 || separator == len(value)-1 {
		return passportStoreETag{}, false
	}
	storeID, revisionRaw := value[:separator], value[separator+1:]
	revision, err := strconv.ParseUint(revisionRaw, 10, 64)
	if err != nil || strconv.FormatUint(revision, 10) != revisionRaw {
		return passportStoreETag{}, false
	}
	return passportStoreETag{StoreID: storeID, Revision: revision}, true
}

func writePassportStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, privatepersonal.ErrStoreMismatch):
		writeError(w, http.StatusConflict, "the private Passport store changed; reload before retrying")
	case errors.Is(err, agentcontext.ErrContinuityStale):
		writeError(w, http.StatusConflict, "the private Passport revision changed; reload before retrying")
	case errors.Is(err, agentcontext.ErrContinuityNotFound):
		writeError(w, http.StatusNotFound, "the selected Passport context item was not found")
	case errors.Is(err, agentcontext.ErrContinuityInvalid):
		writeError(w, http.StatusBadRequest, "the Passport context title, body, or exact source link is invalid")
	case errors.Is(err, agentcontext.ErrContinuityLimit):
		writeError(w, http.StatusInsufficientStorage, "the protected Passport has reached its documented context limit")
	case errors.Is(err, privatepersonal.ErrGmailPassportKeyConflict):
		writeError(w, http.StatusConflict, "this Passport create key is bound to different reviewed content")
	case errors.Is(err, privatepersonal.ErrGmailPassportReplayStale):
		writeError(w, http.StatusConflict, "the prior Passport create result was corrected or removed; review the current item before any new action")
	case errors.Is(err, privatepersonal.ErrGmailPassportJournalLimit):
		writeError(w, http.StatusInsufficientStorage, "the protected Passport create journal reached its retained-key limit")
	default:
		writeError(w, http.StatusServiceUnavailable, "the protected Passport operation could not complete; refresh the saved data before retrying")
	}
}

var _ PassportPersonalStore = (privatepersonal.Store)(nil)
