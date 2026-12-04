package scrollresearch

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testTargetScroll  = "SYNTHETIC-TARGET-001"
	testControlScroll = "SYNTHETIC-CONTROL-001"
)

func TestTargetProjectionAndScientificCeiling(t *testing.T) {
	t.Parallel()
	var seenFilePath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/prize-boards":
			writeTestJSON(w, testBoards())
		case "/api/scrolls":
			writeTestJSON(w, map[string]any{"scrolls": []any{map[string]any{"scroll": testControlScroll, "blocked_by": "synthetic imported text"}}})
		case "/api/findings":
			if r.URL.Query().Get("scroll") == testTargetScroll {
				writeTestJSON(w, map[string]any{"scroll": testTargetScroll, "counts_by_kind": map[string]any{"CURRENT": 1}})
				return
			}
			writeTestJSON(w, map[string]any{
				"scroll":               "",
				"counts_by_kind":       map[string]any{"CURRENT": 2},
				"total_matching_kinds": 2,
				"rows": []any{
					map[string]any{"id": "finding-target", "title": "mentions synthetic-target-001", "excerpt": "target detail"},
					map[string]any{"id": "finding-safe", "title": "synthetic control note", "excerpt": "ordinary excerpt"},
				},
			})
		case "/api/surfaces":
			writeTestJSON(w, map[string]any{"surfaces": map[string]any{"private_campaign": map[string]any{"gates": []any{
				map[string]any{"gate": "NO_QUALIFIED_DETECTOR", "state": "CLOSED"},
				map[string]any{"gate": "BLIND_HUNT", "state": "UNKNOWN"},
			}}}})
		case "/api/file":
			seenFilePath = r.URL.Query().Get("path")
			writeTestJSON(w, map[string]any{"gate": map[string]any{"passed": false}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	connector := New(Config{ReadBaseURL: server.URL, UIBaseURL: "http://127.0.0.1:8790"})

	brief, err := connector.Call(context.Background(), "bhg_research_scroll_brief", json.RawMessage(`{"scroll":"SYNTHETIC-TARGET-001"}`))
	if err != nil {
		t.Fatalf("Call(bhg_research_scroll_brief, target) error = %v, want withheld brief", err)
	}
	briefJSON, _ := json.Marshal(brief.Data)
	if !strings.Contains(string(briefJSON), "WITHHELD") || strings.Contains(string(briefJSON), "TARGET-PRIVATE-READINESS") {
		t.Errorf("target brief = %s, want withheld detail and no target readiness", briefJSON)
	}

	findings, err := connector.Call(context.Background(), "bhg_research_findings", json.RawMessage(`{"limit":10}`))
	if err != nil {
		t.Fatalf("Call(bhg_research_findings) error = %v, want bounded findings", err)
	}
	findingsJSON, _ := json.Marshal(findings.Data)
	if strings.Contains(string(findingsJSON), "finding-target") || strings.Contains(string(findingsJSON), "target detail") || !strings.Contains(string(findingsJSON), "finding-safe") {
		t.Errorf("projected findings = %s, want target-naming excerpt withheld and safe finding retained", findingsJSON)
	}

	globalFindings, err := connector.Call(context.Background(), "bhg_research_findings", json.RawMessage(`{"scroll":"SYNTHETIC-CONTROL-001","query":"test","kind":"CURRENT"}`))
	if err != nil {
		t.Fatalf("Call(bhg_research_findings, control) error = %v, want filtered findings", err)
	}
	if seenFilePath != transferGateFilePath {
		t.Errorf("transfer gate path = %q, want exact allowlisted path %q", seenFilePath, transferGateFilePath)
	}
	if globalFindings.Trust != "untrusted-research-source-data" {
		t.Errorf("research result trust = %q, want untrusted-research-source-data", globalFindings.Trust)
	}

	open, err := connector.Call(context.Background(), "bhg_research_open", json.RawMessage(`{"route":"/workbench","scroll":"SYNTHETIC-CONTROL-001"}`))
	if err != nil {
		t.Fatalf("Call(bhg_research_open) error = %v, want BHG-local navigation link", err)
	}
	openJSON, _ := json.Marshal(open.Data)
	if !strings.Contains(string(openJSON), "panel=mcp") || strings.Contains(string(openJSON), "argus") {
		t.Errorf("BHG navigation link = %s, want BHG MCP workspace only", openJSON)
	}
}

func TestPlanUsesTokenOnlyForDryRunRoutes(t *testing.T) {
	t.Parallel()
	token := "synthetic-local-command-token"
	tokenPath := filepath.Join(t.TempDir(), "command-token")
	if err := os.WriteFile(tokenPath, []byte(token), 0o600); err != nil {
		t.Fatalf("WriteFile(token) error = %v", err)
	}
	var seenPlan map[string]any
	planServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+token {
			t.Errorf("Authorization = %q, want configured local bearer token", got)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /registry":
			writeTestJSON(w, map[string]any{"actions": []any{map[string]any{"action": "acquire.dry_run", "plan_with_empty_params": map[string]any{"changes": "synthetic plan"}}}})
		case "POST /plan":
			if err := json.NewDecoder(r.Body).Decode(&seenPlan); err != nil {
				t.Errorf("Decode(/plan) error = %v, want dry-run request", err)
			}
			writeTestJSON(w, map[string]any{"status": "planned", "dry_run": true})
		case "POST /submit":
			t.Error("Connector sent forbidden /submit request")
			http.Error(w, "forbidden", http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(planServer.Close)
	readServer := newSyntheticReadServer(t)
	connector := New(Config{ReadBaseURL: readServer.URL, PlanBaseURL: planServer.URL, UIBaseURL: "http://127.0.0.1:8790", TokenFilePath: tokenPath})

	result, err := connector.Call(context.Background(), "bhg_research_plan", json.RawMessage(`{"action":"acquire.dry_run","params":{"scroll":"SYNTHETIC-CONTROL-001"}}`))
	if err != nil {
		t.Fatalf("Call(bhg_research_plan) error = %v, want dry-run plan", err)
	}
	if seenPlan["dry_run"] != true || seenPlan["actor"] != "agent:bhg" || seenPlan["action"] != "acquire.dry_run" {
		t.Errorf("/plan body = %#v, want BHG actor and dry_run=true", seenPlan)
	}
	encodedResult, _ := json.Marshal(result)
	if strings.Contains(string(encodedResult), token) || strings.Contains(string(encodedResult), "command-token") {
		t.Errorf("plan result exposed local token material: %s", encodedResult)
	}

	if _, err := connector.Call(context.Background(), "bhg_research_plan", json.RawMessage(`{"action":"../submit"}`)); !errors.Is(err, ErrInvalidArgs) {
		t.Errorf("Call(bhg_research_plan, invalid action) error = %v, want ErrInvalidArgs", err)
	}
}

func TestConfigurationAndRouteAllowlistFailClosed(t *testing.T) {
	t.Parallel()
	connector := New(Config{})
	status := connector.Status()
	if status.Configured || status.ReadServiceConfigured || status.PlanServiceConfigured || status.PlanTokenAvailable {
		t.Errorf("Status() for empty configuration = %#v, want all configuration states unavailable", status)
	}
	if _, err := connector.Call(context.Background(), "bhg_research_overview", json.RawMessage(`{}`)); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("Call(bhg_research_overview) without service configuration error = %v, want ErrNotConfigured", err)
	}
	read, _ := parseLoopbackBase("http://127.0.0.1:8787")
	plan, _ := parseLoopbackBase("http://127.0.0.1:8787")
	if !sameLoopbackOrigin(read, plan) {
		t.Errorf("sameLoopbackOrigin(read, plan) = false, want shared origin detection for separate service validation")
	}
	connector = New(Config{ReadBaseURL: "http://127.0.0.1:8787", PlanBaseURL: "http://127.0.0.1:8787"})
	if connector.Status().PlanServiceConfigured {
		t.Errorf("Status().PlanServiceConfigured = true for shared read/planning origin, want false")
	}
	readBase, _ := parseLoopbackBase("http://127.0.0.1:8787")
	planBase, _ := parseLoopbackBase("http://127.0.0.1:8788")
	connector = &Connector{readBase: readBase, planBase: planBase}
	badRoutes := []struct {
		name   string
		base   *url.URL
		method string
		route  string
		query  url.Values
	}{
		{name: "arbitrary file", base: readBase, method: http.MethodGet, route: "/api/file", query: url.Values{"path": {".env"}}},
		{name: "duplicate file path", base: readBase, method: http.MethodGet, route: "/api/file", query: url.Values{"path": {transferGateFilePath, ".env"}}},
		{name: "source submit", base: planBase, method: http.MethodPost, route: "/submit"},
		{name: "plan on read service", base: readBase, method: http.MethodPost, route: "/plan"},
		{name: "registry on read service", base: readBase, method: http.MethodGet, route: "/registry"},
	}
	for _, test := range badRoutes {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if connector.allowedRoute(test.base, test.method, test.route, test.query) {
				t.Errorf("allowedRoute(%s, %s, %s) = true, want denied", test.method, test.base.Host, test.route)
			}
		})
	}
}

func TestStrictResponseAndRedirectHandling(t *testing.T) {
	t.Parallel()
	malformed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"items":[{"summary":"duplicate"}]}`))
	}))
	t.Cleanup(malformed.Close)
	connector := New(Config{ReadBaseURL: malformed.URL})
	if _, err := connector.Call(context.Background(), "bhg_research_overview", json.RawMessage(`{}`)); !errors.Is(err, ErrServiceFailure) {
		t.Errorf("Call(bhg_research_overview, duplicate JSON) error = %v, want ErrServiceFailure", err)
	}

	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/redirected", http.StatusFound)
	}))
	t.Cleanup(redirect.Close)
	connector = New(Config{ReadBaseURL: redirect.URL})
	if _, err := connector.Call(context.Background(), "bhg_research_overview", json.RawMessage(`{}`)); !errors.Is(err, ErrServiceFailure) {
		t.Errorf("Call(bhg_research_overview, redirect) error = %v, want ErrServiceFailure", err)
	}
}

func TestCallCancellationDoesNotReturnUntrustedServiceResponse(t *testing.T) {
	requestStarted := make(chan struct{})
	responseRelease := make(chan struct{})
	var releaseOnce sync.Once
	releaseResponse := func() { releaseOnce.Do(func() { close(responseRelease) }) }
	const marker = "SYNTHETIC_UNTRUSTED_RESPONSE_MARKER"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/prize-boards" {
			http.NotFound(w, r)
			return
		}
		close(requestStarted)
		<-responseRelease
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"boards":{},"untrusted":"` + marker + `"}`))
	}))
	t.Cleanup(func() {
		releaseResponse()
		server.Close()
	})
	connector := New(Config{ReadBaseURL: server.URL})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	type callResult struct {
		result Result
		err    error
	}
	finished := make(chan callResult, 1)
	go func() {
		result, err := connector.Call(ctx, "bhg_research_overview", json.RawMessage(`{}`))
		finished <- callResult{result: result, err: err}
	}()

	select {
	case <-requestStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("public Call did not reach the synthetic service")
	}
	cancel()
	select {
	case outcome := <-finished:
		if !errors.Is(outcome.err, ErrServiceFailure) {
			t.Fatalf("Call after cancellation error = %v, want generic ErrServiceFailure", outcome.err)
		}
		if outcome.result.Tool != "" || outcome.result.Trust != "" || outcome.result.Error || outcome.result.Data != nil {
			t.Errorf("Call after cancellation returned partial result %#v, want zero result", outcome.result)
		}
		if strings.Contains(outcome.err.Error(), marker) {
			t.Errorf("Call after cancellation leaked untrusted response content in error: %v", outcome.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("public Call did not stop after context cancellation")
	}
	releaseResponse()
}

func newSyntheticReadServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/prize-boards":
			writeTestJSON(w, testBoards())
		case "/api/blockers":
			writeTestJSON(w, map[string]any{"items": []any{map[string]any{"id": "synthetic-blocker", "state": "BLOCKED", "summary": "synthetic evidence is incomplete"}}})
		case "/api/integrity":
			writeTestJSON(w, map[string]any{"chain": map[string]any{"readable": true, "means": "synthetic-only"}})
		case "/api/surfaces":
			writeTestJSON(w, map[string]any{"surfaces": map[string]any{"private_campaign": map[string]any{"gates": []any{}}}})
		case "/api/file":
			writeTestJSON(w, map[string]any{"gate": map[string]any{"passed": false}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func testBoards() map[string]any {
	board := func(scroll, readiness string) map[string]any {
		return map[string]any{
			"route":         "synthetic route",
			"count":         1,
			"rows":          []any{map[string]any{"scroll": scroll, "readiness": readiness, "local_data": "synthetic local data"}},
			"package_ready": []any{},
		}
	}
	return map[string]any{"boards": map[string]any{
		"FIRST_LETTERS": board(testTargetScroll, "TARGET-PRIVATE-READINESS"),
		"GRAND_PRIZE":   board(testControlScroll, "CONTROL-READINESS"),
		"PARIS4_TITLE":  board("SYNTHETIC-TARGET-002", "TARGET-PRIVATE-READINESS"),
	}}
}

func writeTestJSON(w http.ResponseWriter, value any) {
	_ = json.NewEncoder(w).Encode(value)
}
