// Package capabilities describes the host boundary without coupling shared
// product workflows to a specific operating system.
package capabilities

import "strings"

// Profile is a public, read-only description of where BHG runs and which host
// capabilities have actually been qualified. Values are descriptive and do
// not grant authority.
type Profile struct {
	HostOS                   string `json:"host_os"`
	HostArchitecture         string `json:"host_architecture"`
	ExecutionLocation        string `json:"execution_location"`
	CoreOwner                string `json:"core_owner"`
	CoreScope                string `json:"core_scope"`
	DataScope                string `json:"data_scope"`
	SameUserProcessIsolation string `json:"same_user_process_isolation"`
	OwnerVerification        string `json:"owner_verification"`
	ProtectedStorage         string `json:"protected_storage"`
	BackgroundExecution      string `json:"background_execution"`
	PairedDeviceApproval     string `json:"paired_device_approval"`
	RemoteExecution          string `json:"remote_execution"`
}

// ForHost reports the shared-core and host-adapter boundary for one runtime.
// The qualification inputs must come from the active runtime's verified
// security status; OS presence alone never qualifies an adapter.
func ForHost(goos, goarch, runtimeMode, sameUserIsolation, ownerVerification string, sensitiveAuthorization bool) Profile {
	profile := Profile{
		HostOS:                   strings.ToLower(strings.TrimSpace(goos)),
		HostArchitecture:         strings.ToLower(strings.TrimSpace(goarch)),
		ExecutionLocation:        "current-host",
		CoreOwner:                "BHG",
		CoreScope:                "shared-local-core",
		DataScope:                "synthetic-only",
		SameUserProcessIsolation: "not-qualified",
		OwnerVerification:        "not-qualified",
		ProtectedStorage:         "not-qualified",
		BackgroundExecution:      "not-qualified",
		PairedDeviceApproval:     "not-available",
		RemoteExecution:          "not-available",
	}
	if sameUserIsolation != "" {
		profile.SameUserProcessIsolation = strings.ToLower(strings.TrimSpace(sameUserIsolation))
	}
	if ownerVerification != "" {
		profile.OwnerVerification = ownerVerification
	}
	if sensitiveAuthorization && sameUserIsolation == "qualified" && ownerVerification == "qualified" {
		profile.OwnerVerification = "qualified"
	}
	if strings.EqualFold(goos, "windows") {
		if runtimeMode == "windows-separate-service-unqualified" {
			profile.ProtectedStorage = "service-owned-synthetic-only-unqualified"
			profile.BackgroundExecution = "restricted-service-present-unqualified"
		} else if runtimeMode == "windows-packaged-broker" && sensitiveAuthorization && sameUserIsolation == "qualified" && ownerVerification == "qualified" {
			profile.BackgroundExecution = "qualified"
		}
	}
	return profile
}
