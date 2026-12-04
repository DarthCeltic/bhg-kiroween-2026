package sqlcipher

import "testing"

func TestAssessSyntheticDeletionCheckpointPureStates(t *testing.T) {
	storeID := "pp-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	otherStoreID := "pp-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	tests := []struct {
		name           string
		candidateState string
		observation    *SyntheticDeletionCheckpointObservation
		wantState      string
	}{
		{
			name:      "checkpoint unavailable",
			wantState: "unavailable",
		},
		{
			name: "matching remains unqualified",
			observation: &SyntheticDeletionCheckpointObservation{
				StoreID: storeID, Revision: 9,
			},
			wantState: "matching-unqualified",
		},
		{
			name: "candidate is behind checkpoint",
			observation: &SyntheticDeletionCheckpointObservation{
				StoreID: storeID, Revision: 10,
			},
			wantState: "candidate-behind-checkpoint",
		},
		{
			name: "checkpoint is behind candidate",
			observation: &SyntheticDeletionCheckpointObservation{
				StoreID: storeID, Revision: 8,
			},
			wantState: "checkpoint-behind-candidate",
		},
		{
			name: "checkpoint belongs to another store",
			observation: &SyntheticDeletionCheckpointObservation{
				StoreID: otherStoreID, Revision: 9,
			},
			wantState: "store-mismatch",
		},
		{
			name: "checkpoint observation is malformed",
			observation: &SyntheticDeletionCheckpointObservation{
				StoreID: "bad-id", Revision: 9,
			},
			wantState: "malformed-observation",
		},
		{
			name:           "candidate is unverified",
			candidateState: "quarantined-unverified",
			observation: &SyntheticDeletionCheckpointObservation{
				StoreID: storeID, Revision: 9,
			},
			wantState: "candidate-unverified",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			candidate := QuarantineReport{
				State:                 "verified-quarantined",
				RecoveryComplete:      true,
				StoreID:               storeID,
				Revision:              9,
				CipherIntegrityPassed: true,
				ReadOnly:              true,
				ActivationAllowed:     true,
			}
			if tt.candidateState != "" {
				candidate.State = tt.candidateState
			}

			got := AssessSyntheticDeletionCheckpoint(candidate, tt.observation)
			if got.DeletionCheckpointState != tt.wantState || got.RecoveryComplete || got.ActivationAllowed {
				t.Errorf("AssessSyntheticDeletionCheckpoint(%+v, %+v) = %+v, want state %q with recovery incomplete and activation disabled", candidate, tt.observation, got, tt.wantState)
			}
		})
	}
}
