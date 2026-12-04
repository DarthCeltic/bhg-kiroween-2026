package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
)

const gmailCurrentAccountLabel = agents.GmailOwnerAccountID

func (h *Handler) grantGmailAgentSourceRead(w http.ResponseWriter, r *http.Request, runtime *agents.Runtime, request agentSourceReadGrantRequest) {
	if !request.ConfirmExactSource {
		writeError(w, http.StatusBadRequest, "explicit confirmation of this exact Gmail message passage is required")
		return
	}
	reference := agents.SourceReference{
		ConnectorID:   agents.GmailSourceConnectorID,
		AccountID:     request.AccountID,
		Source:        request.Source,
		EventID:       request.EventID,
		PayloadSHA256: request.PayloadSHA256,
		SourceRef:     request.SourceRef,
		SourceSHA256:  request.SourceSHA256,
		MessageRef:    request.MessageRef,
		StartByte:     request.StartByte,
		EndByte:       request.EndByte,
		PassageSHA256: request.PassageSHA256,
	}
	if reference.AccountID != gmailCurrentAccountLabel || reference.Source != agents.GmailSourceReferenceSource {
		writeAgentRuntimeError(w, agents.ErrSourceReadMismatch)
		return
	}
	session, err := runtime.Get(r.PathValue("sessionID"))
	if err != nil {
		writeAgentRuntimeError(w, err)
		return
	}
	if !agentSessionCanReadSource(session, request.SessionGrantID) {
		writeAgentRuntimeError(w, agents.ErrSourceReadDenied)
		return
	}
	if session.EventID != reference.EventID {
		writeAgentRuntimeError(w, agents.ErrSourceReadMismatch)
		return
	}
	if !validGmailAgentPassageRequest(reference) {
		writeAgentRuntimeError(w, agents.ErrInvalidRequest)
		return
	}
	if !h.gmailWakeMatchesReference(reference) {
		writeAgentRuntimeError(w, agents.ErrSourceReadMismatch)
		return
	}
	owner, err := h.resolveGmailSourceOwner(r.Context(), r)
	if err != nil {
		writeAgentRuntimeError(w, agents.ErrSourceReadUnavailable)
		return
	}
	fingerprint, err := h.verifyGmailSourceAvailable(r.Context(), owner, reference)
	if err != nil {
		writeAgentRuntimeError(w, err)
		return
	}
	reference.AccountBindingSHA256 = fingerprint
	reference.OwnerSessionBinding = gmailOwnerSessionBinding(owner)
	validate := func(ctx context.Context, exact agents.SourceReference) error {
		if !h.gmailWakeMatchesReference(exact) || exact.AccountBindingSHA256 != fingerprint || exact.OwnerSessionBinding != gmailOwnerSessionBinding(owner) {
			return agents.ErrSourceReadMismatch
		}
		currentOwner, ownerErr := h.resolveGmailSourceOwner(ctx, r)
		if ownerErr != nil || currentOwner != owner {
			return agents.ErrSourceReadUnavailable
		}
		currentFingerprint, verifyErr := h.verifyGmailSourceAvailable(ctx, currentOwner, exact)
		if verifyErr != nil || currentFingerprint != fingerprint {
			return agents.ErrSourceReadUnavailable
		}
		return nil
	}
	grant, err := runtime.GrantSourceRead(r.Context(), r.PathValue("sessionID"), request.SessionGrantID, reference, request.ConfirmExactSource, validate)
	if err != nil {
		writeAgentRuntimeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, grant)
}

func (h *Handler) resolveGmailAgentSource(ctx context.Context, r *http.Request, reference agents.SourceReference) (agents.SourceDocument, error) {
	if ctx == nil || h.gmail == nil || h.gmailSessions == nil || !h.gmailWakeMatchesReference(reference) {
		return agents.SourceDocument{}, agents.ErrSourceReadMismatch
	}
	owner, err := h.resolveGmailSourceOwner(ctx, r)
	if err != nil || gmailOwnerSessionBinding(owner) != reference.OwnerSessionBinding {
		return agents.SourceDocument{}, agents.ErrSourceReadUnavailable
	}
	fingerprint, err := h.verifyGmailSourceAvailable(ctx, owner, reference)
	if err != nil || fingerprint != reference.AccountBindingSHA256 {
		return agents.SourceDocument{}, agents.ErrSourceReadUnavailable
	}
	thread, err := h.gmail.ReadSource(ctx, owner, fingerprint, reference.SourceRef)
	if err != nil || thread.SourceRef != reference.SourceRef || thread.SHA256 != reference.SourceSHA256 || len(thread.Messages) == 0 || len(thread.Messages) > gmail.MaxThreadMessages {
		return agents.SourceDocument{}, agents.ErrSourceReadMismatch
	}
	var selected *gmail.MessageView
	matches := 0
	for index := range thread.Messages {
		if thread.Messages[index].MessageRef == reference.MessageRef {
			selected = &thread.Messages[index]
			matches++
		}
	}
	if matches != 1 || selected == nil || !utf8.ValidString(selected.BodyText) {
		return agents.SourceDocument{}, agents.ErrSourceReadMismatch
	}
	body := []byte(selected.BodyText)
	if reference.StartByte < 0 || reference.EndByte <= reference.StartByte || reference.EndByte > len(body) ||
		reference.EndByte-reference.StartByte > agents.MaxSourceReadPassageBytes ||
		!utf8.Valid(body[:reference.StartByte]) || !utf8.Valid(body[:reference.EndByte]) {
		return agents.SourceDocument{}, agents.ErrSourceReadMismatch
	}
	passage := body[reference.StartByte:reference.EndByte]
	digest := sha256.Sum256(passage)
	if hex.EncodeToString(digest[:]) != reference.PassageSHA256 {
		return agents.SourceDocument{}, agents.ErrSourceReadMismatch
	}
	currentOwner, ownerErr := h.resolveGmailSourceOwner(ctx, r)
	currentFingerprint, verifyErr := h.verifyGmailSourceAvailable(ctx, currentOwner, reference)
	if ownerErr != nil || verifyErr != nil || currentOwner != owner || currentFingerprint != fingerprint ||
		gmailOwnerSessionBinding(currentOwner) != reference.OwnerSessionBinding || !h.gmailWakeMatchesReference(reference) {
		return agents.SourceDocument{}, agents.ErrSourceReadUnavailable
	}
	return agents.SourceDocument{
		ConnectorID:          reference.ConnectorID,
		AccountID:            reference.AccountID,
		Source:               reference.Source,
		EventID:              reference.EventID,
		PayloadSHA256:        reference.PayloadSHA256,
		SourceRef:            reference.SourceRef,
		SourceSHA256:         reference.SourceSHA256,
		MessageRef:           reference.MessageRef,
		StartByte:            reference.StartByte,
		EndByte:              reference.EndByte,
		PassageSHA256:        reference.PassageSHA256,
		AccountBindingSHA256: fingerprint,
		OwnerSessionBinding:  reference.OwnerSessionBinding,
		Kind:                 "gmail.message.passage",
		Subject:              "Selected Gmail message passage",
		Body:                 string(passage),
		OccurredAt:           selected.Date,
		Trust:                "untrusted_event_content",
	}, nil
}

func (h *Handler) resolveGmailSourceOwner(ctx context.Context, r *http.Request) (gmail.OwnerSession, error) {
	if h == nil || h.gmail == nil || h.gmailSessions == nil || ctx == nil || r == nil {
		return gmail.OwnerSession{}, agents.ErrSourceReadUnavailable
	}
	owner, err := h.gmailSessions.ResolveGmailOwnerSession(ctx, r)
	if err != nil || strings.TrimSpace(owner.OwnerID) == "" || strings.TrimSpace(owner.SessionID) == "" {
		return gmail.OwnerSession{}, agents.ErrSourceReadUnavailable
	}
	return owner, nil
}

func (h *Handler) verifyGmailSourceAvailable(ctx context.Context, owner gmail.OwnerSession, reference agents.SourceReference) (string, error) {
	if h == nil || h.gmail == nil || ctx == nil || owner.OwnerID == "" || owner.SessionID == "" {
		return "", agents.ErrSourceReadUnavailable
	}
	account, err := h.gmail.Account(ctx, owner)
	if err != nil || account.Permission != gmail.PermissionConnected || !isSHA256Text(account.Fingerprint) {
		return "", agents.ErrSourceReadUnavailable
	}
	sources, err := h.gmail.ListSources(ctx, owner, gmail.MaxSelection)
	if err != nil || len(sources) > gmail.MaxSelection {
		return "", agents.ErrSourceReadUnavailable
	}
	for _, source := range sources {
		if source.SourceRef == reference.SourceRef && source.SHA256 == reference.SourceSHA256 && source.AccountFingerprint == account.Fingerprint {
			return account.Fingerprint, nil
		}
	}
	return "", agents.ErrSourceReadMismatch
}

func (h *Handler) gmailWakeMatchesReference(reference agents.SourceReference) bool {
	if h == nil || h.wakes == nil || reference.ConnectorID != agents.GmailSourceConnectorID || reference.AccountID != gmailCurrentAccountLabel ||
		reference.Source != agents.GmailSourceReferenceSource || reference.SourceRef == "" || reference.SourceSHA256 == "" || reference.EventID == "" ||
		!isSHA256Text(reference.SourceSHA256) || !isSHA256Text(reference.PayloadSHA256) {
		return false
	}
	event, err := h.wakes.EventByID(reference.EventID)
	return err == nil && event.ID == reference.EventID && event.Kind == "email.message.received" &&
		event.Source == agents.GmailSourceReferenceSource && event.ExternalID == reference.SourceRef && event.ReferenceOnly &&
		event.ReferencedPayloadSHA256 == reference.SourceSHA256 && event.PayloadHash == reference.PayloadSHA256 &&
		event.Body == "" && event.Trust == "untrusted_source_reference"
}

func agentSessionCanReadSource(session agents.Session, sessionGrantID string) bool {
	return session.ID != "" && session.State == agents.StateRunning && session.Grant.ID == sessionGrantID &&
		session.Grant.State == agents.GrantActive && containsAgentScope(session.ContextScope, agents.ScopeWakeReference) &&
		containsAgentScope(session.ContextScope, agents.ScopeSourceContent) && containsAgentScope(session.ToolScope, agents.ToolSourceContentRead)
}

func containsAgentScope(scope []string, required string) bool {
	for _, value := range scope {
		if value == required {
			return true
		}
	}
	return false
}

func validGmailAgentPassageRequest(reference agents.SourceReference) bool {
	return reference.ConnectorID == agents.GmailSourceConnectorID && reference.AccountID == gmailCurrentAccountLabel &&
		reference.Source == agents.GmailSourceReferenceSource && strings.TrimSpace(reference.SourceRef) == reference.SourceRef &&
		reference.SourceRef != "" && len(reference.SourceRef) <= 128 && isSHA256Text(reference.SourceSHA256) &&
		strings.TrimSpace(reference.MessageRef) == reference.MessageRef && reference.MessageRef != "" && len(reference.MessageRef) <= 128 &&
		reference.StartByte >= 0 && reference.EndByte > reference.StartByte && reference.EndByte-reference.StartByte <= agents.MaxSourceReadPassageBytes &&
		isSHA256Text(reference.PayloadSHA256) && isSHA256Text(reference.PassageSHA256)
}

func gmailOwnerSessionBinding(owner gmail.OwnerSession) string {
	digest := sha256.Sum256([]byte(owner.OwnerID + "\x00" + owner.SessionID))
	return hex.EncodeToString(digest[:])
}
