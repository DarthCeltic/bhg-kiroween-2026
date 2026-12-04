package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/scrollresearch"
)

func TestNewCoreAPIRejectsNonLoopbackOrInvalidAddresses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		address string
	}{
		{name: "hostname", address: "localhost:8787"},
		{name: "wildcard", address: "0.0.0.0:8787"},
		{name: "ipv6 loopback", address: "[::1]:8787"},
		{name: "zero port", address: "127.0.0.1:0"},
		{name: "invalid port", address: "127.0.0.1:abc"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if _, err := NewCoreAPI(test.address); err == nil {
				t.Errorf("NewCoreAPI(%q) error = nil, want non-loopback or invalid address rejection", test.address)
			}
		})
	}
}

func TestCoreAPIReadsOnlyKnownStatusRoutes(t *testing.T) {
	t.Parallel()
	var routes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes = append(routes, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/healthz":
			_, _ = fmt.Fprint(w, `{"status":"local-session-workbench","evidence_storage":"session-memory-only","execution_ledger":"ready-synthetic-only","provider_dispatch":"disabled","agent_runtime":"not-configured","external_connectors":"not-configured","local_model_use":"explicit-per-source-grant-required","build_revision":"0123456789abcdef0123456789abcdef01234567","build_modified":"false","go_version":"go1.27.2"}`)
		case "/api/v1/execution/gates":
			_, _ = fmt.Fprint(w, `{"operation":"invoice.draft.create","environment":"sandbox","provider_writes_enabled":false,"trusted_evaluators_connected":false,"gates":[{"code":"one","label":"one","status":"not_qualified","reason":"blocked","next_action_owner":"engineering","next_action":"qualify"},{"code":"two","label":"two","status":"not_qualified","reason":"blocked","next_action_owner":"engineering","next_action":"qualify"},{"code":"three","label":"three","status":"not_qualified","reason":"blocked","next_action_owner":"engineering","next_action":"qualify"},{"code":"four","label":"four","status":"not_qualified","reason":"blocked","next_action_owner":"engineering","next_action":"qualify"},{"code":"five","label":"five","status":"not_qualified","reason":"blocked","next_action_owner":"engineering","next_action":"qualify"},{"code":"six","label":"six","status":"not_qualified","reason":"blocked","next_action_owner":"engineering","next_action":"qualify"}]}`)
		case "/api/v1/security-boundary":
			_, _ = fmt.Fprint(w, `{"runtime_mode":"unpackaged-development","same_user_process_isolation":"not_qualified","owner_verification":"not_qualified","sensitive_authorization_available":false,"provider_writes_enabled":false,"disclosure":"Synthetic test boundary; sensitive access is unavailable.","host_capabilities":{"host_os":"windows","host_architecture":"amd64","execution_location":"current-host","core_owner":"BHG","core_scope":"shared-local-core","data_scope":"synthetic-only","owner_verification":"not_qualified","protected_storage":"not-qualified","background_execution":"not-qualified","paired_device_approval":"not-available","remote_execution":"not-available"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	parsedURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("url.Parse(%q) error = %v, want valid httptest URL", server.URL, err)
	}
	reader, err := NewCoreAPI(parsedURL.Host)
	if err != nil {
		t.Fatalf("NewCoreAPI(%q) error = %v, want loopback reader", parsedURL.Host, err)
	}

	status, err := reader.Health(context.Background())
	if err != nil {
		t.Fatalf("CoreAPI.Health() error = %v, want valid BHG status", err)
	}
	if status.ProviderDispatch != "disabled" || status.EvidenceStorage != "session-memory-only" {
		t.Errorf("CoreAPI.Health() = %#v, want dispatch disabled and session-only evidence", status)
	}
	if status.BuildRevision != "0123456789abcdef0123456789abcdef01234567" || status.BuildModified != "false" || status.GoVersion != "go1.27.2" {
		t.Errorf("CoreAPI.Health() build identity = %#v, want revision, modified state, and Go version", status)
	}
	readiness, err := reader.InvoiceDraftReadiness(context.Background())
	if err != nil {
		t.Fatalf("CoreAPI.InvoiceDraftReadiness() error = %v, want six-gate readiness", err)
	}
	if readiness.ProviderWritesEnabled || len(readiness.Gates) != 6 {
		t.Errorf("CoreAPI.InvoiceDraftReadiness() = %#v, want six gates and provider writes disabled", readiness)
	}
	boundary, err := reader.SecurityBoundary(context.Background())
	if err != nil {
		t.Fatalf("CoreAPI.SecurityBoundary() error = %v, want complete current qualification state", err)
	}
	if boundary.SensitiveAuthorizationAvailable || boundary.ProviderWritesEnabled || boundary.SameUserProcessIsolation != "not_qualified" || boundary.OwnerVerification != "not_qualified" {
		t.Errorf("CoreAPI.SecurityBoundary() = %#v, want owner/same-user state unqualified and access/writes off", boundary)
	}
	if boundary.HostCapabilities.CoreOwner != "BHG" || boundary.HostCapabilities.ExecutionLocation != "current-host" ||
		boundary.HostCapabilities.RemoteExecution != "not-available" {
		t.Errorf("CoreAPI.SecurityBoundary() host capabilities = %#v, want BHG-owned current-host execution with remote execution unavailable", boundary.HostCapabilities)
	}
	if got, want := strings.Join(routes, ","), "GET /healthz,GET /api/v1/execution/gates,GET /api/v1/security-boundary"; got != want {
		t.Errorf("CoreAPI status routes = %q, want only %q", got, want)
	}
}

func TestCoreAPIFailsClosedOnIncompleteOrContradictorySecurityBoundary(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		body string
	}{
		{
			name: "missing required write state",
			body: `{"runtime_mode":"unpackaged-development","same_user_process_isolation":"not_qualified","owner_verification":"not_qualified","sensitive_authorization_available":false,"disclosure":"locked"}`,
		},
		{
			name: "authorization contradicts qualification",
			body: `{"runtime_mode":"unpackaged-development","same_user_process_isolation":"not_qualified","owner_verification":"not_qualified","sensitive_authorization_available":true,"provider_writes_enabled":false,"disclosure":"locked","host_capabilities":{"host_os":"windows","host_architecture":"amd64","execution_location":"current-host","core_owner":"BHG","core_scope":"shared-local-core","data_scope":"synthetic-only","owner_verification":"not_qualified","protected_storage":"not-qualified","background_execution":"not-qualified","paired_device_approval":"not-available","remote_execution":"not-available"}}`,
		},
		{
			name: "authorization claims qualified identity without packaged runtime",
			body: `{"runtime_mode":"unpackaged-development","same_user_process_isolation":"qualified","owner_verification":"qualified","sensitive_authorization_available":true,"provider_writes_enabled":false,"disclosure":"locked","host_capabilities":{"host_os":"windows","host_architecture":"amd64","execution_location":"current-host","core_owner":"BHG","core_scope":"shared-local-core","data_scope":"synthetic-only","owner_verification":"qualified","protected_storage":"not-qualified","background_execution":"not-qualified","paired_device_approval":"not-available","remote_execution":"not-available"}}`,
		},
		{
			name: "host capability profile contradicts owner boundary",
			body: `{"runtime_mode":"unpackaged-development","same_user_process_isolation":"not_qualified","owner_verification":"not_qualified","sensitive_authorization_available":false,"provider_writes_enabled":false,"disclosure":"locked","host_capabilities":{"host_os":"windows","host_architecture":"amd64","execution_location":"current-host","core_owner":"BHG","core_scope":"shared-local-core","data_scope":"synthetic-only","owner_verification":"qualified","protected_storage":"not-qualified","background_execution":"not-qualified","paired_device_approval":"not-available","remote_execution":"not-available"}}`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/security-boundary" {
					t.Errorf("request = %s %s; want GET /api/v1/security-boundary", r.Method, r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprint(w, test.body)
			}))
			defer server.Close()
			parsedURL, err := url.Parse(server.URL)
			if err != nil {
				t.Fatalf("url.Parse(%q) error = %v", server.URL, err)
			}
			reader, err := NewCoreAPI(parsedURL.Host)
			if err != nil {
				t.Fatalf("NewCoreAPI(%q) error = %v", parsedURL.Host, err)
			}
			defer reader.Close()
			if _, err := reader.SecurityBoundary(context.Background()); err == nil {
				t.Fatal("SecurityBoundary() error = nil, want malformed or contradictory state rejected")
			}
		})
	}
}

func TestCoreAPIRoutesBHGScrollResearchThroughBHGOnly(t *testing.T) {
	t.Parallel()
	var routes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes = append(routes, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.URL.Path {
		case "/api/v1/research/status":
			_ = json.NewEncoder(w).Encode(scrollresearch.New(scrollresearch.Config{}).Status())
		case "/api/v1/research/tools/bhg_research_scrolls":
			if r.Method != http.MethodPost || r.Header.Get("Origin") != "http://"+r.Host {
				t.Errorf("research call method/origin = %s/%q, want POST and same-origin", r.Method, r.Header.Get("Origin"))
			}
			var body struct {
				Arguments map[string]any `json:"arguments"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Arguments["limit"] != float64(5) {
				t.Errorf("research call body = %#v, %v; want fixed tool arguments", body, err)
			}
			_ = json.NewEncoder(w).Encode(scrollresearch.Result{Tool: "bhg_research_scrolls", Trust: "untrusted-research-source-data", Data: map[string]any{"synthetic": true}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	parsedURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("url.Parse(%q) error = %v", server.URL, err)
	}
	core, err := NewCoreAPI(parsedURL.Host)
	if err != nil {
		t.Fatalf("NewCoreAPI(%q) error = %v", parsedURL.Host, err)
	}
	t.Cleanup(core.Close)

	status, err := core.ScrollResearchStatus(context.Background())
	if err != nil || len(status.Tools) != 8 || status.TargetDetails != "withheld" {
		t.Fatalf("ScrollResearchStatus() = %#v, %v; want BHG status with eight fixed tools", status, err)
	}
	result, err := core.CallScrollResearch(context.Background(), "bhg_research_scrolls", json.RawMessage(`{"limit":5}`))
	if err != nil || result.Tool != "bhg_research_scrolls" || result.Trust != "untrusted-research-source-data" {
		t.Fatalf("CallScrollResearch() = %#v, %v; want fixed BHG tool response", result, err)
	}
	if _, err := core.CallScrollResearch(context.Background(), "argus_submit", json.RawMessage(`{}`)); err == nil {
		t.Error("CallScrollResearch(argus_submit) error = nil, want unknown tool rejection")
	}
	if got, want := strings.Join(routes, ","), "GET /api/v1/research/status,POST /api/v1/research/tools/bhg_research_scrolls"; got != want {
		t.Errorf("BHG research API routes = %q, want only %q", got, want)
	}
}

func TestCoreAPIFailsClosedOnScrollResearchToolCatalogDrift(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(*scrollresearch.Status)
	}{
		{
			name: "renamed tool with same catalog size",
			mutate: func(status *scrollresearch.Status) {
				status.Tools[0].Name = "argus_submit"
			},
		},
		{
			name: "tool no longer marked dry run only",
			mutate: func(status *scrollresearch.Status) {
				status.Tools[0].DryRunOnly = false
			},
		},
		{
			name: "tool order changed",
			mutate: func(status *scrollresearch.Status) {
				status.Tools[0], status.Tools[1] = status.Tools[1], status.Tools[0]
			},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			status := scrollresearch.New(scrollresearch.Config{}).Status()
			testCase.mutate(&status)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/research/status" {
					t.Errorf("request = %s %s; want GET /api/v1/research/status", r.Method, r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				if err := json.NewEncoder(w).Encode(status); err != nil {
					t.Errorf("json.NewEncoder(w).Encode(status) error = %v, want nil", err)
				}
			}))
			t.Cleanup(server.Close)
			parsedURL, err := url.Parse(server.URL)
			if err != nil {
				t.Fatalf("url.Parse(%q) error = %v, want valid httptest URL", server.URL, err)
			}
			core, err := NewCoreAPI(parsedURL.Host)
			if err != nil {
				t.Fatalf("NewCoreAPI(%q) error = %v, want loopback core client", parsedURL.Host, err)
			}
			t.Cleanup(core.Close)
			if _, err := core.ScrollResearchStatus(context.Background()); err == nil {
				t.Error("CoreAPI.ScrollResearchStatus() error = nil, want mismatched exact BHG tool catalog rejected")
			}
		})
	}
}

func TestCoreAPIUsesFixedLocalConsentRoutesAndVerifiesExactRead(t *testing.T) {
	item := ContinuityItem{ItemID: "ctx_synthetic", Kind: "note", Version: agentcontext.ContinuityVersion{Number: 1, Title: "Synthetic", Body: "Approved text only."}}
	itemBytes, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(itemBytes)
	requestID := "mcpaccess_0123456789abcdef0123456789abcdef"
	baseRequest := authority.MCPAccessRequest{
		ID: requestID, Tool: "bhg_read_continuity_item", ItemID: item.ItemID, Purpose: "Summarize the approved note",
		Principal: "Kiro test 1.0", Destination: "host model provider", Fields: []string{"kind", "title", "body", "version"},
		SourceSessionID: "continuity_synthetic", SourceRevision: 2, SourceVersion: 1,
		ArgumentsSHA256: digestContinuityAccessArguments(item.ItemID, "Summarize the approved note"),
		ContentSHA256:   hex.EncodeToString(digest[:]), ExpiresAt: time.Now().UTC().Add(time.Minute),
	}
	var routes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes = append(routes, r.Method+" "+r.URL.Path)
		if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("consent request headers Origin/Content-Type = %q/%q", r.Header.Get("Origin"), r.Header.Get("Content-Type"))
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.URL.Path {
		case "/api/v1/mcp/access-requests":
			if r.Method != http.MethodPost {
				t.Errorf("request route method = %s, want POST", r.Method)
			}
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["item_id"] != item.ItemID || body["principal"] != baseRequest.Principal {
				t.Errorf("request route body = %#v, %v", body, err)
			}
			baseRequest.Status = "pending"
			_ = json.NewEncoder(w).Encode(map[string]authority.MCPAccessRequest{"request": baseRequest})
		case "/api/v1/mcp/access-requests/" + requestID + "/read":
			if r.Method != http.MethodPost {
				t.Errorf("read route method = %s, want POST", r.Method)
			}
			baseRequest.Status = "consumed"
			_ = json.NewEncoder(w).Encode(ContinuityRead{Request: baseRequest, Item: item})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	parsedURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewCoreAPI(parsedURL.Host)
	if err != nil {
		t.Fatalf("NewCoreAPI(%q): %v", parsedURL.Host, err)
	}
	defer client.Close()

	requested, err := client.RequestContinuityAccess(context.Background(), item.ItemID, baseRequest.Purpose, baseRequest.Principal)
	if err != nil || requested.Status != "pending" || requested.ID != requestID {
		t.Fatalf("RequestContinuityAccess() = %#v, %v", requested, err)
	}
	read, err := client.ReadContinuityItem(context.Background(), requestID, baseRequest.Principal)
	if err != nil || read.Item.Version.Body != item.Version.Body || read.Request.ContentSHA256 != baseRequest.ContentSHA256 {
		t.Fatalf("ReadContinuityItem() = %#v, %v", read, err)
	}
	if got, want := strings.Join(routes, ","), "POST /api/v1/mcp/access-requests,POST /api/v1/mcp/access-requests/"+requestID+"/read"; got != want {
		t.Errorf("MCP consent API routes = %q, want fixed local routes %q", got, want)
	}
}

func TestCoreAPIRejectsContinuityReadBoundToDifferentMCPPrincipal(t *testing.T) {
	t.Parallel()
	const (
		requestID         = "mcpaccess_0123456789abcdef0123456789abcdef"
		approvedPrincipal = "approved-mcp-host 1.0"
		callerPrincipal   = "different-mcp-host 1.0"
		itemBody          = "SYNTHETIC_APPROVED_ITEM_MUST_NOT_ESCAPE"
	)
	item := ContinuityItem{
		ItemID: "ctx_synthetic", Kind: "note",
		Version: agentcontext.ContinuityVersion{Number: 3, Title: "Synthetic note", Body: itemBody},
	}
	encodedItem, err := json.Marshal(item)
	if err != nil {
		t.Fatalf("json.Marshal(synthetic Continuity item) error = %v, want valid fixture", err)
	}
	itemDigest := sha256.Sum256(encodedItem)
	now := time.Now().UTC()
	approvedAt := now.Add(-2 * time.Second)
	consumedAt := now.Add(-time.Second)
	approvedRequest := authority.MCPAccessRequest{
		ID: requestID, Tool: "bhg_read_continuity_item", ItemID: item.ItemID,
		Purpose: "Review this synthetic note", Principal: approvedPrincipal, Status: "consumed",
		Destination:     "The self-reported synthetic MCP host and its configured provider.",
		Fields:          []string{"item_id", "kind", "version.number", "version.title", "version.body"},
		SourceSessionID: "continuity_synthetic", SourceRevision: 8,
		SourceVersion:   item.Version.Number,
		ArgumentsSHA256: digestContinuityAccessArguments(item.ItemID, "Review this synthetic note"),
		ContentSHA256:   hex.EncodeToString(itemDigest[:]),
		ExpiresAt:       now.Add(time.Minute), ApprovedAt: &approvedAt, ConsumedAt: &consumedAt,
	}
	requestCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/mcp/access-requests/"+requestID+"/read" {
			t.Errorf("Core request = %s %s, want exact one-use item-read route", r.Method, r.URL.Path)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["principal"] != callerPrincipal {
			t.Errorf("Core read body = %#v, %v; want caller principal %q", body, err, callerPrincipal)
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(ContinuityRead{Request: approvedRequest, Item: item}); err != nil {
			t.Errorf("json.NewEncoder(approved read) error = %v, want response sent", err)
		}
	}))
	t.Cleanup(server.Close)
	parsedURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("url.Parse(%q) error = %v, want valid synthetic loopback URL", server.URL, err)
	}
	client, err := NewCoreAPI(parsedURL.Host)
	if err != nil {
		t.Fatalf("NewCoreAPI(%q) error = %v, want synthetic loopback client", parsedURL.Host, err)
	}
	t.Cleanup(client.Close)

	got, err := client.ReadContinuityItem(context.Background(), requestID, callerPrincipal)
	if err == nil {
		t.Fatalf("ReadContinuityItem(%q, %q) error = nil, want approval bound to %q refused", requestID, callerPrincipal, approvedPrincipal)
	}
	if got.Item.ItemID != "" || got.Item.Version.Body != "" || strings.Contains(fmt.Sprintf("%+v", got), itemBody) {
		t.Errorf("ReadContinuityItem() on principal mismatch returned %#v; want no approved item content", got)
	}
	if requestCount != 1 {
		t.Errorf("Core read request count = %d, want one exact principal-bound read attempt", requestCount)
	}
}

func TestCoreAPIRejectsRedirectsAndDuplicateJSONKeys(t *testing.T) {
	t.Parallel()
	destinationCalls := 0
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		destinationCalls++
		_, _ = fmt.Fprint(w, `{"status":"local-session-workbench"}`)
	}))
	defer destination.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Redirect(w, &http.Request{}, destination.URL+"/healthz", http.StatusFound)
	}))
	defer redirect.Close()
	redirectURL, err := url.Parse(redirect.URL)
	if err != nil {
		t.Fatalf("url.Parse(%q) error = %v, want valid redirect URL", redirect.URL, err)
	}
	reader, err := NewCoreAPI(redirectURL.Host)
	if err != nil {
		t.Fatalf("NewCoreAPI(%q) error = %v, want loopback reader", redirectURL.Host, err)
	}
	if _, err := reader.Health(context.Background()); err == nil {
		t.Error("CoreAPI.Health() error = nil, want redirect rejected")
	}
	if destinationCalls != 0 {
		t.Errorf("redirect destination calls = %d, want 0", destinationCalls)
	}

	duplicateServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"status":"not-bhg","status":"local-session-workbench"}`)
	}))
	defer duplicateServer.Close()
	duplicateURL, err := url.Parse(duplicateServer.URL)
	if err != nil {
		t.Fatalf("url.Parse(%q) error = %v, want valid duplicate-key URL", duplicateServer.URL, err)
	}
	duplicateReader, err := NewCoreAPI(duplicateURL.Host)
	if err != nil {
		t.Fatalf("NewCoreAPI(%q) error = %v, want loopback reader", duplicateURL.Host, err)
	}
	if _, err := duplicateReader.Health(context.Background()); err == nil {
		t.Error("CoreAPI.Health() error = nil, want duplicate JSON key rejected")
	}
}
