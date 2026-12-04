package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPStdioContinuityRequestCannotCrossClientPrincipal(t *testing.T) {
	t.Parallel()
	// Separate Serve instances model independent stdio child processes sharing
	// one BHG owner core, which is where a request ID could otherwise be replayed.
	const (
		itemBody        = "SYNTHETIC_MCP_ITEM_BOUND_TO_FIRST_CLIENT"
		approvedName    = "synthetic-approved-host"
		approvedVersion = "1.0"
		otherName       = "synthetic-other-host"
		otherVersion    = "2.0"
	)
	core := newStdioPrincipalBoundCore(itemBody)
	approvedPrincipal := approvedName + " " + approvedVersion
	otherPrincipal := otherName + " " + otherVersion

	approvedClient := newMCPStdioTestClient(t, core, approvedName, approvedVersion)
	requestResult, err := approvedClient.CallTool(context.Background(), &sdk.CallToolParams{
		Name: "bhg_request_continuity_item_access",
		Arguments: map[string]any{
			"item_id": core.item.ItemID,
			"purpose": "Review this synthetic item in the first MCP host",
		},
	})
	if err != nil || requestResult == nil || requestResult.IsError {
		t.Fatalf("approved client CallTool(bhg_request_continuity_item_access) = %#v, %v; want pending item-scoped owner request", requestResult, err)
	}
	requestJSON, err := json.Marshal(requestResult.StructuredContent)
	if err != nil {
		t.Fatalf("json.Marshal(pending Continuity request) error = %v, want bounded request metadata", err)
	}
	var pending continuityAccessRequestResult
	if err := json.Unmarshal(requestJSON, &pending); err != nil {
		t.Fatalf("json.Unmarshal(pending Continuity request) error = %v, want request ID and pending status", err)
	}
	if pending.RequestID != core.request.ID || pending.Status != "pending" || strings.Contains(string(requestJSON), itemBody) {
		t.Fatalf("pending request metadata = %s; want exact pending request ID and no item text", requestJSON)
	}
	if err := core.approve(pending.RequestID); err != nil {
		t.Fatalf("synthetic owner approve(%q) error = %v, want request approved for original principal", pending.RequestID, err)
	}

	otherClient := newMCPStdioTestClient(t, core, otherName, otherVersion)
	denied, deniedErr := otherClient.CallTool(context.Background(), &sdk.CallToolParams{
		Name:      "bhg_read_continuity_item",
		Arguments: map[string]any{"request_id": pending.RequestID},
	})
	if deniedErr == nil && (denied == nil || !denied.IsError) {
		t.Fatalf("other client CallTool(bhg_read_continuity_item, %q) = %#v, nil; want cross-principal denial", pending.RequestID, denied)
	}
	if denied != nil {
		deniedJSON, err := json.Marshal(denied)
		if err != nil {
			t.Fatalf("json.Marshal(cross-principal denial) error = %v, want error result without item body", err)
		}
		if strings.Contains(string(deniedJSON), itemBody) {
			t.Fatalf("other client denial result exposed the first client's item: %s", deniedJSON)
		}
	}

	read, err := approvedClient.CallTool(context.Background(), &sdk.CallToolParams{
		Name:      "bhg_read_continuity_item",
		Arguments: map[string]any{"request_id": pending.RequestID},
	})
	if err != nil || read == nil || read.IsError {
		t.Fatalf("original client CallTool(bhg_read_continuity_item, %q) = %#v, %v; want approved exact request still usable by its bound principal", pending.RequestID, read, err)
	}
	readJSON, err := json.Marshal(read.StructuredContent)
	if err != nil {
		t.Fatalf("json.Marshal(original approved read) error = %v, want item readback", err)
	}
	var recovered ContinuityRead
	if err := json.Unmarshal(readJSON, &recovered); err != nil {
		t.Fatalf("json.Unmarshal(original approved read) error = %v, want exact consumed read", err)
	}
	if recovered.Request.Principal != approvedPrincipal || recovered.Request.Status != "consumed" || recovered.Item.ItemID != core.item.ItemID || recovered.Item.Version.Body != itemBody {
		t.Fatalf("original principal read = %+v; want consumed exact item bound to %q", recovered, approvedPrincipal)
	}
	if got := core.principalAttempts(); len(got) != 2 || got[0] != otherPrincipal || got[1] != approvedPrincipal {
		t.Fatalf("CoreReader principal attempts = %v; want denied second host then approved original host", got)
	}
}

func TestMCPStdioListedContinuityReadRejectsExpiredOrChangedSourceAtCall(t *testing.T) {
	const body = "SYNTHETIC_MCP_PRIVATE_ITEM_MUST_STAY_IN_CORE"
	for _, testCase := range []struct {
		name          string
		expireConsent bool
		changeSource  bool
	}{
		{name: "consent expired after owner review", expireConsent: true},
		{name: "source bytes changed after owner review", changeSource: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			item := ContinuityItem{
				ItemID: "ctx_stdio_freshness_synthetic", Kind: "note",
				Version: agentcontext.ContinuityVersion{Number: 1, Title: "Synthetic exact review", Body: body},
			}
			encodedItem, err := json.Marshal(item)
			if err != nil {
				t.Fatal(err)
			}
			digest := sha256.Sum256(encodedItem)
			const principal = "synthetic-freshness-host 1.0"
			request := authority.MCPAccessRequest{
				ID: "mcpaccess_0123456789abcdef0123456789abcdef", Tool: "bhg_read_continuity_item",
				ItemID: item.ItemID, Purpose: "Review the exact synthetic note", Principal: principal, Status: "pending",
				SourceSessionID: "continuity_stdio_freshness_synthetic", SourceRevision: 1, SourceVersion: item.Version.Number,
				ArgumentsSHA256: digestContinuityAccessArguments(item.ItemID, "Review the exact synthetic note"),
				ContentSHA256:   hex.EncodeToString(digest[:]), ExpiresAt: time.Now().UTC().Add(time.Minute),
			}
			var approved atomic.Bool
			var readCalls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				switch r.URL.Path {
				case "/api/v1/mcp/access-requests":
					if r.Method != http.MethodPost {
						t.Errorf("access request method = %s, want POST", r.Method)
					}
					_ = json.NewEncoder(w).Encode(map[string]authority.MCPAccessRequest{"request": request})
				case "/api/v1/mcp/access-requests/" + request.ID + "/read":
					readCalls.Add(1)
					if r.Method != http.MethodPost || !approved.Load() {
						t.Errorf("read dispatched before synthetic owner review or without POST")
					}
					returnedRequest := request
					returnedRequest.Status = "consumed"
					returnedItem := item
					if testCase.expireConsent {
						returnedRequest.ExpiresAt = time.Now().UTC().Add(-time.Second)
					}
					if testCase.changeSource {
						returnedItem.Version.Body = "SYNTHETIC_CHANGED_SOURCE_MUST_NOT_ESCAPE"
					}
					_ = json.NewEncoder(w).Encode(ContinuityRead{Request: returnedRequest, Item: returnedItem})
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)
			parsed, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			core, err := NewCoreAPI(parsed.Host)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(core.Close)
			client := newMCPStdioTestClient(t, core, "synthetic-freshness-host", "1.0")
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			listed, err := client.ListTools(ctx, nil)
			if err != nil || !hasMCPTool(listed.Tools, "bhg_read_continuity_item") {
				t.Fatalf("tools/list before owner review = %+v, %v; want the consent-bound read tool", listed, err)
			}
			pending, err := client.CallTool(ctx, &sdk.CallToolParams{
				Name:      "bhg_request_continuity_item_access",
				Arguments: map[string]any{"item_id": item.ItemID, "purpose": request.Purpose},
			})
			if err != nil || pending == nil || pending.IsError {
				t.Fatalf("tools/call consent request = %+v, %v; want pending owner review", pending, err)
			}
			pendingJSON, err := json.Marshal(pending.StructuredContent)
			if err != nil || !strings.Contains(string(pendingJSON), request.ID) || strings.Contains(string(pendingJSON), body) {
				t.Fatalf("pending request metadata did not preserve the ID and exclude private bytes: %v", err)
			}
			approved.Store(true) // Synthetic owner review; the stale read response is intentionally misbehaving.
			denied, deniedErr := client.CallTool(ctx, &sdk.CallToolParams{
				Name: "bhg_read_continuity_item", Arguments: map[string]any{"request_id": request.ID},
			})
			if deniedErr == nil && (denied == nil || !denied.IsError) {
				t.Fatalf("tools/call after %s returned private content instead of a denial", testCase.name)
			}
			if denied != nil {
				encoded, err := json.Marshal(denied)
				if err != nil || strings.Contains(string(encoded), body) || strings.Contains(string(encoded), "SYNTHETIC_CHANGED_SOURCE_MUST_NOT_ESCAPE") {
					t.Fatalf("stale MCP tool result exposed private text or could not be encoded: %v", err)
				}
			}
			if got := readCalls.Load(); got != 1 {
				t.Fatalf("core read calls = %d, want exactly one denied consumption attempt", got)
			}
		})
	}
}

func newMCPStdioTestClient(t *testing.T, core CoreReader, name, version string) *sdk.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	serverInput, clientOutput := io.Pipe()
	clientInput, serverOutput := io.Pipe()
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- Serve(ctx, core, fakeDocuments{}, serverInput, serverOutput)
	}()
	t.Cleanup(func() {
		cancel()
		_ = serverInput.Close()
		_ = clientOutput.Close()
		_ = clientInput.Close()
		_ = serverOutput.Close()
		select {
		case err := <-serveDone:
			if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, io.ErrClosedPipe) {
				t.Errorf("Serve(stdio, %q %q) returned %v; want clean synthetic shutdown", name, version, err)
			}
		case <-time.After(time.Second):
			t.Errorf("Serve(stdio, %q %q) did not stop after client teardown", name, version)
		}
	})

	client := sdk.NewClient(&sdk.Implementation{Name: name, Version: version}, nil)
	session, err := client.Connect(ctx, &sdk.IOTransport{Reader: clientInput, Writer: clientOutput, MaxLineLength: maxStdioFrameBytes}, nil)
	if err != nil {
		t.Fatalf("Client.Connect(stdio, %q %q) error = %v, want synthetic BHG MCP session", name, version, err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

type stdioPrincipalBoundCore struct {
	fakeCore
	mu             sync.Mutex
	item           ContinuityItem
	request        authority.MCPAccessRequest
	readPrincipals []string
}

func newStdioPrincipalBoundCore(body string) *stdioPrincipalBoundCore {
	item := ContinuityItem{
		ItemID: "ctx_stdio_synthetic", Kind: "note",
		Version: agentcontext.ContinuityVersion{Number: 4, Title: "Synthetic MCP item", Body: body},
	}
	return &stdioPrincipalBoundCore{item: item}
}

func (core *stdioPrincipalBoundCore) RequestContinuityAccess(_ context.Context, itemID, purpose, principal string) (authority.MCPAccessRequest, error) {
	core.mu.Lock()
	defer core.mu.Unlock()
	if itemID != core.item.ItemID || purpose == "" || principal == "" || core.request.ID != "" {
		return authority.MCPAccessRequest{}, errors.New("invalid or duplicate synthetic access request")
	}
	encoded, err := json.Marshal(core.item)
	if err != nil {
		return authority.MCPAccessRequest{}, err
	}
	digest := sha256.Sum256(encoded)
	now := time.Now().UTC()
	core.request = authority.MCPAccessRequest{
		ID: "mcpaccess_0123456789abcdef0123456789abcdef", Tool: "bhg_read_continuity_item",
		ItemID: itemID, Purpose: purpose, Principal: principal, Status: "pending",
		Destination:     "Self-reported synthetic MCP host; provider identity is not verified.",
		Fields:          []string{"item_id", "kind", "version.number", "version.title", "version.body"},
		SourceSessionID: "continuity_stdio_synthetic", SourceRevision: 1,
		SourceVersion:   core.item.Version.Number,
		ArgumentsSHA256: digestContinuityAccessArguments(itemID, purpose),
		ContentSHA256:   hex.EncodeToString(digest[:]), ExpiresAt: now.Add(5 * time.Minute),
	}
	return core.request, nil
}

func (core *stdioPrincipalBoundCore) ReadContinuityItem(_ context.Context, requestID, principal string) (ContinuityRead, error) {
	core.mu.Lock()
	defer core.mu.Unlock()
	core.readPrincipals = append(core.readPrincipals, principal)
	if core.request.ID != requestID || core.request.Status != "approved" || core.request.Principal != principal {
		return ContinuityRead{}, errors.New("synthetic MCP access request is not approved for this principal")
	}
	core.request.Status = "consumed"
	now := time.Now().UTC()
	core.request.ConsumedAt = &now
	return ContinuityRead{Request: core.request, Item: core.item}, nil
}

func (core *stdioPrincipalBoundCore) approve(requestID string) error {
	core.mu.Lock()
	defer core.mu.Unlock()
	if core.request.ID != requestID || core.request.Status != "pending" {
		return errors.New("synthetic MCP access request cannot be approved")
	}
	now := time.Now().UTC()
	core.request.Status = "approved"
	core.request.ApprovedAt = &now
	return nil
}

func (core *stdioPrincipalBoundCore) principalAttempts() []string {
	core.mu.Lock()
	defer core.mu.Unlock()
	return append([]string(nil), core.readPrincipals...)
}
