package api

import (
	"context"
	"errors"
	"net/http"
	"runtime"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/capabilities"
)

const qualifiedWindowsBrokerRuntime = "windows-packaged-broker"

// SecurityBoundaryStatus is the user-visible qualification state for the
// runtime serving the workbench. It is deliberately separate from authority
// to perform any action.
type SecurityBoundaryStatus struct {
	RuntimeMode                     string               `json:"runtime_mode"`
	SameUserProcessIsolation        string               `json:"same_user_process_isolation"`
	OwnerVerification               string               `json:"owner_verification"`
	SensitiveAuthorizationAvailable bool                 `json:"sensitive_authorization_available"`
	ProviderWritesEnabled           bool                 `json:"provider_writes_enabled"`
	Disclosure                      string               `json:"disclosure"`
	HostCapabilities                capabilities.Profile `json:"host_capabilities"`
}

type securityBoundaryStatus = SecurityBoundaryStatus

// currentHostPreviewExecutionTarget describes where a proposed operation
// would run and which host capabilities it requires. The profile is
// descriptive and never opens an authority or remote-execution route.
func currentHostPreviewExecutionTarget(status SecurityBoundaryStatus, targetStatus string, requirements ...execution.OperationCapabilityRequirement) execution.ExecutionTarget {
	profile := status.HostCapabilities
	return execution.ExecutionTarget{
		Location:              profile.ExecutionLocation,
		HostOS:                profile.HostOS,
		HostArchitecture:      profile.HostArchitecture,
		Status:                targetStatus,
		OwnerPresenceRequired: true,
		RequiredCapabilities:  append([]execution.OperationCapabilityRequirement(nil), requirements...),
		PairedDeviceApproval:  profile.PairedDeviceApproval,
		RemoteExecution:       profile.RemoteExecution,
	}
}

// SensitiveOwnerActionAuthorizer reports qualification and gates protected
// requests. Implementations that cannot prove the exact operation must fail
// closed.
type SensitiveOwnerActionAuthorizer interface {
	SecurityBoundaryStatus() SecurityBoundaryStatus
	AuthorizeSensitiveAction(context.Context, *http.Request) error
}

type sensitiveOwnerActionAuthorizer = SensitiveOwnerActionAuthorizer

// exactSensitiveOwnerActionAuthorizer verifies the one action whose exact
// canonical payload and evidence digests are supplied by the handler. A
// production implementation must use the qualified Windows broker and OS
// authenticator; a generic request authorization cannot satisfy this contract.
type exactSensitiveOwnerActionAuthorizer interface {
	AuthorizeOwnerAction(context.Context, authority.OwnerAction) (authority.VerifiedOwnerAction, error)
}

func unpackagedDevelopmentSecurityBoundary() securityBoundaryStatus {
	return securityBoundaryStatus{
		RuntimeMode:                     "unpackaged-development",
		SameUserProcessIsolation:        "not_qualified",
		OwnerVerification:               "not_qualified",
		SensitiveAuthorizationAvailable: false,
		ProviderWritesEnabled:           false,
		Disclosure:                      "This runtime is session-only and must use synthetic data. Same-user process isolation and OS-backed owner verification are not qualified, so sensitive grants, approvals, and MCP reads are unavailable.",
	}
}

// NewUnqualifiedWindowsServiceOwnerActionAuthorizer describes the current
// separately installed service path while keeping every owner-sensitive action locked.
// It is a status adapter, not an authenticator or a qualification bypass.
func NewUnqualifiedWindowsServiceOwnerActionAuthorizer() SensitiveOwnerActionAuthorizer {
	return unqualifiedWindowsServiceOwnerActionAuthorizer{}
}

type unqualifiedWindowsServiceOwnerActionAuthorizer struct{}

func (unqualifiedWindowsServiceOwnerActionAuthorizer) SecurityBoundaryStatus() SecurityBoundaryStatus {
	return SecurityBoundaryStatus{
		RuntimeMode:                     "windows-separate-service-unqualified",
		SameUserProcessIsolation:        "component-only",
		OwnerVerification:               "not_qualified",
		SensitiveAuthorizationAvailable: false,
		ProviderWritesEnabled:           false,
		Disclosure:                      "The packaged broker and separately installed service-owned synthetic ledger are connected, but the service boundary and OS-backed owner verification are not qualified. Protected reads, mutations, and provider actions remain unavailable.",
	}
}

func (unqualifiedWindowsServiceOwnerActionAuthorizer) AuthorizeSensitiveAction(context.Context, *http.Request) error {
	return errors.New("Windows service owner verification is not qualified")
}

func (status securityBoundaryStatus) sensitiveAuthorizationAvailable() bool {
	return status.RuntimeMode == qualifiedWindowsBrokerRuntime &&
		status.SameUserProcessIsolation == "qualified" &&
		status.OwnerVerification == "qualified" &&
		status.SensitiveAuthorizationAvailable
}

func (h *Handler) securityBoundaryStatus() securityBoundaryStatus {
	var status SecurityBoundaryStatus
	if h.ownerActionAuthorizer == nil {
		status = unpackagedDevelopmentSecurityBoundary()
	} else {
		status = h.ownerActionAuthorizer.SecurityBoundaryStatus()
	}
	status.HostCapabilities = capabilities.ForHost(runtime.GOOS, runtime.GOARCH, status.RuntimeMode,
		status.SameUserProcessIsolation, status.OwnerVerification, status.SensitiveAuthorizationAvailable)
	return status
}

func (h *Handler) sensitiveAuthorizationAvailable() bool {
	return h.securityBoundaryStatus().sensitiveAuthorizationAvailable()
}

func (h *Handler) requireSensitiveAuthorization(w http.ResponseWriter, r *http.Request) bool {
	if !h.requireSensitiveAuthorizationAvailable(w) {
		return false
	}
	if err := h.ownerActionAuthorizer.AuthorizeSensitiveAction(r.Context(), r); err != nil {
		writeError(w, http.StatusConflict, "sensitive owner action could not be verified")
		return false
	}
	return true
}

func (h *Handler) requireSensitiveAuthorizationAvailable(w http.ResponseWriter) bool {
	if !h.sensitiveAuthorizationAvailable() {
		writeError(w, http.StatusConflict, "sensitive owner actions are unavailable until same-user process isolation and OS-backed user verification are qualified")
		return false
	}
	return true
}
