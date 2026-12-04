package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
)

func TestAssertionReviewHoldAPIExcludesPreviewUntilOwnerRelease(t *testing.T) {
	store := evidence.NewStore()
	assertion := addSyntheticDraftEvidence(t, store, "2026-01-01", "2026-12-31", "USD 75.25 per hour")
	comparison, err := store.Import([]byte("Synthetic amended terms: the hourly rate is under review."), "synthetic-amended-agreement.txt", "text/plain", "", "agreement-synthetic")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CompareSources(assertion.SourceID, comparison.ID); err != nil {
		t.Fatalf("CompareSources(synthetic changed snapshots) error = %v, want nil", err)
	}
	handler := newDraftPreviewTestHandler(store)
	basePath := "/api/v1/sources/" + assertion.SourceID + "/compare/" + comparison.ID + "/assertions/" + assertion.ID + "/review-hold"
	body := `{"assertion_version":1}`
	place := func(path, requestBody string, origin string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787"+path, strings.NewReader(requestBody))
		request.Header.Set("Origin", origin)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}

	placed := place(basePath, body, "http://127.0.0.1:5173")
	if placed.Code != http.StatusOK {
		t.Fatalf("place review hold status = %d, want 200; body=%s", placed.Code, placed.Body.String())
	}
	var hold evidence.AssertionReviewHold
	if err := json.Unmarshal(placed.Body.Bytes(), &hold); err != nil {
		t.Fatalf("decode placed hold: %v", err)
	}
	if hold.Status != "active" || hold.AssertionID != assertion.ID || hold.BaselineSourceID != assertion.SourceID || hold.ComparisonSourceID != comparison.ID {
		t.Fatalf("placed hold = %#v, want active baseline-bound hold", hold)
	}
	if got := store.Overview().History[len(store.Overview().History)-1].Kind; got != "assertion.review_hold.held" {
		t.Errorf("hold history kind = %q, want assertion.review_hold.held", got)
	}

	if got := place(basePath, `{"assertion_version":1,"release":true}`, "http://127.0.0.1:5173"); got.Code != http.StatusBadRequest {
		t.Errorf("hold with unknown request field status = %d, want 400", got.Code)
	}
	wrongBaselinePath := "/api/v1/sources/" + comparison.ID + "/compare/" + assertion.SourceID + "/assertions/" + assertion.ID + "/review-hold"
	if got := place(wrongBaselinePath, body, "http://127.0.0.1:5173"); got.Code != http.StatusConflict || !strings.Contains(got.Body.String(), "does not directly cite") {
		t.Errorf("hold with wrong baseline status = %d %s, want specific 409 baseline explanation", got.Code, got.Body.String())
	}
	if got := place(basePath, body, "https://outside.example"); got.Code != http.StatusForbidden {
		t.Errorf("cross-origin hold status = %d, want 403", got.Code)
	}

	previewBody, err := json.Marshal(validPreviewRequest(assertion))
	if err != nil {
		t.Fatal(err)
	}
	preview := httptest.NewRecorder()
	handler.ServeHTTP(preview, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/preview", string(previewBody)))
	if preview.Code != http.StatusConflict || !strings.Contains(preview.Body.String(), "held for owner review") {
		t.Fatalf("draft preview with held assertion = %d %s, want 409 review-hold blocker", preview.Code, preview.Body.String())
	}

	workbench := httptest.NewRecorder()
	handler.ServeHTTP(workbench, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/workbench", nil))
	if workbench.Code != http.StatusOK || !strings.Contains(workbench.Body.String(), `"assertion_review_holds":[{"id":"`+hold.ID+`"`) {
		t.Fatalf("workbench hold snapshot = %d %s, want active local hold visible", workbench.Code, workbench.Body.String())
	}

	releasePath := "/api/v1/assertions/" + assertion.ID + "/review-holds/" + hold.ID + "/release"
	if got := place(releasePath, `{"assertion_version":2}`, "http://127.0.0.1:5173"); got.Code != http.StatusConflict || !strings.Contains(got.Body.String(), "assertion version") {
		t.Errorf("release with wrong assertion version status = %d %s, want specific 409 version explanation", got.Code, got.Body.String())
	}
	released := place(releasePath, body, "http://127.0.0.1:5173")
	if released.Code != http.StatusOK || !strings.Contains(released.Body.String(), `"status":"released"`) {
		t.Fatalf("release review hold = %d %s, want timestamped release", released.Code, released.Body.String())
	}
	preview = httptest.NewRecorder()
	handler.ServeHTTP(preview, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/preview", string(previewBody)))
	if preview.Code != http.StatusOK {
		t.Fatalf("draft preview after owner release = %d %s, want 200 preview-only response", preview.Code, preview.Body.String())
	}
	if !strings.Contains(preview.Body.String(), `"provider_contacted":false`) || !strings.Contains(preview.Body.String(), `"reserved":false`) {
		t.Errorf("post-release invoice preview response = %s, want no provider contact and no reservation", preview.Body.String())
	}
}
