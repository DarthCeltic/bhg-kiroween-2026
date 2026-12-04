package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/capabilities"
	"github.com/DarthCeltic/brain-housing-group/internal/scrollresearch"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const maxCoreResponseBytes = 1 << 20

// CoreAPI reads allowlisted status routes and uses two explicit consent routes on the local core.
type CoreAPI struct {
	baseURL string
	client  *http.Client
}

// Close releases idle loopback connections.
func (c *CoreAPI) Close() {
	c.client.CloseIdleConnections()
}

// NewCoreAPI accepts only a canonical 127.0.0.1 host and an explicit valid port.
func NewCoreAPI(listenAddress string) (*CoreAPI, error) {
	host, port, err := net.SplitHostPort(listenAddress)
	if err != nil || host != "127.0.0.1" || !validPort(port) {
		return nil, errors.New("BHG MCP core address must be 127.0.0.1 with a valid port")
	}

	transport := &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout: 2 * time.Second,
		}).DialContext,
	}
	return &CoreAPI{
		baseURL: "http://" + net.JoinHostPort(host, port),
		client: &http.Client{
			Transport: transport,
			Timeout:   3 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// Health reads the BHG health route and verifies its service identity.
func (c *CoreAPI) Health(ctx context.Context) (HealthStatus, error) {
	var status HealthStatus
	if err := c.getJSON(ctx, "/healthz", &status); err != nil {
		return HealthStatus{}, err
	}
	if status.Status != "local-session-workbench" {
		return HealthStatus{}, errors.New("the loopback endpoint did not identify as the BHG local core")
	}
	return status, nil
}

// SecurityBoundary reads the core's public qualification state and fails closed
// if required status fields are missing or the authorization claim contradicts
// either underlying qualification flag.
func (c *CoreAPI) SecurityBoundary(ctx context.Context) (SecurityBoundaryStatus, error) {
	var response struct {
		RuntimeMode                     string               `json:"runtime_mode"`
		SameUserProcessIsolation        string               `json:"same_user_process_isolation"`
		OwnerVerification               string               `json:"owner_verification"`
		SensitiveAuthorizationAvailable *bool                `json:"sensitive_authorization_available"`
		ProviderWritesEnabled           *bool                `json:"provider_writes_enabled"`
		Disclosure                      string               `json:"disclosure"`
		HostCapabilities                capabilities.Profile `json:"host_capabilities"`
	}
	if err := c.getJSON(ctx, "/api/v1/security-boundary", &response); err != nil {
		return SecurityBoundaryStatus{}, err
	}
	if strings.TrimSpace(response.RuntimeMode) == "" || strings.TrimSpace(response.SameUserProcessIsolation) == "" ||
		strings.TrimSpace(response.OwnerVerification) == "" || strings.TrimSpace(response.Disclosure) == "" ||
		response.SensitiveAuthorizationAvailable == nil || response.ProviderWritesEnabled == nil ||
		strings.TrimSpace(response.HostCapabilities.HostOS) == "" || strings.TrimSpace(response.HostCapabilities.HostArchitecture) == "" ||
		response.HostCapabilities.ExecutionLocation != "current-host" || response.HostCapabilities.CoreOwner != "BHG" ||
		response.HostCapabilities.CoreScope != "shared-local-core" || response.HostCapabilities.DataScope == "" ||
		response.HostCapabilities.PairedDeviceApproval == "" || response.HostCapabilities.RemoteExecution == "" {
		return SecurityBoundaryStatus{}, errors.New("bhg security boundary response is incomplete")
	}
	if response.HostCapabilities.OwnerVerification != response.OwnerVerification {
		return SecurityBoundaryStatus{}, errors.New("bhg host capability profile contradicts owner verification status")
	}
	if *response.SensitiveAuthorizationAvailable && (response.RuntimeMode != "windows-packaged-broker" ||
		response.SameUserProcessIsolation != "qualified" || response.OwnerVerification != "qualified") {
		return SecurityBoundaryStatus{}, errors.New("bhg security boundary response claims authorization without qualified packaged runtime and identity controls")
	}
	return SecurityBoundaryStatus{
		RuntimeMode: response.RuntimeMode, SameUserProcessIsolation: response.SameUserProcessIsolation,
		OwnerVerification: response.OwnerVerification, SensitiveAuthorizationAvailable: *response.SensitiveAuthorizationAvailable,
		ProviderWritesEnabled: *response.ProviderWritesEnabled, Disclosure: response.Disclosure, HostCapabilities: response.HostCapabilities,
	}, nil
}

// InvoiceDraftReadiness reads the read-only execution-gate status route.
func (c *CoreAPI) InvoiceDraftReadiness(ctx context.Context) (execution.DispatchReadiness, error) {
	var readiness execution.DispatchReadiness
	if err := c.getJSON(ctx, "/api/v1/execution/gates", &readiness); err != nil {
		return execution.DispatchReadiness{}, err
	}
	if readiness.Operation != "invoice.draft.create" || readiness.Environment != "sandbox" || len(readiness.Gates) != 6 {
		return execution.DispatchReadiness{}, errors.New("the BHG invoice readiness response has an unexpected contract")
	}
	return readiness, nil
}

// ScrollResearchStatus reads the BHG core's local connector configuration.
func (c *CoreAPI) ScrollResearchStatus(ctx context.Context) (scrollresearch.Status, error) {
	var status scrollresearch.Status
	if err := c.getJSON(ctx, "/api/v1/research/status", &status); err != nil {
		return scrollresearch.Status{}, err
	}
	if !slices.Equal(status.Tools, scrollresearch.Tools()) || status.TargetDetails != "withheld" || status.Execution != "dry-run-planning-only; execution-disabled" {
		return scrollresearch.Status{}, errors.New("BHG Scroll Research status returned an unexpected contract")
	}
	return status, nil
}

// CallScrollResearch uses only one of the fixed BHG research tool names.
func (c *CoreAPI) CallScrollResearch(ctx context.Context, toolName string, arguments json.RawMessage) (scrollresearch.Result, error) {
	if !knownScrollResearchTool(toolName) {
		return scrollresearch.Result{}, errors.New("unknown BHG Scroll Research tool")
	}
	if len(arguments) == 0 {
		arguments = json.RawMessage(`{}`)
	}
	if len(arguments) > 64<<10 || !utf8.Valid(arguments) {
		return scrollresearch.Result{}, errors.New("BHG Scroll Research arguments are invalid or too large")
	}
	var result scrollresearch.Result
	route := "/api/v1/research/tools/" + toolName
	body := struct {
		Arguments json.RawMessage `json:"arguments"`
	}{Arguments: arguments}
	if err := c.postJSON(ctx, route, body, &result); err != nil {
		return scrollresearch.Result{}, err
	}
	if result.Tool != toolName || result.Trust != "untrusted-research-source-data" || result.Error {
		return scrollresearch.Result{}, errors.New("BHG Scroll Research response failed its tool and trust contract")
	}
	return result, nil
}

func knownScrollResearchTool(name string) bool {
	for _, tool := range scrollresearch.Tools() {
		if tool.Name == name {
			return true
		}
	}
	return false
}

// RequestResearchProposal creates an inert, synthetic-only owner-review item.
// BHG rechecks the live action-catalog digest before storing the request.
func (c *CoreAPI) RequestResearchProposal(ctx context.Context, input authority.MCPResearchProposalInput) (authority.MCPResearchProposal, error) {
	var response struct {
		Request authority.MCPResearchProposal `json:"request"`
	}
	body := struct {
		Action        string          `json:"action"`
		Parameters    json.RawMessage `json:"parameters"`
		Purpose       string          `json:"purpose"`
		Principal     string          `json:"principal"`
		CatalogSHA256 string          `json:"catalog_sha256"`
	}{input.Action, input.Parameters, input.Purpose, input.Principal, input.CatalogSHA256}
	if err := c.postJSON(ctx, "/api/v1/mcp/research-proposals", body, &response); err != nil {
		return authority.MCPResearchProposal{}, err
	}
	request := response.Request
	proposalDigest, argumentsDigest, err := digestMCPResearchProposal(request.Action, json.RawMessage(request.Parameters), request.Purpose, request.Principal, request.CatalogSHA256)
	if err != nil || !validMCPResearchProposalID(request.ID) || request.Tool != "bhg_research_plan" || request.Action != strings.TrimSpace(input.Action) ||
		request.Parameters != canonicalSyntheticResearchParameters(input.Parameters) || request.Status != "pending" || request.Principal != input.Principal ||
		!strings.EqualFold(request.CatalogSHA256, strings.TrimSpace(input.CatalogSHA256)) || request.ArgumentsSHA256 != argumentsDigest ||
		request.ProposalSHA256 != proposalDigest || !time.Now().UTC().Before(request.ExpiresAt) {
		return authority.MCPResearchProposal{}, errors.New("BHG research proposal response failed its exact-action binding check")
	}
	return request, nil
}

// ConsumeResearchProposal reads one approved proposal receipt from the fixed
// BHG loopback API. It returns metadata only; it never calls the research planner.
func (c *CoreAPI) ConsumeResearchProposal(ctx context.Context, requestID, principal string) (authority.MCPResearchProposal, error) {
	if !validMCPResearchProposalID(requestID) {
		return authority.MCPResearchProposal{}, errors.New("invalid BHG MCP research proposal ID")
	}
	var response struct {
		Request authority.MCPResearchProposal `json:"request"`
	}
	body := struct {
		Principal string `json:"principal"`
	}{Principal: principal}
	route := "/api/v1/mcp/research-proposals/" + url.PathEscape(requestID) + "/consume"
	if err := c.postJSON(ctx, route, body, &response); err != nil {
		return authority.MCPResearchProposal{}, err
	}
	request := response.Request
	proposalDigest, argumentsDigest, err := digestMCPResearchProposal(request.Action, json.RawMessage(request.Parameters), request.Purpose, request.Principal, request.CatalogSHA256)
	if err != nil || request.ID != requestID || request.Status != "consumed" || request.Tool != "bhg_research_plan" ||
		request.Action != "acquire.dry_run" || request.Principal != principal || !validMCPResearchDigest(request.CatalogSHA256) ||
		request.ArgumentsSHA256 != argumentsDigest || request.ProposalSHA256 != proposalDigest || request.ConsumedAt == nil {
		return authority.MCPResearchProposal{}, errors.New("BHG research proposal response failed its approval binding check")
	}
	return request, nil
}

// RequestContinuityAccess creates a pending BHG owner-consent request without
// returning private item contents to the MCP host.
func (c *CoreAPI) RequestContinuityAccess(ctx context.Context, itemID, purpose, principal string) (authority.MCPAccessRequest, error) {
	var response struct {
		Request authority.MCPAccessRequest `json:"request"`
	}
	body := struct {
		ItemID    string `json:"item_id"`
		Purpose   string `json:"purpose"`
		Principal string `json:"principal"`
	}{ItemID: itemID, Purpose: purpose, Principal: principal}
	if err := c.postJSON(ctx, "/api/v1/mcp/access-requests", body, &response); err != nil {
		return authority.MCPAccessRequest{}, err
	}
	argumentsDigest := digestContinuityAccessArguments(response.Request.ItemID, response.Request.Purpose)
	if response.Request.ID == "" || response.Request.Status != "pending" || response.Request.Tool != "bhg_read_continuity_item" || response.Request.Principal != principal ||
		response.Request.ArgumentsSHA256 != argumentsDigest || response.Request.ItemID != strings.TrimSpace(itemID) || response.Request.Purpose != strings.TrimSpace(purpose) || !time.Now().UTC().Before(response.Request.ExpiresAt) {
		return authority.MCPAccessRequest{}, errors.New("BHG MCP access request returned an unexpected contract")
	}
	return response.Request, nil
}

// ReadContinuityItem consumes one exact, owner-approved access request.
func (c *CoreAPI) ReadContinuityItem(ctx context.Context, requestID, principal string) (ContinuityRead, error) {
	if !validMCPAccessRequestID(requestID) {
		return ContinuityRead{}, errors.New("invalid BHG MCP access request ID")
	}
	var response ContinuityRead
	body := struct {
		Principal string `json:"principal"`
	}{Principal: principal}
	route := "/api/v1/mcp/access-requests/" + url.PathEscape(requestID) + "/read"
	if err := c.postJSON(ctx, route, body, &response); err != nil {
		return ContinuityRead{}, err
	}
	if response.Request.ID != requestID || response.Request.Status != "consumed" || response.Request.Tool != "bhg_read_continuity_item" ||
		response.Request.Principal != principal || response.Item.ItemID != response.Request.ItemID || response.Item.Version.Number != response.Request.SourceVersion {
		return ContinuityRead{}, errors.New("BHG MCP Continuity response failed the approval binding check")
	}
	if response.Request.ArgumentsSHA256 != digestContinuityAccessArguments(response.Request.ItemID, response.Request.Purpose) {
		return ContinuityRead{}, errors.New("BHG MCP Continuity arguments do not match the approved request")
	}
	encoded, err := json.Marshal(response.Item)
	if err != nil {
		return ContinuityRead{}, errors.New("BHG MCP Continuity response could not be verified")
	}
	digest := sha256.Sum256(encoded)
	if hex.EncodeToString(digest[:]) != response.Request.ContentSHA256 {
		return ContinuityRead{}, errors.New("BHG MCP Continuity response digest does not match its approved version")
	}
	if !time.Now().UTC().Before(response.Request.ExpiresAt) {
		return ContinuityRead{}, errors.New("BHG MCP Continuity approval expired before release")
	}
	return response, nil
}

func (c *CoreAPI) postJSON(ctx context.Context, route string, body, destination any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return errors.New("could not encode the BHG MCP request")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+route, bytes.NewReader(encoded))
	if err != nil {
		return errors.New("could not prepare the BHG MCP request")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Cache-Control", "no-store")
	request.Header.Set("Origin", c.baseURL)
	response, err := c.client.Do(request)
	if err != nil {
		return fmt.Errorf("BHG local consent request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusCreated {
		return fmt.Errorf("BHG local consent route returned HTTP %d", response.StatusCode)
	}
	contentType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || strings.ToLower(contentType) != "application/json" {
		return errors.New("BHG local consent route returned a non-JSON response")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxCoreResponseBytes+1))
	if err != nil || len(data) > maxCoreResponseBytes {
		return errors.New("BHG local consent response exceeded its read limit")
	}
	if err := strictjson.Decode(data, destination); err != nil {
		return fmt.Errorf("BHG local consent response failed strict JSON validation: %w", err)
	}
	return nil
}

func validMCPAccessRequestID(value string) bool {
	if !strings.HasPrefix(value, "mcpaccess_") || len(value) != len("mcpaccess_")+32 {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(value, "mcpaccess_"))
	return err == nil
}

func validMCPResearchProposalID(value string) bool {
	if !strings.HasPrefix(value, "mcpresearch_") || len(value) != len("mcpresearch_")+32 {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(value, "mcpresearch_"))
	return err == nil
}

func canonicalSyntheticResearchParameters(raw json.RawMessage) string {
	var parameters struct {
		Scroll string `json:"scroll"`
	}
	if len(raw) == 0 || strictjson.Decode(raw, &parameters) != nil || parameters.Scroll != "SYNTHETIC-CONTROL-001" {
		return ""
	}
	encoded, err := json.Marshal(parameters)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func digestMCPResearchProposal(action string, parameters json.RawMessage, purpose, principal, catalogDigest string) (string, string, error) {
	proposal := struct {
		Tool       string          `json:"tool"`
		Action     string          `json:"action"`
		Parameters json.RawMessage `json:"parameters"`
	}{Tool: "bhg_research_plan", Action: action, Parameters: parameters}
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
	}{"bhg_research_plan", action, hex.EncodeToString(proposalSum[:]), purpose, principal, catalogDigest}
	encodedArguments, err := json.Marshal(arguments)
	if err != nil {
		return "", "", err
	}
	argumentsSum := sha256.Sum256(encodedArguments)
	return hex.EncodeToString(proposalSum[:]), hex.EncodeToString(argumentsSum[:]), nil
}

func validMCPResearchDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func digestContinuityAccessArguments(itemID, purpose string) string {
	arguments := struct {
		Tool    string `json:"tool"`
		ItemID  string `json:"item_id"`
		Purpose string `json:"purpose"`
	}{Tool: "bhg_read_continuity_item", ItemID: itemID, Purpose: purpose}
	encoded, err := json.Marshal(arguments)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func (c *CoreAPI) getJSON(ctx context.Context, route string, destination any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+route, nil)
	if err != nil {
		return errors.New("could not prepare a read-only BHG status request")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Cache-Control", "no-store")
	response, err := c.client.Do(request)
	if err != nil {
		return fmt.Errorf("BHG local status request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("BHG local status route returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxCoreResponseBytes+1))
	if err != nil {
		return errors.New("could not read the BHG local status response")
	}
	if len(body) > maxCoreResponseBytes {
		return errors.New("BHG local status response exceeded its size limit")
	}
	if err := strictjson.Decode(body, destination); err != nil {
		return fmt.Errorf("BHG local status response failed strict JSON validation: %w", err)
	}
	return nil
}

func validPort(port string) bool {
	parsed, err := strconv.Atoi(port)
	return err == nil && parsed > 0 && parsed <= 65535 && strconv.Itoa(parsed) == port
}

var _ CoreReader = (*CoreAPI)(nil)
