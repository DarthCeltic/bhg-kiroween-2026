package capabilities

import "testing"

func TestForHostSeparatesSharedCoreFromUnqualifiedHostAdapters(t *testing.T) {
	tests := []struct {
		name              string
		goos              string
		runtimeMode       string
		sameUserIsolation string
		ownerVerification string
		sensitive         bool
		wantOS            string
		wantIsolation     string
		wantOwner         string
		wantStorage       string
		wantBackground    string
	}{
		{
			name: "windows packaged service stays unqualified",
			goos: "windows", runtimeMode: "windows-separate-service-unqualified",
			sameUserIsolation: "component-only", ownerVerification: "not-qualified",
			wantOS: "windows", wantIsolation: "component-only", wantOwner: "not-qualified", wantStorage: "service-owned-synthetic-only-unqualified",
			wantBackground: "restricted-service-present-unqualified",
		},
		{
			name: "linux shares core while host adapters remain unqualified",
			goos: "linux", runtimeMode: "unpackaged-development",
			sameUserIsolation: "not-qualified", ownerVerification: "not-qualified",
			wantOS: "linux", wantIsolation: "not-qualified", wantOwner: "not-qualified", wantStorage: "not-qualified", wantBackground: "not-qualified",
		},
		{
			name: "owner verification and same-user isolation stay separate",
			goos: "windows", runtimeMode: "windows-packaged-broker",
			sameUserIsolation: "component-only", ownerVerification: "qualified", sensitive: true,
			wantOS: "windows", wantIsolation: "component-only", wantOwner: "qualified", wantStorage: "not-qualified", wantBackground: "not-qualified",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := ForHost(test.goos, "AMD64", test.runtimeMode, test.sameUserIsolation, test.ownerVerification, test.sensitive)
			if got.HostOS != test.wantOS || got.HostArchitecture != "amd64" {
				t.Fatalf("host = %q/%q, want %q/amd64", got.HostOS, got.HostArchitecture, test.wantOS)
			}
			if got.OwnerVerification != test.wantOwner {
				t.Fatalf("owner verification = %q, want %q", got.OwnerVerification, test.wantOwner)
			}
			if got.SameUserProcessIsolation != test.wantIsolation {
				t.Fatalf("same-user process isolation = %q, want %q", got.SameUserProcessIsolation, test.wantIsolation)
			}
			if got.ExecutionLocation != "current-host" || got.CoreOwner != "BHG" || got.CoreScope != "shared-local-core" {
				t.Fatalf("shared core/target profile = %+v, want BHG shared core on current host", got)
			}
			if got.DataScope != "synthetic-only" || got.PairedDeviceApproval != "not-available" || got.RemoteExecution != "not-available" {
				t.Fatalf("unqualified scope/remote capabilities = %+v, want synthetic-only and remote capabilities unavailable", got)
			}
			if got.ProtectedStorage != test.wantStorage || got.BackgroundExecution != test.wantBackground {
				t.Fatalf("storage/background = %q/%q, want %q/%q", got.ProtectedStorage, got.BackgroundExecution, test.wantStorage, test.wantBackground)
			}
		})
	}
}
