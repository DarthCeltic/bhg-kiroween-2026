package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

const familySharingAPIPrefix = "/api/v1/family-sharing/v1"

// verifiedFamilyAdultPrincipal is an optional identity capability on the
// already-authenticated owner authorizer. The current single-owner product
// authorizers do not implement it, so real family access stays unavailable.
// Synthetic acceptance uses a test-only implementation with two credentials.
type verifiedFamilyAdultPrincipal interface {
	VerifiedFamilyAdultPrincipal(context.Context, *http.Request) (agentcontext.FamilySharingPrincipalIdentity, error)
}

type familySharingRouteHandler func(http.ResponseWriter, *http.Request, string)

type createSyntheticFamilyItemRequest struct {
	ContractVersion      string `json:"contract_version"`
	Title                string `json:"title"`
	Body                 string `json:"body"`
	ConfirmSyntheticOnly bool   `json:"confirm_synthetic_only"`
}

type createFamilySharingInvitationRequest struct {
	ContractVersion           string `json:"contract_version"`
	RecipientAdultID          string `json:"recipient_adult_id"`
	ItemID                    string `json:"item_id"`
	ExpectedItemVersion       int    `json:"expected_item_version"`
	ExpectedItemContentSHA256 string `json:"expected_item_content_sha256"`
	Scope                     string `json:"scope"`
	Purpose                   string `json:"purpose"`
	ExpiresInSeconds          int    `json:"expires_in_seconds"`
	ConfirmExactShare         bool   `json:"confirm_exact_share"`
}

type acceptFamilySharingInvitationRequest struct {
	ContractVersion   string `json:"contract_version"`
	ConfirmExactScope bool   `json:"confirm_exact_scope"`
}

type declineFamilySharingInvitationRequest struct {
	ContractVersion     string `json:"contract_version"`
	ConfirmExactDecline bool   `json:"confirm_exact_decline"`
}

type cancelFamilySharingInvitationRequest struct {
	ContractVersion    string `json:"contract_version"`
	ConfirmExactCancel bool   `json:"confirm_exact_cancel"`
}

type revokeFamilySharingGrantRequest struct {
	ContractVersion   string `json:"contract_version"`
	ConfirmExactGrant bool   `json:"confirm_exact_grant"`
}

type surrenderFamilySharingGrantRequest struct {
	ContractVersion       string `json:"contract_version"`
	ConfirmExactSurrender bool   `json:"confirm_exact_surrender"`
}

type acknowledgeRecipientPanelCopyClearRequest struct {
	ContractVersion         string `json:"contract_version"`
	CompartmentID           string `json:"compartment_id"`
	ItemID                  string `json:"item_id"`
	ContentSHA256           string `json:"content_sha256"`
	ConfirmPanelCopyCleared bool   `json:"confirm_panel_copy_cleared"`
	RecipientCompartmentID  string `json:"recipient_compartment_id,omitempty"`
	ItemVersion             int    `json:"item_version,omitempty"`
	ReviewedRevision        uint64 `json:"reviewed_revision,omitempty"`
	OperationID             string `json:"operation_id,omitempty"`
}

type registerSyntheticFamilyDeviceRequest struct {
	ContractVersion      string `json:"contract_version"`
	Label                string `json:"label"`
	ConfirmSyntheticOnly bool   `json:"confirm_synthetic_only"`
}

type syncSyntheticFamilyDeviceRequest struct {
	ContractVersion      string `json:"contract_version"`
	OperationID          string `json:"operation_id"`
	ItemID               string `json:"item_id,omitempty"`
	BaseVersion          int    `json:"base_version"`
	Title                string `json:"title"`
	Body                 string `json:"body"`
	ConfirmSyntheticOnly bool   `json:"confirm_synthetic_only"`
}

type acknowledgeSyntheticFamilyDeviceRequest struct {
	ContractVersion   string `json:"contract_version"`
	AfterCursor       uint64 `json:"after_cursor"`
	NextCursor        uint64 `json:"next_cursor"`
	BatchSHA256       string `json:"batch_sha256"`
	ConfirmExactBatch bool   `json:"confirm_exact_batch"`
}

type revokeSyntheticFamilyDeviceRequest struct {
	ContractVersion    string `json:"contract_version"`
	ConfirmExactDevice bool   `json:"confirm_exact_device"`
}

type prepareFamilyDeviceApprovalRequest struct {
	ContractVersion    string `json:"contract_version"`
	RequesterDeviceID  string `json:"requester_device_id"`
	ApproverDeviceID   string `json:"approver_device_id"`
	OperationID        string `json:"operation_id"`
	ItemID             string `json:"item_id"`
	BaseVersion        int    `json:"base_version"`
	Title              string `json:"title"`
	Body               string `json:"body"`
	ConfirmExactAction bool   `json:"confirm_exact_action"`
}

type familyDeviceApprovalActorRequest struct {
	ContractVersion    string `json:"contract_version"`
	ActorDeviceID      string `json:"actor_device_id"`
	ActionSHA256       string `json:"action_sha256"`
	ConfirmExactAction bool   `json:"confirm_exact_action"`
}

type familyDeviceApprovalExecuteRequest struct {
	ContractVersion    string `json:"contract_version"`
	RequesterDeviceID  string `json:"requester_device_id"`
	ActionSHA256       string `json:"action_sha256"`
	ConfirmExactAction bool   `json:"confirm_exact_action"`
}

type familySharingItemResponse struct {
	ContractVersion string                         `json:"contract_version"`
	Item            agentcontext.FamilySharingItem `json:"item"`
	Access          string                         `json:"access"`
}

type familySharingInvitationResponse struct {
	ContractVersion string                               `json:"contract_version"`
	Invitation      agentcontext.FamilySharingInvitation `json:"invitation"`
}

type familySharingGrantResponse struct {
	ContractVersion string                          `json:"contract_version"`
	Grant           agentcontext.FamilySharingGrant `json:"grant"`
}

type familyCopyDispositionResponse struct {
	ContractVersion string                                           `json:"contract_version"`
	Receipt         agentcontext.FamilySharingCopyDispositionReceipt `json:"receipt"`
}

type familySharingDeviceResponse struct {
	ContractVersion string                           `json:"contract_version"`
	Device          agentcontext.FamilySharingDevice `json:"device"`
}

type familyDeviceApprovalResponse struct {
	ContractVersion string                                  `json:"contract_version"`
	Approval        agentcontext.FamilyDeviceActionApproval `json:"approval"`
}

type familyDeviceApprovalExecutionResponse struct {
	ContractVersion string                              `json:"contract_version"`
	Result          agentcontext.FamilyDeviceSyncResult `json:"result"`
}

type familyDeviceSyncOperationReceiptResponse struct {
	ContractVersion string                                        `json:"contract_version"`
	Receipt         agentcontext.FamilyDeviceSyncOperationReceipt `json:"receipt"`
}

func registerFamilySharingRoutes(mux *http.ServeMux, handler *Handler) {
	registerFamilySharingHouseholdExitRoutes(mux, handler)
	registerFamilySourceForgetRoutes(mux, handler)
	registerFamilyItemForgetRoutes(mux, handler)
	mux.HandleFunc("GET "+familySharingAPIPrefix+"/me", handler.familySharingRoute(handler.readFamilySharingOverview))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/items", handler.familySharingRoute(handler.createSyntheticFamilyItem))
	mux.HandleFunc("GET "+familySharingAPIPrefix+"/compartments/{compartmentID}/items/{itemID}", handler.familySharingRoute(handler.readFamilySharingItem))
	mux.HandleFunc("GET "+familySharingAPIPrefix+"/grants/{grantID}/items/{itemID}", handler.familySharingRoute(handler.readGrantedFamilySharingItem))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/invitations", handler.familySharingRoute(handler.createFamilySharingInvitation))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/invitations/{invitationID}/accept", handler.familySharingRoute(handler.acceptFamilySharingInvitation))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/invitations/{invitationID}/decline", handler.familySharingRoute(handler.declineFamilySharingInvitation))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/invitations/{invitationID}/cancel", handler.familySharingRoute(handler.cancelFamilySharingInvitation))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/grants/{grantID}/revoke", handler.familySharingRoute(handler.revokeFamilySharingGrant))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/grants/{grantID}/surrender", handler.familySharingRoute(handler.surrenderFamilySharingGrant))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/grants/{grantID}/copy-disposition", handler.familySharingRoute(handler.acknowledgeRecipientPanelCopyClear))
	mux.HandleFunc("GET "+familySharingAPIPrefix+"/grants/{grantID}/copy-disposition/operations/{operationID}", handler.familySharingRoute(handler.readRecipientPanelCopyDispositionV2))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/devices", handler.familySharingRoute(handler.registerSyntheticFamilyDevice))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/devices/{deviceID}/sync", handler.familySharingRoute(handler.syncSyntheticFamilyDevice))
	mux.HandleFunc("GET "+familySharingAPIPrefix+"/devices/{deviceID}/operations/{operationID}", handler.familySharingRoute(handler.readSyntheticFamilyDeviceSyncOperation))
	mux.HandleFunc("GET "+familySharingAPIPrefix+"/devices/{deviceID}/changes", handler.familySharingRoute(handler.readSyntheticFamilyDeviceChanges))
	mux.HandleFunc("GET "+familySharingAPIPrefix+"/devices/{deviceID}/ack", handler.familySharingRoute(handler.readSyntheticFamilyDeviceAckReceipt))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/devices/{deviceID}/ack", handler.familySharingRoute(handler.acknowledgeSyntheticFamilyDeviceChanges))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/devices/{deviceID}/revoke", handler.familySharingRoute(handler.revokeSyntheticFamilyDevice))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/device-approvals", handler.familySharingRoute(handler.prepareFamilyDeviceActionApproval))
	mux.HandleFunc("GET "+familySharingAPIPrefix+"/device-approvals/{approvalID}", handler.familySharingRoute(handler.readFamilyDeviceActionApproval))
	mux.HandleFunc("GET "+familySharingAPIPrefix+"/device-approvals/operations/{operationID}", handler.familySharingRoute(handler.readFamilyDeviceActionApprovalByOperation))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/device-approvals/{approvalID}/approve", handler.familySharingRoute(handler.approveFamilyDeviceAction))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/device-approvals/{approvalID}/revoke", handler.familySharingRoute(handler.revokeFamilyDeviceActionApproval))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/device-approvals/{approvalID}/execute", handler.familySharingRoute(handler.executeFamilyDeviceAction))
}

func (h *Handler) familySharingRoute(next familySharingRouteHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !h.requireSensitiveAuthorization(w, r) {
			return
		}
		resolver, ok := h.ownerActionAuthorizer.(verifiedFamilyAdultPrincipal)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "family sharing is locked until a qualified identity provider can distinguish each adult")
			return
		}
		identity, err := resolver.VerifiedFamilyAdultPrincipal(r.Context(), r)
		if err != nil {
			writeError(w, http.StatusConflict, "the authenticated adult identity could not be resolved")
			return
		}
		if identity.AdultID == "" || identity.PassportOwnerID == "" || identity.IdentityRevision == 0 {
			writeError(w, http.StatusConflict, "the authenticated Passport owner identity is incomplete")
			return
		}
		if !strings.HasPrefix(identity.AdultID, "adult-synth-") || !strings.HasPrefix(identity.PassportOwnerID, "passport-owner-synth-") {
			writeError(w, http.StatusServiceUnavailable, "this family-sharing rehearsal accepts only synthetic adult identities")
			return
		}
		repository, err := h.familySharingRepository()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "the family-sharing compartment store is unavailable")
			return
		}
		binder, ok := repository.(privatepersonal.FamilySharingPrincipalBindingRepository)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "the authenticated Passport owner cannot be bound to a private adult compartment")
			return
		}
		binding, err := binder.BindPassportOwnerToAdult(r.Context(), identity)
		if err != nil {
			writeError(w, http.StatusConflict, "the authenticated Passport owner binding is missing, stale, or ambiguous")
			return
		}
		if binding.PassportOwnerID != identity.PassportOwnerID || binding.AdultID != identity.AdultID ||
			binding.IdentityRevision != identity.IdentityRevision || binding.CompartmentID == "" {
			writeError(w, http.StatusConflict, "the authenticated Passport owner binding could not be verified")
			return
		}
		overview, err := repository.Overview(r.Context(), identity.AdultID)
		if err != nil || overview.AdultID != identity.AdultID || overview.CompartmentID != binding.CompartmentID {
			writeError(w, http.StatusConflict, "the authenticated Passport owner does not resolve to the current private compartment")
			return
		}
		next(w, r, identity.AdultID)
	}
}

func (h *Handler) familySharingRepository() (privatepersonal.FamilySharingRepository, error) {
	if h.passportStore == nil {
		return nil, privatepersonal.ErrUnavailable
	}
	// Lifecycle wrappers such as the Windows managed store must vend a
	// repository backed by the exact already-open store. A provider failure is
	// authoritative: do not fall back to opening or reconstructing another
	// repository from an unwrapped store value.
	if provider, ok := h.passportStore.(privatepersonal.FamilySharingRepositoryProvider); ok {
		repository, err := provider.FamilySharingRepository()
		if err != nil {
			return nil, err
		}
		if repository == nil {
			return nil, privatepersonal.ErrUnavailable
		}
		return repository, nil
	}
	if _, ok := h.passportStore.(privatepersonal.Store); !ok {
		return nil, privatepersonal.ErrUnavailable
	}
	if repository, ok := h.passportStore.(privatepersonal.FamilySharingRepository); ok {
		if repository == nil {
			return nil, privatepersonal.ErrUnavailable
		}
		return repository, nil
	}
	store, ok := h.passportStore.(privatepersonal.Store)
	if !ok {
		return nil, privatepersonal.ErrUnavailable
	}
	return privatepersonal.NewFamilySharingRepository(store)
}

func (h *Handler) unavailableFamilySharing(w http.ResponseWriter) {
	writeError(w, http.StatusServiceUnavailable, "the service-owned synthetic privatepersonal store is unavailable; no family-sharing state was read or written")
}

func (h *Handler) readFamilySharingOverview(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	overview, err := repository.Overview(r.Context(), adultID)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, overview)
}

func (h *Handler) createSyntheticFamilyItem(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request createSyntheticFamilyItemRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilySharingContractVersion {
		writeError(w, http.StatusBadRequest, "the family-sharing contract version is unsupported")
		return
	}
	item, err := repository.CreateItem(r.Context(), adultID, request.Title, request.Body, request.ConfirmSyntheticOnly)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, familySharingItemResponse{
		ContractVersion: agentcontext.FamilySharingContractVersion,
		Item:            item,
		Access:          "owner_compartment",
	})
}

func (h *Handler) registerSyntheticFamilyDevice(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request registerSyntheticFamilyDeviceRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilyDeviceSyncContractVersion {
		writeError(w, http.StatusBadRequest, "the family device-sync contract version is unsupported")
		return
	}
	device, err := repository.RegisterDevice(r.Context(), adultID, request.Label, request.ConfirmSyntheticOnly)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, familySharingDeviceResponse{ContractVersion: agentcontext.FamilyDeviceSyncContractVersion, Device: device})
}

func (h *Handler) syncSyntheticFamilyDevice(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request syncSyntheticFamilyDeviceRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilyDeviceSyncContractVersion {
		writeError(w, http.StatusBadRequest, "the family device-sync contract version is unsupported")
		return
	}
	result, err := repository.SyncDeviceItem(r.Context(), adultID, r.PathValue("deviceID"), request.OperationID, request.ItemID, request.BaseVersion, request.Title, request.Body, request.ConfirmSyntheticOnly)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) readSyntheticFamilyDeviceSyncOperation(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	receipt, err := repository.ReadDeviceSyncOperation(r.Context(), adultID, r.PathValue("deviceID"), r.PathValue("operationID"))
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familyDeviceSyncOperationReceiptResponse{
		ContractVersion: agentcontext.FamilyDeviceSyncContractVersion,
		Receipt:         receipt,
	})
}

func (h *Handler) readSyntheticFamilyDeviceChanges(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	batch, err := repository.ReadDeviceChanges(r.Context(), adultID, r.PathValue("deviceID"))
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, batch)
}

func (h *Handler) acknowledgeSyntheticFamilyDeviceChanges(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request acknowledgeSyntheticFamilyDeviceRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilyDeviceSyncContractVersion {
		writeError(w, http.StatusBadRequest, "the family device-sync contract version is unsupported")
		return
	}
	result, err := repository.AcknowledgeDeviceChanges(r.Context(), adultID, r.PathValue("deviceID"), request.AfterCursor,
		request.NextCursor, request.BatchSHA256, request.ConfirmExactBatch)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) readSyntheticFamilyDeviceAckReceipt(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	query := r.URL.Query()
	if len(query) != 5 || len(query["contract_version"]) != 1 || len(query["compartment_id"]) != 1 ||
		len(query["after_cursor"]) != 1 || len(query["next_cursor"]) != 1 || len(query["batch_sha256"]) != 1 ||
		query.Get("contract_version") != agentcontext.FamilyDeviceSyncContractVersion {
		writeError(w, http.StatusBadRequest, "the exact family device-sync receipt query is invalid")
		return
	}
	afterCursor, afterErr := strconv.ParseUint(query.Get("after_cursor"), 10, 64)
	nextCursor, nextErr := strconv.ParseUint(query.Get("next_cursor"), 10, 64)
	if afterErr != nil || nextErr != nil || strconv.FormatUint(afterCursor, 10) != query.Get("after_cursor") ||
		strconv.FormatUint(nextCursor, 10) != query.Get("next_cursor") {
		writeError(w, http.StatusBadRequest, "the exact family device-sync cursor range is invalid")
		return
	}
	result, err := repository.ReadDeviceAckReceipt(r.Context(), adultID, r.PathValue("deviceID"), query.Get("compartment_id"),
		afterCursor, nextCursor, query.Get("batch_sha256"))
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) revokeSyntheticFamilyDevice(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request revokeSyntheticFamilyDeviceRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilyDeviceSyncContractVersion {
		writeError(w, http.StatusBadRequest, "the family device-sync contract version is unsupported")
		return
	}
	device, err := repository.RevokeDevice(r.Context(), adultID, r.PathValue("deviceID"), request.ConfirmExactDevice)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familySharingDeviceResponse{ContractVersion: agentcontext.FamilyDeviceSyncContractVersion, Device: device})
}

func (h *Handler) prepareFamilyDeviceActionApproval(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request prepareFamilyDeviceApprovalRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilyDeviceApprovalContractVersion {
		writeError(w, http.StatusBadRequest, "the synthetic device-approval contract version is unsupported")
		return
	}
	approval, err := repository.PrepareDeviceActionApproval(r.Context(), adultID, agentcontext.FamilyDeviceActionApprovalRequest{
		RequesterDeviceID: request.RequesterDeviceID, ApproverDeviceID: request.ApproverDeviceID,
		OperationID: request.OperationID, ItemID: request.ItemID, BaseVersion: request.BaseVersion,
		Title: request.Title, Body: request.Body,
	}, request.ConfirmExactAction)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	approval.Result = nil
	writeJSON(w, http.StatusCreated, familyDeviceApprovalResponse{ContractVersion: agentcontext.FamilyDeviceApprovalContractVersion, Approval: approval})
}

func (h *Handler) readFamilyDeviceActionApproval(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	approval, err := repository.ReadDeviceActionApproval(r.Context(), adultID, r.PathValue("approvalID"))
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	approval.Result = nil
	writeJSON(w, http.StatusOK, familyDeviceApprovalResponse{ContractVersion: agentcontext.FamilyDeviceApprovalContractVersion, Approval: approval})
}

func (h *Handler) readFamilyDeviceActionApprovalByOperation(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	approval, err := repository.ReadDeviceActionApprovalByOperation(r.Context(), adultID, r.PathValue("operationID"))
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	// Result content is returned only after the owner explicitly repeats the
	// exact consumed operation. A lookup restores the challenge, not the result.
	approval.Result = nil
	writeJSON(w, http.StatusOK, familyDeviceApprovalResponse{ContractVersion: agentcontext.FamilyDeviceApprovalContractVersion, Approval: approval})
}

func (h *Handler) approveFamilyDeviceAction(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request familyDeviceApprovalActorRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilyDeviceApprovalContractVersion {
		writeError(w, http.StatusBadRequest, "the synthetic device-approval contract version is unsupported")
		return
	}
	approval, err := repository.ApproveDeviceAction(r.Context(), adultID, r.PathValue("approvalID"), request.ActorDeviceID, request.ActionSHA256, request.ConfirmExactAction)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familyDeviceApprovalResponse{ContractVersion: agentcontext.FamilyDeviceApprovalContractVersion, Approval: approval})
}

func (h *Handler) revokeFamilyDeviceActionApproval(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request familyDeviceApprovalActorRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilyDeviceApprovalContractVersion {
		writeError(w, http.StatusBadRequest, "the synthetic device-approval contract version is unsupported")
		return
	}
	approval, err := repository.RevokeDeviceActionApproval(r.Context(), adultID, r.PathValue("approvalID"), request.ActorDeviceID, request.ActionSHA256, request.ConfirmExactAction)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familyDeviceApprovalResponse{ContractVersion: agentcontext.FamilyDeviceApprovalContractVersion, Approval: approval})
}

func (h *Handler) executeFamilyDeviceAction(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request familyDeviceApprovalExecuteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilyDeviceApprovalContractVersion {
		writeError(w, http.StatusBadRequest, "the synthetic device-approval contract version is unsupported")
		return
	}
	result, err := repository.ExecuteDeviceActionApproval(r.Context(), adultID, r.PathValue("approvalID"), request.RequesterDeviceID, request.ActionSHA256, request.ConfirmExactAction)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familyDeviceApprovalExecutionResponse{ContractVersion: agentcontext.FamilyDeviceApprovalContractVersion, Result: result})
}

func (h *Handler) readFamilySharingItem(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	item, err := repository.ReadItem(r.Context(), adultID, r.PathValue("compartmentID"), r.PathValue("itemID"))
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familySharingItemResponse{
		ContractVersion: agentcontext.FamilySharingContractVersion,
		Item:            item,
		Access:          "owner_compartment",
	})
}

func (h *Handler) readGrantedFamilySharingItem(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	item, err := repository.ReadGrantedItem(r.Context(), adultID, r.PathValue("grantID"), r.PathValue("itemID"))
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familySharingItemResponse{
		ContractVersion: agentcontext.FamilySharingContractVersion,
		Item:            item,
		Access:          agentcontext.FamilySharingScopePassportItemRead,
	})
}

func (h *Handler) createFamilySharingInvitation(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request createFamilySharingInvitationRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilySharingContractVersion || request.Scope != agentcontext.FamilySharingScopePassportItemRead {
		writeError(w, http.StatusBadRequest, "the invitation must use the supported contract version and exact item-read scope")
		return
	}
	invitation, err := repository.CreateInvitation(r.Context(), adultID, request.RecipientAdultID, request.ItemID, request.ExpectedItemVersion, request.ExpectedItemContentSHA256, request.Purpose, request.ExpiresInSeconds, request.ConfirmExactShare)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, familySharingInvitationResponse{
		ContractVersion: agentcontext.FamilySharingContractVersion,
		Invitation:      invitation,
	})
}

func (h *Handler) acceptFamilySharingInvitation(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request acceptFamilySharingInvitationRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilySharingContractVersion {
		writeError(w, http.StatusBadRequest, "the family-sharing contract version is unsupported")
		return
	}
	grant, err := repository.AcceptInvitation(r.Context(), adultID, r.PathValue("invitationID"), request.ConfirmExactScope)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familySharingGrantResponse{
		ContractVersion: agentcontext.FamilySharingContractVersion,
		Grant:           grant,
	})
}

func (h *Handler) declineFamilySharingInvitation(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request declineFamilySharingInvitationRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilySharingContractVersion {
		writeError(w, http.StatusBadRequest, "the family-sharing contract version is unsupported")
		return
	}
	invitation, err := repository.DeclineInvitation(r.Context(), adultID, r.PathValue("invitationID"), request.ConfirmExactDecline)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familySharingInvitationResponse{
		ContractVersion: agentcontext.FamilySharingContractVersion,
		Invitation:      invitation,
	})
}

func (h *Handler) cancelFamilySharingInvitation(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request cancelFamilySharingInvitationRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilySharingContractVersion {
		writeError(w, http.StatusBadRequest, "the family-sharing contract version is unsupported")
		return
	}
	invitation, err := repository.CancelInvitation(r.Context(), adultID, r.PathValue("invitationID"), request.ConfirmExactCancel)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familySharingInvitationResponse{
		ContractVersion: agentcontext.FamilySharingContractVersion,
		Invitation:      invitation,
	})
}

func (h *Handler) revokeFamilySharingGrant(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request revokeFamilySharingGrantRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilySharingContractVersion {
		writeError(w, http.StatusBadRequest, "the family-sharing contract version is unsupported")
		return
	}
	grant, err := repository.RevokeGrant(r.Context(), adultID, r.PathValue("grantID"), request.ConfirmExactGrant)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familySharingGrantResponse{
		ContractVersion: agentcontext.FamilySharingContractVersion,
		Grant:           grant,
	})
}

func (h *Handler) surrenderFamilySharingGrant(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request surrenderFamilySharingGrantRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilySharingContractVersion {
		writeError(w, http.StatusBadRequest, "the family-sharing contract version is unsupported")
		return
	}
	grant, err := repository.SurrenderGrant(r.Context(), adultID, r.PathValue("grantID"), request.ConfirmExactSurrender)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familySharingGrantResponse{
		ContractVersion: agentcontext.FamilySharingContractVersion,
		Grant:           grant,
	})
}

func (h *Handler) acknowledgeRecipientPanelCopyClear(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	var request acknowledgeRecipientPanelCopyClearRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion == agentcontext.FamilySharingCopyDispositionContractVersion {
		if request.RecipientCompartmentID != "" || request.ItemVersion != 0 || request.ReviewedRevision != 0 || request.OperationID != "" {
			writeError(w, http.StatusBadRequest, "the copy-disposition request fields do not match its contract version")
			return
		}
		writeError(w, http.StatusConflict, "copy-disposition v1 writes are no longer accepted; review and submit the exact v2 operation")
		return
	}
	if request.ContractVersion != agentcontext.FamilySharingCopyDispositionContractVersionV2 {
		writeError(w, http.StatusBadRequest, "the copy-disposition contract version is unsupported")
		return
	}
	v2Repository, ok := repository.(privatepersonal.FamilySharingCopyDispositionV2Repository)
	if !ok {
		h.unavailableFamilySharing(w)
		return
	}
	receipt, created, err := v2Repository.AcknowledgeRecipientPanelCopyClearV2(
		r.Context(), adultID, r.PathValue("grantID"), request.CompartmentID,
		request.RecipientCompartmentID, request.ItemID, request.ItemVersion,
		request.ContentSHA256, request.ReviewedRevision, request.OperationID,
		request.ConfirmPanelCopyCleared,
	)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, familyCopyDispositionResponse{
		ContractVersion: agentcontext.FamilySharingCopyDispositionContractVersionV2,
		Receipt:         receipt,
	})
}

func (h *Handler) readRecipientPanelCopyDispositionV2(w http.ResponseWriter, r *http.Request, adultID string) {
	repository, err := h.familySharingRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	v2Repository, ok := repository.(privatepersonal.FamilySharingCopyDispositionV2Repository)
	if !ok {
		h.unavailableFamilySharing(w)
		return
	}
	receipt, err := v2Repository.ReadRecipientPanelCopyDispositionV2(
		r.Context(), adultID, r.PathValue("grantID"), r.PathValue("operationID"),
	)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familyCopyDispositionResponse{
		ContractVersion: agentcontext.FamilySharingCopyDispositionContractVersionV2,
		Receipt:         receipt,
	})
}

func writeFamilySharingError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, agentcontext.ErrFamilySharingInvalid):
		writeError(w, http.StatusBadRequest, "the synthetic family-sharing request is invalid")
	case errors.Is(err, agentcontext.ErrFamilySharingNotFound), errors.Is(err, agentcontext.ErrFamilySharingAccessDenied), errors.Is(err, agentcontext.ErrFamilyDeviceNotFound):
		writeError(w, http.StatusNotFound, "the requested family item or invitation is unavailable")
	case errors.Is(err, agentcontext.ErrFamilySharingExpired), errors.Is(err, agentcontext.ErrFamilyDeviceRevoked):
		writeError(w, http.StatusGone, "the family-sharing invitation, grant, device, or approval is no longer active")
	case errors.Is(err, agentcontext.ErrFamilySharingConflict), errors.Is(err, agentcontext.ErrFamilyDeviceSyncConflict):
		writeError(w, http.StatusConflict, "the family-sharing state changed; refresh and review the exact action and current item version")
	case errors.Is(err, agentcontext.ErrFamilySharingLimit):
		writeError(w, http.StatusInsufficientStorage, "the synthetic family-sharing store limit was reached")
	default:
		writeError(w, http.StatusServiceUnavailable, "synthetic family sharing is unavailable; no access was granted")
	}
}
