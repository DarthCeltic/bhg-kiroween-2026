//go:build integration

package main

import (
	"bufio"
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
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPCommandStdioConformance(t *testing.T) {
	packageDirectory, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd() = %v, want cmd/bhg package directory", err)
	}
	tempRoot := t.TempDir()
	commandPath := filepath.Join(tempRoot, "bhg")
	if runtime.GOOS == "windows" {
		commandPath += ".exe"
	}
	build := exec.Command("go", "build", "-o", commandPath, ".")
	build.Dir = packageDirectory
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/bhg = %v, output %s; want actual BHG command binary", err, output)
	}

	projectRoot := filepath.Join(tempRoot, "synthetic-project")
	writeSyntheticMCPProject(t, projectRoot)
	var requestMu sync.Mutex
	var requests []string
	var delayFirstHealth atomic.Bool
	delayFirstHealth.Store(true)
	fixture := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestMu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		requestMu.Unlock()
		if r.Method != http.MethodGet {
			http.Error(w, "synthetic MCP fixture permits GET only", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/healthz":
			if delayFirstHealth.CompareAndSwap(true, false) {
				select {
				case <-time.After(8 * time.Second):
				case <-r.Context().Done():
					return
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "local-session-workbench", "evidence_storage": "synthetic",
				"execution_ledger": "synthetic", "provider_dispatch": "disabled",
				"agent_runtime": "synthetic", "external_connectors": "disabled", "local_model_use": "disabled",
			})
		case "/api/v1/security-boundary":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"runtime_mode": "synthetic-integration", "same_user_process_isolation": "not_qualified",
				"owner_verification": "not_qualified", "sensitive_authorization_available": false,
				"provider_writes_enabled": false, "disclosure": "Synthetic fixture only; no authority is granted.",
				"host_capabilities": map[string]any{
					"host_os": runtime.GOOS, "host_architecture": runtime.GOARCH,
					"execution_location": "current-host", "core_owner": "BHG", "core_scope": "shared-local-core",
					"data_scope": "synthetic-only", "owner_verification": "not_qualified",
					"protected_storage": "not-qualified", "background_execution": "not-qualified",
					"paired_device_approval": "not-available", "remote_execution": "not-available",
				},
			})
		default:
			http.Error(w, "unexpected synthetic MCP route", http.StatusNotFound)
		}
	}))
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen(127.0.0.1:0) = %v, want synthetic loopback BHG core", err)
	}
	fixture.Listener = listener
	fixture.Start()
	t.Cleanup(fixture.Close)
	fixtureURL, err := url.Parse(fixture.URL)
	if err != nil || fixtureURL.Hostname() != "127.0.0.1" {
		t.Fatalf("synthetic fixture URL %q parsed as %#v, %v; want canonical loopback URL", fixture.URL, fixtureURL, err)
	}

	first := startMCPConformanceChild(t, commandPath, projectRoot, fixtureURL.Host)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	first.session, err = connectMCPConformanceChild(ctx, first)
	if err != nil {
		t.Fatalf("MCP initialize over actual bhg mcp stdio = %v, stderr %s; want initialized BHG subprocess", err, first.stderr.String())
	}
	assertMCPConformanceAllowlist(t, ctx, first.session)

	started := time.Now()
	status, statusErr := first.session.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_status"})
	if statusErr == nil && (status == nil || !status.IsError) {
		t.Fatalf("tools/call(bhg_status) against delayed synthetic health route = %#v, nil; want bounded timeout error", status)
	}
	if elapsed := time.Since(started); elapsed >= 6*time.Second {
		t.Fatalf("tools/call(bhg_status) timeout elapsed = %v, want CoreAPI's bounded request timeout below 6 seconds", elapsed)
	}
	if !mcpConformanceErrorMentionsTimeout(status, statusErr) {
		t.Fatalf("tools/call(bhg_status) timeout result = %#v, %v; want a timeout/deadline diagnostic", status, statusErr)
	}

	status, statusErr = first.session.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_status"})
	if statusErr != nil || status == nil || status.IsError {
		t.Fatalf("tools/call(bhg_status) after timeout = %#v, %v; want recovered read-only status call", status, statusErr)
	}
	statusObject := mcpConformanceObject(t, "bhg_status", status.StructuredContent)
	if statusObject["status"] != "local-session-workbench" || statusObject["provider_dispatch"] != "disabled" {
		t.Errorf("tools/call(bhg_status) structured result = %#v, want synthetic core status with dispatch disabled", statusObject)
	}

	boundary, boundaryErr := first.session.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_security_boundary"})
	if boundaryErr != nil || boundary == nil || boundary.IsError {
		t.Fatalf("tools/call(bhg_security_boundary) = %#v, %v; want synthetic read-only boundary", boundary, boundaryErr)
	}
	boundaryObject := mcpConformanceObject(t, "bhg_security_boundary", boundary.StructuredContent)
	if boundaryObject["runtime_mode"] != "synthetic-integration" || boundaryObject["provider_writes_enabled"] != false ||
		boundaryObject["sensitive_authorization_available"] != false {
		t.Errorf("tools/call(bhg_security_boundary) structured result = %#v, want synthetic mode with authorization and provider writes disabled", boundaryObject)
	}

	unknown, unknownErr := first.session.CallTool(ctx, &sdk.CallToolParams{
		Name: "bhg_execute_action", Arguments: map[string]any{"action": "synthetic-only"},
	})
	var protocolErr *jsonrpc.Error
	if !errors.As(unknownErr, &protocolErr) {
		t.Fatalf("tools/call(bhg_execute_action) = %#v, error %v; want JSON-RPC unknown-tool rejection", unknown, unknownErr)
	}
	if protocolErr.Code != jsonrpc.CodeInvalidParams || !strings.Contains(protocolErr.Message, `unknown tool "bhg_execute_action"`) {
		t.Fatalf("tools/call(bhg_execute_action) error = %#v, want invalid-params unknown-tool rejection", protocolErr)
	}
	boundary, boundaryErr = first.session.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_security_boundary"})
	if boundaryErr != nil || boundary == nil || boundary.IsError {
		t.Fatalf("tools/call(bhg_security_boundary) after unknown-tool rejection = %#v, %v; want live session to remain usable", boundary, boundaryErr)
	}
	stopMCPConformanceChild(t, first, true)

	// The same binary and synthetic service must accept a new MCP session after clean EOF shutdown.
	restarted := startMCPConformanceChild(t, commandPath, projectRoot, fixtureURL.Host)
	restartCtx, restartCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer restartCancel()
	restarted.session, err = connectMCPConformanceChild(restartCtx, restarted)
	if err != nil {
		t.Fatalf("MCP initialize after bhg mcp process restart = %v, stderr %s; want a fresh stdio session", err, restarted.stderr.String())
	}
	assertMCPConformanceAllowlist(t, restartCtx, restarted.session)
	status, statusErr = restarted.session.CallTool(restartCtx, &sdk.CallToolParams{Name: "bhg_status"})
	if statusErr != nil || status == nil || status.IsError {
		t.Fatalf("tools/call(bhg_status) after restart = %#v, %v; want bounded synthetic status", status, statusErr)
	}
	boundary, boundaryErr = restarted.session.CallTool(restartCtx, &sdk.CallToolParams{Name: "bhg_security_boundary"})
	if boundaryErr != nil || boundary == nil || boundary.IsError {
		t.Fatalf("tools/call(bhg_security_boundary) after restart = %#v, %v; want bounded synthetic boundary", boundary, boundaryErr)
	}
	stopMCPConformanceChild(t, restarted, true)

	// A malformed tools/call frame must be rejected before dispatching an API request.
	malformed := startMCPConformanceChild(t, commandPath, projectRoot, fixtureURL.Host)
	stdoutReader := bufio.NewReader(malformed.stdout)
	initialize := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2026-07-28","capabilities":{},"clientInfo":{"name":"malformed-conformance-test","version":"synthetic"}}}` + "\n"
	if _, err := malformed.stdin.Write([]byte(initialize)); err != nil {
		t.Fatalf("write initialize request to raw bhg mcp = %v, want subprocess handshake", err)
	}
	initializeLine := make(chan struct {
		line string
		err  error
	}, 1)
	go func() {
		line, err := stdoutReader.ReadString('\n')
		initializeLine <- struct {
			line string
			err  error
		}{line: line, err: err}
	}()
	select {
	case response := <-initializeLine:
		if response.err != nil || !strings.Contains(response.line, `"name":"bhg"`) {
			t.Fatalf("raw initialize response = %q, %v; want BHG server identity", response.line, response.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("raw initialize response did not arrive within 5 seconds")
	}
	if _, err := malformed.stdin.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n")); err != nil {
		t.Fatalf("write initialized notification to raw bhg mcp = %v, want protocol session setup", err)
	}
	tail := make(chan struct {
		data []byte
		err  error
	}, 1)
	go func() {
		data, err := io.ReadAll(stdoutReader)
		tail <- struct {
			data []byte
			err  error
		}{data: data, err: err}
	}()
	duplicateArgumentCall := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"bhg_project_document","arguments":{"document":"backlog","document":"../.env"}}}` + "\n"
	if _, err := malformed.stdin.Write([]byte(duplicateArgumentCall)); err != nil {
		t.Fatalf("write duplicate-key tools/call frame = %v, want strict JSON rejection", err)
	}
	_ = malformed.stdin.Close()
	waitErr := waitMCPConformanceChild(malformed, 5*time.Second)
	malformed.completed = true
	select {
	case output := <-tail:
		if output.err != nil && !errors.Is(output.err, io.EOF) {
			t.Errorf("read raw MCP output after malformed tools/call = %v, want stream close", output.err)
		}
		if len(output.data) != 0 {
			t.Errorf("raw MCP output after malformed tools/call = %q, want no tool result", output.data)
		}
	case <-time.After(2 * time.Second):
		t.Error("raw MCP output stream did not close after malformed tools/call")
	}
	if waitErr != nil && strings.Contains(waitErr.Error(), "did not exit") {
		t.Errorf("bhg mcp after malformed tools/call = %v, want bounded fail-closed termination", waitErr)
	}

	requestMu.Lock()
	gotRequests := append([]string(nil), requests...)
	requestMu.Unlock()
	wantRequests := []string{
		"GET /healthz", "GET /healthz", "GET /api/v1/security-boundary", "GET /api/v1/security-boundary",
		"GET /healthz", "GET /api/v1/security-boundary",
	}
	if !slices.Equal(gotRequests, wantRequests) {
		t.Errorf("synthetic core requests = %v, want only ordered read-only status/boundary calls %v", gotRequests, wantRequests)
	}
}

func writeSyntheticMCPProject(t *testing.T, projectRoot string) {
	t.Helper()
	files := map[string]string{
		"go.mod":               "module github.com/DarthCeltic/brain-housing-group\n\ngo 1.27.2\n",
		"docs/BACKLOG.md":      "# Synthetic backlog\n",
		"docs/BUILD-STATUS.md": "# Synthetic build status\n",
		"docs/DECISIONS.md":    "# Synthetic decisions\n",
	}
	for relativePath, contents := range files {
		path := filepath.Join(projectRoot, filepath.FromSlash(relativePath))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatalf("os.MkdirAll(%q) = %v, want synthetic MCP project fixture directory", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatalf("os.WriteFile(%q) = %v, want synthetic MCP project fixture", path, err)
		}
	}
}

type mcpConformanceChild struct {
	command   *exec.Cmd
	stdin     io.WriteCloser
	stdout    io.ReadCloser
	stderr    *mcpConformanceBuffer
	session   *sdk.ClientSession
	completed bool
}

type mcpConformanceBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *mcpConformanceBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(data)
}

func (b *mcpConformanceBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func startMCPConformanceChild(t *testing.T, commandPath, projectRoot, listenAddress string) *mcpConformanceChild {
	t.Helper()
	command := exec.Command(commandPath, "mcp")
	command.Dir = projectRoot
	command.Env = mcpConformanceEnvironment(projectRoot, listenAddress)
	child := &mcpConformanceChild{command: command, stderr: &mcpConformanceBuffer{}}
	command.Stderr = child.stderr
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatalf("bhg mcp StdinPipe() = %v, want MCP command input", err)
	}
	child.stdin = stdin
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatalf("bhg mcp StdoutPipe() = %v, want MCP command output", err)
	}
	child.stdout = stdout
	if err := command.Start(); err != nil {
		t.Fatalf("start actual bhg mcp subprocess = %v, stderr %s; want stdio server", err, child.stderr.String())
	}
	t.Cleanup(func() {
		if child.completed || child.command.Process == nil {
			return
		}
		_ = child.stdin.Close()
		_ = child.command.Process.Kill()
		_ = child.command.Wait()
		child.completed = true
	})
	return child
}

func connectMCPConformanceChild(ctx context.Context, child *mcpConformanceChild) (*sdk.ClientSession, error) {
	client := sdk.NewClient(&sdk.Implementation{Name: "bhg-stdio-conformance-test", Version: "synthetic"}, nil)
	session, err := client.Connect(ctx, &sdk.IOTransport{Reader: child.stdout, Writer: child.stdin}, nil)
	if err != nil {
		return nil, err
	}
	init := session.InitializeResult()
	if init == nil || init.ServerInfo == nil || init.ServerInfo.Name != "bhg" {
		_ = session.Close()
		return nil, fmt.Errorf("initialize result %#v did not identify server bhg", init)
	}
	return session, nil
}

func assertMCPConformanceAllowlist(t *testing.T, ctx context.Context, session *sdk.ClientSession) {
	t.Helper()
	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("tools/list from actual bhg mcp subprocess = %v; want declared bounded BHG allowlist", err)
	}
	got := make([]string, 0, len(listed.Tools))
	for _, tool := range listed.Tools {
		got = append(got, tool.Name)
	}
	slices.Sort(got)
	want := []string{
		"bhg_invoice_draft_readiness", "bhg_project_document", "bhg_read_continuity_item",
		"bhg_read_research_proposal", "bhg_request_continuity_item_access", "bhg_request_research_proposal",
		"bhg_research_actions", "bhg_research_findings",
		"bhg_research_jobs", "bhg_research_open", "bhg_research_overview", "bhg_research_plan",
		"bhg_research_scroll_brief", "bhg_research_scrolls", "bhg_research_status",
		"bhg_security_boundary", "bhg_status",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("tools/list names from actual bhg mcp subprocess = %v, want exact declared allowlist %v", got, want)
	}
}

func mcpConformanceObject(t *testing.T, operation string, value any) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal(%s structured content) = %v, want JSON object", operation, err)
	}
	var result map[string]any
	if err := json.Unmarshal(encoded, &result); err != nil {
		t.Fatalf("json.Unmarshal(%s structured content %s) = %v, want JSON object", operation, encoded, err)
	}
	return result
}

func mcpConformanceErrorMentionsTimeout(result *sdk.CallToolResult, err error) bool {
	text := strings.ToLower(fmt.Sprint(err))
	if result != nil {
		for _, content := range result.Content {
			if item, ok := content.(*sdk.TextContent); ok {
				text += " " + strings.ToLower(item.Text)
			}
		}
	}
	return strings.Contains(text, "timeout") || strings.Contains(text, "deadline exceeded")
}

func stopMCPConformanceChild(t *testing.T, child *mcpConformanceChild, wantCleanExit bool) {
	t.Helper()
	if child.session != nil {
		if err := child.session.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("MCP client close = %v, want clean stdio shutdown", err)
		}
	}
	_ = child.stdin.Close()
	waitErr := waitMCPConformanceChild(child, 5*time.Second)
	if wantCleanExit && waitErr != nil {
		t.Errorf("actual bhg mcp process exit after stdin EOF = %v, stderr %s; want clean exit", waitErr, child.stderr.String())
	}
}

func waitMCPConformanceChild(child *mcpConformanceChild, timeout time.Duration) error {
	done := make(chan error, 1)
	go func() { done <- child.command.Wait() }()
	select {
	case err := <-done:
		child.completed = true
		return err
	case <-time.After(timeout):
		_ = child.command.Process.Kill()
		err := <-done
		child.completed = true
		if err != nil {
			return fmt.Errorf("subprocess did not exit within %s and was terminated: %w", timeout, err)
		}
		return fmt.Errorf("subprocess did not exit within %s and was terminated", timeout)
	}
}

func mcpConformanceEnvironment(projectRoot, listenAddress string) []string {
	env := make([]string, 0, 7)
	for _, key := range []string{"PATH", "SYSTEMROOT", "WINDIR", "TEMP", "TMP"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	env = append(env,
		"BHG_LISTEN_ADDR="+listenAddress,
		"BHG_PROJECT_ROOT="+projectRoot,
	)
	return env
}
