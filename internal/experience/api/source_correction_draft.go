package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	watchregistry "github.com/DarthCeltic/brain-housing-group/internal/watch"
)

const (
	maxSourceCorrectionDrafts     = 100
	maxCorrectionWordingBytes     = 4096
	maxCorrectionWordingRunes     = 1000
	maxCorrectionQuoteBytes       = 2048
	maxCorrectionReviewChallenges = 32
)

var (
	errCorrectionDraftUnavailable  = errors.New("correction draft service unavailable")
	errCorrectionDraftStale        = errors.New("correction draft evidence is stale")
	errCorrectionDraftUnlinked     = errors.New("correction draft source pair is unlinked")
	errCorrectionDraftUnassessable = errors.New("correction draft evidence is incomplete or unassessable")
	errCorrectionDraftUnsupported  = errors.New("correction draft evidence is unsupported")
	errCorrectionDraftDuplicate    = errors.New("correction draft already exists")
	errCorrectionDraftLimit        = errors.New("correction draft session limit reached")
)

type sourceCorrectionDraftRequest struct {
	WatchPair             *watchregistry.CurrentChangedPair `json:"watch_pair,omitempty"`
	BaselineSHA256        string                            `json:"baseline_sha256"`
	ComparisonSHA256      string                            `json:"comparison_sha256"`
	AssertionVersion      int                               `json:"assertion_version"`
	AssertionSourceID     string                            `json:"assertion_source_id"`
	AssertionSourceSHA256 string                            `json:"assertion_source_sha256"`
	AssertionPath         []string                          `json:"assertion_path"`
	EvidenceStartByte     int                               `json:"evidence_start_byte"`
	EvidenceQuote         string                            `json:"evidence_quote"`
	ProposedWording       string                            `json:"proposed_wording"`
}

type sourceCorrectionEvidenceAnchor struct {
	SourceID     string `json:"source_id"`
	SourceSHA256 string `json:"source_sha256"`
	StartByte    int    `json:"start_byte"`
	ByteLength   int    `json:"byte_length"`
	QuoteSHA256  string `json:"quote_sha256"`
}

// sourceCorrectionDraft is an owner-entered, process-session proposal. It is
// intentionally disconnected from assertion mutation, approval, and execution.
type sourceCorrectionDraft struct {
	ID                       string                            `json:"id"`
	Status                   string                            `json:"status"`
	StaleReason              string                            `json:"stale_reason,omitempty"`
	CreatedAt                time.Time                         `json:"created_at"`
	SessionOnly              bool                              `json:"session_only"`
	ProposalOnly             bool                              `json:"proposal_only"`
	ProposedWording          string                            `json:"proposed_wording"`
	WatchPair                *watchregistry.CurrentChangedPair `json:"watch_pair,omitempty"`
	Baseline                 sourceImpactSource                `json:"baseline"`
	Comparison               sourceImpactSource                `json:"comparison"`
	ComparisonLineageStatus  string                            `json:"comparison_lineage_status"`
	LineageHistorySHA256     string                            `json:"lineage_history_sha256"`
	AssertionID              string                            `json:"assertion_id"`
	AssertionVersion         int                               `json:"assertion_version"`
	AssertionSHA256          string                            `json:"assertion_sha256"`
	AssertionSourceID        string                            `json:"assertion_source_id"`
	AssertionSourceSHA256    string                            `json:"assertion_source_sha256"`
	AssertionPath            []string                          `json:"assertion_path"`
	ComparisonPath           []string                          `json:"comparison_path"`
	EvidenceAnchor           sourceCorrectionEvidenceAnchor    `json:"evidence_anchor"`
	SourceTextIncluded       bool                              `json:"source_text_included"`
	EvidenceQuoteIncluded    bool                              `json:"evidence_quote_included"`
	LineageVerified          bool                              `json:"lineage_verified"`
	SemanticSupportAssessed  bool                              `json:"semantic_support_assessed"`
	AcceptedAssertionChanged bool                              `json:"accepted_assertion_changed"`
	ApprovalsInvalidated     bool                              `json:"approvals_invalidated"`
	SendAuthorized           bool                              `json:"send_authorized"`
	ProviderWritesEnabled    bool                              `json:"provider_writes_enabled"`
	ReviewDisposition        string                            `json:"review_disposition,omitempty"`
	ReviewedAt               *time.Time                        `json:"reviewed_at,omitempty"`
	ReviewActionSHA256       string                            `json:"review_action_sha256,omitempty"`
	ReviewActionEvidence     *authority.VerifiedActionEvidence `json:"review_action_evidence,omitempty"`
}

type sourceCorrectionDraftSession struct {
	mu         sync.RWMutex
	drafts     map[string]sourceCorrectionDraft
	challenges map[string]sourceCorrectionReviewChallenge
}

type sourceCorrectionReviewChallenge struct {
	DraftID   string
	Decision  string
	Action    authority.OwnerAction
	ExpiresAt time.Time
}

type sourceCorrectionReviewOptionsRequest struct {
	Decision           string `json:"decision"`
	ConfirmExactAction bool   `json:"confirm_exact_action"`
}

type sourceCorrectionReviewCompleteRequest struct {
	Decision   string          `json:"decision"`
	CeremonyID string          `json:"ceremony_id"`
	Assertion  json.RawMessage `json:"assertion"`
}

type sourceCorrectionReviewCancelRequest struct {
	Decision   string `json:"decision"`
	CeremonyID string `json:"ceremony_id"`
}

type sourceCorrectionDraftAPI struct {
	evidence          *evidence.Store
	session           *sourceCorrectionDraftSession
	ownerVerification ownerVerificationWorkflow
	watchRegistry     func() *watchregistry.SessionRegistry
}

type ownerActionProofVerifier interface {
	VerifyOwnerAction(context.Context, string, authority.OwnerAction, []byte) (authority.VerifiedOwnerAction, error)
}

// registerSourceCorrectionDraftRoutes mounts only the owner-verified,
// process-session proposal endpoints. Root mounts this alongside apiRoutes.
func (h *Handler) registerSourceCorrectionDraftRoutes(mux *http.ServeMux) {
	api := sourceCorrectionDraftAPI{
		evidence:          h.evidence,
		session:           &sourceCorrectionDraftSession{drafts: make(map[string]sourceCorrectionDraft), challenges: make(map[string]sourceCorrectionReviewChallenge)},
		ownerVerification: h.ownerVerification,
		watchRegistry:     func() *watchregistry.SessionRegistry { return h.watchSessionRegistry },
	}
	mux.HandleFunc("GET /api/v1/watch/correction-drafts", h.requireSensitiveAuthorizationFor(api.list))
	mux.HandleFunc("POST /api/v1/sources/{sourceID}/compare/{comparisonID}/assertions/{assertionID}/correction-drafts", h.requireSensitiveAuthorizationFor(api.create))
	mux.HandleFunc("POST /api/v1/watch/correction-drafts/{draftID}/review/options", h.requireSensitiveAuthorizationFor(api.reviewOptions))
	mux.HandleFunc("POST /api/v1/watch/correction-drafts/{draftID}/review/complete", h.requireSensitiveAuthorizationFor(api.completeReview))
	mux.HandleFunc("POST /api/v1/watch/correction-drafts/{draftID}/review/cancel", h.requireSensitiveAuthorizationFor(api.cancelReview))
}

func (api sourceCorrectionDraftAPI) list(w http.ResponseWriter, _ *http.Request) {
	if !api.ready(w) {
		return
	}

	api.session.mu.RLock()
	drafts := make([]sourceCorrectionDraft, 0, len(api.session.drafts))
	for _, draft := range api.session.drafts {
		drafts = append(drafts, draft)
	}
	api.session.mu.RUnlock()

	for index := range drafts {
		if drafts[index].Status == "pending_owner_review" {
			if reason := api.staleReason(drafts[index]); reason != "" {
				drafts[index].Status = "stale"
				drafts[index].StaleReason = reason
			}
		}
	}
	sort.Slice(drafts, func(i, j int) bool {
		if !drafts[i].CreatedAt.Equal(drafts[j].CreatedAt) {
			return drafts[i].CreatedAt.Before(drafts[j].CreatedAt)
		}
		return drafts[i].ID < drafts[j].ID
	})
	writeJSON(w, http.StatusOK, drafts)
}

func (api sourceCorrectionDraftAPI) create(w http.ResponseWriter, r *http.Request) {
	if !api.ready(w) {
		return
	}
	var request sourceCorrectionDraftRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	wording, err := normalizeCorrectionWording(request.ProposedWording)
	if err != nil {
		writeError(w, http.StatusBadRequest, "proposed wording must be valid, non-empty plain text within the session limit")
		return
	}
	request.ProposedWording = wording

	baselineID, comparisonID, assertionID := r.PathValue("sourceID"), r.PathValue("comparisonID"), r.PathValue("assertionID")
	registry := api.currentWatchRegistry()
	if registry != nil {
		if request.WatchPair == nil || request.WatchPair.BaselineSourceID != baselineID ||
			request.WatchPair.ComparisonSourceID != comparisonID ||
			request.WatchPair.BaselineSHA256 != request.BaselineSHA256 ||
			request.WatchPair.ComparisonSHA256 != request.ComparisonSHA256 {
			writeError(w, http.StatusConflict, "the exact latest Watch version pair is missing or mismatched; refresh Watch before preparing a proposal")
			return
		}
	} else if request.WatchPair != nil {
		writeError(w, http.StatusServiceUnavailable, "the session Watch registry is unavailable; no version-bound proposal was created")
		return
	}
	var draft sourceCorrectionDraft
	commit := func() error {
		var err error
		draft, err = api.buildDraft(baselineID, comparisonID, assertionID, request)
		if err != nil {
			return err
		}
		api.session.mu.Lock()
		defer api.session.mu.Unlock()
		if _, duplicate := api.session.drafts[draft.ID]; duplicate {
			return errCorrectionDraftDuplicate
		}
		if len(api.session.drafts) >= maxSourceCorrectionDrafts {
			return errCorrectionDraftLimit
		}
		// Recheck authoritative evidence while the exact Watch pair stays locked.
		if api.staleEvidenceReason(draft) != "" {
			return errCorrectionDraftStale
		}
		api.session.drafts[draft.ID] = draft
		return nil
	}
	if registry != nil {
		err = registry.WithCurrentChangedPair(*request.WatchPair, commit)
		if errors.Is(err, watchregistry.ErrRevisionConflict) || errors.Is(err, watchregistry.ErrInvalidRequest) {
			writeError(w, http.StatusConflict, "the exact latest Watch version pair changed; refresh Watch before preparing a proposal")
			return
		}
	} else {
		err = commit()
	}
	if err != nil {
		switch {
		case errors.Is(err, errCorrectionDraftDuplicate):
			writeError(w, http.StatusConflict, "an identical correction draft already exists in this BHG session")
		case errors.Is(err, errCorrectionDraftLimit):
			writeError(w, http.StatusTooManyRequests, "the process-session correction draft limit is reached")
		default:
			writeCorrectionDraftError(w, err)
		}
		return
	}
	writeJSON(w, http.StatusCreated, draft)
}

func (api sourceCorrectionDraftAPI) reviewOptions(w http.ResponseWriter, r *http.Request) {
	if !api.ready(w) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var request sourceCorrectionReviewOptionsRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.Decision != "reject" {
		writeCorrectionAcceptanceBlocked(w)
		return
	}
	if !request.ConfirmExactAction {
		writeError(w, http.StatusBadRequest, "review the exact correction proposal and confirm its rejection before starting fresh owner verification")
		return
	}
	ceremony, ok := api.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || ceremony == nil {
		writeError(w, http.StatusServiceUnavailable, "the service-owned exact-action owner-verification workflow is unavailable")
		return
	}
	draft, ok := api.currentDraft(r.PathValue("draftID"))
	if !ok || draft.Status != "pending_owner_review" {
		writeError(w, http.StatusConflict, "this correction proposal is missing, stale, or already reviewed; refresh Watch before acting")
		return
	}
	if reason := api.staleReason(draft); reason != "" {
		api.markDraftStale(draft.ID, reason)
		writeError(w, http.StatusConflict, "the exact source pair, assertion, lineage, or quote anchor changed; refresh Watch before reviewing this proposal")
		return
	}
	action, payload, evidenceJSON, err := correctionDispositionAction(draft, request.Decision)
	if err != nil {
		writeError(w, http.StatusConflict, "the exact correction review action could not be reconstructed")
		return
	}
	options, err := ceremony.BeginOwnerAction(r.Context(), action)
	if err != nil || options.Action != action || options.Options == nil || options.CeremonyID == "" || !time.Now().Before(options.ExpiresAt) {
		writeError(w, http.StatusConflict, "a fresh owner-verification challenge for this exact correction rejection could not be prepared")
		return
	}
	options.Payload = payload
	options.Evidence = evidenceJSON
	api.session.mu.Lock()
	defer api.session.mu.Unlock()
	now := time.Now().UTC()
	for id, challenge := range api.session.challenges {
		if !now.Before(challenge.ExpiresAt) {
			delete(api.session.challenges, id)
		}
	}
	if len(api.session.challenges) >= maxCorrectionReviewChallenges {
		_ = ceremony.CancelOwnerAction(r.Context(), options.CeremonyID, action)
		writeError(w, http.StatusTooManyRequests, "too many correction review challenges are pending; refresh and try again")
		return
	}
	current, exists := api.session.drafts[draft.ID]
	if !exists || current.Status != "pending_owner_review" || correctionDraftStateDigest(current) != correctionDraftStateDigest(draft) || api.staleEvidenceReason(current) != "" {
		_ = ceremony.CancelOwnerAction(r.Context(), options.CeremonyID, action)
		writeError(w, http.StatusConflict, "the correction proposal changed while the owner challenge was being prepared; refresh Watch before continuing")
		return
	}
	if _, duplicate := api.session.challenges[options.CeremonyID]; duplicate {
		_ = ceremony.CancelOwnerAction(r.Context(), options.CeremonyID, action)
		writeError(w, http.StatusConflict, "the owner-verification service reused a correction challenge identifier")
		return
	}
	api.session.challenges[options.CeremonyID] = sourceCorrectionReviewChallenge{
		DraftID: draft.ID, Decision: request.Decision, Action: action, ExpiresAt: options.ExpiresAt.UTC(),
	}
	writeJSON(w, http.StatusCreated, options)
}

func (api sourceCorrectionDraftAPI) completeReview(w http.ResponseWriter, r *http.Request) {
	if !api.ready(w) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var request sourceCorrectionReviewCompleteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.Decision != "reject" {
		writeCorrectionAcceptanceBlocked(w)
		return
	}
	if request.CeremonyID == "" || !validJSONCredential(request.Assertion) {
		writeError(w, http.StatusBadRequest, "a fresh correction review ceremony and WebAuthn assertion are required")
		return
	}
	ceremony, ceremonyOK := api.ownerVerification.(ownerActionCeremonyWorkflow)
	verifier, verifierOK := api.ownerVerification.(ownerActionProofVerifier)
	if !ceremonyOK || ceremony == nil || !verifierOK || verifier == nil {
		writeError(w, http.StatusServiceUnavailable, "the service-owned exact-action owner-verification workflow is unavailable")
		return
	}
	api.session.mu.RLock()
	challenge, exists := api.session.challenges[request.CeremonyID]
	api.session.mu.RUnlock()
	if !exists || challenge.DraftID != r.PathValue("draftID") || challenge.Decision != request.Decision || !time.Now().Before(challenge.ExpiresAt) {
		writeError(w, http.StatusConflict, "the correction review challenge is unknown, expired, or bound to a different action")
		return
	}
	draft, ok := api.currentDraft(challenge.DraftID)
	if !ok || draft.Status != "pending_owner_review" || api.staleReason(draft) != "" {
		api.discardReviewChallenge(r.Context(), ceremony, request.CeremonyID, challenge)
		writeError(w, http.StatusConflict, "the correction proposal became stale or was already reviewed; no owner disposition was recorded")
		return
	}
	currentAction, _, _, err := correctionDispositionAction(draft, request.Decision)
	if err != nil || currentAction != challenge.Action {
		api.discardReviewChallenge(r.Context(), ceremony, request.CeremonyID, challenge)
		writeError(w, http.StatusConflict, "the exact correction proposal changed after challenge preparation; no owner disposition was recorded")
		return
	}
	proof, err := verifier.VerifyOwnerAction(r.Context(), request.CeremonyID, challenge.Action, request.Assertion)
	if err != nil || !proof.Matches(challenge.Action) || proof.ChallengeID() != request.CeremonyID || !time.Now().Before(proof.ExpiresAt()) {
		api.session.mu.Lock()
		delete(api.session.challenges, request.CeremonyID)
		api.session.mu.Unlock()
		writeError(w, http.StatusConflict, "owner verification expired, was replayed, or no longer matched the current correction proposal; refresh before continuing")
		return
	}
	current, exists := api.currentDraft(challenge.DraftID)
	if !exists || current.Status != "pending_owner_review" || api.staleReason(current) != "" {
		api.session.mu.Lock()
		delete(api.session.challenges, request.CeremonyID)
		api.session.mu.Unlock()
		writeError(w, http.StatusConflict, "the correction proposal changed during owner verification; no disposition was recorded")
		return
	}
	actionAfterVerification, _, _, err := correctionDispositionAction(current, request.Decision)
	if err != nil || actionAfterVerification != challenge.Action {
		api.session.mu.Lock()
		delete(api.session.challenges, request.CeremonyID)
		api.session.mu.Unlock()
		writeError(w, http.StatusConflict, "the exact correction action changed during owner verification; no disposition was recorded")
		return
	}
	var result sourceCorrectionDraft
	finish := func() error {
		api.session.mu.Lock()
		defer api.session.mu.Unlock()
		stored, exists := api.session.drafts[challenge.DraftID]
		pending, challengeExists := api.session.challenges[request.CeremonyID]
		if !exists || !challengeExists || pending.Action != challenge.Action || stored.Status != "pending_owner_review" ||
			correctionDraftStateDigest(stored) != correctionDraftStateDigest(current) || api.staleEvidenceReason(stored) != "" {
			return errCorrectionDraftStale
		}
		now := time.Now().UTC()
		proofEvidence := proof.Evidence()
		stored.Status = "rejected"
		stored.ReviewDisposition = "rejected"
		stored.ReviewedAt = &now
		stored.ReviewActionSHA256 = proofEvidence.ActionSHA256
		stored.ReviewActionEvidence = &proofEvidence
		api.session.drafts[stored.ID] = stored
		delete(api.session.challenges, request.CeremonyID)
		result = stored
		return nil
	}
	registry := api.currentWatchRegistry()
	if registry != nil && current.WatchPair != nil {
		err = registry.WithCurrentChangedPair(*current.WatchPair, finish)
	} else if registry != nil || current.WatchPair != nil {
		err = errCorrectionDraftStale
	} else {
		err = finish()
	}
	if err != nil {
		api.session.mu.Lock()
		delete(api.session.challenges, request.CeremonyID)
		api.session.mu.Unlock()
		writeError(w, http.StatusConflict, "the correction proposal changed before its session disposition was recorded; refresh before continuing")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (api sourceCorrectionDraftAPI) cancelReview(w http.ResponseWriter, r *http.Request) {
	if !api.ready(w) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var request sourceCorrectionReviewCancelRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.Decision != "reject" || request.CeremonyID == "" {
		writeError(w, http.StatusBadRequest, "the current exact correction review challenge is required")
		return
	}
	ceremony, ok := api.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || ceremony == nil {
		writeError(w, http.StatusServiceUnavailable, "the service-owned exact-action owner-verification workflow is unavailable")
		return
	}
	api.session.mu.RLock()
	challenge, exists := api.session.challenges[request.CeremonyID]
	api.session.mu.RUnlock()
	if !exists || challenge.DraftID != r.PathValue("draftID") || challenge.Decision != request.Decision ||
		ceremony.CancelOwnerAction(r.Context(), request.CeremonyID, challenge.Action) != nil {
		writeError(w, http.StatusConflict, "the exact correction review challenge is unavailable and will expire automatically")
		return
	}
	api.session.mu.Lock()
	delete(api.session.challenges, request.CeremonyID)
	api.session.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (api sourceCorrectionDraftAPI) currentDraft(id string) (sourceCorrectionDraft, bool) {
	api.session.mu.RLock()
	draft, ok := api.session.drafts[id]
	api.session.mu.RUnlock()
	return draft, ok
}

func (api sourceCorrectionDraftAPI) markDraftStale(id, reason string) {
	api.session.mu.Lock()
	defer api.session.mu.Unlock()
	if draft, ok := api.session.drafts[id]; ok && draft.Status == "pending_owner_review" {
		draft.Status, draft.StaleReason = "stale", reason
		api.session.drafts[id] = draft
	}
}

func (api sourceCorrectionDraftAPI) discardReviewChallenge(ctx context.Context, ceremony ownerActionCeremonyWorkflow, id string, challenge sourceCorrectionReviewChallenge) {
	_ = ceremony.CancelOwnerAction(ctx, id, challenge.Action)
	api.session.mu.Lock()
	delete(api.session.challenges, id)
	api.session.mu.Unlock()
}

func writeCorrectionAcceptanceBlocked(w http.ResponseWriter) {
	writeError(w, http.StatusConflict, "acceptance is unavailable: the evidence source cannot atomically persist the exact owner-action proof with a new assertion and selective approval invalidation. The proposal remains review-only; no accepted fact or provider state changed")
}

type correctionDispositionPayload struct {
	DraftID               string `json:"draft_id"`
	Decision              string `json:"decision"`
	ProposedWordingSHA256 string `json:"proposed_wording_sha256"`
	Effect                string `json:"effect"`
}

type correctionDispositionEvidence struct {
	WatchPair          *watchregistry.CurrentChangedPair `json:"watch_pair,omitempty"`
	Baseline           sourceImpactSource                `json:"baseline"`
	Comparison         sourceImpactSource                `json:"comparison"`
	AssertionID        string                            `json:"assertion_id"`
	AssertionVersion   int                               `json:"assertion_version"`
	AssertionSHA256    string                            `json:"assertion_sha256"`
	AssertionSourceID  string                            `json:"assertion_source_id"`
	AssertionSourceSHA string                            `json:"assertion_source_sha256"`
	AssertionPath      []string                          `json:"assertion_path"`
	ComparisonPath     []string                          `json:"comparison_path"`
	LineageHistorySHA  string                            `json:"lineage_history_sha256"`
	EvidenceAnchor     sourceCorrectionEvidenceAnchor    `json:"evidence_anchor"`
}

func correctionDispositionAction(draft sourceCorrectionDraft, decision string) (authority.OwnerAction, json.RawMessage, json.RawMessage, error) {
	if decision != "reject" || draft.ID == "" || draft.AssertionID == "" || draft.AssertionVersion < 1 ||
		!validCorrectionDigest(draft.Baseline.SHA256) || !validCorrectionDigest(draft.Comparison.SHA256) ||
		!validCorrectionDigest(draft.AssertionSHA256) || !validCorrectionDigest(draft.AssertionSourceSHA256) ||
		!validCorrectionDigest(draft.LineageHistorySHA256) || !validCorrectionDigest(draft.EvidenceAnchor.SourceSHA256) ||
		!validCorrectionDigest(draft.EvidenceAnchor.QuoteSHA256) {
		return authority.OwnerAction{}, nil, nil, errors.New("correction disposition binding is incomplete")
	}
	wordingDigest := sha256.Sum256([]byte(draft.ProposedWording))
	payload, err := json.Marshal(correctionDispositionPayload{
		DraftID: draft.ID, Decision: decision, ProposedWordingSHA256: hex.EncodeToString(wordingDigest[:]),
		Effect: "reject proposal only; accepted assertion, history, approvals, and provider state remain unchanged",
	})
	if err != nil {
		return authority.OwnerAction{}, nil, nil, err
	}
	evidenceJSON, err := json.Marshal(correctionDispositionEvidence{
		WatchPair: draft.WatchPair,
		Baseline:  draft.Baseline, Comparison: draft.Comparison, AssertionID: draft.AssertionID,
		AssertionVersion: draft.AssertionVersion, AssertionSHA256: draft.AssertionSHA256,
		AssertionSourceID: draft.AssertionSourceID, AssertionSourceSHA: draft.AssertionSourceSHA256,
		AssertionPath: append([]string(nil), draft.AssertionPath...), ComparisonPath: append([]string(nil), draft.ComparisonPath...),
		LineageHistorySHA: draft.LineageHistorySHA256, EvidenceAnchor: draft.EvidenceAnchor,
	})
	if err != nil {
		return authority.OwnerAction{}, nil, nil, err
	}
	payloadDigest := sha256.Sum256(payload)
	evidenceDigest := sha256.Sum256(evidenceJSON)
	actionID := "watch-correction:" + draft.ID + ":" + decision
	if len(actionID) > 256 {
		return authority.OwnerAction{}, nil, nil, errors.New("correction draft id exceeds exact-action bounds")
	}
	action := authority.OwnerAction{
		ActionID: actionID, Operation: "watch.correction.reject", AccountIdentity: "assertion:" + draft.AssertionID,
		PayloadSHA256: hex.EncodeToString(payloadDigest[:]), EvidenceSHA256: hex.EncodeToString(evidenceDigest[:]),
		PolicyID: "bhg.watch.correction-disposition.v1", PolicyVersion: 1,
	}
	return action, payload, evidenceJSON, nil
}

func correctionDraftStateDigest(draft sourceCorrectionDraft) string {
	encoded, err := json.Marshal(draft)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func validCorrectionDigest(value string) bool {
	if len(value) != sha256.Size*2 || value != strings.ToLower(value) {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func (api sourceCorrectionDraftAPI) ready(w http.ResponseWriter) bool {
	if api.evidence == nil || api.session == nil {
		writeCorrectionDraftError(w, errCorrectionDraftUnavailable)
		return false
	}
	return true
}

func (api sourceCorrectionDraftAPI) currentWatchRegistry() *watchregistry.SessionRegistry {
	if api.watchRegistry == nil {
		return nil
	}
	return api.watchRegistry()
}

func (api sourceCorrectionDraftAPI) buildDraft(baselineID, comparisonID, assertionID string, request sourceCorrectionDraftRequest) (sourceCorrectionDraft, error) {
	comparison, err := api.evidence.CompareSources(baselineID, comparisonID)
	if err != nil {
		return sourceCorrectionDraft{}, err
	}
	if comparison.ContentStatus != "changed" {
		return sourceCorrectionDraft{}, errCorrectionDraftStale
	}
	if comparison.BaselineAssertionsCapped {
		return sourceCorrectionDraft{}, errCorrectionDraftUnassessable
	}
	if request.BaselineSHA256 != comparison.Baseline.SHA256 || request.ComparisonSHA256 != comparison.Comparison.SHA256 {
		return sourceCorrectionDraft{}, errCorrectionDraftStale
	}

	lineage, err := api.evidence.PreviewSourceLineage(baselineID)
	if err != nil {
		return sourceCorrectionDraft{}, err
	}
	if lineage.DescendantsTruncated || lineage.AssertionsTruncated {
		return sourceCorrectionDraft{}, errCorrectionDraftUnassessable
	}
	if lineage.LineageVerified || lineage.RootSourceID != baselineID {
		return sourceCorrectionDraft{}, errCorrectionDraftUnassessable
	}
	var comparisonPath []string
	for _, descendant := range lineage.Descendants {
		if descendant.SourceID == comparisonID {
			comparisonPath = append([]string(nil), descendant.Path...)
			break
		}
	}
	if len(comparisonPath) == 0 {
		return sourceCorrectionDraft{}, errCorrectionDraftUnlinked
	}

	var reference *evidence.SourceLineageAssertionReference
	for index := range lineage.Assertions {
		if lineage.Assertions[index].AssertionID == assertionID {
			reference = &lineage.Assertions[index]
			break
		}
	}
	if reference == nil {
		return sourceCorrectionDraft{}, errCorrectionDraftUnsupported
	}
	if !sameCorrectionPath(request.AssertionPath, reference.Path) {
		return sourceCorrectionDraft{}, errCorrectionDraftStale
	}
	if !pathAffectedByComparison(reference.Path, baselineID, comparisonID) {
		return sourceCorrectionDraft{}, errCorrectionDraftUnsupported
	}

	overview := api.evidence.Overview()
	lineageHistorySHA256, err := correctionLineageHistoryDigest(overview, comparisonPath, reference.Path)
	if err != nil {
		return sourceCorrectionDraft{}, fmt.Errorf("digest correction lineage history: %w", err)
	}
	assertion, ok := currentOwnerAcceptedAssertion(overview, assertionID)
	if !ok || assertion.Version != reference.Version || assertion.SourceID != reference.SourceID || assertion.SourceSHA256 != reference.SourceSHA256 ||
		request.AssertionVersion != assertion.Version || request.AssertionSourceID != assertion.SourceID || request.AssertionSourceSHA256 != assertion.SourceSHA256 {
		return sourceCorrectionDraft{}, errCorrectionDraftStale
	}
	if isSupersededAssertion(overview, assertion.ID) {
		return sourceCorrectionDraft{}, errCorrectionDraftStale
	}
	if err := verifyCorrectionAssertionEvidence(api.evidence, overview, assertion); err != nil {
		return sourceCorrectionDraft{}, err
	}

	anchor, err := verifyCorrectionEvidenceAnchor(api.evidence, comparison.Comparison, request.EvidenceStartByte, request.EvidenceQuote)
	if err != nil {
		return sourceCorrectionDraft{}, err
	}
	if strings.EqualFold(strings.TrimSpace(assertion.Value), strings.TrimSpace(request.ProposedWording)) {
		return sourceCorrectionDraft{}, errCorrectionDraftUnsupported
	}

	assertionSHA, err := digestAssertion(assertion)
	if err != nil {
		return sourceCorrectionDraft{}, fmt.Errorf("digest current assertion: %w", err)
	}
	draft := sourceCorrectionDraft{
		Status: "pending_owner_review", SessionOnly: true, ProposalOnly: true,
		ProposedWording:         request.ProposedWording,
		WatchPair:               request.WatchPair,
		Baseline:                sourceImpactSource{ID: comparison.Baseline.ID, SHA256: comparison.Baseline.SHA256},
		Comparison:              sourceImpactSource{ID: comparison.Comparison.ID, SHA256: comparison.Comparison.SHA256},
		ComparisonLineageStatus: "declared", LineageHistorySHA256: lineageHistorySHA256,
		AssertionID: assertion.ID, AssertionVersion: assertion.Version, AssertionSHA256: assertionSHA,
		AssertionSourceID: assertion.SourceID, AssertionSourceSHA256: assertion.SourceSHA256,
		AssertionPath:  append([]string(nil), reference.Path...),
		ComparisonPath: comparisonPath,
		EvidenceAnchor: anchor, SourceTextIncluded: false, EvidenceQuoteIncluded: false,
		LineageVerified: false, SemanticSupportAssessed: false,
		AcceptedAssertionChanged: false, ApprovalsInvalidated: false, SendAuthorized: false, ProviderWritesEnabled: false,
		CreatedAt: time.Now().UTC(),
	}
	draft.ID = correctionDraftID(draft)
	return draft, nil
}

func (api sourceCorrectionDraftAPI) staleReason(draft sourceCorrectionDraft) string {
	registry := api.currentWatchRegistry()
	if registry != nil {
		if draft.WatchPair == nil || !registry.CurrentChangedPairMatches(*draft.WatchPair) {
			return "watch_version_pair_changed"
		}
	} else if draft.WatchPair != nil {
		return "watch_registry_unavailable"
	}
	return api.staleEvidenceReason(draft)
}

func (api sourceCorrectionDraftAPI) staleEvidenceReason(draft sourceCorrectionDraft) string {
	comparison, err := api.evidence.CompareSources(draft.Baseline.ID, draft.Comparison.ID)
	if err != nil || comparison.ContentStatus != "changed" || comparison.Baseline.SHA256 != draft.Baseline.SHA256 || comparison.Comparison.SHA256 != draft.Comparison.SHA256 || comparison.BaselineAssertionsCapped {
		return "source_pair_changed_or_unassessable"
	}
	lineage, err := api.evidence.PreviewSourceLineage(draft.Baseline.ID)
	if err != nil || lineage.DescendantsTruncated || lineage.AssertionsTruncated || lineage.LineageVerified {
		return "lineage_changed_or_unassessable"
	}
	var comparisonPath []string
	for _, descendant := range lineage.Descendants {
		if descendant.SourceID == draft.Comparison.ID {
			comparisonPath = append([]string(nil), descendant.Path...)
			break
		}
	}
	if len(comparisonPath) == 0 {
		return "comparison_no_longer_linked"
	}
	if !sameCorrectionPath(comparisonPath, draft.ComparisonPath) {
		return "comparison_lineage_changed"
	}
	var reference *evidence.SourceLineageAssertionReference
	for index := range lineage.Assertions {
		if lineage.Assertions[index].AssertionID == draft.AssertionID {
			reference = &lineage.Assertions[index]
			break
		}
	}
	if reference == nil || reference.Version != draft.AssertionVersion || reference.SourceID != draft.AssertionSourceID ||
		reference.SourceSHA256 != draft.AssertionSourceSHA256 || !sameCorrectionPath(reference.Path, draft.AssertionPath) ||
		!pathAffectedByComparison(reference.Path, draft.Baseline.ID, draft.Comparison.ID) {
		return "affected_assertion_changed_or_unlinked"
	}
	overview := api.evidence.Overview()
	lineageHistorySHA256, err := correctionLineageHistoryDigest(overview, comparisonPath, reference.Path)
	if err != nil || lineageHistorySHA256 != draft.LineageHistorySHA256 {
		return "lineage_history_changed"
	}
	assertion, ok := currentOwnerAcceptedAssertion(overview, draft.AssertionID)
	if !ok || assertion.Version != draft.AssertionVersion || assertion.SourceID != draft.AssertionSourceID || assertion.SourceSHA256 != draft.AssertionSourceSHA256 || isSupersededAssertion(overview, assertion.ID) {
		return "affected_assertion_no_longer_current"
	}
	assertionSHA, err := digestAssertion(assertion)
	if err != nil || assertionSHA != draft.AssertionSHA256 {
		return "affected_assertion_changed"
	}
	if err := verifyCorrectionAssertionEvidence(api.evidence, overview, assertion); err != nil {
		return "assertion_evidence_unavailable"
	}
	anchorSource, err := api.evidence.Detail(draft.EvidenceAnchor.SourceID)
	if err != nil || anchorSource.Source.SHA256 != draft.EvidenceAnchor.SourceSHA256 || anchorSource.Source.ID != draft.Comparison.ID {
		return "evidence_anchor_source_changed"
	}
	content := []byte(anchorSource.Text)
	start := draft.EvidenceAnchor.StartByte
	length := draft.EvidenceAnchor.ByteLength
	if start < 0 || length <= 0 || start > len(content) || length > len(content)-start ||
		!utf8.Valid(content[:start]) || !utf8.Valid(content[:start+length]) {
		return "evidence_anchor_changed_or_unassessable"
	}
	quote := content[start : start+length]
	quoteSHA := sha256.Sum256(quote)
	quoteStart, unique := uniqueCorrectionQuote(content, quote)
	if hex.EncodeToString(quoteSHA[:]) != draft.EvidenceAnchor.QuoteSHA256 || !unique || quoteStart != start {
		return "evidence_anchor_changed_or_ambiguous"
	}
	return ""
}

func sameCorrectionPath(left, right []string) bool {
	if len(left) == 0 || len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func correctionLineageHistoryDigest(overview evidence.Overview, paths ...[]string) (string, error) {
	sourceIDs := make(map[string]struct{})
	pathSnapshot := make([][]string, 0, len(paths))
	for _, path := range paths {
		pathCopy := append([]string(nil), path...)
		pathSnapshot = append(pathSnapshot, pathCopy)
		for _, sourceID := range pathCopy {
			if sourceID != "" {
				sourceIDs[sourceID] = struct{}{}
			}
		}
	}
	events := make([]evidence.SourceLineageEvent, 0)
	for _, event := range overview.SourceLineageEvents {
		if _, relevant := sourceIDs[event.SourceID]; relevant {
			events = append(events, event)
		}
	}
	data, err := json.Marshal(struct {
		Paths  [][]string                    `json:"paths"`
		Events []evidence.SourceLineageEvent `json:"events"`
	}{Paths: pathSnapshot, Events: events})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

func pathAffectedByComparison(path []string, baselineID, comparisonID string) bool {
	if len(path) == 0 || path[0] != baselineID {
		return false
	}
	if len(path) == 1 {
		return true
	}
	for _, sourceID := range path[1:] {
		if sourceID == comparisonID {
			return true
		}
	}
	return false
}

func currentOwnerAcceptedAssertion(overview evidence.Overview, assertionID string) (evidence.Assertion, bool) {
	var assertion evidence.Assertion
	found := false
	for _, candidate := range overview.Assertions {
		if candidate.ID == assertionID {
			assertion = candidate
			found = true
			break
		}
	}
	if !found || assertion.OwnerValidation != "accepted_by_owner" {
		return evidence.Assertion{}, false
	}
	for _, retraction := range overview.AssertionRetractions {
		if retraction.AssertionID == assertionID {
			return evidence.Assertion{}, false
		}
	}
	return assertion, true
}

func verifyCorrectionAssertionEvidence(store *evidence.Store, overview evidence.Overview, assertion evidence.Assertion) error {
	var span evidence.Span
	spanFound := false
	for _, candidate := range overview.Spans {
		if candidate.ID == assertion.EvidenceSpanID {
			span = candidate
			spanFound = true
			break
		}
	}
	if !spanFound || span.SourceID != assertion.SourceID || span.EndByte <= span.StartByte || len(span.Quote) == 0 {
		return errCorrectionDraftUnsupported
	}
	if len(span.Quote) > evidence.MaxSourceComparisonQuoteBytes {
		return errCorrectionDraftUnassessable
	}
	detail, err := store.Detail(assertion.SourceID)
	if err != nil {
		return err
	}
	content := []byte(detail.Text)
	digest := sha256.Sum256(content)
	if detail.Source.ID != assertion.SourceID || detail.Source.SHA256 != assertion.SourceSHA256 ||
		detail.Source.ByteLength != len(content) || hex.EncodeToString(digest[:]) != assertion.SourceSHA256 {
		return errCorrectionDraftStale
	}
	if span.StartByte < 0 || span.EndByte > len(content) || !utf8.Valid(content[:span.StartByte]) || !utf8.Valid(content[:span.EndByte]) ||
		string(content[span.StartByte:span.EndByte]) != span.Quote {
		return errCorrectionDraftUnsupported
	}
	return nil
}

func isSupersededAssertion(overview evidence.Overview, targetID string) bool {
	byID := make(map[string]evidence.Assertion, len(overview.Assertions))
	retracted := make(map[string]struct{}, len(overview.AssertionRetractions))
	for _, assertion := range overview.Assertions {
		byID[assertion.ID] = assertion
	}
	for _, retraction := range overview.AssertionRetractions {
		retracted[retraction.AssertionID] = struct{}{}
	}
	for _, candidate := range overview.Assertions {
		if candidate.ID == targetID || candidate.OwnerValidation != "accepted_by_owner" {
			continue
		}
		if _, inactive := retracted[candidate.ID]; inactive {
			continue
		}
		seen := make(map[string]struct{})
		for predecessorID := candidate.SupersedesAssertion; predecessorID != ""; {
			if predecessorID == targetID {
				return true
			}
			if _, duplicate := seen[predecessorID]; duplicate {
				break
			}
			seen[predecessorID] = struct{}{}
			predecessor, ok := byID[predecessorID]
			if !ok {
				break
			}
			predecessorID = predecessor.SupersedesAssertion
		}
	}
	return false
}

func verifyCorrectionEvidenceAnchor(store *evidence.Store, comparison evidence.Source, start int, quote string) (sourceCorrectionEvidenceAnchor, error) {
	quoteBytes := []byte(quote)
	if len(quoteBytes) == 0 || len(quoteBytes) > maxCorrectionQuoteBytes || !utf8.ValidString(quote) || strings.TrimSpace(quote) == "" || start < 0 {
		return sourceCorrectionEvidenceAnchor{}, errCorrectionDraftUnsupported
	}
	detail, err := store.Detail(comparison.ID)
	if err != nil {
		return sourceCorrectionEvidenceAnchor{}, err
	}
	content := []byte(detail.Text)
	if detail.Source.SHA256 != comparison.SHA256 || start > len(content) || len(quoteBytes) > len(content)-start ||
		!utf8.Valid(content[:start]) || !utf8.Valid(content[:start+len(quoteBytes)]) {
		return sourceCorrectionEvidenceAnchor{}, errCorrectionDraftUnsupported
	}
	quoteStart, unique := uniqueCorrectionQuote(content, quoteBytes)
	if !bytes.Equal(content[start:start+len(quoteBytes)], quoteBytes) || !unique || quoteStart != start {
		return sourceCorrectionEvidenceAnchor{}, errCorrectionDraftUnsupported
	}
	quoteSHA := sha256.Sum256(quoteBytes)
	return sourceCorrectionEvidenceAnchor{
		SourceID: comparison.ID, SourceSHA256: comparison.SHA256, StartByte: start,
		ByteLength: len(quoteBytes), QuoteSHA256: hex.EncodeToString(quoteSHA[:]),
	}, nil
}

func uniqueCorrectionQuote(content, quote []byte) (int, bool) {
	if len(quote) == 0 {
		return -1, false
	}
	first := bytes.Index(content, quote)
	if first < 0 {
		return -1, false
	}
	if bytes.Index(content[first+1:], quote) >= 0 {
		return first, false
	}
	return first, true
}

func normalizeCorrectionWording(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > maxCorrectionWordingBytes || !utf8.ValidString(value) || utf8.RuneCountInString(value) > maxCorrectionWordingRunes {
		return "", errCorrectionDraftUnsupported
	}
	for _, char := range value {
		if unicode.IsControl(char) && char != '\n' && char != '\t' {
			return "", errCorrectionDraftUnsupported
		}
	}
	return value, nil
}

func digestAssertion(assertion evidence.Assertion) (string, error) {
	data, err := json.Marshal(assertion)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

func correctionDraftID(draft sourceCorrectionDraft) string {
	key := struct {
		WatchPair         *watchregistry.CurrentChangedPair `json:"watch_pair,omitempty"`
		BaselineID        string
		BaselineSHA256    string
		ComparisonID      string
		ComparisonSHA256  string
		LineageHistory    string
		AssertionID       string
		AssertionVersion  int
		AssertionSHA256   string
		AssertionPath     []string
		ComparisonPath    []string
		ProposedWording   string
		AnchorStartByte   int
		AnchorByteLength  int
		AnchorQuoteSHA256 string
	}{
		WatchPair:  draft.WatchPair,
		BaselineID: draft.Baseline.ID, BaselineSHA256: draft.Baseline.SHA256,
		ComparisonID: draft.Comparison.ID, ComparisonSHA256: draft.Comparison.SHA256, LineageHistory: draft.LineageHistorySHA256,
		AssertionID: draft.AssertionID, AssertionVersion: draft.AssertionVersion,
		AssertionSHA256: draft.AssertionSHA256, ProposedWording: draft.ProposedWording,
		AssertionPath:   draft.AssertionPath,
		ComparisonPath:  draft.ComparisonPath,
		AnchorStartByte: draft.EvidenceAnchor.StartByte, AnchorByteLength: draft.EvidenceAnchor.ByteLength,
		AnchorQuoteSHA256: draft.EvidenceAnchor.QuoteSHA256,
	}
	data, _ := json.Marshal(key)
	digest := sha256.Sum256(data)
	return "correction_" + hex.EncodeToString(digest[:16])
}

func writeCorrectionDraftError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, evidence.ErrNotFound):
		writeStoreError(w, err)
	case errors.Is(err, evidence.ErrInvalid):
		writeError(w, http.StatusBadRequest, "choose two distinct, intact imported source snapshots")
	case errors.Is(err, errCorrectionDraftStale):
		writeError(w, http.StatusConflict, "the selected source pair or assertion changed; refresh the impact preview and review again")
	case errors.Is(err, errCorrectionDraftUnlinked):
		writeError(w, http.StatusConflict, "the comparison snapshot is not linked to the selected baseline by the current owner-declared lineage")
	case errors.Is(err, errCorrectionDraftUnassessable):
		writeError(w, http.StatusConflict, "the impact evidence is truncated or unassessable; no correction draft was created")
	case errors.Is(err, errCorrectionDraftUnsupported):
		writeError(w, http.StatusUnprocessableEntity, "select a current affected assertion and a unique exact quote from the changed comparison snapshot")
	case errors.Is(err, errCorrectionDraftUnavailable):
		writeError(w, http.StatusServiceUnavailable, "session correction drafts are unavailable in this BHG process")
	default:
		writeError(w, http.StatusServiceUnavailable, "the correction draft could not be prepared; no accepted evidence was changed")
	}
}
