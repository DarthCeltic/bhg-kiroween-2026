package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestSyntheticDraftApprovalRequiresExactConfirmationBeforeReadingDraft(t *testing.T) {
	operationID := "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	activity := &draftReviewActivityStub{fakeExecutionActivityReader: &fakeExecutionActivityReader{}}
	handler := newHandlerWithIdentity(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(),
		learning.NewOllama(), nil, activity, nil, nil, "127.0.0.1:8787", "http://127.0.0.1:5173")
	handler = qualifyAPIHandlerForTest(handler)
	path := "/api/v1/execution/operations/" + operationID + "/approval/options"

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, path, `{"confirm_exact_action":false}`))
	if response.Code != http.StatusBadRequest || len(activity.ids) != 0 {
		t.Fatalf("unconfirmed draft approval = %d calls=%v %s; want 400 before reading the saved draft", response.Code, activity.ids, response.Body.String())
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, path, `{"confirm_exact_action":true}`))
	if response.Code != http.StatusServiceUnavailable || len(activity.ids) != 0 {
		t.Fatalf("confirmed approval without an account-bound workflow = %d calls=%v %s; want fail-closed 503 before reading draft details", response.Code, activity.ids, response.Body.String())
	}
}
