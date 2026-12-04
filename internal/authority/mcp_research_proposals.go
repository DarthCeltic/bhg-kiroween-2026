package authority

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	mcpResearchProposalTool     = "bhg_research_plan"
	mcpResearchProposalAction   = "acquire.dry_run"
	mcpResearchProposalLifetime = 5 * time.Minute
	maxMCPResearchProposals     = 50
)

var (
	ErrMCPResearchProposalInvalid = errors.New("invalid MCP research proposal")
	ErrMCPResearchProposalState   = errors.New("MCP research proposal is not available in this state")
	ErrMCPResearchProposalExpired = errors.New("MCP research proposal expired")
	ErrMCPResearchProposalStale   = errors.New("MCP research proposal catalog changed")
	ErrMCPResearchProposalMissing = errors.New("MCP research proposal not found")
)

// MCPResearchProposal is an inert owner-review request for one fixed synthetic
// dry-run action. It cannot authorize or execute a research job.
type MCPResearchProposal struct {
	ID                string     `json:"id"`
	Tool              string     `json:"tool"`
	Action            string     `json:"action"`
	Parameters        string     `json:"parameters_json"`
	Purpose           string     `json:"purpose"`
	Principal         string     `json:"principal"`
	PrincipalVerified bool       `json:"principal_verified"`
	Destination       string     `json:"destination"`
	Retention         string     `json:"retention"`
	CatalogSHA256     string     `json:"catalog_sha256"`
	ArgumentsSHA256   string     `json:"arguments_sha256"`
	ProposalSHA256    string     `json:"proposal_sha256"`
	Status            string     `json:"status"`
	CreatedAt         time.Time  `json:"created_at"`
	ExpiresAt         time.Time  `json:"expires_at"`
	ApprovedAt        *time.Time `json:"approved_at,omitempty"`
	ConsumedAt        *time.Time `json:"consumed_at,omitempty"`
	RevokedAt         *time.Time `json:"revoked_at,omitempty"`
}

// MCPResearchProposalInput contains a specific purpose and the exact catalog
// version observed by the requesting MCP host.
type MCPResearchProposalInput struct {
	Action        string
	Parameters    json.RawMessage
	Purpose       string
	Principal     string
	CatalogSHA256 string
}

// MCPResearchProposalStore owns short-lived, review-only MCP proposals.
// Requests contain synthetic parameters only and disappear with the process.
type MCPResearchProposalStore struct {
	mu       sync.Mutex
	requests map[string]MCPResearchProposal
	order    []string
	now      func() time.Time
}

func NewMCPResearchProposalStore() *MCPResearchProposalStore {
	return &MCPResearchProposalStore{requests: make(map[string]MCPResearchProposal), now: time.Now}
}

// Request creates a pending proposal after validating its exact synthetic-only
// action, parameters, purpose, principal, and catalog digest.
func (s *MCPResearchProposalStore) Request(input MCPResearchProposalInput) (MCPResearchProposal, error) {
	if s == nil {
		return MCPResearchProposal{}, ErrMCPResearchProposalInvalid
	}
	input.Action = strings.TrimSpace(input.Action)
	input.Purpose = strings.TrimSpace(input.Purpose)
	principalInput := strings.TrimSpace(input.Principal)
	principal := sanitizeMCPResearchPrincipal(principalInput)
	catalogDigest := strings.ToLower(strings.TrimSpace(input.CatalogSHA256))
	parameters, err := normalizeSyntheticResearchParameters(input.Parameters)
	if err != nil || input.Action != mcpResearchProposalAction || !validMCPResearchPurpose(input.Purpose) || principal == "" ||
		principalInput != "" && principal == "" || !validMCPResearchDigest(catalogDigest) {
		return MCPResearchProposal{}, ErrMCPResearchProposalInvalid
	}
	proposalDigest, argumentsDigest, err := digestMCPResearchProposal(input.Action, parameters, input.Purpose, principal, catalogDigest)
	if err != nil {
		return MCPResearchProposal{}, ErrMCPResearchProposalInvalid
	}
	id, err := newMCPResearchProposalID()
	if err != nil {
		return MCPResearchProposal{}, err
	}
	now := s.currentTime()
	request := MCPResearchProposal{
		ID: id, Tool: mcpResearchProposalTool, Action: input.Action, Parameters: string(parameters),
		Purpose: input.Purpose, Principal: principal, PrincipalVerified: false,
		Destination:   "Self-reported MCP host \"" + principal + "\" requested an inert BHG review item. No configured model provider is visible to BHG.",
		Retention:     "The proposal metadata and synthetic parameters remain in BHG process memory until expiry, bounded pruning, or process exit. The MCP host already supplied these parameters and may retain its copy.",
		CatalogSHA256: catalogDigest, ArgumentsSHA256: argumentsDigest, ProposalSHA256: proposalDigest,
		Status: "pending", CreatedAt: now, ExpiresAt: now.Add(mcpResearchProposalLifetime),
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(now)
	if len(s.requests) >= maxMCPResearchProposals {
		s.pruneOldestTerminalLocked()
		if len(s.requests) >= maxMCPResearchProposals {
			return MCPResearchProposal{}, ErrMCPResearchProposalState
		}
	}
	s.requests[id] = cloneMCPResearchProposal(request)
	s.order = append([]string{id}, s.order...)
	return cloneMCPResearchProposal(request), nil
}

// List returns a snapshot for the owner-review surface.
func (s *MCPResearchProposalStore) List() []MCPResearchProposal {
	if s == nil {
		return []MCPResearchProposal{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(s.currentTime())
	result := make([]MCPResearchProposal, 0, len(s.order))
	for _, id := range s.order {
		if request, ok := s.requests[id]; ok {
			result = append(result, cloneMCPResearchProposal(request))
		}
	}
	return result
}

// Approve records owner review only. It does not execute or authorize the action.
func (s *MCPResearchProposalStore) Approve(id, currentCatalogSHA256 string) (MCPResearchProposal, error) {
	return s.decide(id, "approved", currentCatalogSHA256)
}

// Deny closes a pending proposal without authorizing any action.
func (s *MCPResearchProposalStore) Deny(id string) (MCPResearchProposal, error) {
	return s.decide(id, "denied", "")
}

// Revoke invalidates an approved proposal before it is read once by the same
// self-reported MCP principal.
func (s *MCPResearchProposalStore) Revoke(id string) (MCPResearchProposal, error) {
	if s == nil {
		return MCPResearchProposal{}, ErrMCPResearchProposalMissing
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.currentTime()
	s.expireLocked(now)
	request, ok := s.requests[id]
	if !ok {
		return MCPResearchProposal{}, ErrMCPResearchProposalMissing
	}
	if request.Status == "expired" {
		return cloneMCPResearchProposal(request), ErrMCPResearchProposalExpired
	}
	if request.Status != "approved" {
		return MCPResearchProposal{}, ErrMCPResearchProposalState
	}
	request.Status = "revoked"
	request.RevokedAt = &now
	s.requests[id] = request
	return cloneMCPResearchProposal(request), nil
}

// Consume acknowledges one approved proposal for the exact current catalog and
// principal. The result remains an inert proposal; this method never executes it.
func (s *MCPResearchProposalStore) Consume(id, principal, currentCatalogSHA256 string) (MCPResearchProposal, error) {
	if s == nil {
		return MCPResearchProposal{}, ErrMCPResearchProposalMissing
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.currentTime()
	s.expireLocked(now)
	request, ok := s.requests[id]
	if !ok {
		return MCPResearchProposal{}, ErrMCPResearchProposalMissing
	}
	if request.Status == "expired" {
		return cloneMCPResearchProposal(request), ErrMCPResearchProposalExpired
	}
	if request.Status != "approved" || request.Tool != mcpResearchProposalTool || request.Principal != sanitizeMCPResearchPrincipal(principal) {
		return MCPResearchProposal{}, ErrMCPResearchProposalState
	}
	if !validMCPResearchDigest(currentCatalogSHA256) || !strings.EqualFold(request.CatalogSHA256, currentCatalogSHA256) {
		request.Status = "stale"
		s.requests[id] = request
		return cloneMCPResearchProposal(request), ErrMCPResearchProposalStale
	}
	request.Status = "consumed"
	request.ConsumedAt = &now
	s.requests[id] = request
	return cloneMCPResearchProposal(request), nil
}

func (s *MCPResearchProposalStore) decide(id, decision, currentCatalogSHA256 string) (MCPResearchProposal, error) {
	if s == nil {
		return MCPResearchProposal{}, ErrMCPResearchProposalMissing
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.currentTime()
	s.expireLocked(now)
	request, ok := s.requests[id]
	if !ok {
		return MCPResearchProposal{}, ErrMCPResearchProposalMissing
	}
	if request.Status == "expired" {
		return cloneMCPResearchProposal(request), ErrMCPResearchProposalExpired
	}
	if request.Status != "pending" {
		return MCPResearchProposal{}, ErrMCPResearchProposalState
	}
	if decision == "approved" {
		if !validMCPResearchDigest(currentCatalogSHA256) || !strings.EqualFold(request.CatalogSHA256, currentCatalogSHA256) {
			request.Status = "stale"
			s.requests[id] = request
			return cloneMCPResearchProposal(request), ErrMCPResearchProposalStale
		}
		request.ApprovedAt = &now
	}
	request.Status = decision
	s.requests[id] = request
	return cloneMCPResearchProposal(request), nil
}

func (s *MCPResearchProposalStore) expireLocked(now time.Time) {
	for id, request := range s.requests {
		if (request.Status == "pending" || request.Status == "approved") && !now.Before(request.ExpiresAt) {
			request.Status = "expired"
			s.requests[id] = request
		}
	}
	if len(s.order) > maxMCPResearchProposals {
		s.pruneLocked(maxMCPResearchProposals)
	}
}

func (s *MCPResearchProposalStore) pruneLocked(keep int) {
	for _, id := range s.order[keep:] {
		delete(s.requests, id)
	}
	s.order = append([]string(nil), s.order[:keep]...)
}

func (s *MCPResearchProposalStore) pruneOldestTerminalLocked() {
	for index := len(s.order) - 1; index >= 0; index-- {
		id := s.order[index]
		request, ok := s.requests[id]
		if !ok || request.Status == "denied" || request.Status == "revoked" || request.Status == "consumed" || request.Status == "expired" || request.Status == "stale" {
			delete(s.requests, id)
			s.order = append(s.order[:index], s.order[index+1:]...)
			return
		}
	}
}

func (s *MCPResearchProposalStore) currentTime() time.Time {
	if s != nil && s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}

func normalizeSyntheticResearchParameters(raw json.RawMessage) ([]byte, error) {
	if len(raw) == 0 || len(raw) > 4096 || !utf8.Valid(raw) {
		return nil, ErrMCPResearchProposalInvalid
	}
	var parameters struct {
		Scroll string `json:"scroll"`
	}
	if err := strictjson.Decode(raw, &parameters); err != nil || parameters.Scroll != "SYNTHETIC-CONTROL-001" {
		return nil, ErrMCPResearchProposalInvalid
	}
	return json.Marshal(parameters)
}

func digestMCPResearchProposal(action string, parameters []byte, purpose, principal, catalogDigest string) (string, string, error) {
	proposal := struct {
		Tool       string          `json:"tool"`
		Action     string          `json:"action"`
		Parameters json.RawMessage `json:"parameters"`
	}{Tool: mcpResearchProposalTool, Action: action, Parameters: parameters}
	encodedProposal, err := json.Marshal(proposal)
	if err != nil {
		return "", "", err
	}
	proposalSum := sha256.Sum256(encodedProposal)
	arguments := struct {
		Tool           string `json:"tool"`
		Action         string `json:"action"`
		ProposalSHA256 string `json:"proposal_sha256"`
		Purpose        string `json:"purpose"`
		Principal      string `json:"principal"`
		CatalogSHA256  string `json:"catalog_sha256"`
	}{mcpResearchProposalTool, action, hex.EncodeToString(proposalSum[:]), purpose, principal, catalogDigest}
	encodedArguments, err := json.Marshal(arguments)
	if err != nil {
		return "", "", err
	}
	argumentsSum := sha256.Sum256(encodedArguments)
	return hex.EncodeToString(proposalSum[:]), hex.EncodeToString(argumentsSum[:]), nil
}

func sanitizeMCPResearchPrincipal(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 120 || !utf8.ValidString(value) {
		return ""
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return ""
		}
	}
	return value
}

func validMCPResearchPurpose(value string) bool {
	if utf8.RuneCountInString(value) < 8 || utf8.RuneCountInString(value) > 240 || !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func validMCPResearchDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func newMCPResearchProposalID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "mcpresearch_" + hex.EncodeToString(raw[:]), nil
}

func cloneMCPResearchProposal(request MCPResearchProposal) MCPResearchProposal {
	if request.ApprovedAt != nil {
		approvedAt := *request.ApprovedAt
		request.ApprovedAt = &approvedAt
	}
	if request.ConsumedAt != nil {
		consumedAt := *request.ConsumedAt
		request.ConsumedAt = &consumedAt
	}
	if request.RevokedAt != nil {
		revokedAt := *request.RevokedAt
		request.RevokedAt = &revokedAt
	}
	return request
}
