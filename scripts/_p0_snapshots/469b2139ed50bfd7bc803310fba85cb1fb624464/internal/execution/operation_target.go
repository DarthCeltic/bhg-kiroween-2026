package execution

// OperationCapabilityRequirement identifies a host capability that must be
// qualified before a proposed operation can proceed. Status is descriptive;
// this record never grants authority.
type OperationCapabilityRequirement struct {
	Code      string `json:"code"`
	Status    string `json:"status"`
	NeededFor string `json:"needed_for"`
}

// ExecutionTarget tells the owner where a proposed operation would run and
// which local host capabilities are required. It is shared-core data and does
// not imply pairing, remote approval, or execution permission.
type ExecutionTarget struct {
	Location              string                           `json:"location"`
	HostOS                string                           `json:"host_os"`
	HostArchitecture      string                           `json:"host_architecture"`
	Status                string                           `json:"status"`
	OwnerPresenceRequired bool                             `json:"owner_presence_required"`
	RequiredCapabilities  []OperationCapabilityRequirement `json:"required_capabilities"`
	PairedDeviceApproval  string                           `json:"paired_device_approval"`
	RemoteExecution       string                           `json:"remote_execution"`
}
