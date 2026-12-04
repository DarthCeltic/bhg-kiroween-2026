package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/scrollresearch"
)

const (
	mcpResearchProposalRoute = "/api/v1/mcp/research-proposals"
	mcpResearchPlanAction    = "acquire.dry_run"
)

type mcpResearchCatalogReader interface {
	Call(context.Context, string, json.RawMessage) (scrollresearch.Result, error)
}

type mcpResearchProposalOwnerGate func(http.HandlerFunc) http.HandlerFunc

// MCPResearchProposalAPI serves an inert synthetic proposal queue. The
// create-only endpoint accepts no private source text and cannot execute a
// plan. Owner review endpoints must be wrapped in the product's owner gate.
type MCPResearchProposalAPI struct {
	store     *authority.MCPResearchProposalStore
	catalog   mcpResearchCatalogReader
	ownerGate mcpResearchProposalOwnerGate
}

// NewMCPResearchProposalAPI requires the same owner gate used by protected BHG
// APIs; without it, owner listing and decisions are unavailable.
func NewMCPResearchProposalAPI(store *authority.MCPResearchProposalStore, catalog mcpResearchCatalogReader, ownerGate mcpResearchProposalOwnerGate) (*MCPResearchProposalAPI, error) {
	if store == nil || catalog == nil || ownerGate == nil {
		return nil, errors.New("MCP research proposal store, catalog reader, and owner gate are required")
	}
	return &MCPResearchProposalAPI{store: store, catalog: catalog, ownerGate: ownerGate}, nil
}

// Register mounts the inert MCP request endpoint and owner-gated review
// endpoints. The caller remains responsible for mounting this on BHG's fixed
// loopback API and sharing the same store with the MCP client adapter.
func (a *MCPResearchProposalAPI) Register(mux *http.ServeMux) error {
	if a == nil || mux == nil {
		return errors.New("MCP research proposal API and route mux are required")
	}
	mux.HandleFunc("POST "+mcpResearchProposalRoute, a.create)
	mux.HandleFunc("GET "+mcpResearchProposalRoute, a.ownerGate(a.list))
	mux.HandleFunc("POST "+mcpResearchProposalRoute+"/{proposalID}/decision", a.ownerGate(a.decide))
	mux.HandleFunc("POST "+mcpResearchProposalRoute+"/{proposalID}/consume", a.consume)
	return nil
}

func (h *Handler) registerMCPResearchProposalRoutes(mux *http.ServeMux) {
	if h == nil || mux == nil {
		panic("MCP research proposal route registration requires a handler and mux")
	}
	if h.mcpResearchProposals == nil {
		h.mcpResearchProposals = authority.NewMCPResearchProposalStore()
	}
	catalog := h.scrollResearch
	if catalog == nil {
		catalog = scrollresearch.New(scrollresearch.Config{})
	}
	api, err := NewMCPResearchProposalAPI(h.mcpResearchProposals, catalog, h.requireSensitiveAuthorizationFor)
	if err != nil {
		panic("construct MCP research proposal routes: " + err.Error())
	}
	if err := api.Register(mux); err != nil {
		panic("register MCP research proposal routes: " + err.Error())
	}
}

type mcpResearchProposalCreateBody struct {
	Action        string          `json:"action"`
	Parameters    json.RawMessage `json:"parameters"`
	Purpose       string          `json:"purpose"`
	Principal     string          `json:"principal"`
	CatalogSHA256 string          `json:"catalog_sha256"`
}

type mcpResearchProposalDecisionBody struct {
	Decision string `json:"decision"`
}

type mcpResearchProposalConsumeBody struct {
	Principal string `json:"principal"`
}

type mcpResearchProposalListResponse struct {
	Requests []authority.MCPResearchProposal `json:"requests"`
	ReadOnly bool                            `json:"read_only"`
}

func (a *MCPResearchProposalAPI) create(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var body mcpResearchProposalCreateBody
	if !decodeStrictJSON(w, r, &body) {
		return
	}
	currentDigest, actions, err := a.currentActionCatalog(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the current local research action catalog is unavailable; no proposal was created")
		return
	}
	if !containsResearchAction(actions, body.Action) {
		writeError(w, http.StatusConflict, "the requested action is absent from the current BHG research catalog")
		return
	}
	if !strings.EqualFold(strings.TrimSpace(body.CatalogSHA256), currentDigest) {
		writeError(w, http.StatusConflict, "the research action catalog changed; rediscover the current actions before proposing")
		return
	}
	request, err := a.store.Request(authority.MCPResearchProposalInput{
		Action: body.Action, Parameters: body.Parameters, Purpose: body.Purpose,
		Principal: body.Principal, CatalogSHA256: currentDigest,
	})
	if err != nil {
		writeMCPResearchProposalError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]authority.MCPResearchProposal{"request": request})
}

func (a *MCPResearchProposalAPI) list(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, mcpResearchProposalListResponse{Requests: a.store.List(), ReadOnly: true})
}

func (a *MCPResearchProposalAPI) decide(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var body mcpResearchProposalDecisionBody
	if !decodeStrictJSON(w, r, &body) {
		return
	}
	id := strings.TrimSpace(r.PathValue("proposalID"))
	var request authority.MCPResearchProposal
	var err error
	switch body.Decision {
	case "approve":
		currentDigest, _, catalogErr := a.currentActionCatalog(r.Context())
		if catalogErr != nil {
			writeError(w, http.StatusServiceUnavailable, "the current local research action catalog is unavailable; proposal remains unapproved")
			return
		}
		request, err = a.store.Approve(id, currentDigest)
	case "deny":
		request, err = a.store.Deny(id)
	case "revoke":
		request, err = a.store.Revoke(id)
	default:
		writeError(w, http.StatusBadRequest, "decision must be approve, deny, or revoke")
		return
	}
	if err != nil {
		writeMCPResearchProposalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]authority.MCPResearchProposal{"request": request})
}

func (a *MCPResearchProposalAPI) consume(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var body mcpResearchProposalConsumeBody
	if !decodeStrictJSON(w, r, &body) {
		return
	}
	currentDigest, _, err := a.currentActionCatalog(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the current local research action catalog is unavailable; approved proposal was not released")
		return
	}
	request, err := a.store.Consume(strings.TrimSpace(r.PathValue("proposalID")), body.Principal, currentDigest)
	if err != nil {
		writeMCPResearchProposalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]authority.MCPResearchProposal{"request": request})
}

func (a *MCPResearchProposalAPI) currentActionCatalog(ctx context.Context) (string, []string, error) {
	result, err := a.catalog.Call(ctx, "bhg_research_actions", json.RawMessage(`{}`))
	if err != nil || result.Tool != "bhg_research_actions" || result.Trust != "untrusted-research-source-data" || result.Error {
		return "", nil, errors.New("local research action catalog did not satisfy its BHG contract")
	}
	encoded, err := json.Marshal(result.Data)
	if err != nil || len(encoded) == 0 {
		return "", nil, errors.New("local research action catalog could not be encoded")
	}
	var envelope struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(encoded, &envelope); err != nil || len(envelope.Data) == 0 {
		return "", nil, errors.New("local research action catalog is incomplete")
	}
	data, err := json.Marshal(envelope.Data)
	if err != nil {
		return "", nil, errors.New("local research action catalog could not be normalized")
	}
	digest := sha256.Sum256(data)
	actions := make([]string, 0, len(envelope.Data))
	for _, rawAction := range envelope.Data {
		var action struct {
			Name string `json:"action"`
		}
		if err := json.Unmarshal(rawAction, &action); err != nil || action.Name == "" {
			return "", nil, errors.New("local research action catalog contains an empty action")
		}
		actions = append(actions, action.Name)
	}
	return hex.EncodeToString(digest[:]), actions, nil
}

func containsResearchAction(actions []string, target string) bool {
	for _, action := range actions {
		if action == target {
			return true
		}
	}
	return false
}

func writeMCPResearchProposalError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, authority.ErrMCPResearchProposalMissing):
		writeError(w, http.StatusNotFound, "MCP research proposal not found")
	case errors.Is(err, authority.ErrMCPResearchProposalExpired):
		writeError(w, http.StatusGone, "MCP research proposal expired; rediscover and prepare a new exact review request")
	case errors.Is(err, authority.ErrMCPResearchProposalStale):
		writeError(w, http.StatusConflict, "the current research action catalog changed; this proposal is stale and was not released")
	case errors.Is(err, authority.ErrMCPResearchProposalState):
		writeError(w, http.StatusConflict, "MCP research proposal is denied, revoked, consumed, or not owner-approved")
	case errors.Is(err, authority.ErrMCPResearchProposalInvalid):
		writeError(w, http.StatusBadRequest, "only the exact synthetic research action parameters can be proposed")
	default:
		writeError(w, http.StatusServiceUnavailable, "the MCP research proposal could not be recorded")
	}
}
