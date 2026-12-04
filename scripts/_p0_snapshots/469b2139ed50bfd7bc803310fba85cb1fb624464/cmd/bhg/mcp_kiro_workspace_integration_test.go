//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type kiroWorkspaceServerConfig struct {
	Command       string   `json:"command"`
	Args          []string `json:"args"`
	Disabled      *bool    `json:"disabled"`
	AutoApprove   []string `json:"autoApprove"`
	DisabledTools []string `json:"disabledTools"`
}

func TestKiroWorkspaceMCPConfigLaunchesReadOnlyBHGTools(t *testing.T) {
	packageDirectory, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd() = %v, want cmd/bhg package directory", err)
	}
	repositoryRoot, err := filepath.Abs(filepath.Join(packageDirectory, "..", ".."))
	if err != nil {
		t.Fatalf("filepath.Abs(repository root) = %v", err)
	}
	configPath := filepath.Join(repositoryRoot, ".kiro", "settings", "mcp.json")
	configBytes, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) = %v, want committed Kiro workspace MCP config", configPath, err)
	}

	var top map[string]json.RawMessage
	if err := json.Unmarshal(configBytes, &top); err != nil {
		t.Fatalf("json.Unmarshal(Kiro workspace config) = %v, want valid JSON", err)
	}
	if len(top) != 1 {
		t.Fatalf("Kiro workspace config top-level keys = %v, want only mcpServers", mapKeys(top))
	}
	var servers map[string]json.RawMessage
	if err := json.Unmarshal(top["mcpServers"], &servers); err != nil {
		t.Fatalf("json.Unmarshal(mcpServers) = %v, want BHG server map", err)
	}
	if len(servers) != 1 {
		t.Fatalf("Kiro workspace MCP server names = %v, want only bhg", mapKeys(servers))
	}
	serverRaw, ok := servers["bhg"]
	if !ok {
		t.Fatalf("Kiro workspace MCP server names = %v, want bhg", mapKeys(servers))
	}
	var serverFields map[string]json.RawMessage
	if err := json.Unmarshal(serverRaw, &serverFields); err != nil {
		t.Fatalf("json.Unmarshal(bhg server config) = %v, want local server object", err)
	}
	gotFields := mapKeys(serverFields)
	slices.Sort(gotFields)
	wantFields := []string{"args", "autoApprove", "command", "disabled", "disabledTools"}
	if !slices.Equal(gotFields, wantFields) {
		t.Fatalf("BHG Kiro server config fields = %v, want only %v; no URL, credentials, or unreviewed options", gotFields, wantFields)
	}
	var configured kiroWorkspaceServerConfig
	if err := json.Unmarshal(serverRaw, &configured); err != nil {
		t.Fatalf("json.Unmarshal(bhg server config) = %v, want typed command contract", err)
	}
	if configured.Command != "go" || !slices.Equal(configured.Args, []string{"run", "./cmd/bhg", "mcp"}) {
		t.Fatalf("BHG configured launch = %q %v, want go run ./cmd/bhg mcp from repository root", configured.Command, configured.Args)
	}
	if configured.Disabled == nil || *configured.Disabled {
		t.Fatalf("BHG configured disabled = %v, want enabled stdio server", configured.Disabled)
	}
	if configured.AutoApprove == nil || len(configured.AutoApprove) != 0 {
		t.Fatalf("BHG autoApprove = %v, want an explicit empty list", configured.AutoApprove)
	}
	wantDisabled := []string{
		"bhg_read_continuity_item",
		"bhg_read_research_proposal",
		"bhg_request_continuity_item_access",
		"bhg_request_research_proposal",
		"bhg_research_plan",
	}
	if !slices.Equal(configured.DisabledTools, wantDisabled) {
		t.Fatalf("BHG disabledTools = %v, want exact non-read-only set %v", configured.DisabledTools, wantDisabled)
	}

	if _, err := exec.LookPath(configured.Command); err != nil {
		t.Fatalf("configured command %q is unavailable on PATH: %v; fail closed instead of substituting another executable", configured.Command, err)
	}

	var requestMu sync.Mutex
	var requests []string
	fixture := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestMu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		requestMu.Unlock()
		if r.Method != http.MethodGet || r.URL.Path != "/healthz" {
			http.Error(w, "unexpected synthetic core route", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"status":"local-session-workbench","evidence_storage":"session-memory-only","execution_ledger":"ready-synthetic-only","provider_dispatch":"disabled","agent_runtime":"not-configured","external_connectors":"not-configured","local_model_use":"explicit-per-source-grant-required"}`)
	}))
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen(127.0.0.1:0) = %v, want isolated synthetic core fixture", err)
	}
	fixture.Listener = listener
	fixture.Start()
	t.Cleanup(fixture.Close)
	fixtureURL, err := url.Parse(fixture.URL)
	if err != nil || fixtureURL.Hostname() != "127.0.0.1" {
		t.Fatalf("synthetic core fixture URL %q parsed as %#v, %v; want canonical loopback", fixture.URL, fixtureURL, err)
	}

	projectRoot := t.TempDir()
	module := "module github.com/DarthCeltic/brain-housing-group\n\ngo 1.26.0\n"
	if err := os.WriteFile(filepath.Join(projectRoot, "go.mod"), []byte(module), 0o600); err != nil {
		t.Fatalf("os.WriteFile(synthetic go.mod) = %v", err)
	}
	command := exec.Command(configured.Command, configured.Args...)
	command.Dir = repositoryRoot
	command.Env = kiroWorkspaceTestEnvironment(fixtureURL.Host, projectRoot)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatalf("configured go run StdinPipe() = %v", err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatalf("configured go run StdoutPipe() = %v", err)
	}
	if err := command.Start(); err != nil {
		t.Fatalf("start configured BHG stdio command = %v, stderr %s", err, stderr.String())
	}
	finished := false
	t.Cleanup(func() {
		if finished {
			return
		}
		_ = stdin.Close()
		if command.Process != nil {
			_ = command.Process.Kill()
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client := sdk.NewClient(&sdk.Implementation{Name: "bhg-kiro-config-contract", Version: "synthetic"}, nil)
	session, err := client.Connect(ctx, &sdk.IOTransport{Reader: stdout, Writer: stdin}, nil)
	if err != nil {
		t.Fatalf("MCP initialize using exact Kiro command = %v, stderr %s", err, stderr.String())
	}
	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("tools/list using exact Kiro command = %v, stderr %s", err, stderr.String())
	}

	gotNames := make([]string, 0, len(listed.Tools))
	nonReadOnly := make([]string, 0)
	for _, tool := range listed.Tools {
		gotNames = append(gotNames, tool.Name)
		if tool.Annotations == nil {
			t.Errorf("advertised BHG tool %q has no annotations", tool.Name)
			continue
		}
		if !tool.Annotations.ReadOnlyHint {
			nonReadOnly = append(nonReadOnly, tool.Name)
		}
		if tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint ||
			tool.Annotations.OpenWorldHint == nil || *tool.Annotations.OpenWorldHint {
			t.Errorf("advertised BHG tool %q has destructive/open-world annotations %#v; want closed bounded surface", tool.Name, tool.Annotations)
		}
	}
	slices.Sort(gotNames)
	slices.Sort(nonReadOnly)
	wantAllServerTools := []string{
		"bhg_invoice_draft_readiness",
		"bhg_project_document",
		"bhg_read_continuity_item",
		"bhg_read_research_proposal",
		"bhg_request_continuity_item_access",
		"bhg_request_research_proposal",
		"bhg_research_actions",
		"bhg_research_findings",
		"bhg_research_jobs",
		"bhg_research_open",
		"bhg_research_overview",
		"bhg_research_plan",
		"bhg_research_scroll_brief",
		"bhg_research_scrolls",
		"bhg_research_status",
		"bhg_security_boundary",
		"bhg_status",
	}
	if !slices.Equal(gotNames, wantAllServerTools) {
		t.Fatalf("actual bhg mcp tools/list = %v, want fixed 17-tool server catalog %v", gotNames, wantAllServerTools)
	}
	if !slices.Equal(nonReadOnly, configured.DisabledTools) {
		t.Fatalf("server's non-read-only tools = %v, Kiro disabledTools = %v; want every protected/non-read-only tool hidden from this workspace agent", nonReadOnly, configured.DisabledTools)
	}
	effectiveNames := make([]string, 0, len(gotNames)-len(configured.DisabledTools))
	disabled := make(map[string]struct{}, len(configured.DisabledTools))
	for _, name := range configured.DisabledTools {
		disabled[name] = struct{}{}
	}
	for _, name := range gotNames {
		if _, blocked := disabled[name]; !blocked {
			effectiveNames = append(effectiveNames, name)
		}
	}
	wantReadOnlyTools := []string{
		"bhg_invoice_draft_readiness",
		"bhg_project_document",
		"bhg_research_actions",
		"bhg_research_findings",
		"bhg_research_jobs",
		"bhg_research_open",
		"bhg_research_overview",
		"bhg_research_scroll_brief",
		"bhg_research_scrolls",
		"bhg_research_status",
		"bhg_security_boundary",
		"bhg_status",
	}
	if !slices.Equal(effectiveNames, wantReadOnlyTools) {
		t.Fatalf("configured Kiro agent-facing projection = %v, want exact 12-tool read-only set %v", effectiveNames, wantReadOnlyTools)
	}

	result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_status"})
	if err != nil || result == nil || result.IsError {
		t.Fatalf("tools/call(bhg_status) = %#v, %v, stderr %s; want synthetic read-only status", result, err, stderr.String())
	}
	encoded, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("json.Marshal(bhg_status result) = %v", err)
	}
	var status map[string]any
	if err := json.Unmarshal(encoded, &status); err != nil {
		t.Fatalf("json.Unmarshal(bhg_status result %s) = %v", encoded, err)
	}
	if status["status"] != "local-session-workbench" || status["provider_dispatch"] != "disabled" {
		t.Fatalf("synthetic bhg_status = %s, want local core and provider dispatch disabled", encoded)
	}
	requestMu.Lock()
	gotRequests := append([]string(nil), requests...)
	requestMu.Unlock()
	if !slices.Equal(gotRequests, []string{"GET /healthz"}) {
		t.Fatalf("synthetic core requests = %v, want only the local GET /healthz route", gotRequests)
	}

	if err := session.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("MCP session close = %v, want clean stdio shutdown", err)
	}
	_ = stdin.Close()
	wait := make(chan error, 1)
	go func() { wait <- command.Wait() }()
	select {
	case err := <-wait:
		finished = true
		if err != nil {
			t.Errorf("configured bhg mcp exit = %v, stderr %s; want clean stdio EOF exit", err, stderr.String())
		}
	case <-time.After(15 * time.Second):
		_ = command.Process.Kill()
		finished = true
		t.Fatalf("configured bhg mcp did not exit after stdio EOF; stderr %s", stderr.String())
	}
}

func kiroWorkspaceTestEnvironment(coreAddress, projectRoot string) []string {
	allowed := map[string]struct{}{
		"PATH": {}, "SYSTEMROOT": {}, "WINDIR": {}, "COMSPEC": {},
		"TEMP": {}, "TMP": {}, "USERPROFILE": {}, "HOMEDRIVE": {}, "HOMEPATH": {},
		"APPDATA": {}, "LOCALAPPDATA": {}, "GOPATH": {}, "GOMODCACHE": {}, "GOCACHE": {},
	}
	result := make([]string, 0, len(allowed)+5)
	for _, entry := range os.Environ() {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if _, keep := allowed[strings.ToUpper(key)]; keep {
			result = append(result, entry)
		}
	}
	result = append(result,
		"GOTOOLCHAIN=local",
		"GOPROXY=off",
		"GOSUMDB=off",
		"BHG_LISTEN_ADDR="+coreAddress,
		"BHG_PROJECT_ROOT="+projectRoot,
	)
	return result
}

func mapKeys(values map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
