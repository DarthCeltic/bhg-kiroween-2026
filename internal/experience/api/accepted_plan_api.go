package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const maxAcceptedPlanAPIJSONBody = 2<<20 + 4096

type acceptedPlanWriteRequest struct {
	ExpectedStoreID       string                    `json:"expected_store_id"`
	ExpectedStoreRevision uint64                    `json:"expected_store_revision"`
	ExpectedPlanRevision  uint64                    `json:"expected_plan_revision"`
	Plan                  agentcontext.AcceptedPlan `json:"plan"`
}

type acceptedPlanProposalWriteRequest struct {
	ExpectedStoreID          string                            `json:"expected_store_id"`
	ExpectedStoreRevision    uint64                            `json:"expected_store_revision"`
	ExpectedPlanRevision     uint64                            `json:"expected_plan_revision"`
	ExpectedProposalRevision uint64                            `json:"expected_proposal_revision"`
	Proposal                 agentcontext.AcceptedPlanProposal `json:"proposal"`
}

type acceptedPlanForgetRequest struct {
	PlanID                string `json:"plan_id"`
	ExpectedStoreID       string `json:"expected_store_id"`
	ExpectedStoreRevision uint64 `json:"expected_store_revision"`
	ExpectedPlanRevision  uint64 `json:"expected_plan_revision"`
}

func (h *Handler) readAcceptedPlan(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	repository, session, ok := h.acceptedPlanRepositoryForRequest(w, r)
	if !ok {
		return
	}
	snapshot, err := repository.Snapshot(r.Context())
	if err != nil {
		writeAcceptedPlanRepositoryError(w, err)
		return
	}
	if snapshot.OwnerBinding != agentcontext.AcceptedPlanOwnerBinding(session.OwnerID()) {
		writeError(w, http.StatusServiceUnavailable, "accepted plan repository returned a different owner binding")
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (h *Handler) saveAcceptedPlan(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request acceptedPlanWriteRequest
	if !decodeStrictJSONLimit(w, r, &request, maxAcceptedPlanAPIJSONBody) {
		return
	}
	repository, session, ok := h.acceptedPlanRepositoryForRequest(w, r)
	if !ok {
		return
	}
	if err := h.validateAcceptedPlanSourceReferences(r.Context(), session.OwnerID(), request.Plan.SourceRefs); err != nil {
		writeAcceptedPlanSourceReferenceError(w, err)
		return
	}
	result, err := repository.Save(r.Context(), request.ExpectedStoreID, request.ExpectedStoreRevision, request.ExpectedPlanRevision, request.Plan)
	if err != nil {
		writeAcceptedPlanRepositoryError(w, err)
		return
	}
	if err := validateAcceptedPlanWriteResult(
		agentcontext.AcceptedPlanOwnerBinding(session.OwnerID()), request.ExpectedStoreID,
		request.ExpectedStoreRevision, request.ExpectedPlanRevision, request.Plan, result,
	); err != nil {
		writeError(w, http.StatusServiceUnavailable, "accepted plan write did not return a matching readback receipt")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) saveAcceptedPlanProposal(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request acceptedPlanProposalWriteRequest
	if !decodeStrictJSONLimit(w, r, &request, maxAcceptedPlanAPIJSONBody) {
		return
	}
	repository, session, ok := h.acceptedPlanRepositoryForRequest(w, r)
	if !ok {
		return
	}
	if err := h.validateAcceptedPlanSourceReferences(r.Context(), session.OwnerID(), request.Proposal.Plan.SourceRefs); err != nil {
		writeAcceptedPlanSourceReferenceError(w, err)
		return
	}
	result, err := repository.SaveProposal(r.Context(), request.ExpectedStoreID, request.ExpectedStoreRevision, request.ExpectedPlanRevision, request.ExpectedProposalRevision, request.Proposal)
	if err != nil {
		writeAcceptedPlanRepositoryError(w, err)
		return
	}
	if err := validateAcceptedPlanProposalWriteResult(
		agentcontext.AcceptedPlanOwnerBinding(session.OwnerID()), request.ExpectedStoreID,
		request.ExpectedStoreRevision, request.ExpectedPlanRevision, request.ExpectedProposalRevision, request.Proposal, result,
	); err != nil {
		writeError(w, http.StatusServiceUnavailable, "accepted plan proposal write did not return a matching readback receipt")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func validateAcceptedPlanProposalWriteResult(
	wantOwnerBinding string,
	expectedStoreID string,
	expectedStoreRevision uint64,
	expectedPlanRevision uint64,
	expectedProposalRevision uint64,
	requested agentcontext.AcceptedPlanProposal,
	result agentcontext.AcceptedPlanProposalWriteResult,
) error {
	maxRevision := uint64(^uint64(0) >> 1)
	if wantOwnerBinding == "" || expectedStoreID == "" || expectedStoreRevision >= maxRevision || expectedProposalRevision >= maxRevision || expectedPlanRevision > maxRevision {
		return agentcontext.ErrAcceptedPlanReadbackMismatch
	}
	wantDigest, err := agentcontext.AcceptedPlanProposalDigest(requested)
	if err != nil {
		return err
	}
	snapshot := result.Snapshot
	receipt := result.Receipt
	proposal := snapshot.Proposal
	if snapshot.OwnerBinding != wantOwnerBinding || receipt.OwnerBinding != wantOwnerBinding ||
		snapshot.StoreID != expectedStoreID || receipt.StoreID != expectedStoreID ||
		snapshot.StoreRevision < expectedStoreRevision+1 || snapshot.PlanRevision != expectedPlanRevision || proposal == nil ||
		proposal.ProposalRevision != expectedProposalRevision+1 || proposal.StoreRevision != expectedStoreRevision+1 ||
		proposal.BasePlanRevision != expectedPlanRevision || proposal.Digest != wantDigest ||
		proposal.RecordedAt == "" || proposal.Status != "draft" && proposal.Status != "proposed" ||
		receipt.PlanID != requested.PlanID || receipt.CommittedStoreRevision != proposal.StoreRevision ||
		receipt.PlanRevision != snapshot.PlanRevision || receipt.ProposalRevision != proposal.ProposalRevision ||
		receipt.BasePlanRevision != proposal.BasePlanRevision || receipt.Digest != wantDigest || receipt.RecordedAt != proposal.RecordedAt {
		return agentcontext.ErrAcceptedPlanReadbackMismatch
	}
	requestedJSON, requestedErr := json.Marshal(requested)
	readbackJSON, readbackErr := json.Marshal(proposal.Proposal)
	if requestedErr != nil || readbackErr != nil || !bytes.Equal(requestedJSON, readbackJSON) {
		return agentcontext.ErrAcceptedPlanReadbackMismatch
	}
	return nil
}

func validateAcceptedPlanWriteResult(
	wantOwnerBinding string,
	expectedStoreID string,
	expectedStoreRevision uint64,
	expectedPlanRevision uint64,
	requestedPlan agentcontext.AcceptedPlan,
	result agentcontext.AcceptedPlanWriteResult,
) error {
	maxRevision := uint64(^uint64(0) >> 1)
	if wantOwnerBinding == "" || expectedStoreID == "" || expectedStoreRevision >= maxRevision || expectedPlanRevision >= maxRevision {
		return agentcontext.ErrAcceptedPlanReadbackMismatch
	}
	wantDigest, err := agentcontext.AcceptedPlanDigest(requestedPlan)
	if err != nil {
		return err
	}
	wantCommittedStoreRevision := expectedStoreRevision + 1
	wantPlanRevision := expectedPlanRevision + 1
	snapshot := result.Snapshot
	receipt := result.Receipt
	if snapshot.OwnerBinding != wantOwnerBinding || receipt.OwnerBinding != wantOwnerBinding ||
		snapshot.StoreID != expectedStoreID || receipt.StoreID != expectedStoreID ||
		snapshot.StoreRevision < wantCommittedStoreRevision || snapshot.StoreRevision < snapshot.PlanStoreRevision ||
		snapshot.PlanStoreRevision != wantCommittedStoreRevision || receipt.CommittedStoreRevision != wantCommittedStoreRevision ||
		snapshot.PlanRevision != wantPlanRevision || receipt.PlanRevision != wantPlanRevision ||
		snapshot.Digest != wantDigest || receipt.Digest != wantDigest || snapshot.Current == nil ||
		snapshot.Current.PlanID != requestedPlan.PlanID || receipt.PlanID != requestedPlan.PlanID || receipt.RecordedAt == "" ||
		len(snapshot.History) == 0 || snapshot.History[0].PlanRevision != wantPlanRevision ||
		snapshot.History[0].StoreRevision != wantCommittedStoreRevision || snapshot.History[0].Digest != wantDigest ||
		snapshot.History[0].RecordedAt != receipt.RecordedAt {
		return agentcontext.ErrAcceptedPlanReadbackMismatch
	}
	readbackDigest, err := agentcontext.AcceptedPlanDigest(*snapshot.Current)
	if err != nil || readbackDigest != wantDigest {
		return agentcontext.ErrAcceptedPlanReadbackMismatch
	}
	return nil
}

func (h *Handler) forgetAcceptedPlan(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request acceptedPlanForgetRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	repository, session, ok := h.acceptedPlanRepositoryForRequest(w, r)
	if !ok {
		return
	}
	result, err := repository.Forget(r.Context(), request.PlanID, request.ExpectedStoreID, request.ExpectedStoreRevision, request.ExpectedPlanRevision)
	if err != nil {
		writeAcceptedPlanRepositoryError(w, err)
		return
	}
	if result.OwnerBinding != agentcontext.AcceptedPlanOwnerBinding(session.OwnerID()) || result.StoreID != request.ExpectedStoreID ||
		result.PlanID != request.PlanID || result.RemovedRevisions < 0 || result.RemovedRevisions == 0 && !result.RemovedProposal ||
		!result.RemovedFromCurrent || result.BackupsInspected || result.Complete {
		writeError(w, http.StatusServiceUnavailable, "accepted plan forget could not verify its current-store removal scope")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) acceptedPlanRepositoryForRequest(
	w http.ResponseWriter,
	r *http.Request,
) (agentcontext.AcceptedPlanRepository, ownerauth.OwnerSession, bool) {
	session, ok := r.Context().Value(activeOwnerSessionContextKey{}).(ownerauth.OwnerSession)
	if !ok || session.OwnerID() == "" || session.SessionID() == "" {
		writeError(w, http.StatusUnauthorized, "a current BHG owner session is required for accepted planning")
		return nil, ownerauth.OwnerSession{}, false
	}
	if h == nil || h.acceptedPlanRepositoryFactory == nil {
		writeError(w, http.StatusServiceUnavailable, "protected accepted plan storage is unavailable in this runtime")
		return nil, ownerauth.OwnerSession{}, false
	}
	repository, err := h.acceptedPlanRepositoryFactory(r.Context(), session)
	if err != nil || repository == nil {
		writeAcceptedPlanRepositoryError(w, err)
		return nil, ownerauth.OwnerSession{}, false
	}
	return repository, session, true
}

func writeAcceptedPlanRepositoryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, agentcontext.ErrAcceptedPlanInvalid), errors.Is(err, agentcontext.ErrAcceptedPlanProposalInvalid):
		writeError(w, http.StatusBadRequest, "accepted plan is incomplete or invalid")
	case errors.Is(err, agentcontext.ErrAcceptedPlanStale), errors.Is(err, agentcontext.ErrAcceptedPlanStoreMismatch):
		writeError(w, http.StatusConflict, "accepted plan changed; read the current plan before saving")
	case errors.Is(err, agentcontext.ErrAcceptedPlanOwnerMismatch):
		writeError(w, http.StatusForbidden, "accepted plan owner binding did not match the current owner session")
	case errors.Is(err, agentcontext.ErrAcceptedPlanCorrupt), errors.Is(err, agentcontext.ErrAcceptedPlanReadbackMismatch):
		writeError(w, http.StatusServiceUnavailable, "accepted plan storage could not verify a consistent readback")
	case err == nil:
		writeError(w, http.StatusServiceUnavailable, "protected accepted plan storage is unavailable in this runtime")
	default:
		writeError(w, http.StatusServiceUnavailable, "protected accepted plan storage is unavailable in this runtime")
	}
}
