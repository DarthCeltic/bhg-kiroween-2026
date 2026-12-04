package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

const gmailModelInputVersion = "bhg-gmail-review-transcript-v1"

const gmailModelDestinationLabel = "local Ollama runtime at 127.0.0.1:11434"

var (
	errGmailModelInputTooLarge = errors.New("Gmail model input is too large")
	errGmailModelInputEmpty    = errors.New("Gmail model input is empty")
)

type gmailModelGrantRequest struct {
	ModelName         string `json:"model_name"`
	ModelDigest       string `json:"model_digest"`
	GmailSourceSHA256 string `json:"gmail_source_sha256"`
	ModelInputSHA256  string `json:"model_input_sha256"`
	DestinationURL    string `json:"destination_url"`
}

type gmailModelPreviewResponse struct {
	SourceRef                string `json:"source_ref"`
	GmailSourceSHA256        string `json:"gmail_source_sha256"`
	ModelName                string `json:"model_name"`
	ModelDigest              string `json:"model_digest"`
	ModelInputSHA256         string `json:"model_input_sha256"`
	ModelInputBytes          int    `json:"model_input_bytes"`
	ModelInput               string `json:"model_input"`
	Destination              string `json:"destination"`
	DestinationURL           string `json:"destination_url"`
	Purpose                  string `json:"purpose"`
	ModelQualificationStatus string `json:"model_qualification_status"`
	ReviewOnly               bool   `json:"review_only"`
}

type gmailModelGrantResponse struct {
	Grant                    authority.LocalModelGrant `json:"grant"`
	SourceRef                string                    `json:"source_ref"`
	GmailSourceSHA256        string                    `json:"gmail_source_sha256"`
	ModelInputSHA256         string                    `json:"model_input_sha256"`
	ModelInputBytes          int                       `json:"model_input_bytes"`
	Destination              string                    `json:"destination"`
	DestinationURL           string                    `json:"destination_url"`
	Purpose                  string                    `json:"purpose"`
	ModelQualificationStatus string                    `json:"model_qualification_status"`
	ReviewOnly               bool                      `json:"review_only"`
}

type gmailProposalRequest struct {
	GrantID   string `json:"grant_id"`
	SourceRef string `json:"source_ref"`
}

type gmailProposalResponse struct {
	SourceRef                string                 `json:"source_ref"`
	GmailSourceSHA256        string                 `json:"gmail_source_sha256"`
	ModelInputSHA256         string                 `json:"model_input_sha256"`
	ModelInput               string                 `json:"model_input"`
	Batch                    learning.ProposalBatch `json:"batch"`
	ModelQualificationStatus string                 `json:"model_qualification_status"`
	ReviewOnly               bool                   `json:"review_only"`
	Accepted                 bool                   `json:"accepted"`
	Persisted                bool                   `json:"persisted"`
}

// previewGmailModelInput lets the owner inspect the exact source transcript,
// local recipient, and model identity before creating a purpose-bound grant.
// It performs a metadata-only model scan and never calls inference.
func (h *Handler) previewGmailModelInput(w http.ResponseWriter, r *http.Request) {
	h.withGmailOwner(w, r, func(owner gmail.OwnerSession) {
		var request gmailModelGrantRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		request.ModelName = strings.TrimSpace(request.ModelName)
		request.ModelDigest = strings.TrimSpace(request.ModelDigest)
		if request.ModelName == "" || request.ModelDigest == "" {
			writeError(w, http.StatusBadRequest, "select one installed local model by its exact name and digest")
			return
		}
		if h.models == nil {
			writeError(w, http.StatusServiceUnavailable, "the local model catalog is unavailable; no Gmail content was analyzed")
			return
		}
		sourceRef := r.PathValue("sourceRef")
		source, thread, err := h.loadGmailStoredSource(r.Context(), owner, sourceRef)
		if errors.Is(err, gmail.ErrSourceNotFound) {
			writeError(w, http.StatusNotFound, "the selected Gmail source is not available to this owner")
			return
		}
		if err != nil {
			writeGmailSourceReadError(w, err)
			return
		}
		input, err := gmailModelInput(thread)
		if err != nil {
			writeGmailModelInputError(w, err)
			return
		}
		destinationURL, ok := currentGmailModelDestination(h.models)
		if !ok || destinationURL != learning.OllamaBaseURL {
			writeError(w, http.StatusServiceUnavailable, "the selected local model runtime is not the approved loopback destination; no Gmail content was analyzed")
			return
		}
		catalog, err := h.models.Scan(r.Context())
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "the local model catalog is unavailable; no Gmail content was analyzed")
			return
		}
		confirmedDestinationURL, hasDestination := currentGmailModelDestination(h.models)
		if !hasDestination || confirmedDestinationURL != destinationURL || confirmedDestinationURL != learning.OllamaBaseURL {
			writeError(w, http.StatusConflict, "the local model destination changed while previewing; prepare a new exact preview")
			return
		}
		model, ok := findModel(catalog, request.ModelName, request.ModelDigest)
		if !ok {
			writeError(w, http.StatusConflict, "the selected local model is unavailable with that exact digest")
			return
		}
		writeJSON(w, http.StatusOK, gmailModelPreviewResponse{
			SourceRef: sourceRef, GmailSourceSHA256: source.SHA256,
			ModelName: model.Name, ModelDigest: model.Digest,
			ModelInputSHA256: digestGmailModelInput(input), ModelInputBytes: len(input), ModelInput: string(input),
			Destination: gmailModelDestinationLabel, DestinationURL: destinationURL, Purpose: authority.LocalModelPurpose,
			ModelQualificationStatus: "not_qualified", ReviewOnly: true,
		})
	})
}

func (h *Handler) grantGmailModel(w http.ResponseWriter, r *http.Request) {
	h.withGmailOwner(w, r, func(owner gmail.OwnerSession) {
		var request gmailModelGrantRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		request.ModelName = strings.TrimSpace(request.ModelName)
		request.ModelDigest = strings.TrimSpace(request.ModelDigest)
		request.GmailSourceSHA256 = strings.TrimSpace(request.GmailSourceSHA256)
		request.ModelInputSHA256 = strings.TrimSpace(request.ModelInputSHA256)
		request.DestinationURL = strings.TrimSpace(request.DestinationURL)
		if request.ModelName == "" || request.ModelDigest == "" || !isSHA256Text(request.GmailSourceSHA256) ||
			!isSHA256Text(request.ModelInputSHA256) || request.DestinationURL == "" {
			writeError(w, http.StatusBadRequest, "grant consent must include the exact preview source, transcript, model, and destination")
			return
		}
		if h.grants == nil || h.models == nil {
			writeError(w, http.StatusServiceUnavailable, "the local model permission or runtime is unavailable; no Gmail content was analyzed")
			return
		}
		sourceRef := r.PathValue("sourceRef")
		source, thread, err := h.loadGmailStoredSource(r.Context(), owner, sourceRef)
		if errors.Is(err, gmail.ErrSourceNotFound) {
			writeError(w, http.StatusNotFound, "the selected Gmail source is not available to this owner")
			return
		}
		if err != nil {
			writeGmailSourceReadError(w, err)
			return
		}
		input, err := gmailModelInput(thread)
		if err != nil {
			writeGmailModelInputError(w, err)
			return
		}
		inputDigest := digestGmailModelInput(input)
		if source.SHA256 != request.GmailSourceSHA256 || inputDigest != request.ModelInputSHA256 {
			writeModelError(w, http.StatusConflict, "preview_changed", "the selected Gmail source or transcript changed after preview; review the current content again before granting access")
			return
		}
		destinationURL, ok := currentGmailModelDestination(h.models)
		if !ok || destinationURL != learning.OllamaBaseURL || destinationURL != request.DestinationURL {
			writeModelError(w, http.StatusConflict, "destination_changed", "the local inference destination changed after preview; review the current destination again before granting access")
			return
		}
		catalog, err := h.models.Scan(r.Context())
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "the local model catalog is unavailable; no Gmail content was analyzed")
			return
		}
		confirmedDestinationURL, hasDestination := currentGmailModelDestination(h.models)
		if !hasDestination || confirmedDestinationURL != destinationURL || confirmedDestinationURL != request.DestinationURL {
			writeModelError(w, http.StatusConflict, "destination_changed", "the local inference destination changed while granting; review the current destination again")
			return
		}
		model, ok := findModel(catalog, request.ModelName, request.ModelDigest)
		if !ok {
			writeError(w, http.StatusConflict, "the selected local model is unavailable with that exact digest")
			return
		}
		sourceID := gmailModelSourceID(sourceRef, thread.SHA256)
		grant, err := h.grants.GrantForPurposeAtDestination(sourceID, inputDigest, model.Name, model.Digest,
			authority.LocalModelPurpose, destinationURL)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "BHG could not retain the exact local-model permission; no inference was started")
			return
		}
		writeJSON(w, http.StatusCreated, gmailModelGrantResponse{
			Grant: grant, SourceRef: sourceRef, GmailSourceSHA256: source.SHA256,
			ModelInputSHA256: inputDigest, ModelInputBytes: len(input),
			Destination: gmailModelDestinationLabel, DestinationURL: destinationURL, Purpose: authority.LocalModelPurpose,
			ModelQualificationStatus: "not_qualified", ReviewOnly: true,
		})
	})
}

func (h *Handler) proposeGmailTerms(w http.ResponseWriter, r *http.Request) {
	h.withGmailOwner(w, r, func(owner gmail.OwnerSession) {
		var request gmailProposalRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		request.GrantID = strings.TrimSpace(request.GrantID)
		request.SourceRef = strings.TrimSpace(request.SourceRef)
		if h.grants == nil || h.models == nil {
			writeError(w, http.StatusServiceUnavailable, "the local model permission or runtime is unavailable; no Gmail content was analyzed")
			return
		}
		grant, ok := h.grants.Active(request.GrantID)
		if !ok || grant.Purpose != authority.LocalModelPurpose {
			writeGmailGrantInactiveError(w, grant)
			return
		}
		source, thread, err := h.loadGmailStoredSource(r.Context(), owner, request.SourceRef)
		if errors.Is(err, gmail.ErrSourceNotFound) {
			writeError(w, http.StatusNotFound, "the selected Gmail source is not available to this owner")
			return
		}
		if err != nil {
			writeGmailSourceReadError(w, err)
			return
		}
		input, err := gmailModelInput(thread)
		if err != nil {
			writeGmailModelInputError(w, err)
			return
		}
		inputDigest := digestGmailModelInput(input)
		sourceID := gmailModelSourceID(request.SourceRef, thread.SHA256)
		if grant.SourceID != sourceID || grant.SourceSHA256 != inputDigest {
			writeModelError(w, http.StatusConflict, "source_changed", "the selected Gmail message or exact model input changed after permission; review and authorize the current source again")
			return
		}
		destinationURL, hasDestination := currentGmailModelDestination(h.models)
		if !hasDestination || destinationURL != learning.OllamaBaseURL || destinationURL != grant.Destination {
			writeModelError(w, http.StatusConflict, "destination_changed", "the local inference destination changed after consent; review and authorize the current destination again")
			return
		}
		catalog, err := h.models.Scan(r.Context())
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "the local model runtime is unavailable; no proposal was generated")
			return
		}
		model, ok := findModel(catalog, grant.ModelName, grant.ModelDigest)
		if !ok {
			writeModelError(w, http.StatusConflict, "model_unavailable", "the granted local model is unavailable or its digest changed")
			return
		}
		currentDestinationURL, hasDestination := currentGmailModelDestination(h.models)
		if !hasDestination || currentDestinationURL != learning.OllamaBaseURL || currentDestinationURL != grant.Destination {
			writeModelError(w, http.StatusConflict, "destination_changed", "the local inference destination changed after consent; review and authorize the current destination again")
			return
		}
		current, active := h.grants.Active(request.GrantID)
		if !active || current.SourceID != sourceID || current.SourceSHA256 != inputDigest || current.ModelName != model.Name || current.ModelDigest != model.Digest || current.Destination != currentDestinationURL || current.Purpose != authority.LocalModelPurpose {
			writeGmailGrantInactiveError(w, current)
			return
		}
		if r.Context().Err() != nil {
			return
		}
		if err := h.grants.ConsumeActive(current); err != nil {
			latest, _ := h.grants.Active(request.GrantID)
			writeGmailGrantInactiveError(w, latest)
			return
		}
		batch, err := h.models.Propose(r.Context(), learning.ProposalInput{
			Model: model, Source: input, SourceID: sourceID, SourceSHA256: inputDigest,
		})
		if err != nil {
			writeGmailModelError(w, err)
			return
		}
		if r.Context().Err() != nil {
			return
		}
		latestSource, latestThread, err := h.loadGmailStoredSource(r.Context(), owner, request.SourceRef)
		if err != nil {
			writeModelError(w, http.StatusConflict, "source_changed", "the selected Gmail source could not be revalidated after local analysis; the proposal was discarded")
			return
		}
		latestInput, err := gmailModelInput(latestThread)
		if err != nil || latestSource.SourceRef != source.SourceRef || latestSource.SHA256 != source.SHA256 ||
			latestThread.SHA256 != thread.SHA256 || digestGmailModelInput(latestInput) != inputDigest ||
			gmailModelSourceID(request.SourceRef, latestThread.SHA256) != sourceID {
			writeModelError(w, http.StatusConflict, "source_changed", "the selected Gmail source or exact transcript changed during local analysis; the proposal was discarded")
			return
		}
		latestCatalog, err := h.models.Scan(r.Context())
		if err != nil || !latestCatalog.Available {
			writeModelError(w, http.StatusServiceUnavailable, "model_unavailable", "the exact local model could not be revalidated after analysis; the proposal was discarded")
			return
		}
		latestModel, found := findModel(latestCatalog, model.Name, model.Digest)
		if !found {
			writeModelError(w, http.StatusConflict, "model_unavailable", "the granted local model is no longer installed with the exact digest; the proposal was discarded")
			return
		}
		if !h.checkSourceProposalDestination(w, grant) {
			return
		}
		latestGrant, _ := h.grants.Active(request.GrantID)
		if latestGrant.RevokedAt != nil {
			writeModelError(w, http.StatusForbidden, "grant_revoked", "the exact Gmail source/model permission was revoked during inference; the proposal was discarded")
			return
		}
		if latestGrant.Status != "consumed" || latestGrant.ConsumedAt == nil ||
			!latestGrant.ConsumedAt.Before(latestGrant.ExpiresAt) ||
			!latestGrant.GrantedAt.Equal(current.GrantedAt) || !latestGrant.ExpiresAt.Equal(current.ExpiresAt) ||
			!sameSourceProposalGrant(latestGrant, current) {
			writeModelError(w, http.StatusForbidden, "grant_inactive", "the exact Gmail source/model permission expired or changed before proposal return; the proposal was discarded")
			return
		}
		for index := range batch.Candidates {
			candidate := &batch.Candidates[index]
			candidate.SourceID = sourceID
			candidate.SourceSHA256 = inputDigest
			candidate.ModelName = latestModel.Name
			candidate.ModelDigest = latestModel.Digest
			candidate.Status = "untrusted_proposal"
			candidate.ValueCheckStatus = learning.CheckProposalValueMarkersInSource(candidate.Value, candidate.Quote, input, candidate.StartByte, candidate.EndByte)
		}
		batch.ModelName = latestModel.Name
		response := gmailProposalResponse{
			SourceRef: request.SourceRef, GmailSourceSHA256: source.SHA256,
			ModelInputSHA256: inputDigest, ModelInput: string(input), Batch: batch,
			ModelQualificationStatus: "not_qualified", ReviewOnly: true,
			Accepted: false, Persisted: false,
		}
		err = h.grants.CommitConsumed(current, func() error {
			writeJSON(w, http.StatusOK, response)
			return nil
		})
		if errors.Is(err, authority.ErrGrantInactive) || errors.Is(err, authority.ErrGrantNotFound) {
			writeModelError(w, http.StatusForbidden, "grant_inactive", "the exact Gmail source/model permission expired, was revoked, or changed before the proposal could be returned")
			return
		}
		if err != nil {
			writeModelError(w, http.StatusInternalServerError, "proposal_retention_failed", "the local Gmail proposal could not be returned under its exact permission")
		}
	})
}

type localModelDestinationProvider interface {
	Destination() string
}

func currentLocalModelDestination(models learning.LocalModelProvider) (string, bool) {
	destinationProvider, ok := models.(localModelDestinationProvider)
	if !ok {
		return "", false
	}
	destination := strings.TrimSpace(destinationProvider.Destination())
	return destination, destination != ""
}

func currentGmailModelDestination(models learning.LocalModelProvider) (string, bool) {
	return currentLocalModelDestination(models)
}

func writeGmailGrantInactiveError(w http.ResponseWriter, grant authority.LocalModelGrant) {
	switch grant.Status {
	case "expired":
		writeModelError(w, http.StatusGone, "grant_expired", "the exact local-model consent expired; review the source and authorize it again")
	case "consumed":
		writeModelError(w, http.StatusConflict, "grant_replayed", "this exact local-model consent was already used; review the source and authorize a new run")
	case "revoked":
		writeModelError(w, http.StatusForbidden, "grant_revoked", "this exact local-model consent was revoked before inference")
	default:
		writeModelError(w, http.StatusForbidden, "grant_inactive", "an active local Gmail source/model review permission is required")
	}
}

func gmailModelInput(thread gmail.CapturedThread) ([]byte, error) {
	if len(thread.Messages) == 0 {
		return nil, errors.New("Gmail source has no reviewable messages")
	}
	var builder strings.Builder
	hasBody := false
	for index, message := range thread.Messages {
		if index > 0 {
			builder.WriteString("\n\n--- BHG MESSAGE BOUNDARY ---\n\n")
		}
		builder.WriteString("Subject: ")
		builder.WriteString(message.Subject)
		builder.WriteString("\nFrom: ")
		builder.WriteString(message.From)
		builder.WriteString("\nDate: ")
		builder.WriteString(message.Date.UTC().Format("2006-01-02T15:04:05.999999999Z"))
		builder.WriteString("\n\n")
		builder.WriteString(message.BodyText)
		if strings.TrimSpace(message.BodyText) != "" {
			hasBody = true
		}
	}
	input := []byte(builder.String())
	if !utf8.Valid(input) {
		return nil, errors.New("Gmail review text is not valid UTF-8")
	}
	if len(input) > learning.MaxLocalAnalysisBytes {
		return nil, fmt.Errorf("%w: limit is %d bytes", errGmailModelInputTooLarge, learning.MaxLocalAnalysisBytes)
	}
	if !hasBody {
		return nil, errGmailModelInputEmpty
	}
	return input, nil
}

func digestGmailModelInput(input []byte) string {
	digest := sha256.Sum256(input)
	return hex.EncodeToString(digest[:])
}

func gmailModelSourceID(sourceRef, rawDigest string) string {
	return gmailModelInputVersion + ":" + sourceRef + ":" + strings.ToLower(rawDigest)
}

func writeGmailModelInputError(w http.ResponseWriter, err error) {
	if errors.Is(err, errGmailModelInputTooLarge) {
		writeModelError(w, http.StatusRequestEntityTooLarge, "source_too_large", "the selected Gmail review transcript exceeds the 6 KiB local inference limit and was not sent")
		return
	}
	writeError(w, http.StatusUnprocessableEntity, "the selected Gmail source has no supported reviewable plain text; BHG did not call a model")
}

func writeGmailModelError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, learning.ErrSourceTooLarge):
		writeModelError(w, http.StatusRequestEntityTooLarge, "source_too_large", "the selected Gmail review transcript exceeds the 6 KiB local inference limit")
	case errors.Is(err, learning.ErrModelRequestTimeout), errors.Is(err, context.DeadlineExceeded):
		writeModelError(w, http.StatusGatewayTimeout, "model_timeout", "local Gmail analysis timed out; BHG retained no proposal automatically")
	case errors.Is(err, learning.ErrRuntimeUnavailable):
		writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "the local model runtime is unavailable")
	case errors.Is(err, learning.ErrModelOutputSchema):
		writeModelError(w, http.StatusBadGateway, "schema_mismatch", "the local model response did not match the proposal format")
	case errors.Is(err, learning.ErrModelResponseIncomplete):
		writeModelError(w, http.StatusBadGateway, "incomplete_response", "the local model response ended before a complete proposal was returned")
	case errors.Is(err, learning.ErrModelResponseTooLarge):
		writeModelError(w, http.StatusBadGateway, "response_too_large", "the local model response exceeded the allowed size")
	default:
		var statusError *learning.HTTPStatusError
		if errors.As(err, &statusError) {
			writeModelError(w, http.StatusBadGateway, "runtime_rejected_request", "the local model runtime rejected the Gmail review request")
			return
		}
		writeModelError(w, http.StatusBadGateway, "invalid_proposal_response", "the local model did not return a valid Gmail proposal batch")
	}
}
