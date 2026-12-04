package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
)

func TestOwnerVerificationAPIIsServiceOnlyAndEnforcesFirstEnrollment(t *testing.T) {
	manager, err := ownerauth.Open(filepath.Join(t.TempDir(), "owner-auth.db"), "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("ownerauth.Open() error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	handler := &Handler{ownerVerification: manager}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, handler)

	statusResponse := httptest.NewRecorder()
	mux.ServeHTTP(statusResponse, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/owner-verification/status", nil))
	if statusResponse.Code != http.StatusOK {
		t.Fatalf("GET owner status = %d %s, want 200", statusResponse.Code, statusResponse.Body.String())
	}
	var status ownerVerificationStatusResponse
	if err := json.Unmarshal(statusResponse.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode owner status: %v", err)
	}
	if !status.Available || status.Enrolled || status.SyntheticActionCompleted {
		t.Fatalf("initial owner status = %+v, want available, unenrolled and no action", status)
	}

	registrationResponse := httptest.NewRecorder()
	mux.ServeHTTP(registrationResponse, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/enrollment/options", "{}"))
	if registrationResponse.Code != http.StatusOK {
		t.Fatalf("POST enrollment options = %d %s, want 200", registrationResponse.Code, registrationResponse.Body.String())
	}
	var registration ownerauth.RegistrationOptions
	if err := json.Unmarshal(registrationResponse.Body.Bytes(), &registration); err != nil {
		t.Fatalf("decode registration options: %v", err)
	}
	if registration.CeremonyID == "" || registration.Options == nil || registration.Options.Response.AuthenticatorSelection.UserVerification != "required" {
		t.Fatalf("registration options = %+v, want live user-verification-required ceremony", registration)
	}

	workflowResponse := httptest.NewRecorder()
	mux.ServeHTTP(workflowResponse, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/synthetic-action/options", "{}"))
	if workflowResponse.Code != http.StatusConflict || !strings.Contains(workflowResponse.Body.String(), "register an owner credential") {
		t.Fatalf("POST synthetic action options before enrollment = %d %s, want 409", workflowResponse.Code, workflowResponse.Body.String())
	}

	badFinish := localWriteRequest(http.MethodPost, "/api/v1/owner-verification/enrollment/complete", `{"ceremony_id":"`+registration.CeremonyID+`","credential":{}}`)
	finishResponse := httptest.NewRecorder()
	mux.ServeHTTP(finishResponse, badFinish)
	if finishResponse.Code != http.StatusConflict {
		t.Fatalf("POST malformed registration response = %d %s, want 409", finishResponse.Code, finishResponse.Body.String())
	}
	replayResponse := httptest.NewRecorder()
	mux.ServeHTTP(replayResponse, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/enrollment/complete", `{"ceremony_id":"`+registration.CeremonyID+`","credential":{}}`))
	if replayResponse.Code != http.StatusConflict {
		t.Fatalf("POST replayed registration response = %d %s, want 409", replayResponse.Code, replayResponse.Body.String())
	}
	unenrolled, err := manager.Status(context.Background())
	if err != nil || unenrolled.Enrolled {
		t.Fatalf("owner status after rejected enrollment = (%+v, %v), want unchanged", unenrolled, err)
	}
}

func TestOwnerStatusExposesServiceStartForHonestPassportRecoveryState(t *testing.T) {
	manager, err := ownerauth.Open(filepath.Join(t.TempDir(), "owner-auth.db"), "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("ownerauth.Open() error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	startedAt := time.Date(2026, time.November, 7, 14, 30, 0, 123456789, time.UTC)
	handler := &Handler{ownerVerification: manager, serviceStartedAt: startedAt}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, handler)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/owner-verification/status", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("GET owner status = %d %s, want 200", response.Code, response.Body.String())
	}
	var status ownerVerificationStatusResponse
	if err := json.Unmarshal(response.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode owner status: %v", err)
	}
	if status.ServiceStartedAt != startedAt.Format(time.RFC3339Nano) {
		t.Fatalf("service_started_at = %q, want %q", status.ServiceStartedAt, startedAt.Format(time.RFC3339Nano))
	}
}

func TestOwnerVerificationBootstrapRoutesRemainUnavailableWithoutServiceStore(t *testing.T) {
	handler := &Handler{}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, handler)
	for _, path := range []string{
		"/api/v1/owner-verification/enrollment/options",
		"/api/v1/owner-verification/enrollment/complete",
		"/api/v1/owner-verification/synthetic-action/options",
		"/api/v1/owner-verification/synthetic-action/complete",
		"/api/v1/owner-verification/synthetic-action/cancel",
		"/api/v1/owner-verification/credentials/recovery/options",
		"/api/v1/owner-verification/credentials/recovery/complete",
		"/api/v1/owner-verification/credentials/recovery/cancel",
	} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, path, "{}"))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "service-owned owner verification") {
			t.Errorf("POST %s without service store = %d %s, want fail-closed 409", path, response.Code, response.Body.String())
		}
	}
}

func TestSyntheticPassportAPISeparatesStoreFailuresFromRejectedChallenges(t *testing.T) {
	workflow := &syntheticPassportErrorWorkflow{beginErr: ownerauth.ErrUnavailable}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, &Handler{ownerVerification: workflow})

	optionsFailure := httptest.NewRecorder()
	mux.ServeHTTP(optionsFailure, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/synthetic-passport/options", "{}"))
	if optionsFailure.Code != http.StatusServiceUnavailable || !strings.Contains(optionsFailure.Body.String(), "refresh owner status") {
		t.Fatalf("POST unavailable Passport options = %d %s, want 503 with recovery guidance", optionsFailure.Code, optionsFailure.Body.String())
	}

	workflow.beginErr = ownerauth.ErrSyntheticPassportSavePending
	pending := httptest.NewRecorder()
	mux.ServeHTTP(pending, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/synthetic-passport/options", "{}"))
	if pending.Code != http.StatusConflict {
		t.Fatalf("POST pending Passport options = %d %s, want 409", pending.Code, pending.Body.String())
	}

	workflow.completeErr = ownerauth.ErrUnavailable
	completeFailure := httptest.NewRecorder()
	mux.ServeHTTP(completeFailure, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/synthetic-passport/complete", `{"ceremony_id":"current-ceremony","assertion":{}}`))
	if completeFailure.Code != http.StatusServiceUnavailable || !strings.Contains(completeFailure.Body.String(), "refresh owner status") {
		t.Fatalf("POST unavailable Passport completion = %d %s, want 503 with reconciliation guidance", completeFailure.Code, completeFailure.Body.String())
	}

	workflow.completeErr = ownerauth.ErrOwnerActionRejected
	rejected := httptest.NewRecorder()
	mux.ServeHTTP(rejected, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/synthetic-passport/complete", `{"ceremony_id":"stale-ceremony","assertion":{}}`))
	if rejected.Code != http.StatusConflict {
		t.Fatalf("POST rejected Passport completion = %d %s, want 409", rejected.Code, rejected.Body.String())
	}
}

func TestOwnerCredentialRecoveryRoutesRequireServiceCeremonyAndPreserveFailClosedErrors(t *testing.T) {
	workflow := &credentialRecoveryWorkflowStub{
		options: ownerauth.CredentialRecoveryOptions{
			CeremonyID: "recovery-ceremony", CredentialCount: 1,
			CredentialFingerprints: []string{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		},
		result: ownerauth.CredentialRecoveryResult{RevokedCredentialCount: 1, ReEnrollmentAvailable: true},
	}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, &Handler{ownerVerification: workflow})

	options := httptest.NewRecorder()
	mux.ServeHTTP(options, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/credentials/recovery/options", "{}"))
	if options.Code != http.StatusOK || !strings.Contains(options.Body.String(), "credential_fingerprints") || workflow.beginCalls != 1 {
		t.Fatalf("POST recovery options = %d %s, begin calls %d; want service-issued options with credential fingerprint", options.Code, options.Body.String(), workflow.beginCalls)
	}

	malformed := httptest.NewRecorder()
	mux.ServeHTTP(malformed, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/credentials/recovery/complete", `{}`))
	if malformed.Code != http.StatusBadRequest || workflow.completeCalls != 0 {
		t.Fatalf("POST recovery completion without assertion = %d %s, complete calls %d; want 400 and no mutation", malformed.Code, malformed.Body.String(), workflow.completeCalls)
	}

	workflow.completeErr = ownerauth.ErrOwnerActionRejected
	rejected := httptest.NewRecorder()
	mux.ServeHTTP(rejected, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/credentials/recovery/complete", `{"ceremony_id":"recovery-ceremony","assertion":{}}`))
	if rejected.Code != http.StatusConflict || !strings.Contains(rejected.Body.String(), "credentials were preserved") || workflow.completeCalls != 1 {
		t.Fatalf("POST rejected recovery completion = %d %s, complete calls %d; want explicit fail-closed 409", rejected.Code, rejected.Body.String(), workflow.completeCalls)
	}

	workflow.completeErr = nil
	completed := httptest.NewRecorder()
	mux.ServeHTTP(completed, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/credentials/recovery/complete", `{"ceremony_id":"recovery-ceremony","assertion":{}}`))
	if completed.Code != http.StatusOK || !strings.Contains(completed.Body.String(), `"reenrollment_available":true`) || workflow.completeCalls != 2 {
		t.Fatalf("POST successful recovery completion = %d %s, complete calls %d; want 200 with explicit re-enrollment state", completed.Code, completed.Body.String(), workflow.completeCalls)
	}
}

func TestOwnerCredentialRecoveryCancelRequiresKnownServiceCeremony(t *testing.T) {
	const ceremonyID = "recovery-ceremony"
	workflow := &credentialRecoveryWorkflowStub{
		options: ownerauth.CredentialRecoveryOptions{CeremonyID: ceremonyID},
	}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, &Handler{ownerVerification: workflow})

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/credentials/recovery/cancel", `{"ceremony_id":"`+ceremonyID+`"}`))
	if response.Code != http.StatusNoContent || workflow.cancelCalls != 1 || workflow.cancelledID != ceremonyID {
		t.Fatalf("POST cancel recovery = status %d, calls %d, ceremony %q; want 204 and exact service ceremony", response.Code, workflow.cancelCalls, workflow.cancelledID)
	}

	unknown := httptest.NewRecorder()
	mux.ServeHTTP(unknown, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/credentials/recovery/cancel", `{"ceremony_id":"unknown-ceremony"}`))
	if unknown.Code != http.StatusConflict || workflow.cancelCalls != 2 {
		t.Fatalf("POST cancel unknown recovery = status %d, calls %d; want 409 after exact service lookup", unknown.Code, workflow.cancelCalls)
	}
}

func TestProtectedSyntheticActionCancelRouteRequiresKnownServiceCeremony(t *testing.T) {
	ceremonyID := "0123456789abcdef0123456789abcdef"
	workflow := &cancelableOwnerVerificationWorkflow{ceremonyID: ceremonyID}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, &Handler{ownerVerification: workflow})

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/synthetic-action/cancel", `{"ceremony_id":"`+ceremonyID+`"}`))
	if response.Code != http.StatusNoContent || workflow.cancelCalls != 1 || workflow.lastCanceledID != ceremonyID {
		t.Fatalf("POST cancel known ceremony = status %d, calls %d, id %q; want 204 and one exact service cancellation", response.Code, workflow.cancelCalls, workflow.lastCanceledID)
	}

	empty := httptest.NewRecorder()
	mux.ServeHTTP(empty, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/synthetic-action/cancel", `{}`))
	if empty.Code != http.StatusBadRequest || workflow.cancelCalls != 1 {
		t.Fatalf("POST cancel missing ceremony = status %d, calls %d; want 400 and no service cancellation", empty.Code, workflow.cancelCalls)
	}

	unknownID := "fedcba9876543210fedcba9876543210"
	unknown := httptest.NewRecorder()
	mux.ServeHTTP(unknown, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/synthetic-action/cancel", `{"ceremony_id":"`+unknownID+`"}`))
	if unknown.Code != http.StatusConflict || workflow.cancelCalls != 2 || workflow.lastCanceledID != unknownID {
		t.Fatalf("POST cancel unknown ceremony = status %d, calls %d, id %q; want rejected conflict after one scoped service lookup", unknown.Code, workflow.cancelCalls, workflow.lastCanceledID)
	}
}

func TestOwnerVerificationAPIOffersOnlyTheFixedSyntheticAction(t *testing.T) {
	workflow := &fixedOwnerVerificationWorkflow{}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, &Handler{ownerVerification: workflow})
	optionsResponse := httptest.NewRecorder()
	mux.ServeHTTP(optionsResponse, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/synthetic-action/options", `{"action":{"operation":"invoice.send"}}`))
	if optionsResponse.Code != http.StatusOK {
		t.Fatalf("POST fixed synthetic action options = %d %s, want 200", optionsResponse.Code, optionsResponse.Body.String())
	}
	var options ownerauth.ActionOptions
	if err := json.Unmarshal(optionsResponse.Body.Bytes(), &options); err != nil {
		t.Fatalf("decode fixed synthetic action options: %v", err)
	}
	if options.Action.ActionID != "bhg.synthetic.first-protected.v1" ||
		options.Action.Operation != "synthetic.protected_workflow.record" ||
		options.Action.Operation == "invoice.send" ||
		string(options.Payload) != `{"kind":"protected-synthetic-workflow","schema_version":1,"value":"owner-verified"}` ||
		string(options.Evidence) != `{"fixture":"built-in-synthetic","source":"BHG","value":"sample-only"}` {
		t.Fatalf("fixed action options = %+v, want only the server-defined synthetic action", options)
	}

	body, err := json.Marshal(struct {
		CeremonyID string          `json:"ceremony_id"`
		Assertion  json.RawMessage `json:"assertion"`
	}{options.CeremonyID, json.RawMessage(`{}`)})
	if err != nil {
		t.Fatalf("encode rejected synthetic assertion request: %v", err)
	}
	completion := httptest.NewRecorder()
	mux.ServeHTTP(completion, localWriteRequest(http.MethodPost, "/api/v1/owner-verification/synthetic-action/complete", string(body)))
	if completion.Code != http.StatusConflict {
		t.Fatalf("POST fake synthetic assertion = %d %s, want fail-closed 409", completion.Code, completion.Body.String())
	}
}

type fixedOwnerVerificationWorkflow struct{}

type syntheticPassportErrorWorkflow struct {
	fixedOwnerVerificationWorkflow
	beginErr    error
	completeErr error
}

func (workflow *syntheticPassportErrorWorkflow) BeginSyntheticPassportSave(context.Context) (ownerauth.SyntheticPassportSaveOptions, error) {
	return ownerauth.SyntheticPassportSaveOptions{}, workflow.beginErr
}

func (workflow *syntheticPassportErrorWorkflow) CompleteSyntheticPassportSave(context.Context, string, []byte) (ownerauth.SyntheticPassportItem, error) {
	return ownerauth.SyntheticPassportItem{}, workflow.completeErr
}

func (workflow *syntheticPassportErrorWorkflow) CancelSyntheticPassportSave(context.Context, string) error {
	return nil
}

func (workflow *syntheticPassportErrorWorkflow) SyntheticPassportItem(context.Context) (ownerauth.SyntheticPassportItem, bool, error) {
	return ownerauth.SyntheticPassportItem{}, false, nil
}

func (fixedOwnerVerificationWorkflow) Status(context.Context) (ownerauth.Status, error) {
	return ownerauth.Status{Enrolled: true, RPID: "bhg.local", Origin: "https://bhg.local"}, nil
}

func (fixedOwnerVerificationWorkflow) ProtectedSyntheticAction(context.Context) (ownerauth.SyntheticActionRecord, bool, error) {
	return ownerauth.SyntheticActionRecord{}, false, nil
}

func (fixedOwnerVerificationWorkflow) BeginRegistration(context.Context) (ownerauth.RegistrationOptions, error) {
	return ownerauth.RegistrationOptions{}, ownerauth.ErrEnrollmentClosed
}

func (fixedOwnerVerificationWorkflow) FinishRegistration(context.Context, string, []byte) (ownerauth.Status, error) {
	return ownerauth.Status{}, ownerauth.ErrEnrollmentRejected
}

func (workflow fixedOwnerVerificationWorkflow) BeginProtectedSyntheticAction(context.Context) (ownerauth.ActionOptions, error) {
	return ownerauth.ActionOptions{
		CeremonyID: "synthetic-ceremony",
		Action: authority.OwnerAction{
			ActionID: "bhg.synthetic.first-protected.v1", Operation: "synthetic.protected_workflow.record",
			AccountIdentity: "bhg-local:protected-synthetic-state", PolicyID: "bhg.owner_verified_synthetic.v1", PolicyVersion: 1,
		},
		Payload:  json.RawMessage(`{"kind":"protected-synthetic-workflow","schema_version":1,"value":"owner-verified"}`),
		Evidence: json.RawMessage(`{"fixture":"built-in-synthetic","source":"BHG","value":"sample-only"}`),
	}, nil
}

func (workflow fixedOwnerVerificationWorkflow) CompleteProtectedSyntheticAction(context.Context, string, []byte) (ownerauth.SyntheticActionRecord, error) {
	return ownerauth.SyntheticActionRecord{}, ownerauth.ErrOwnerActionRejected
}

func (workflow fixedOwnerVerificationWorkflow) CancelProtectedSyntheticAction(context.Context, string) error {
	return nil
}

func (workflow fixedOwnerVerificationWorkflow) BeginCredentialRecovery(context.Context) (ownerauth.CredentialRecoveryOptions, error) {
	return ownerauth.CredentialRecoveryOptions{}, ownerauth.ErrCredentialNotEnrolled
}

func (workflow fixedOwnerVerificationWorkflow) CompleteCredentialRecovery(context.Context, string, []byte) (ownerauth.CredentialRecoveryResult, error) {
	return ownerauth.CredentialRecoveryResult{}, ownerauth.ErrOwnerActionRejected
}

func (workflow fixedOwnerVerificationWorkflow) CancelCredentialRecovery(context.Context, string) error {
	return ownerauth.ErrOwnerActionRejected
}

type cancelableOwnerVerificationWorkflow struct {
	fixedOwnerVerificationWorkflow
	ceremonyID     string
	cancelCalls    int
	lastCanceledID string
}

func (workflow *cancelableOwnerVerificationWorkflow) CancelProtectedSyntheticAction(_ context.Context, ceremonyID string) error {
	workflow.cancelCalls++
	workflow.lastCanceledID = ceremonyID
	if ceremonyID != workflow.ceremonyID {
		return ownerauth.ErrOwnerActionRejected
	}
	return nil
}

type credentialRecoveryWorkflowStub struct {
	fixedOwnerVerificationWorkflow
	options       ownerauth.CredentialRecoveryOptions
	result        ownerauth.CredentialRecoveryResult
	completeErr   error
	beginCalls    int
	completeCalls int
	cancelCalls   int
	cancelledID   string
}

func (workflow *credentialRecoveryWorkflowStub) BeginCredentialRecovery(context.Context) (ownerauth.CredentialRecoveryOptions, error) {
	workflow.beginCalls++
	return workflow.options, nil
}

func (workflow *credentialRecoveryWorkflowStub) CompleteCredentialRecovery(_ context.Context, _ string, _ []byte) (ownerauth.CredentialRecoveryResult, error) {
	workflow.completeCalls++
	if workflow.completeErr != nil {
		return ownerauth.CredentialRecoveryResult{}, workflow.completeErr
	}
	return workflow.result, nil
}

func (workflow *credentialRecoveryWorkflowStub) CancelCredentialRecovery(_ context.Context, ceremonyID string) error {
	workflow.cancelCalls++
	workflow.cancelledID = ceremonyID
	if ceremonyID != workflow.options.CeremonyID {
		return ownerauth.ErrOwnerActionRejected
	}
	return nil
}
