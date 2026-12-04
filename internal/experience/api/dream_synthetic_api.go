package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/dream"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

type dreamSyntheticCreateRequest struct {
	FixtureID           string `json:"fixture_id"`
	ConfirmProposalOnly bool   `json:"confirm_proposal_only"`
}

type dreamSyntheticDecisionRequest struct {
	Decision             string `json:"decision"`
	ExpectedReviewSHA256 string `json:"expected_review_sha256"`
}

type dreamLocalModelEditRequest struct {
	ExpectedReviewSHA256 string `json:"expected_review_sha256"`
	Predicate            string `json:"predicate"`
	Value                string `json:"value"`
}

type dreamSyntheticProposalResponse struct {
	Boundary string         `json:"data_boundary"`
	Proposal dream.Proposal `json:"proposal"`
	Effects  dream.Effects  `json:"effects"`
}

type dreamSyntheticProposalListResponse struct {
	Boundary  string           `json:"data_boundary"`
	Proposals []dream.Proposal `json:"proposals"`
	Effects   dream.Effects    `json:"effects"`
}

type dreamLocalModelPreviewRequest struct {
	ModelName   string `json:"model_name"`
	ModelDigest string `json:"model_digest"`
}

type dreamLocalModelPreviewResponse struct {
	FixtureID                string `json:"fixture_id"`
	SourceID                 string `json:"source_id"`
	SourceFilename           string `json:"source_filename"`
	SourceSHA256             string `json:"source_sha256"`
	SourceSizeBytes          int    `json:"source_size_bytes"`
	SourceText               string `json:"source_text"`
	SelectedQuote            string `json:"selected_quote"`
	SelectedStartByte        int    `json:"selected_start_byte"`
	SelectedEndByte          int    `json:"selected_end_byte"`
	ModelName                string `json:"model_name"`
	ModelDigest              string `json:"model_digest"`
	Destination              string `json:"destination"`
	DestinationURL           string `json:"destination_url"`
	Purpose                  string `json:"purpose"`
	ModelQualificationStatus string `json:"model_qualification_status"`
	ReviewOnly               bool   `json:"review_only"`
}

type dreamLocalModelGrantRequest struct {
	SourceSHA256        string `json:"source_sha256"`
	ModelName           string `json:"model_name"`
	ModelDigest         string `json:"model_digest"`
	DestinationURL      string `json:"destination_url"`
	ConfirmExactRequest bool   `json:"confirm_exact_request"`
}

type dreamLocalModelGrantResponse struct {
	Grant                    authority.LocalModelGrant `json:"grant"`
	SourceID                 string                    `json:"source_id"`
	SourceSHA256             string                    `json:"source_sha256"`
	ModelName                string                    `json:"model_name"`
	ModelDigest              string                    `json:"model_digest"`
	Destination              string                    `json:"destination"`
	DestinationURL           string                    `json:"destination_url"`
	Purpose                  string                    `json:"purpose"`
	ModelQualificationStatus string                    `json:"model_qualification_status"`
	ReviewOnly               bool                      `json:"review_only"`
}

type dreamLocalModelAnalyzeRequest struct {
	GrantID string `json:"grant_id"`
}

type dreamLocalModelProposalResponse struct {
	DataBoundary             string                `json:"data_boundary"`
	Proposals                []dream.ModelProposal `json:"proposals"`
	Rejected                 int                   `json:"rejected"`
	Effects                  dream.Effects         `json:"effects"`
	ModelQualificationStatus string                `json:"model_qualification_status"`
	ReviewOnly               bool                  `json:"review_only"`
	Accepted                 bool                  `json:"accepted"`
	Persisted                bool                  `json:"persisted"`
}

type dreamLocalModelProposalListResponse struct {
	DataBoundary             string                `json:"data_boundary"`
	Proposals                []dream.ModelProposal `json:"proposals"`
	Effects                  dream.Effects         `json:"effects"`
	ModelQualificationStatus string                `json:"model_qualification_status"`
	ReviewOnly               bool                  `json:"review_only"`
}

// registerDreamSyntheticRoutes exposes a bounded synthetic proposal cycle.
// The integration owner mounts this registrar through the existing router;
// each route uses the same packaged owner-verification gate as other
// sensitive owner workflows.
func (h *Handler) registerDreamSyntheticRoutes(mux *http.ServeMux) {
	protected := func(pattern string, handler func(*dream.Cycle) http.HandlerFunc) {
		mux.Handle(pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if !h.requireSensitiveAuthorization(w, r) {
				return
			}
			cycle := h.currentDreamCycle()
			if cycle == nil {
				writeError(w, http.StatusServiceUnavailable, "the synthetic Dream review cycle is unavailable; no proposal was changed")
				return
			}
			handler(cycle)(w, r)
		}))
	}
	protected("GET /api/v1/dream/synthetic/proposals", h.listDreamSyntheticProposals)
	protected("POST /api/v1/dream/synthetic/proposals", h.createDreamSyntheticProposal)
	protected("POST /api/v1/dream/synthetic/proposals/{proposalID}/decision", h.decideDreamSyntheticProposal)
	protected("GET /api/v1/dream/synthetic/model-proposals", h.listDreamLocalModelProposals)
	protected("POST /api/v1/dream/synthetic/model-preview", h.previewDreamLocalModel)
	protected("POST /api/v1/dream/synthetic/model-grants", h.grantDreamLocalModel)
	protected("POST /api/v1/dream/synthetic/model-proposals", h.analyzeDreamLocalModel)
	protected("POST /api/v1/dream/synthetic/model-proposals/{proposalID}/edit", h.editDreamLocalModelProposal)
	protected("POST /api/v1/dream/synthetic/model-proposals/{proposalID}/decision", h.decideDreamLocalModelProposal)
}

func (h *Handler) previewDreamLocalModel(cycle *dream.Cycle) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request dreamLocalModelPreviewRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		request.ModelName = strings.TrimSpace(request.ModelName)
		request.ModelDigest = strings.TrimSpace(request.ModelDigest)
		if request.ModelName == "" || !isSHA256Text(request.ModelDigest) {
			writeError(w, http.StatusBadRequest, "choose one installed local model by its exact name and digest")
			return
		}
		if h.models == nil {
			writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "the local model inventory is unavailable; no Dream source was analyzed")
			return
		}
		evidence := dream.SyntheticAcceptedEvidence()
		source := dream.SyntheticSource()
		if !strings.EqualFold(evidence.SourceSHA256, digestLocalModelInput(source)) {
			writeModelError(w, http.StatusServiceUnavailable, "source_unavailable", "the fixed synthetic Dream source failed its integrity check")
			return
		}
		destinationURL, available := currentLocalModelDestination(h.models)
		if !available || destinationURL != learning.OllamaBaseURL {
			writeModelError(w, http.StatusServiceUnavailable, "destination_unavailable", "the fixed local Ollama destination is unavailable; no Dream source was analyzed")
			return
		}
		catalog, err := h.models.Scan(r.Context())
		if err != nil {
			if r.Context().Err() != nil {
				return
			}
			writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "local model metadata is unavailable; no Dream source was analyzed")
			return
		}
		if !catalog.Available {
			writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "local model metadata is unavailable; no Dream source was analyzed")
			return
		}
		confirmedDestination, stillAvailable := currentLocalModelDestination(h.models)
		if !stillAvailable || confirmedDestination != destinationURL || confirmedDestination != learning.OllamaBaseURL {
			writeModelError(w, http.StatusConflict, "destination_changed", "the local model destination changed while preparing the preview; prepare a new exact preview")
			return
		}
		model, ok := findModel(catalog, request.ModelName, request.ModelDigest)
		if !ok || !isDreamLocalModel(model) {
			writeModelError(w, http.StatusConflict, "model_unavailable", "the selected model is not installed with that exact digest")
			return
		}
		writeJSON(w, http.StatusOK, dreamLocalModelPreviewResponse{
			FixtureID: dream.SyntheticFixtureID, SourceID: evidence.SourceID, SourceFilename: evidence.SourceFilename,
			SourceSHA256: evidence.SourceSHA256, SourceSizeBytes: len(source), SourceText: string(source),
			SelectedQuote: evidence.Quote, SelectedStartByte: evidence.StartByte, SelectedEndByte: evidence.EndByte,
			ModelName: model.Name, ModelDigest: model.Digest, Destination: "local Ollama runtime at 127.0.0.1:11434",
			DestinationURL: destinationURL, Purpose: authority.LocalModelPurpose,
			ModelQualificationStatus: "not_qualified", ReviewOnly: true,
		})
	}
}

func (h *Handler) grantDreamLocalModel(cycle *dream.Cycle) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request dreamLocalModelGrantRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		request.SourceSHA256 = strings.TrimSpace(request.SourceSHA256)
		request.ModelName = strings.TrimSpace(request.ModelName)
		request.ModelDigest = strings.TrimSpace(request.ModelDigest)
		request.DestinationURL = strings.TrimSpace(request.DestinationURL)
		if !request.ConfirmExactRequest || !isSHA256Text(request.SourceSHA256) || request.ModelName == "" || !isSHA256Text(request.ModelDigest) || request.DestinationURL == "" {
			writeError(w, http.StatusBadRequest, "review and confirm the exact synthetic source, installed model, purpose, and local destination before granting")
			return
		}
		if cycle == nil || h.models == nil || h.grants == nil {
			writeModelError(w, http.StatusServiceUnavailable, "permission_unavailable", "the exact Dream model permission or local runtime is unavailable")
			return
		}
		evidence := dream.SyntheticAcceptedEvidence()
		if !strings.EqualFold(request.SourceSHA256, evidence.SourceSHA256) {
			writeModelError(w, http.StatusConflict, "source_changed", "the synthetic Dream source changed after preview; review the exact current source again")
			return
		}
		destinationURL, available := currentLocalModelDestination(h.models)
		if !available || destinationURL != learning.OllamaBaseURL || destinationURL != request.DestinationURL {
			writeModelError(w, http.StatusConflict, "destination_changed", "the local model destination changed after preview; review the exact destination again")
			return
		}
		catalog, err := h.models.Scan(r.Context())
		if err != nil {
			if r.Context().Err() != nil {
				return
			}
			writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "local model metadata is unavailable; no Dream grant was created")
			return
		}
		if !catalog.Available {
			writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "local model metadata is unavailable; no Dream grant was created")
			return
		}
		confirmedDestination, stillAvailable := currentLocalModelDestination(h.models)
		if !stillAvailable || confirmedDestination != destinationURL || confirmedDestination != request.DestinationURL {
			writeModelError(w, http.StatusConflict, "destination_changed", "the local model destination changed while granting; review it again before granting access")
			return
		}
		model, ok := findModel(catalog, request.ModelName, request.ModelDigest)
		if !ok || !isDreamLocalModel(model) {
			writeModelError(w, http.StatusConflict, "model_unavailable", "the selected model is not installed with that exact digest")
			return
		}
		grant, err := h.grants.GrantForPurposeAtDestination(evidence.SourceID, evidence.SourceSHA256, model.Name, model.Digest, authority.LocalModelPurpose, destinationURL)
		if err != nil {
			writeModelError(w, http.StatusServiceUnavailable, "permission_unavailable", "BHG could not retain the exact Dream model grant")
			return
		}
		writeJSON(w, http.StatusCreated, dreamLocalModelGrantResponse{
			Grant: grant, SourceID: evidence.SourceID, SourceSHA256: evidence.SourceSHA256,
			ModelName: model.Name, ModelDigest: model.Digest, Destination: "local Ollama runtime at 127.0.0.1:11434",
			DestinationURL: destinationURL, Purpose: authority.LocalModelPurpose,
			ModelQualificationStatus: "not_qualified", ReviewOnly: true,
		})
	}
}

func (h *Handler) analyzeDreamLocalModel(cycle *dream.Cycle) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request dreamLocalModelAnalyzeRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		request.GrantID = strings.TrimSpace(request.GrantID)
		if cycle == nil || h.models == nil || h.grants == nil {
			writeModelError(w, http.StatusServiceUnavailable, "permission_unavailable", "the exact Dream model permission or local runtime is unavailable")
			return
		}
		grant, active := h.grants.Active(request.GrantID)
		if !active || grant.Purpose != authority.LocalModelPurpose || grant.SourceID != dream.SyntheticAcceptedEvidence().SourceID {
			writeDreamModelGrantInactiveError(w, grant)
			return
		}
		evidence := dream.SyntheticAcceptedEvidence()
		source := dream.SyntheticSource()
		digest := digestLocalModelInput(source)
		if !strings.EqualFold(grant.SourceSHA256, digest) || !strings.EqualFold(evidence.SourceSHA256, digest) {
			writeModelError(w, http.StatusConflict, "source_changed", "the local grant does not match the exact synthetic Dream source")
			return
		}
		if !h.checkDreamLocalModelDestination(w, grant) {
			return
		}
		catalog, err := h.models.Scan(r.Context())
		if err != nil {
			if r.Context().Err() != nil {
				return
			}
			writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "local model metadata is unavailable; no Dream proposal was generated")
			return
		}
		if !catalog.Available {
			writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "local model metadata is unavailable; no Dream proposal was generated")
			return
		}
		if !h.checkDreamLocalModelDestination(w, grant) {
			return
		}
		model, ok := findModel(catalog, grant.ModelName, grant.ModelDigest)
		if !ok || !isDreamLocalModel(model) {
			writeModelError(w, http.StatusConflict, "model_unavailable", "the granted local model is unavailable or has changed")
			return
		}
		current, active := h.grants.Active(request.GrantID)
		if !active || !sameDreamModelGrant(current, grant) {
			writeDreamModelGrantInactiveError(w, current)
			return
		}
		if r.Context().Err() != nil {
			return
		}
		if err := h.grants.ConsumeActive(current); err != nil {
			latest, _ := h.grants.Active(request.GrantID)
			writeDreamModelGrantInactiveError(w, latest)
			return
		}
		batch, err := h.models.Propose(r.Context(), learning.ProposalInput{
			Model: model, Source: append([]byte(nil), source...), SourceID: evidence.SourceID, SourceSHA256: digest,
		})
		if r.Context().Err() != nil {
			return
		}
		if err != nil {
			writeModelError(w, http.StatusServiceUnavailable, "inference_failed", "the local Dream proposal run failed; no proposal was retained")
			return
		}
		latest, _ := h.grants.Active(request.GrantID)
		if latest.Status != "consumed" || latest.RevokedAt != nil || !sameDreamModelGrant(latest, current) {
			writeModelError(w, http.StatusForbidden, "grant_revoked", "the local Dream grant was revoked during inference; the result was not retained")
			return
		}
		if !h.checkDreamLocalModelDestination(w, grant) {
			return
		}
		if batch.ModelName != model.Name || len(batch.Candidates) > 5 {
			writeModelError(w, http.StatusBadGateway, "schema_mismatch", "the local model result did not match the approved model response bounds")
			return
		}
		candidates := make([]dream.ModelProposalCandidate, 0, len(batch.Candidates))
		for _, candidate := range batch.Candidates {
			candidates = append(candidates, dream.ModelProposalCandidate{
				Predicate: candidate.Predicate, Value: candidate.Value,
				ValueCheckStatus: learning.CheckProposalValueMarkersInSource(candidate.Value, candidate.Quote, source, candidate.StartByte, candidate.EndByte),
				Quote:            candidate.Quote, StartByte: candidate.StartByte, EndByte: candidate.EndByte,
				SourceID: candidate.SourceID, SourceSHA256: candidate.SourceSHA256,
				ModelName: candidate.ModelName, ModelDigest: candidate.ModelDigest, Status: candidate.Status,
			})
		}
		var proposals []dream.ModelProposal
		err = h.grants.CommitConsumed(current, func() error {
			var retainErr error
			proposals, retainErr = cycle.RetainModelProposalsContext(r.Context(), grant.ID, model.Name, model.Digest, candidates)
			return retainErr
		})
		if errors.Is(err, authority.ErrGrantInactive) || errors.Is(err, authority.ErrGrantNotFound) {
			latest, _ := h.grants.Active(request.GrantID)
			writeDreamModelGrantInactiveError(w, latest)
			return
		}
		if err != nil {
			writeModelError(w, http.StatusBadGateway, "schema_mismatch", "local model output failed BHG's exact synthetic-source review checks; no proposal was retained")
			return
		}
		effects := dream.BoundaryEffects()
		effects.ModelCalled = true
		boundary := dreamDataBoundary(cycle)
		writeJSON(w, http.StatusOK, dreamLocalModelProposalResponse{
			DataBoundary: boundary, Proposals: proposals, Rejected: batch.Rejected, Effects: effects,
			ModelQualificationStatus: "not_qualified", ReviewOnly: true, Accepted: false,
			Persisted: boundary == "privatepersonal_candidate_unqualified" && len(proposals) > 0,
		})
	}
}

func (h *Handler) listDreamLocalModelProposals(cycle *dream.Cycle) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		boundary := dreamDataBoundary(cycle)
		writeJSON(w, http.StatusOK, dreamLocalModelProposalListResponse{
			DataBoundary: boundary, Proposals: cycle.ListModelProposals(),
			Effects: dream.BoundaryEffects(), ModelQualificationStatus: "not_qualified", ReviewOnly: true,
		})
	}
}

func (h *Handler) decideDreamLocalModelProposal(cycle *dream.Cycle) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request dreamSyntheticDecisionRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		proposal, err := cycle.DecideModelProposalContext(r.Context(), r.PathValue("proposalID"), request.Decision, request.ExpectedReviewSHA256)
		if err != nil {
			writeDreamSyntheticError(w, err)
			return
		}
		boundary := dreamDataBoundary(cycle)
		writeJSON(w, http.StatusOK, dreamLocalModelProposalResponse{
			DataBoundary: boundary, Proposals: []dream.ModelProposal{proposal},
			Effects: dream.BoundaryEffects(), ModelQualificationStatus: "not_qualified", ReviewOnly: true,
			Accepted: false, Persisted: boundary == "privatepersonal_candidate_unqualified",
		})
	}
}

func (h *Handler) editDreamLocalModelProposal(cycle *dream.Cycle) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request dreamLocalModelEditRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		proposal, err := cycle.EditModelProposalContext(r.Context(),
			r.PathValue("proposalID"), request.ExpectedReviewSHA256, request.Predicate, request.Value,
		)
		if err != nil {
			writeDreamSyntheticError(w, err)
			return
		}
		boundary := dreamDataBoundary(cycle)
		writeJSON(w, http.StatusOK, dreamLocalModelProposalResponse{
			DataBoundary: boundary, Proposals: []dream.ModelProposal{proposal},
			Effects: dream.BoundaryEffects(), ModelQualificationStatus: "not_qualified", ReviewOnly: true,
			Accepted: false, Persisted: boundary == "privatepersonal_candidate_unqualified",
		})
	}
}

func (h *Handler) checkDreamLocalModelDestination(w http.ResponseWriter, grant authority.LocalModelGrant) bool {
	destination, available := currentLocalModelDestination(h.models)
	if available && destination == learning.OllamaBaseURL && destination == grant.Destination {
		return true
	}
	if h.grants != nil {
		_, _ = h.grants.Revoke(grant.ID)
	}
	writeModelError(w, http.StatusConflict, "destination_changed", "the approved Dream model destination changed; the grant was revoked before proposal retention")
	return false
}

func sameDreamModelGrant(current, expected authority.LocalModelGrant) bool {
	return current.ID == expected.ID && current.SourceID == expected.SourceID &&
		strings.EqualFold(current.SourceSHA256, expected.SourceSHA256) && current.ModelName == expected.ModelName &&
		strings.EqualFold(current.ModelDigest, expected.ModelDigest) && current.Destination == expected.Destination &&
		current.Purpose == expected.Purpose
}

func writeDreamModelGrantInactiveError(w http.ResponseWriter, grant authority.LocalModelGrant) {
	switch grant.Status {
	case "expired":
		writeModelError(w, http.StatusGone, "grant_expired", "the exact Dream local-model grant expired; review the synthetic source and authorize it again")
	case "consumed":
		writeModelError(w, http.StatusConflict, "grant_replayed", "this exact Dream local-model grant was already used; review and authorize a new run")
	case "revoked":
		writeModelError(w, http.StatusForbidden, "grant_revoked", "this exact Dream local-model grant was revoked before inference")
	default:
		writeModelError(w, http.StatusForbidden, "grant_inactive", "an active exact Dream source/model/destination grant is required")
	}
}

func digestLocalModelInput(input []byte) string {
	digest := sha256.Sum256(input)
	return hex.EncodeToString(digest[:])
}

func isDreamLocalModel(model learning.Model) bool {
	return model.Name != "" && !strings.Contains(strings.ToLower(model.Name), "cloud") &&
		model.SizeBytes > 0 && isSHA256Text(model.Digest)
}

func (h *Handler) listDreamSyntheticProposals(cycle *dream.Cycle) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, dreamSyntheticProposalListResponse{
			Boundary:  dreamDataBoundary(cycle),
			Proposals: cycle.List(),
			Effects:   dream.BoundaryEffects(),
		})
	}
}

func (h *Handler) createDreamSyntheticProposal(cycle *dream.Cycle) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request dreamSyntheticCreateRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if request.FixtureID != dream.SyntheticFixtureID || !request.ConfirmProposalOnly {
			writeError(w, http.StatusBadRequest, "choose the exact synthetic Dream fixture and confirm proposal-only review")
			return
		}
		proposal, created, err := cycle.CreateSyntheticProposalContext(r.Context())
		if err != nil {
			writeDreamSyntheticError(w, err)
			return
		}
		status := http.StatusOK
		if created {
			status = http.StatusCreated
		}
		writeJSON(w, status, dreamSyntheticProposalResponse{
			Boundary: dreamDataBoundary(cycle),
			Proposal: proposal,
			Effects:  dream.BoundaryEffects(),
		})
	}
}

func (h *Handler) decideDreamSyntheticProposal(cycle *dream.Cycle) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request dreamSyntheticDecisionRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		proposal, err := cycle.DecideContext(r.Context(), r.PathValue("proposalID"), request.Decision, request.ExpectedReviewSHA256)
		if err != nil {
			writeDreamSyntheticError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, dreamSyntheticProposalResponse{
			Boundary: dreamDataBoundary(cycle),
			Proposal: proposal,
			Effects:  dream.BoundaryEffects(),
		})
	}
}

func writeDreamSyntheticError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, dream.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "the synthetic proposal request is invalid")
	case errors.Is(err, dream.ErrNotFound):
		writeError(w, http.StatusNotFound, "the exact Dream proposal was not found in the configured data boundary")
	case errors.Is(err, dream.ErrDecisionConflict):
		writeError(w, http.StatusConflict, "the proposal already has a different owner decision")
	case errors.Is(err, dream.ErrStaleReview):
		writeError(w, http.StatusConflict, "the proposal review changed; refresh and review the exact current evidence and context before choosing again")
	case errors.Is(err, dream.ErrEditLimit):
		writeError(w, http.StatusInsufficientStorage, "the process-session Dream proposal edit history is full; review the current wording without adding another revision")
	case errors.Is(err, dream.ErrSessionFull):
		writeError(w, http.StatusInsufficientStorage, "the process-session Dream proposal list is full; restart BHG to clear it")
	default:
		writeError(w, http.StatusServiceUnavailable, "the synthetic Dream proposal cycle is unavailable")
	}
}
