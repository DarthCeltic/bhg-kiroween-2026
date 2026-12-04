package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestSyntheticContextDiscoveryIsOwnerGatedAndUsesOnlyFixedFixtures(t *testing.T) {
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, &Handler{ownerActionAuthorizer: authorizer})

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/context/discovery/synthetic?q=monthly+cap", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("synthetic discovery status = %d %s, want 200", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
	}
	if authorizer.calls != 1 {
		t.Fatalf("owner authorization calls = %d, want 1", authorizer.calls)
	}

	var result agentcontext.ContextDiscoveryResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode synthetic discovery result: %v", err)
	}
	if result.Authority != "discovery_only" || result.DataBoundary != "process_session_only" || !result.NoExternalSend {
		t.Errorf("discovery authority/boundary = %q/%q no_external_send=%t", result.Authority, result.DataBoundary, result.NoExternalSend)
	}
	if result.Query != "monthly cap" || result.ScannedSources != 2 || result.ExcludedUnextractedSources != 1 || !result.Ambiguous || len(result.Candidates) != 2 {
		t.Errorf("unexpected synthetic fixture result: %+v", result)
	}
	for _, candidate := range result.Candidates {
		if !strings.HasPrefix(candidate.Source.ID, "synthetic-context-") {
			t.Errorf("non-synthetic source returned: %q", candidate.Source.ID)
		}
	}
	if strings.Contains(response.Body.String(), "USD 400") || strings.Contains(response.Body.String(), "USD 500") || strings.Contains(response.Body.String(), "needs review") {
		t.Errorf("discovery response exposed a full synthetic source passage: %s", response.Body.String())
	}
}

func TestSyntheticContextDiscoveryRejectsUnqualifiedOwnerAndMalformedQueries(t *testing.T) {
	for _, test := range []struct {
		name       string
		status     securityBoundaryStatus
		path       string
		wantStatus int
		wantAuth   int
	}{
		{
			name:       "unqualified owner",
			status:     unpackagedDevelopmentSecurityBoundary(),
			path:       "/api/v1/context/discovery/synthetic?q=monthly+cap",
			wantStatus: http.StatusConflict,
			wantAuth:   0,
		},
		{
			name:       "unknown query field",
			status:     qualifiedTestSecurityBoundary(),
			path:       "/api/v1/context/discovery/synthetic?q=monthly+cap&source=private",
			wantStatus: http.StatusBadRequest,
			wantAuth:   1,
		},
		{
			name:       "repeated query",
			status:     qualifiedTestSecurityBoundary(),
			path:       "/api/v1/context/discovery/synthetic?q=monthly&q=cap",
			wantStatus: http.StatusBadRequest,
			wantAuth:   1,
		},
		{
			name:       "out of bounds limit",
			status:     qualifiedTestSecurityBoundary(),
			path:       "/api/v1/context/discovery/synthetic?q=monthly&limit=21",
			wantStatus: http.StatusBadRequest,
			wantAuth:   1,
		},
		{
			name:       "too many terms",
			status:     qualifiedTestSecurityBoundary(),
			path:       "/api/v1/context/discovery/synthetic?q=one+two+three+four+five+six+seven+eight+nine",
			wantStatus: http.StatusBadRequest,
			wantAuth:   1,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			authorizer := &fakeSensitiveOwnerActionAuthorizer{status: test.status}
			mux := http.NewServeMux()
			registerAPIRoutes(mux, &Handler{ownerActionAuthorizer: authorizer})
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, localWriteRequest(http.MethodGet, test.path, ""))
			if response.Code != test.wantStatus {
				t.Errorf("status = %d %s, want %d", response.Code, response.Body.String(), test.wantStatus)
			}
			if response.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
			}
			if authorizer.calls != test.wantAuth {
				t.Errorf("owner authorization calls = %d, want %d", authorizer.calls, test.wantAuth)
			}
		})
	}
}

func TestSyntheticContextDiscoveryRejectsMalformedRawQueryEncoding(t *testing.T) {
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, &Handler{ownerActionAuthorizer: authorizer})
	request := localWriteRequest(http.MethodGet, "/api/v1/context/discovery/synthetic", "")
	request.URL.RawQuery = "q=monthly+cap&%zz=private"
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "query string is malformed") {
		t.Fatalf("synthetic discovery with malformed raw query = %d %s, want 400", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "private") || authorizer.calls != 1 || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("malformed discovery query response leaked data or skipped policy: body=%s auth=%d cache=%q", response.Body.String(), authorizer.calls, response.Header().Get("Cache-Control"))
	}
}
