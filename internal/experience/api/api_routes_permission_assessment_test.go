package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestNormalAPIRouterRegistersPayPalPermissionAssessmentBehindOwnerBoundary(t *testing.T) {
	t.Run("unqualified owner is denied before assessment", func(t *testing.T) {
		reader := &fakePayPalPermissionAssessmentIdentityLinker{}
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: unpackagedDevelopmentSecurityBoundary()}
		handler := &Handler{paypalIdentity: reader, ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		registerAPIRoutes(mux, handler)

		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/execution/paypal/permission-assessment", ""))
		if response.Code != http.StatusConflict || reader.assessmentCalls != 0 || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("normal router unqualified PayPal permission assessment = %d/%d %s; want fail-closed 409 before assessment", response.Code, reader.assessmentCalls, response.Body.String())
		}
	})

	t.Run("qualified owner reaches assessment", func(t *testing.T) {
		reader := &fakePayPalPermissionAssessmentIdentityLinker{snapshot: execution.PayPalPermissionAssessmentSnapshot{
			Assessment: execution.Assessment{Outcome: execution.EvidenceMissing},
		}}
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{paypalIdentity: reader, ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		registerAPIRoutes(mux, handler)

		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/execution/paypal/permission-assessment", ""))
		if response.Code != http.StatusOK || reader.assessmentCalls != 1 || authorizer.calls != 1 {
			t.Fatalf("normal router qualified PayPal permission assessment = %d/%d/%d %s; want 200/1/1", response.Code, authorizer.calls, reader.assessmentCalls, response.Body.String())
		}
	})
}
