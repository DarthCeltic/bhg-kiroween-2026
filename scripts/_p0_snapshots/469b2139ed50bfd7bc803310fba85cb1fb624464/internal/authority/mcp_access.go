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
)

const (
	mcpContinuityReadTool  = "bhg_read_continuity_item"
	mcpAccessLifetime      = 5 * time.Minute
	maxMCPAccessRequests   = 50
	mcpAccessPolicyVersion = "mcp-continuity-egress-v2"
)

var (
	ErrMCPAccessInvalid = errors.New("invalid MCP access request")
	ErrMCPAccessState   = errors.New("MCP access request is not available in this state")
	ErrMCPAccessExpired = errors.New("MCP access request expired")
	ErrMCPAccessMissing = errors.New("MCP access request not found")
)

// MCPAccessRequest is an expiring, one-item, one-use consent decision for a
// private Continuity read. Principal is supplied by the MCP handshake and is
// deliberately marked unverified because MCP client identity is self-asserted.
type MCPAccessRequest struct {
	ID                string             `json:"id"`
	Tool              string             `json:"tool"`
	ItemID            string             `json:"item_id"`
	Purpose           string             `json:"purpose"`
	Principal         string             `json:"principal"`
	PrincipalVerified bool               `json:"principal_verified"`
	Destination       string             `json:"destination"`
	Retention         MCPAccessRetention `json:"retention"`
	Fields            []string           `json:"fields"`
	PolicyVersion     string             `json:"policy_version"`
	Scope             string             `json:"scope"`
	ExcludedFields    []string           `json:"excluded_fields"`
	RedactedFields    []string           `json:"redacted_fields"`
	SourceSessionID   string             `json:"source_session_id"`
	SourceRevision    uint64             `json:"source_revision"`
	SourceVersion     int                `json:"source_version"`
	ArgumentsSHA256   string             `json:"arguments_sha256"`
	ContentSHA256     string             `json:"content_sha256"`
	Status            string             `json:"status"`
	CreatedAt         time.Time          `json:"created_at"`
	ExpiresAt         time.Time          `json:"expires_at"`
	ApprovedAt        *time.Time         `json:"approved_at,omitempty"`
	ConsumedAt        *time.Time         `json:"consumed_at,omitempty"`
	RevokedAt         *time.Time         `json:"revoked_at,omitempty"`
}

// MCPAccessRetention records what BHG, the self-reported host, and its model
// provider can retain for this one-use read. Provider retention is outside
// BHG's observable boundary.
type MCPAccessRetention struct {
	BHG           string `json:"bhg"`
	MCPHost       string `json:"mcp_host"`
	ModelProvider string `json:"model_provider"`
}

// MCPAccessRequestInput contains the exact source version and data digest
// covered by an owner decision. The content itself is not retained here.
type MCPAccessRequestInput struct {
	ItemID          string
	Purpose         string
	Principal       string
	SourceSessionID string
	SourceRevision  uint64
	SourceVersion   int
	ContentSHA256   string
}

// MCPAccessStore owns volatile consent requests for MCP access to BHG session
// data. Requests disappear when the core process exits.
type MCPAccessStore struct {
	mu       sync.Mutex
	requests map[string]MCPAccessRequest
	order    []string
	now      func() time.Time
}

func NewMCPAccessStore() *MCPAccessStore {
	return &MCPAccessStore{requests: make(map[string]MCPAccessRequest), now: time.Now}
}

func (s *MCPAccessStore) Request(input MCPAccessRequestInput) (MCPAccessRequest, error) {
	if s == nil {
		return MCPAccessRequest{}, ErrMCPAccessInvalid
	}
	input.ItemID = strings.TrimSpace(input.ItemID)
	input.Purpose = strings.TrimSpace(input.Purpose)
	principalInput := strings.TrimSpace(input.Principal)
	input.Principal = sanitizeMCPPrincipal(principalInput)
	input.SourceSessionID = strings.TrimSpace(input.SourceSessionID)
	input.ContentSHA256 = strings.ToLower(strings.TrimSpace(input.ContentSHA256))
	if input.ItemID == "" || len(input.ItemID) > 120 || !validMCPPurpose(input.Purpose) || input.SourceSessionID == "" || len(input.SourceSessionID) > 120 ||
		input.SourceRevision == 0 || input.SourceVersion < 1 || !validSHA256(input.ContentSHA256) || principalInput != "" && input.Principal == "" {
		return MCPAccessRequest{}, ErrMCPAccessInvalid
	}
	if input.Principal == "" {
		input.Principal = "Unknown MCP host"
	}
	argumentsDigest, err := digestMCPAccessArguments(input.ItemID, input.Purpose)
	if err != nil {
		return MCPAccessRequest{}, err
	}
	id, err := newMCPAccessID()
	if err != nil {
		return MCPAccessRequest{}, err
	}
	now := s.currentTime()
	request := MCPAccessRequest{
		ID:                id,
		Tool:              mcpContinuityReadTool,
		ItemID:            input.ItemID,
		Purpose:           input.Purpose,
		Principal:         input.Principal,
		PrincipalVerified: false,
		Destination:       "Self-reported MCP host \"" + input.Principal + "\" and any model provider configured by that host; neither identity is verified by BHG.",
		Retention: MCPAccessRetention{
			BHG:           "The source remains in the current in-memory Continuity session. This request stores metadata and digests, not a second content copy. Request metadata remains in memory until process exit or bounded queue pruning.",
			MCPHost:       "If approved, the host receives the exact one-item read over stdio. BHG cannot prevent the host from retaining its returned copy.",
			ModelProvider: "The host may send the item to its configured model provider. Provider identity and retention are not visible to BHG.",
		},
		Fields:          []string{"item_id", "kind", "version.number", "version.title", "version.body", "version.topic", "version.valid_from", "version.valid_until", "version.saved_at"},
		PolicyVersion:   mcpAccessPolicyVersion,
		Scope:           "one Continuity item; latest current version only; one read; expires after five minutes",
		ExcludedFields:  []string{"other_items", "prior_versions", "other_sessions", "attachments", "source_evidence", "owner_credentials", "execution_authority"},
		RedactedFields:  []string{},
		SourceSessionID: input.SourceSessionID,
		SourceRevision:  input.SourceRevision,
		SourceVersion:   input.SourceVersion,
		ArgumentsSHA256: argumentsDigest,
		ContentSHA256:   input.ContentSHA256,
		Status:          "pending",
		CreatedAt:       now,
		ExpiresAt:       now.Add(mcpAccessLifetime),
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(now)
	if len(s.requests) >= maxMCPAccessRequests {
		s.pruneOldestTerminalLocked()
		if len(s.requests) >= maxMCPAccessRequests {
			return MCPAccessRequest{}, ErrMCPAccessState
		}
	}
	s.requests[id] = cloneMCPAccessRequest(request)
	s.order = append([]string{id}, s.order...)
	return cloneMCPAccessRequest(request), nil
}

func (s *MCPAccessStore) List() []MCPAccessRequest {
	if s == nil {
		return []MCPAccessRequest{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(s.currentTime())
	result := make([]MCPAccessRequest, 0, len(s.order))
	for _, id := range s.order {
		if request, ok := s.requests[id]; ok {
			result = append(result, cloneMCPAccessRequest(request))
		}
	}
	return result
}

func (s *MCPAccessStore) Approve(id string) (MCPAccessRequest, error) {
	return s.decide(id, "approved")
}

func (s *MCPAccessStore) Deny(id string) (MCPAccessRequest, error) {
	return s.decide(id, "denied")
}

func (s *MCPAccessStore) Revoke(id string) (MCPAccessRequest, error) {
	if s == nil {
		return MCPAccessRequest{}, ErrMCPAccessMissing
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.currentTime()
	s.expireLocked(now)
	request, ok := s.requests[id]
	if !ok {
		return MCPAccessRequest{}, ErrMCPAccessMissing
	}
	if request.Status == "expired" {
		return cloneMCPAccessRequest(request), ErrMCPAccessExpired
	}
	if request.Status != "approved" {
		return MCPAccessRequest{}, ErrMCPAccessState
	}
	request.Status = "revoked"
	request.RevokedAt = &now
	s.requests[id] = request
	return cloneMCPAccessRequest(request), nil
}

func (s *MCPAccessStore) Consume(id, principal string) (MCPAccessRequest, error) {
	if s == nil {
		return MCPAccessRequest{}, ErrMCPAccessMissing
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.currentTime()
	s.expireLocked(now)
	request, ok := s.requests[id]
	if !ok {
		return MCPAccessRequest{}, ErrMCPAccessMissing
	}
	if request.Status == "expired" {
		return cloneMCPAccessRequest(request), ErrMCPAccessExpired
	}
	if request.Status != "approved" || request.Tool != mcpContinuityReadTool || request.Principal != sanitizeMCPPrincipal(principal) {
		return MCPAccessRequest{}, ErrMCPAccessState
	}
	request.Status = "consumed"
	request.ConsumedAt = &now
	s.requests[id] = request
	return cloneMCPAccessRequest(request), nil
}

func (s *MCPAccessStore) decide(id, decision string) (MCPAccessRequest, error) {
	if s == nil {
		return MCPAccessRequest{}, ErrMCPAccessMissing
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.currentTime()
	s.expireLocked(now)
	request, ok := s.requests[id]
	if !ok {
		return MCPAccessRequest{}, ErrMCPAccessMissing
	}
	if request.Status == "expired" {
		return cloneMCPAccessRequest(request), ErrMCPAccessExpired
	}
	if request.Status != "pending" {
		return MCPAccessRequest{}, ErrMCPAccessState
	}
	if !now.Before(request.ExpiresAt) {
		request.Status = "expired"
		s.requests[id] = request
		return cloneMCPAccessRequest(request), ErrMCPAccessExpired
	}
	request.Status = decision
	if decision == "approved" {
		request.ApprovedAt = &now
	}
	s.requests[id] = request
	return cloneMCPAccessRequest(request), nil
}

func (s *MCPAccessStore) expireLocked(now time.Time) {
	for id, request := range s.requests {
		if (request.Status == "pending" || request.Status == "approved") && !now.Before(request.ExpiresAt) {
			request.Status = "expired"
			s.requests[id] = request
		}
	}
	s.pruneLocked(maxMCPAccessRequests)
}

func (s *MCPAccessStore) pruneLocked(keep int) {
	if len(s.order) <= keep {
		return
	}
	for _, id := range s.order[keep:] {
		delete(s.requests, id)
	}
	s.order = append([]string(nil), s.order[:keep]...)
}

func (s *MCPAccessStore) pruneOldestTerminalLocked() {
	for index := len(s.order) - 1; index >= 0; index-- {
		id := s.order[index]
		request, ok := s.requests[id]
		if !ok || request.Status == "denied" || request.Status == "revoked" || request.Status == "consumed" || request.Status == "expired" {
			delete(s.requests, id)
			s.order = append(s.order[:index], s.order[index+1:]...)
			return
		}
	}
}

func (s *MCPAccessStore) currentTime() time.Time {
	if s != nil && s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}

func validMCPPurpose(value string) bool {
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

func sanitizeMCPPrincipal(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 120 || !utf8.ValidString(value) {
		return ""
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return ""
		}
	}
	return value
}

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func digestMCPAccessArguments(itemID, purpose string) (string, error) {
	arguments := struct {
		Tool    string `json:"tool"`
		ItemID  string `json:"item_id"`
		Purpose string `json:"purpose"`
	}{Tool: mcpContinuityReadTool, ItemID: itemID, Purpose: purpose}
	encoded, err := json.Marshal(arguments)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func newMCPAccessID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "mcpaccess_" + hex.EncodeToString(raw[:]), nil
}

func cloneMCPAccessRequest(request MCPAccessRequest) MCPAccessRequest {
	request.Fields = append([]string(nil), request.Fields...)
	request.ExcludedFields = append([]string(nil), request.ExcludedFields...)
	request.RedactedFields = append([]string{}, request.RedactedFields...)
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
