//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	experienceapi "github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
	"golang.org/x/sys/windows"
)

const (
	portableRehearsalAuthorityVersion   = 1
	portableRehearsalAuthorityFile      = "synthetic-authority-state.json"
	portableRehearsalAuthorityID        = "portable-rehearsal-authority-test-only"
	portableRehearsalOwnerID            = "synthetic-owner-rehearsal"
	portableRehearsalReplacementOwnerID = "synthetic-replacement-device-owner"
	portableRehearsalProcessModeEnv     = "BHG_PORTABLE_REHEARSAL_PROCESS_MODE"
	portableRehearsalDataRootEnv        = "BHG_PORTABLE_REHEARSAL_DATA_ROOT"
	portableRehearsalAuthorityRootEnv   = "BHG_PORTABLE_REHEARSAL_AUTHORITY_ROOT"
	portableRehearsalOwnerFilesEnv      = "BHG_PORTABLE_REHEARSAL_OWNER_FILES"
	portableRehearsalVaultIDEnv         = "BHG_PORTABLE_REHEARSAL_VAULT_ID"
	portableRehearsalOwnerIDEnv         = "BHG_PORTABLE_REHEARSAL_OWNER_ID"
	portableRehearsalHistoryCountEnv    = "BHG_PORTABLE_REHEARSAL_HISTORY_COUNT"
	portableRehearsalArchiveIDEnv       = "BHG_PORTABLE_REHEARSAL_ARCHIVE_ID"
	portableRehearsalArchiveSHAEnv      = "BHG_PORTABLE_REHEARSAL_ARCHIVE_SHA256"
	portableRehearsalStaleTokenEnv      = "BHG_PORTABLE_REHEARSAL_STALE_TOKEN"
	portableRehearsalSourceMarker       = "synthetic-portable-source-marker-26nov"
	portableRehearsalRecipientMarker    = "synthetic-portable-recipient-only-marker-26nov"
)

type portableRehearsalPendingExport struct {
	Binding    PortableArchiveDeliveryBinding `json:"binding"`
	Base       RestoreDeletionCheckpoint      `json:"base_checkpoint"`
	Checkpoint RestoreDeletionCheckpoint      `json:"checkpoint"`
	Registered bool                           `json:"registered"`
	Verified   bool                           `json:"verified"`
	Committed  bool                           `json:"committed"`
}

type portableRehearsalApprovalGrant struct {
	OwnerID                string                           `json:"owner_id"`
	ActionSHA256           string                           `json:"action_sha256"`
	OwnerActionSHA256      string                           `json:"owner_action_sha256"`
	OwnerAction            authority.OwnerAction            `json:"owner_action"`
	VerifiedActionEvidence authority.VerifiedActionEvidence `json:"verified_action_evidence"`
	RegisteredAt           time.Time                        `json:"registered_at"`
}

// This file stores authority metadata only. It is a restart feasibility
// model, not a production provider or rollback-resistant store.
type portableRehearsalAuthorityState struct {
	Version          int                                       `json:"version"`
	Current          RestoreDeletionCheckpoint                 `json:"current_checkpoint"`
	History          []RestoreDeletionCheckpoint               `json:"checkpoint_history"`
	Pending          map[string]portableRehearsalPendingExport `json:"pending_exports"`
	ApprovalGrants   map[string]portableRehearsalApprovalGrant `json:"approval_grants"`
	ApprovalReceipts map[string]RestoreOwnerApprovalReceipt    `json:"approval_receipts"`
}

type portableRehearsalAuthority struct {
	root                 string
	journal              *fileRestoreJournalOperations
	now                  func() time.Time
	afterActivationLease func()
	beforeRegistration   func()
	registrationErr      error
	unavailable          bool
}

var (
	_ IndependentDeletionCheckpointAuthority = (*portableRehearsalAuthority)(nil)
	_ PortableExportConfirmationAuthority    = (*portableRehearsalAuthority)(nil)
	_ PortableArchiveCheckpointAuthority     = (*portableRehearsalAuthority)(nil)
	_ RestoreCheckpointLineageAuthority      = (*portableRehearsalAuthority)(nil)
	_ ExactRestoreOwnerApprovalAuthority     = (*portableRehearsalAuthority)(nil)
	_ RestoreCandidateRetentionPolicy        = portableRehearsalRetention{}
)

func newPortableRehearsalAuthority(root string) (*portableRehearsalAuthority, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	journal, err := newFileRestoreJournalOperations(root)
	if err != nil {
		return nil, err
	}
	return &portableRehearsalAuthority{root: root, journal: journal, now: func() time.Time { return time.Now().UTC() }}, nil
}

func (authority *portableRehearsalAuthority) ProviderID() string { return portableRehearsalAuthorityID }

func (authority *portableRehearsalAuthority) initialize(ctx context.Context, vaultID, vaultSHA string, sequence uint64) error {
	return authority.update(ctx, func(state *portableRehearsalAuthorityState) error {
		if state.Version != 0 || !restoreTokenPattern.MatchString(vaultID) || !isRestoreSHA256(vaultSHA) || sequence == 0 {
			return ErrRestoreReplay
		}
		checkpoint := authority.checkpoint(vaultID, vaultSHA, "", sequence, "seed")
		state.Version = portableRehearsalAuthorityVersion
		state.Current = checkpoint
		state.History = []RestoreDeletionCheckpoint{checkpoint}
		state.Pending = map[string]portableRehearsalPendingExport{}
		state.ApprovalGrants = map[string]portableRehearsalApprovalGrant{}
		state.ApprovalReceipts = map[string]RestoreOwnerApprovalReceipt{}
		return nil
	})
}

func (authority *portableRehearsalAuthority) FreshCheckpoint(ctx context.Context, vaultID string) (RestoreDeletionCheckpoint, error) {
	var result RestoreDeletionCheckpoint
	err := authority.read(ctx, func(state portableRehearsalAuthorityState) error {
		if state.Current.VaultID != vaultID {
			return ErrRestoreCheckpointInvalid
		}
		result = state.Current
		return nil
	})
	return result, err
}

func (authority *portableRehearsalAuthority) VerifyCheckpoint(ctx context.Context, checkpoint RestoreDeletionCheckpoint) error {
	return authority.read(ctx, func(state portableRehearsalAuthorityState) error {
		if !authority.validCheckpoint(checkpoint) {
			return ErrRestoreCheckpointInvalid
		}
		for _, known := range state.History {
			if samePortableRehearsalCheckpoint(known, checkpoint) {
				return nil
			}
		}
		for _, pending := range state.Pending {
			if samePortableRehearsalCheckpoint(pending.Checkpoint, checkpoint) {
				return nil
			}
		}
		return ErrRestoreCheckpointInvalid
	})
}

func (authority *portableRehearsalAuthority) AcquireActivationLease(ctx context.Context, checkpoint RestoreDeletionCheckpoint) (func(), error) {
	if authority == nil || authority.unavailable {
		return nil, ErrRestoreAuthorityUnavailable
	}
	release, err := authority.journal.AcquireExclusive(ctx)
	if err != nil || release == nil {
		return nil, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	state, err := authority.readLocked()
	if err != nil || !samePortableRehearsalCheckpoint(state.Current, checkpoint) {
		release()
		return nil, errors.Join(ErrRestoreCheckpointChanged, err)
	}
	if authority.afterActivationLease != nil {
		authority.afterActivationLease()
	}
	return release, nil
}

func (authority *portableRehearsalAuthority) AttestPortableArchiveSnapshot(ctx context.Context, base RestoreDeletionCheckpoint, snapshotSHA string) (RestoreDeletionCheckpoint, error) {
	var result RestoreDeletionCheckpoint
	err := authority.update(ctx, func(state *portableRehearsalAuthorityState) error {
		if !samePortableRehearsalCheckpoint(state.Current, base) || !isRestoreSHA256(snapshotSHA) {
			return ErrRestoreCheckpointChanged
		}
		result = authority.checkpoint(base.VaultID, snapshotSHA, base.VaultSHA256, base.Sequence, "attest-"+snapshotSHA[:12])
		state.Current = result
		state.History = append(state.History, result)
		return nil
	})
	return result, err
}

func (authority *portableRehearsalAuthority) PrepareFreshPortableExport(ctx context.Context, base RestoreDeletionCheckpoint, archiveID, snapshotSHA string) (RestoreDeletionCheckpoint, error) {
	var result RestoreDeletionCheckpoint
	err := authority.update(ctx, func(state *portableRehearsalAuthorityState) error {
		if !samePortableRehearsalCheckpoint(state.Current, base) || !restoreBackupIDPattern.MatchString(archiveID) ||
			!isRestoreSHA256(snapshotSHA) || base.Sequence == ^uint64(0) {
			return ErrRestoreCheckpointChanged
		}
		if existing, ok := state.Pending[archiveID]; ok {
			if !samePortableRehearsalCheckpoint(existing.Base, base) || existing.Binding.SnapshotSHA256 != snapshotSHA {
				return ErrRestoreReplay
			}
			result = existing.Checkpoint
			return nil
		}
		result = authority.checkpoint(base.VaultID, snapshotSHA, base.VaultSHA256, base.Sequence+1, "export-"+archiveID[:12])
		state.Pending[archiveID] = portableRehearsalPendingExport{Base: base, Checkpoint: result}
		return nil
	})
	return result, err
}

func (authority *portableRehearsalAuthority) RegisterPortableArchiveDelivery(ctx context.Context, binding PortableArchiveDeliveryBinding) error {
	if authority.beforeRegistration != nil {
		authority.beforeRegistration()
	}
	if authority.registrationErr != nil {
		return authority.registrationErr
	}
	return authority.update(ctx, func(state *portableRehearsalAuthorityState) error {
		pending, ok := state.Pending[binding.ArchiveID]
		if !ok || !portableRehearsalBindingMatches(pending.Checkpoint, binding) || pending.Committed {
			return ErrRestoreCheckpointChanged
		}
		if pending.Registered && pending.Binding != binding {
			return ErrRestoreReplay
		}
		pending.Binding = binding
		pending.Registered = true
		state.Pending[binding.ArchiveID] = pending
		return nil
	})
}

func (authority *portableRehearsalAuthority) VerifyPendingPortableArchiveDelivery(ctx context.Context, binding PortableArchiveDeliveryBinding) error {
	return authority.update(ctx, func(state *portableRehearsalAuthorityState) error {
		pending, ok := state.Pending[binding.ArchiveID]
		if !ok || !pending.Registered || pending.Binding != binding || !portableRehearsalBindingMatches(pending.Checkpoint, binding) ||
			!authority.validCheckpoint(pending.Checkpoint) || !pending.Checkpoint.ExpiresAt.After(authority.now()) {
			return ErrRestoreCheckpointChanged
		}
		if !pending.Committed && !samePortableRehearsalCheckpoint(state.Current, pending.Base) {
			return ErrRestoreCheckpointChanged
		}
		pending.Verified = true
		state.Pending[binding.ArchiveID] = pending
		return nil
	})
}

func (authority *portableRehearsalAuthority) CommitPortableArchiveDelivery(ctx context.Context, binding PortableArchiveDeliveryBinding) error {
	return authority.update(ctx, func(state *portableRehearsalAuthorityState) error {
		pending, ok := state.Pending[binding.ArchiveID]
		if !ok || !pending.Registered || !pending.Verified || pending.Binding != binding || !portableRehearsalBindingMatches(pending.Checkpoint, binding) {
			return ErrRestoreCheckpointChanged
		}
		if pending.Committed && samePortableRehearsalCheckpoint(state.Current, pending.Checkpoint) {
			return nil
		}
		if !samePortableRehearsalCheckpoint(state.Current, pending.Base) || !pending.Checkpoint.ExpiresAt.After(authority.now()) {
			return ErrRestoreCheckpointChanged
		}
		state.Current = pending.Checkpoint
		state.History = append(state.History, pending.Checkpoint)
		pending.Committed = true
		state.Pending[binding.ArchiveID] = pending
		return nil
	})
}

func (authority *portableRehearsalAuthority) VerifyCheckpointDescendant(ctx context.Context, ancestor, descendant RestoreDeletionCheckpoint) error {
	return authority.read(ctx, func(state portableRehearsalAuthorityState) error {
		if !authority.validCheckpoint(ancestor) || !authority.validCheckpoint(descendant) ||
			descendant.VaultID != ancestor.VaultID || descendant.Sequence <= ancestor.Sequence ||
			descendant.SourceVaultSHA256 != ancestor.VaultSHA256 || !samePortableRehearsalCheckpoint(state.Current, descendant) {
			return ErrRestoreCheckpointChanged
		}
		return nil
	})
}

func (authority *portableRehearsalAuthority) RecordVerifiedAuthorization(
	ctx context.Context,
	approvalID string,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) error {
	now := authority.now().UTC()
	ownerActionSHA256, digestErr := action.DigestSHA256()
	if !restoreTokenPattern.MatchString(approvalID) || !restoreTokenPattern.MatchString(action.AccountIdentity) ||
		!strings.HasPrefix(action.ActionID, "portable-restore:") ||
		!restoreTokenPattern.MatchString(strings.TrimPrefix(action.ActionID, "portable-restore:")) ||
		action.Operation != "activate_portable_restore" || action.PolicyID != "portable-recovery-owner-restore-v1" ||
		action.PolicyVersion != 1 || !isRestoreSHA256(action.PayloadSHA256) || !isRestoreSHA256(action.EvidenceSHA256) ||
		digestErr != nil || !proof.Matches(action) || proof.ChallengeID() == "" || proof.VerifiedAt().IsZero() ||
		!proof.ExpiresAt().After(now) || proof.VerifiedAt().After(now.Add(restoreClockSkew)) {
		return ErrRestoreApprovalInvalid
	}
	return authority.update(ctx, func(state *portableRehearsalAuthorityState) error {
		if _, exists := state.ApprovalGrants[approvalID]; exists {
			return ErrRestoreReplay
		}
		if _, exists := state.ApprovalReceipts[approvalID]; exists {
			return ErrRestoreReplay
		}
		state.ApprovalGrants[approvalID] = portableRehearsalApprovalGrant{
			OwnerID: action.AccountIdentity, ActionSHA256: action.PayloadSHA256,
			OwnerActionSHA256: ownerActionSHA256, OwnerAction: action,
			VerifiedActionEvidence: proof.Evidence(), RegisteredAt: now,
		}
		return nil
	})
}

func (authority *portableRehearsalAuthority) ReadAuthorization(
	ctx context.Context,
	approvalID string,
	ownerID string,
) (RestoreOwnerAuthorizationStatus, error) {
	result := RestoreOwnerAuthorizationStatus{State: RestoreOwnerAuthorizationNotFound}
	err := authority.read(ctx, func(state portableRehearsalAuthorityState) error {
		grant, exists := state.ApprovalGrants[approvalID]
		if !exists || grant.OwnerID != ownerID {
			return nil
		}
		result.OwnerAction = grant.OwnerAction
		if receipt, consumed := state.ApprovalReceipts[approvalID]; consumed {
			result.State = RestoreOwnerAuthorizationConsumed
			result.Receipt = &receipt
			return nil
		}
		if !grant.VerifiedActionEvidence.ExpiresAt.After(authority.now()) {
			result.State = RestoreOwnerAuthorizationExpired
			return nil
		}
		result.State = RestoreOwnerAuthorizationPending
		return nil
	})
	return result, err
}

func (authority *portableRehearsalAuthority) ConsumeExact(ctx context.Context, approvalID, ownerID, actionSHA string) (RestoreOwnerApprovalReceipt, error) {
	var result RestoreOwnerApprovalReceipt
	err := authority.update(ctx, func(state *portableRehearsalAuthorityState) error {
		grant, exists := state.ApprovalGrants[approvalID]
		if !exists || grant.OwnerID != ownerID || grant.ActionSHA256 != actionSHA ||
			grant.OwnerAction.AccountIdentity != ownerID || grant.OwnerAction.PayloadSHA256 != actionSHA ||
			grant.OwnerActionSHA256 == "" || grant.VerifiedActionEvidence.ActionSHA256 != grant.OwnerActionSHA256 ||
			!grant.VerifiedActionEvidence.ExpiresAt.After(authority.now()) {
			return ErrRestoreApprovalInvalid
		}
		if _, consumed := state.ApprovalReceipts[approvalID]; consumed {
			return ErrRestoreReplay
		}
		result = RestoreOwnerApprovalReceipt{
			ReceiptID: "receipt-" + approvalID, ApprovalID: approvalID, OwnerID: ownerID,
			ActionSHA256: actionSHA, UseCount: 1, ConsumedAt: authority.now(),
		}
		result.Proof = portableRehearsalApprovalProof(result)
		state.ApprovalReceipts[approvalID] = result
		return nil
	})
	return result, err
}

func (authority *portableRehearsalAuthority) VerifyConsumedReceipt(ctx context.Context, receipt RestoreOwnerApprovalReceipt) error {
	return authority.read(ctx, func(state portableRehearsalAuthorityState) error {
		known, exists := state.ApprovalReceipts[receipt.ApprovalID]
		grant, granted := state.ApprovalGrants[receipt.ApprovalID]
		if !exists || !granted || grant.OwnerID != receipt.OwnerID || grant.ActionSHA256 != receipt.ActionSHA256 ||
			grant.OwnerActionSHA256 == "" || grant.VerifiedActionEvidence.ActionSHA256 != grant.OwnerActionSHA256 ||
			!samePortableRehearsalApproval(known, receipt) || receipt.Proof != portableRehearsalApprovalProof(receipt) {
			return ErrRestoreApprovalInvalid
		}
		return nil
	})
}

func (authority *portableRehearsalAuthority) checkpoint(vaultID, vaultSHA, sourceSHA string, sequence uint64, suffix string) RestoreDeletionCheckpoint {
	now := authority.now().UTC()
	checkpoint := RestoreDeletionCheckpoint{
		AuthorityID: portableRehearsalAuthorityID, CheckpointID: fmt.Sprintf("rehearsal-%d-%s", sequence, suffix),
		VaultID: vaultID, VaultSHA256: vaultSHA, SourceVaultSHA256: sourceSHA,
		Sequence: sequence, IssuedAt: now, ExpiresAt: now.Add(4 * time.Minute),
	}
	checkpoint.SHA256 = RestoreDeletionCheckpointDigest(checkpoint)
	checkpoint.Proof = "synthetic-test-proof:" + checkpoint.SHA256
	return checkpoint
}

func (authority *portableRehearsalAuthority) validCheckpoint(checkpoint RestoreDeletionCheckpoint) bool {
	return checkpoint.AuthorityID == portableRehearsalAuthorityID && checkpoint.VaultID != "" &&
		checkpoint.CheckpointID != "" && checkpoint.Sequence > 0 && isRestoreSHA256(checkpoint.VaultSHA256) &&
		(checkpoint.SourceVaultSHA256 == "" || isRestoreSHA256(checkpoint.SourceVaultSHA256)) &&
		checkpoint.SHA256 == RestoreDeletionCheckpointDigest(checkpoint) &&
		checkpoint.Proof == "synthetic-test-proof:"+checkpoint.SHA256
}

func (authority *portableRehearsalAuthority) read(ctx context.Context, inspect func(portableRehearsalAuthorityState) error) error {
	if authority == nil || authority.unavailable || ctx == nil || ctx.Err() != nil {
		return ErrRestoreAuthorityUnavailable
	}
	release, err := authority.journal.AcquireExclusive(ctx)
	if err != nil || release == nil {
		return errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	defer release()
	state, err := authority.readLocked()
	if err != nil {
		return err
	}
	return inspect(state)
}

func (authority *portableRehearsalAuthority) readStateForTest(ctx context.Context) (portableRehearsalAuthorityState, error) {
	var result portableRehearsalAuthorityState
	err := authority.read(ctx, func(state portableRehearsalAuthorityState) error {
		result = state
		return nil
	})
	return result, err
}

func (authority *portableRehearsalAuthority) update(ctx context.Context, mutate func(*portableRehearsalAuthorityState) error) error {
	if authority == nil || authority.unavailable || ctx == nil || ctx.Err() != nil {
		return ErrRestoreAuthorityUnavailable
	}
	release, err := authority.journal.AcquireExclusive(ctx)
	if err != nil || release == nil {
		return errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	defer release()
	state, err := authority.readLocked()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if errors.Is(err, os.ErrNotExist) {
		state = portableRehearsalAuthorityState{}
	}
	if err := mutate(&state); err != nil {
		return err
	}
	return authority.writeLocked(ctx, state)
}

func (authority *portableRehearsalAuthority) readLocked() (portableRehearsalAuthorityState, error) {
	path := filepath.Join(authority.root, portableRehearsalAuthorityFile)
	encoded, err := os.ReadFile(path)
	if err != nil {
		return portableRehearsalAuthorityState{}, err
	}
	if len(encoded) == 0 || len(encoded) > 1<<20 {
		return portableRehearsalAuthorityState{}, ErrRestoreAuthorityUnavailable
	}
	var state portableRehearsalAuthorityState
	if err := strictjson.Decode(encoded, &state); err != nil || state.Version != portableRehearsalAuthorityVersion ||
		state.Pending == nil || state.ApprovalGrants == nil || state.ApprovalReceipts == nil || len(state.History) == 0 {
		return portableRehearsalAuthorityState{}, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	return state, nil
}

func (authority *portableRehearsalAuthority) writeLocked(ctx context.Context, state portableRehearsalAuthorityState) (resultErr error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	encoded, err := json.Marshal(state)
	if err != nil || len(encoded) == 0 || len(encoded) > 1<<20 {
		return errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	stage, err := os.CreateTemp(authority.root, ".synthetic-authority-*.tmp")
	if err != nil {
		return err
	}
	stagePath := stage.Name()
	defer func() {
		if stage != nil {
			resultErr = errors.Join(resultErr, stage.Close())
		}
		if stagePath != "" {
			_ = os.Remove(stagePath)
		}
	}()
	if err := stage.Chmod(0o600); err != nil {
		return err
	}
	if _, err := stage.Write(encoded); err != nil {
		return err
	}
	if err := stage.Sync(); err != nil {
		return err
	}
	if err := stage.Close(); err != nil {
		stage = nil
		return err
	}
	stage = nil
	source, err := windows.UTF16PtrFromString(stagePath)
	if err != nil {
		return err
	}
	destination, err := windows.UTF16PtrFromString(filepath.Join(authority.root, portableRehearsalAuthorityFile))
	if err != nil {
		return err
	}
	if err := windows.MoveFileEx(source, destination, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return err
	}
	stagePath = ""
	return nil
}

func samePortableRehearsalCheckpoint(left, right RestoreDeletionCheckpoint) bool {
	return left.AuthorityID == right.AuthorityID && left.CheckpointID == right.CheckpointID && left.VaultID == right.VaultID &&
		left.VaultSHA256 == right.VaultSHA256 && left.SourceVaultSHA256 == right.SourceVaultSHA256 && left.Sequence == right.Sequence &&
		left.SHA256 == right.SHA256 && left.Proof == right.Proof && left.IssuedAt.Equal(right.IssuedAt) && left.ExpiresAt.Equal(right.ExpiresAt)
}

func samePortableRehearsalApproval(left, right RestoreOwnerApprovalReceipt) bool {
	return left.ReceiptID == right.ReceiptID && left.ApprovalID == right.ApprovalID && left.OwnerID == right.OwnerID &&
		left.ActionSHA256 == right.ActionSHA256 && left.UseCount == right.UseCount && left.Proof == right.Proof && left.ConsumedAt.Equal(right.ConsumedAt)
}

func portableRehearsalVerifiedOwnerAction(t *testing.T, action authority.OwnerAction) authority.VerifiedOwnerAction {
	t.Helper()
	store := authority.NewOwnerChallengeStore()
	challenge, err := store.Issue(action, 2*time.Minute)
	if err != nil {
		t.Fatalf("issue synthetic exact owner challenge: %v", err)
	}
	proof, err := store.VerifyAndConsume(context.Background(), challenge.ID, action,
		[]byte("synthetic portable restore assertion fixture"), portableRehearsalOwnerAssertionVerifier{})
	if err != nil || !proof.Matches(action) {
		t.Fatalf("verify synthetic exact owner challenge: proof=%+v error=%v", proof, err)
	}
	return proof
}

type portableRehearsalOwnerAssertionVerifier struct{}

func (portableRehearsalOwnerAssertionVerifier) VerifyOwnerAssertion(_ context.Context, _ string, assertion []byte) ([]byte, error) {
	if len(assertion) == 0 {
		return nil, errors.New("synthetic assertion is empty")
	}
	return []byte("synthetic portable restore credential"), nil
}

func portableRehearsalBindingMatches(checkpoint RestoreDeletionCheckpoint, binding PortableArchiveDeliveryBinding) bool {
	return binding.ArchiveID != "" && isRestoreSHA256(binding.ArchiveSHA256) &&
		binding.SnapshotSHA256 == checkpoint.VaultSHA256 && binding.CheckpointSHA256 == checkpoint.SHA256 &&
		binding.CheckpointSequence == checkpoint.Sequence && binding.SourceVaultSHA256 == checkpoint.SourceVaultSHA256
}

func portableRehearsalApprovalProof(receipt RestoreOwnerApprovalReceipt) string {
	value := receipt.ReceiptID + "\n" + receipt.ApprovalID + "\n" + receipt.OwnerID + "\n" + receipt.ActionSHA256 + "\n1"
	digest := sha256.Sum256([]byte(value))
	return "synthetic-test-approval:" + hex.EncodeToString(digest[:])
}

type portableRehearsalProtector struct{}

func (portableRehearsalProtector) ProtectForOwner(_ context.Context, ownerID string, key []byte) ([]byte, error) {
	if ownerID == "" || len(key) != sqlcipher.RequiredKeyBytes {
		return nil, ErrPortableArchiveInvalid
	}
	return append([]byte(nil), key...), nil
}

func (portableRehearsalProtector) UnprotectForOwner(_ context.Context, ownerID string, blob []byte) ([]byte, error) {
	if ownerID == "" || len(blob) != sqlcipher.RequiredKeyBytes {
		return nil, ErrPortableArchiveInvalid
	}
	return append([]byte(nil), blob...), nil
}

// portableRehearsalOwnerBoundProtector is a test-only identity binding seam.
// It deliberately does not provide confidentiality or model Windows DPAPI.
type portableRehearsalOwnerBoundProtector struct{}

const portableRehearsalBoundKeyPrefix = "synthetic-owner-bound-test-v1"

func (portableRehearsalOwnerBoundProtector) ProtectForOwner(_ context.Context, ownerID string, key []byte) ([]byte, error) {
	if ownerID == "" || len(key) != sqlcipher.RequiredKeyBytes {
		return nil, ErrPortableArchiveInvalid
	}
	ownerDigest := sha256.Sum256([]byte(ownerID))
	blob := append([]byte(portableRehearsalBoundKeyPrefix), ownerDigest[:16]...)
	blob = append(blob, key...)
	return blob, nil
}

func (portableRehearsalOwnerBoundProtector) UnprotectForOwner(_ context.Context, ownerID string, blob []byte) ([]byte, error) {
	identityBytes := len(portableRehearsalBoundKeyPrefix) + 16
	if ownerID == "" || len(blob) != identityBytes+sqlcipher.RequiredKeyBytes ||
		string(blob[:len(portableRehearsalBoundKeyPrefix)]) != portableRehearsalBoundKeyPrefix {
		return nil, ErrPortableArchiveInvalid
	}
	ownerDigest := sha256.Sum256([]byte(ownerID))
	if !bytes.Equal(blob[len(portableRehearsalBoundKeyPrefix):identityBytes], ownerDigest[:16]) {
		return nil, ErrPortableArchiveInvalid
	}
	return append([]byte(nil), blob[identityBytes:]...), nil
}

type portableRehearsalRetention struct{}

func (portableRehearsalRetention) ValidateRestoreRetention(_ context.Context, request RestoreActivationRequest, prior RestoreVaultState, candidate RestoreCandidateState) error {
	if validateRestoreRetentionSelection(request) != nil || prior.VaultID != request.VaultID || candidate.VaultID != request.VaultID || candidate.BackupID != request.BackupID ||
		prior.SHA256 != request.ExpectedActiveSHA256 || candidate.SHA256 != request.BackupSHA256 || candidate.DeletionSequence < prior.DeletionSequence {
		return ErrRestoreDigestMismatch
	}
	return nil
}

func TestPortableRecoveryDec4SyntheticDurableRehearsal(t *testing.T) {
	if mode := os.Getenv(portableRehearsalProcessModeEnv); mode != "" {
		runPortableRehearsalDeliveryProcess(t, mode)
		return
	}
	ctx := context.Background()
	vaultID := "portable-rehearsal-vault"
	ownerID := portableRehearsalOwnerID
	vaultPath, _, connector, store := openSyntheticBackupSource(t)
	dataRoot := filepath.Dir(vaultPath)
	sourceMarker, sourceRevision, err := store.Create(ctx, 0, agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic portable source marker",
			Body:  portableRehearsalSourceMarker,
		},
	})
	if err != nil || sourceRevision != 1 || len(sourceMarker.Versions) != 1 {
		t.Fatalf("create source marker in synthetic SQLCipher store = item %+v revision %d error %v; want one durable synthetic row", sourceMarker, sourceRevision, err)
	}
	sourceJournalMode, err := portableRehearsalJournalMode(ctx, connector)
	if err != nil || sourceJournalMode != "wal" {
		t.Fatalf("initial SQLCipher source journal mode = %q, error %v; want WAL-backed source for the export path check", sourceJournalMode, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close synthetic store before checkpoint setup: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close synthetic SQLCipher connector before setup: %v", err)
	}
	databaseKey := bytes.Repeat([]byte{0x4d}, sqlcipher.RequiredKeyBytes)
	defer wipe(databaseKey)
	if err := writeKeyEnvelope(filepath.Join(vaultPath, keyFileName), databaseKey); err != nil {
		t.Fatalf("write synthetic owner key envelope: %v", err)
	}
	databasePath := filepath.Join(vaultPath, databaseFileName)
	activeSHA, _, err := hashRestoreExchangeFile(databasePath, maxRestoreExchangeFileBytes)
	if err != nil {
		t.Fatalf("hash closed synthetic SQLCipher database: %v", err)
	}

	authorityRoot := t.TempDir()
	authority, err := newPortableRehearsalAuthority(authorityRoot)
	if err != nil {
		t.Fatalf("create test-only durable authority: %v", err)
	}
	if err := authority.initialize(ctx, vaultID, activeSHA, 7); err != nil {
		t.Fatalf("initialize synthetic checkpoint authority: %v", err)
	}
	protector := portableRehearsalProtector{}
	opener := &Opener{ownerSID: ownerID, protector: protector}
	service, workspace := newPortableRehearsalWorkspace(t, dataRoot, opener, authority, vaultID)
	if err := service.SeedInitialActiveFromCheckpoint(ctx, vaultID); err != nil {
		t.Fatalf("seed synthetic source from durable checkpoint: %v", err)
	}
	sourceGenerationDirectory := portableRehearsalActiveGenerationDirectory(t, service)
	sourceGenerationBeforeExportA, err := snapshotPortableRehearsalGeneration(sourceGenerationDirectory)
	if err != nil || sourceGenerationBeforeExportA.Entries != portableRehearsalExpectedGenerationEntries() {
		t.Fatalf("snapshot WAL-backed source generation before archive A = %+v, error %v; want exact three-file generation", sourceGenerationBeforeExportA, err)
	}
	checkpointBeforeExportA, err := authority.FreshCheckpoint(ctx, vaultID)
	if err != nil {
		t.Fatalf("read source checkpoint before archive A export: %v", err)
	}

	// Export A uses the real SQLCipher snapshot writer and archive codec. The
	// key stays in this test as the simulated owner's copy outside BHG. The
	// source database was in WAL mode; the immutable generation must retain its
	// exact three-file inventory and hashes after the real export path closes.
	exportA, err := workspace.CreatePortableArchive(ctx)
	if err != nil {
		t.Fatalf("create archive A from synthetic SQLCipher store: %v", err)
	}
	sourceGenerationAfterExportA, inventoryErr := snapshotPortableRehearsalGeneration(sourceGenerationDirectory)
	if inventoryErr != nil || sourceGenerationAfterExportA != sourceGenerationBeforeExportA {
		t.Fatalf("WAL-backed source export changed immutable generation: entries before=%q after=%q DB before=%s after=%s key-envelope before=%s after=%s error=%v", sourceGenerationBeforeExportA.Entries, sourceGenerationAfterExportA.Entries, sourceGenerationBeforeExportA.DatabaseSHA256, sourceGenerationAfterExportA.DatabaseSHA256, sourceGenerationBeforeExportA.KeyEnvelopeSHA256, sourceGenerationAfterExportA.KeyEnvelopeSHA256, inventoryErr)
	}
	defer wipe(exportA.Archive)
	defer wipe(exportA.RecoveryKey)
	decodedA, err := decodePortableArchive(exportA.Archive, exportA.RecoveryKey)
	if err != nil {
		t.Fatalf("decode owner-held archive A: %v", err)
	}
	defer wipe(decodedA.Snapshot)
	defer wipe(decodedA.DatabaseKey)
	checkpointBeforeAConfirmation, err := authority.FreshCheckpoint(ctx, vaultID)
	if err != nil || !samePortableRehearsalCheckpoint(checkpointBeforeAConfirmation, checkpointBeforeExportA) ||
		decodedA.Manifest.Checkpoint.Sequence <= checkpointBeforeExportA.Sequence ||
		exportA.Metadata.FreshnessStatus != "awaiting-owner-confirmation" || !exportA.Metadata.OwnerConfirmationRequired {
		t.Fatalf("archive A preparation advanced freshness or omitted owner confirmation: before=%+v current=%+v archive=%+v metadata=%+v error=%v", checkpointBeforeExportA, checkpointBeforeAConfirmation, decodedA.Manifest.Checkpoint, exportA.Metadata, err)
	}

	// A replacement device with no vault can authenticate and inspect the
	// archive's SQLCipher structure without creating durable quarantine state.
	// This is deliberately not a freshness, owner, or activation decision.
	noVaultRoot := t.TempDir()
	preflight, preflightErr := PreflightPortableArchiveWithoutVault(ctx, noVaultRoot, exportA.Archive, exportA.RecoveryKey)
	if preflightErr != nil || preflight.State != "ephemeral-read-only-preflight" ||
		preflight.Archive.ArchiveSHA256 != exportA.Metadata.ArchiveSHA256 ||
		preflight.Archive.FreshnessStatus != "unverified-no-independent-witness" ||
		preflight.DatabaseIntegrity != "verified-read-only" ||
		preflight.ContentClassification != "unverified-owner-supplied-archive" ||
		preflight.DeletionCheckpointStatus != "not-verified-no-independent-witness" ||
		preflight.CandidatePersisted || preflight.ActivationAllowed || preflight.ItemCount != 1 || len(preflight.Blockers) < 3 {
		t.Fatalf("no-vault portable archive preflight = %+v, error %v; want authenticated ephemeral read-only inspection with all qualification gates closed", preflight, preflightErr)
	}
	if entries, readErr := os.ReadDir(noVaultRoot); readErr != nil || len(entries) != 0 {
		t.Fatalf("no-vault root after successful preflight contains %v, error %v; want no vault or temporary candidate", entries, readErr)
	}
	wrongRecoveryKey := append([]byte(nil), exportA.RecoveryKey...)
	wrongRecoveryKey[0] ^= 0xff
	if wrongPreflight, wrongErr := PreflightPortableArchiveWithoutVault(ctx, noVaultRoot, exportA.Archive, wrongRecoveryKey); !errors.Is(wrongErr, ErrPortableArchiveInvalid) || wrongPreflight.State != "" {
		t.Fatalf("no-vault preflight with wrong owner key = %+v, error %v; want authenticated refusal", wrongPreflight, wrongErr)
	}
	wipe(wrongRecoveryKey)
	if entries, readErr := os.ReadDir(noVaultRoot); readErr != nil || len(entries) != 0 {
		t.Fatalf("no-vault root after failed preflight contains %v, error %v; want no residual temporary file", entries, readErr)
	}
	provisionedRoot := t.TempDir()
	provisionedVault := filepath.Join(provisionedRoot, vaultDirectoryName)
	if err := os.Mkdir(provisionedVault, 0o700); err != nil {
		t.Fatalf("create sentinel existing vault for no-vault refusal: %v", err)
	}
	provisionedSentinel := filepath.Join(provisionedVault, "preserve-me")
	if err := os.WriteFile(provisionedSentinel, []byte("synthetic existing vault state"), 0o600); err != nil {
		t.Fatalf("write existing-vault sentinel: %v", err)
	}
	if provisionedPreflight, provisionedErr := PreflightPortableArchiveWithoutVault(ctx, provisionedRoot, exportA.Archive, exportA.RecoveryKey); !errors.Is(provisionedErr, ErrPortablePreflightVaultPresent) || provisionedPreflight.State != "" {
		t.Fatalf("preflight when vault already exists = %+v, error %v; want refusal before inspection", provisionedPreflight, provisionedErr)
	}
	if sentinel, readErr := os.ReadFile(provisionedSentinel); readErr != nil || string(sentinel) != "synthetic existing vault state" {
		t.Fatalf("existing-vault sentinel after preflight refusal = %q, error %v; want unchanged", sentinel, readErr)
	}
	if entries, readErr := os.ReadDir(provisionedRoot); readErr != nil || len(entries) != 1 || entries[0].Name() != vaultDirectoryName {
		t.Fatalf("provisioned root after preflight refusal contains %v, error %v; want original vault only", entries, readErr)
	}
	interruptedRoot := t.TempDir()
	interruptedBootstrap := filepath.Join(interruptedRoot, ".bhg-personal-vault-init-synthetic")
	if err := os.Mkdir(interruptedBootstrap, 0o700); err != nil {
		t.Fatalf("create interrupted-bootstrap sentinel: %v", err)
	}
	if interruptedPreflight, interruptedErr := PreflightPortableArchiveWithoutVault(ctx, interruptedRoot, exportA.Archive, exportA.RecoveryKey); !errors.Is(interruptedErr, ErrPartialState) || interruptedPreflight.State != "" {
		t.Fatalf("preflight with interrupted vault bootstrap = %+v, error %v; want fail-closed rejection", interruptedPreflight, interruptedErr)
	}
	if entries, readErr := os.ReadDir(interruptedRoot); readErr != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(interruptedBootstrap) {
		t.Fatalf("interrupted root after preflight refusal contains %v, error %v; want original bootstrap sentinel only", entries, readErr)
	}

	ownerFilesA := filepath.Join(t.TempDir(), "owner-held-recovery-pair-A")
	if err := os.Mkdir(ownerFilesA, 0o700); err != nil {
		t.Fatalf("create synthetic owner-held A directory outside BHG: %v", err)
	}
	archiveAPath := filepath.Join(ownerFilesA, "archive-A.bhgpr")
	keyAPath := filepath.Join(ownerFilesA, "archive-A.key")
	if err := os.WriteFile(archiveAPath, exportA.Archive, 0o600); err != nil {
		t.Fatalf("save synthetic owner-held A archive outside BHG: %v", err)
	}
	if err := os.WriteFile(keyAPath, exportA.RecoveryKey, 0o600); err != nil {
		t.Fatalf("save synthetic owner-held A key outside BHG: %v", err)
	}
	savedArchiveA, err := os.ReadFile(archiveAPath)
	if err != nil {
		t.Fatalf("reselect exact owner-held A archive: %v", err)
	}
	defer wipe(savedArchiveA)
	savedKeyA, err := os.ReadFile(keyAPath)
	if err != nil || len(savedKeyA) != sqlcipher.RequiredKeyBytes {
		wipe(savedKeyA)
		t.Fatalf("reselect separate owner-held A key: length %d error %v", len(savedKeyA), err)
	}
	defer wipe(savedKeyA)
	proofA, err := workspace.VerifyPortableArchiveDelivery(ctx, exportA.Metadata.ID,
		exportA.Metadata.ArchiveSHA256, savedArchiveA, savedKeyA)
	if err != nil || proofA.Metadata.ID != exportA.Metadata.ID ||
		proofA.Metadata.ArchiveSHA256 != exportA.Metadata.ArchiveSHA256 ||
		proofA.CheckpointSHA256 != decodedA.Manifest.Checkpoint.SHA256 {
		t.Fatalf("authenticate exact saved A pair before checkpoint confirmation: proof=%+v error=%v", proofA, err)
	}
	checkpointAfterAReadback, err := authority.FreshCheckpoint(ctx, vaultID)
	if err != nil || !samePortableRehearsalCheckpoint(checkpointAfterAReadback, checkpointBeforeExportA) {
		t.Fatalf("verifying saved A advanced freshness before confirmation: current=%+v error=%v; want unchanged checkpoint %+v", checkpointAfterAReadback, err, checkpointBeforeExportA)
	}
	if err := workspace.ConfirmPortableArchiveExport(ctx, proofA); err != nil {
		t.Fatalf("confirm exact owner-saved A archive/key pair: %v", err)
	}
	checkpointA, err := authority.FreshCheckpoint(ctx, vaultID)
	if err != nil || !samePortableRehearsalCheckpoint(checkpointA, decodedA.Manifest.Checkpoint) {
		t.Fatalf("archive A checkpoint after exact owner confirmation: current=%+v archive=%+v error=%v", checkpointA, decodedA.Manifest.Checkpoint, err)
	}
	previewA, err := workspace.PreviewPortableArchive(ctx, exportA.Archive, exportA.RecoveryKey)
	if err != nil || previewA.State != "quarantined" || previewA.ActivationAllowed || previewA.Preview.ActivationAllowed ||
		previewA.Preview.DatabaseIntegrity != "verified-read-only" {
		t.Fatalf("preview archive A = state %q, activation %t, error %v; want read-only quarantine", previewA.State, previewA.ActivationAllowed, err)
	}
	if previewA.Archive.ArchiveSHA256 != exportA.Metadata.ArchiveSHA256 {
		t.Fatalf("archive A preview digest = %s, export digest = %s", previewA.Archive.ArchiveSHA256, exportA.Metadata.ArchiveSHA256)
	}

	transactionA := "restore-A-transaction"
	approvalA := "restore-A-approval"
	reviewA, err := workspace.ReviewPortableRestore(ctx, previewA.Archive.ID, ownerID, transactionA, approvalA, RestoreRetentionKeepDisplaced)
	if err != nil || reviewA.ActivationAllowed || reviewA.ActionSHA256 == "" {
		t.Fatalf("review archive A = %+v, error %v; want exact action with activation still gated", reviewA, err)
	}
	statusBeforeAuthorization, err := workspace.ReadPortableRestoreOwnerActionStatus(ctx, previewA.Archive.ID, ownerID,
		transactionA, approvalA, RestoreRetentionKeepDisplaced)
	if err != nil || statusBeforeAuthorization.State != "not-found" || statusBeforeAuthorization.Activation != nil {
		t.Fatalf("restore status before owner authorization = %+v error %v; want read-only not-found", statusBeforeAuthorization, err)
	}
	actionA, err := privatepersonal.PortableRestoreOwnerAction(ownerID, transactionA, reviewA)
	if err != nil {
		t.Fatalf("build exact synthetic owner action for A: %v", err)
	}
	ownerProofA := portableRehearsalVerifiedOwnerAction(t, actionA)
	if err := workspace.RecordPortableRestoreOwnerAuthorization(ctx, previewA.Archive.ID, ownerID, transactionA,
		approvalA, RestoreRetentionKeepDisplaced, actionA, ownerProofA); err != nil {
		t.Fatalf("persist exact verified synthetic owner authorization for A: %v", err)
	}
	statusAfterAuthorization, err := workspace.ReadPortableRestoreOwnerActionStatus(ctx, previewA.Archive.ID, ownerID,
		transactionA, approvalA, RestoreRetentionKeepDisplaced)
	if err != nil || statusAfterAuthorization.State != "authorization-pending-no-journal" ||
		statusAfterAuthorization.ActionSHA256 != reviewA.ActionSHA256 {
		t.Fatalf("restore status after exact owner proof = %+v error %v; want durable pending authorization", statusAfterAuthorization, err)
	}
	activationA, err := workspace.ActivatePortableRestore(ctx, previewA.Archive.ID, ownerID, transactionA, approvalA, RestoreRetentionKeepDisplaced)
	if err != nil || activationA.State != restoreJournalCommitted || activationA.SnapshotSHA256 != exportA.Metadata.SnapshotSHA256 ||
		activationA.ActivationAvailableInProduct || !activationA.FreshExportRequired {
		t.Fatalf("activate A = %+v, error %v; want committed synthetic restore and closed product gate", activationA, err)
	}
	statusAfterActivation, err := workspace.ReadPortableRestoreOwnerActionStatus(ctx, previewA.Archive.ID, ownerID,
		transactionA, approvalA, RestoreRetentionKeepDisplaced)
	if err != nil || statusAfterActivation.State != "committed" || statusAfterActivation.ActiveVaultSHA256 != reviewA.SnapshotSHA256 ||
		statusAfterActivation.Activation == nil || !statusAfterActivation.Activation.DisplacedGenerationRetained {
		t.Fatalf("restore status after commit = %+v error %v; want exact committed active candidate and retained prior", statusAfterActivation, err)
	}
	activeA, err := inspectPortableRehearsalActive(t, service)
	if err != nil || activeA.BackupID != exportA.Metadata.ID || activeA.SHA256 != decodedA.Manifest.SnapshotSHA256 {
		t.Fatalf("active A after approval = %+v, error %v", activeA, err)
	}

	// Reopen with fresh service and authority objects. The actual owner
	// workspace must export B from the recovered active generation.
	authorityAfterRestart, err := newPortableRehearsalAuthority(authorityRoot)
	if err != nil {
		t.Fatalf("reopen synthetic authority before B export: %v", err)
	}
	restartedSource, restartedSourceWorkspace := newPortableRehearsalWorkspace(t, dataRoot, opener, authorityAfterRestart, vaultID)
	recoveredA, err := restartedSource.Recover(ctx)
	if err != nil || recoveredA.State != restoreJournalCommitted || recoveredA.ActiveVault.BackupID != exportA.Metadata.ID {
		t.Fatalf("recover A before B export = %+v, error %v", recoveredA, err)
	}
	exportB, err := restartedSourceWorkspace.CreatePortableArchive(ctx)
	if err != nil {
		t.Fatalf("create B through recovered owner workspace: %v", err)
	}
	defer wipe(exportB.Archive)
	defer wipe(exportB.RecoveryKey)
	if exportB.Metadata.ID == exportA.Metadata.ID || bytes.Equal(exportB.RecoveryKey, exportA.RecoveryKey) ||
		!exportB.Metadata.OwnerConfirmationRequired || exportB.Metadata.FreshnessStatus != "awaiting-owner-confirmation" {
		t.Fatalf("archive B lifecycle metadata/key does not show a fresh owner confirmation: %+v", exportB.Metadata)
	}
	decodedB, err := decodePortableArchive(exportB.Archive, exportB.RecoveryKey)
	if err != nil {
		t.Fatalf("decode owner-held archive B: %v", err)
	}
	defer wipe(decodedB.Snapshot)
	defer wipe(decodedB.DatabaseKey)
	checkpointB := decodedB.Manifest.Checkpoint
	if checkpointB.Sequence <= checkpointA.Sequence || checkpointB.VaultSHA256 != exportB.Metadata.SnapshotSHA256 ||
		checkpointB.SourceVaultSHA256 != activeA.SHA256 || checkpointB.VaultSHA256 == activeA.SHA256 {
		t.Fatalf("B checkpoint does not bind a fresh semantic snapshot to active A: %+v active=%+v", checkpointB, activeA)
	}
	checkpointBeforeDelivery, err := authorityAfterRestart.FreshCheckpoint(ctx, vaultID)
	if err != nil || !samePortableRehearsalCheckpoint(checkpointBeforeDelivery, checkpointA) {
		t.Fatalf("pre-confirmation B export advanced checkpoint: %+v, error %v", checkpointBeforeDelivery, err)
	}

	wrongKey := append([]byte(nil), exportB.RecoveryKey...)
	wrongKey[0] ^= 0xff
	if _, err := restartedSourceWorkspace.VerifyPortableArchiveDelivery(ctx, exportB.Metadata.ID, exportB.Metadata.ArchiveSHA256, exportB.Archive, wrongKey); err == nil {
		wipe(wrongKey)
		t.Fatal("B delivery verification accepted an incorrect owner-held key")
	}
	wipe(wrongKey)
	checkpointAfterWrongKey, err := authorityAfterRestart.FreshCheckpoint(ctx, vaultID)
	activeAfterWrongKey, activeErr := inspectPortableRehearsalActive(t, restartedSource)
	if err != nil || !samePortableRehearsalCheckpoint(checkpointAfterWrongKey, checkpointA) || activeErr != nil || activeAfterWrongKey != activeA {
		t.Fatalf("failed B delivery changed prior checkpoint/active A: checkpoint=%+v active=%+v errors=%v/%v", checkpointAfterWrongKey, activeAfterWrongKey, err, activeErr)
	}

	ownerFiles := filepath.Join(t.TempDir(), "owner-held-recovery-pair")
	if err := os.Mkdir(ownerFiles, 0o700); err != nil {
		t.Fatalf("create synthetic owner-held archive directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ownerFiles, "archive-B.bhgpr"), exportB.Archive, 0o600); err != nil {
		t.Fatalf("save synthetic owner-held archive B outside BHG: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ownerFiles, "archive-B.key"), exportB.RecoveryKey, 0o600); err != nil {
		t.Fatalf("save synthetic owner-held recovery key B outside BHG: %v", err)
	}

	// Exercise the real API owner/session/token gates with the actual workspace.
	// Neither a bare confirmation nor another session can advance B.
	ownerSession := gmail.OwnerSession{OwnerID: ownerID, SessionID: "synthetic-process-session"}
	apiHandler, sessionResolver := newPortableRehearsalAPIHandler(t, restartedSourceWorkspace, ownerID, ownerSession)
	missingVerification := portableRehearsalConfirmRequest(t, apiHandler, sessionResolver, ownerSession, exportB.Metadata.ID, exportB.Metadata.ArchiveSHA256, "")
	if missingVerification.Code != http.StatusBadRequest {
		t.Fatalf("confirm B without a saved-copy verification token = %d %s; want 400 and no checkpoint advance", missingVerification.Code, missingVerification.Body.String())
	}
	checkpointAfterMissingVerification, err := authorityAfterRestart.FreshCheckpoint(ctx, vaultID)
	if err != nil || !samePortableRehearsalCheckpoint(checkpointAfterMissingVerification, checkpointA) {
		t.Fatalf("missing verification token changed current checkpoint: got %+v, error %v; want A %+v", checkpointAfterMissingVerification, err, checkpointA)
	}
	verifyResponse := portableRehearsalVerifyRequest(t, apiHandler, sessionResolver, ownerSession, exportB.Metadata.ID, exportB.Archive, exportB.RecoveryKey)
	var verification struct {
		VerificationToken string `json:"verification_token"`
	}
	if err := json.Unmarshal(verifyResponse.Body.Bytes(), &verification); verifyResponse.Code != http.StatusOK || err != nil || verification.VerificationToken == "" {
		t.Fatalf("verify exact owner-saved B through API = %d %s, decode error %v; want short-lived session proof", verifyResponse.Code, verifyResponse.Body.String(), err)
	}
	wrongSession := ownerSession
	wrongSession.SessionID = "different-synthetic-session"
	wrongSessionResponse := portableRehearsalConfirmRequest(t, apiHandler, sessionResolver, wrongSession, exportB.Metadata.ID, exportB.Metadata.ArchiveSHA256, verification.VerificationToken)
	if wrongSessionResponse.Code != http.StatusConflict {
		t.Fatalf("confirm B from another owner session = %d %s; want 409 with no checkpoint advance", wrongSessionResponse.Code, wrongSessionResponse.Body.String())
	}
	checkpointAfterWrongSession, err := authorityAfterRestart.FreshCheckpoint(ctx, vaultID)
	if err != nil || !samePortableRehearsalCheckpoint(checkpointAfterWrongSession, checkpointA) {
		t.Fatalf("wrong-session confirmation changed current checkpoint: got %+v, error %v; want A %+v", checkpointAfterWrongSession, err, checkpointA)
	}
	stateBeforeBCommit, err := authorityAfterRestart.readStateForTest(ctx)
	if err != nil || !samePortableRehearsalCheckpoint(stateBeforeBCommit.Current, checkpointA) {
		t.Fatalf("read synthetic authority before B confirmation: current=%+v error=%v; want A", stateBeforeBCommit.Current, err)
	}
	wrongAttestation := portableRehearsalConfirmRequestWithAttestation(
		t, apiHandler, sessionResolver, ownerSession, exportB.Metadata.ID, exportB.Metadata.ArchiveSHA256,
		verification.VerificationToken, false,
	)
	if wrongAttestation.Code != http.StatusBadRequest {
		t.Fatalf("confirm B with a valid proof but no saved-copy attestation = %d %s; want 400", wrongAttestation.Code, wrongAttestation.Body.String())
	}
	stateAfterWrongAttestation, err := authorityAfterRestart.readStateForTest(ctx)
	activeAfterWrongAttestation, activeAttestationErr := inspectPortableRehearsalActive(t, restartedSource)
	if err != nil || !samePortableRehearsalCheckpoint(stateAfterWrongAttestation.Current, checkpointA) ||
		len(stateAfterWrongAttestation.History) != len(stateBeforeBCommit.History) ||
		len(stateAfterWrongAttestation.Pending) != len(stateBeforeBCommit.Pending) ||
		len(stateAfterWrongAttestation.ApprovalReceipts) != len(stateBeforeBCommit.ApprovalReceipts) ||
		activeAttestationErr != nil || activeAfterWrongAttestation != activeA {
		t.Fatalf("false saved-copy attestation changed B authority or active A: state=%+v history=%d/%d pending=%d/%d approvals=%d/%d active=%+v want checkpoint A and unchanged state; errors=%v/%v", stateAfterWrongAttestation.Current, len(stateAfterWrongAttestation.History), len(stateBeforeBCommit.History), len(stateAfterWrongAttestation.Pending), len(stateBeforeBCommit.Pending), len(stateAfterWrongAttestation.ApprovalReceipts), len(stateBeforeBCommit.ApprovalReceipts), activeAfterWrongAttestation, err, activeAttestationErr)
	}

	// Reuse the same in-memory proof with the correct confirmation. This writer
	// discards the successful HTTP reply after the durable checkpoint commit.
	lostReply := &portableRehearsalLostReplyWriter{}
	portableRehearsalConfirmRequestTo(
		t, apiHandler, sessionResolver, ownerSession, exportB.Metadata.ID, exportB.Metadata.ArchiveSHA256,
		verification.VerificationToken, true, lostReply,
	)
	stateAfterBCommit, err := authorityAfterRestart.readStateForTest(ctx)
	if lostReply.status != http.StatusNoContent || err != nil ||
		!samePortableRehearsalCheckpoint(stateAfterBCommit.Current, checkpointB) ||
		len(stateAfterBCommit.History) != len(stateBeforeBCommit.History)+1 {
		t.Fatalf("exact B confirmation using the same proof after false attestation = discarded status %d checkpoint=%+v history=%d error=%v; want dropped 204 and exactly one durable B advance", lostReply.status, stateAfterBCommit.Current, len(stateAfterBCommit.History), err)
	}
	if closeable, ok := apiHandler.(interface{ Close() }); ok {
		closeable.Close()
	}

	// The owner process committed B but its HTTP reply was dropped. A fresh PID
	// must reject that process's memory-only proof, reselect the saved pair,
	// create new proof, and reconcile the already-current checkpoint.
	postCommitToken := runPortableRehearsalDeliverySubprocess(t, "lost-response", dataRoot, authorityRoot, ownerFiles, vaultID, ownerID,
		len(stateBeforeBCommit.History), exportB.Metadata.ID, exportB.Metadata.ArchiveSHA256, verification.VerificationToken)
	authorityAfterLostResponse, err := newPortableRehearsalAuthority(authorityRoot)
	if err != nil {
		t.Fatalf("reopen synthetic authority after process loss: %v", err)
	}
	checkpointAfterLostReply, err := authorityAfterLostResponse.FreshCheckpoint(ctx, vaultID)
	if err != nil || !samePortableRehearsalCheckpoint(checkpointAfterLostReply, checkpointB) {
		t.Fatalf("durable checkpoint after lost B reply = %+v, error %v; want B %+v", checkpointAfterLostReply, err, checkpointB)
	}
	stateAfterFirstCommit, err := authorityAfterLostResponse.readStateForTest(ctx)
	if err != nil || !samePortableRehearsalCheckpoint(stateAfterFirstCommit.Current, checkpointB) ||
		len(stateAfterFirstCommit.History) != len(stateAfterBCommit.History) {
		t.Fatalf("state after fresh-PID B reconciliation = checkpoint %+v history %d error %v; want B and no extra advance", stateAfterFirstCommit.Current, len(stateAfterFirstCommit.History), err)
	}
	runPortableRehearsalDeliverySubprocess(t, "reconcile", dataRoot, authorityRoot, ownerFiles, vaultID, ownerID,
		len(stateBeforeBCommit.History), exportB.Metadata.ID, exportB.Metadata.ArchiveSHA256, postCommitToken)
	stateAfterReconcile, err := authorityAfterLostResponse.readStateForTest(ctx)
	if err != nil || !samePortableRehearsalCheckpoint(stateAfterReconcile.Current, checkpointB) || len(stateAfterReconcile.History) != len(stateAfterFirstCommit.History) {
		t.Fatalf("checkpoint after new-process B reconciliation = %+v history %d error %v; want B and one freshness advance", stateAfterReconcile.Current, len(stateAfterReconcile.History), err)
	}
	restartedAfterLostResponse := reopenPortableRehearsalService(t, dataRoot, opener, authorityAfterLostResponse, vaultID)
	recoveredAAfterB, err := restartedAfterLostResponse.Recover(ctx)
	if err != nil || recoveredAAfterB.State != restoreJournalCommitted || recoveredAAfterB.ActiveVault.BackupID != exportA.Metadata.ID {
		t.Fatalf("recover A under durable descendant checkpoint B = %+v, error %v", recoveredAAfterB, err)
	}

	// This recipient starts with a fresh, empty synthetic SQLCipher store and a
	// different owner identity. A test-only bootstrap authority seeds the exact
	// empty prior generation. The authenticated preview below binds its new key
	// envelope to the replacement owner. Device provisioning and installed-owner
	// bootstrap remain outside this rehearsal.
	targetVault, _, targetConnector, targetStore := openSyntheticBackupSource(t)
	targetRoot := filepath.Dir(targetVault)
	targetSnapshot, err := targetStore.Snapshot(ctx)
	targetSnapshotMarkers := portableRehearsalSnapshotMarkers(targetSnapshot, portableRehearsalSourceMarker, portableRehearsalRecipientMarker)
	if err != nil || len(targetSnapshot.Items) != 0 || targetSnapshotMarkers[portableRehearsalSourceMarker] || targetSnapshotMarkers[portableRehearsalRecipientMarker] {
		t.Fatalf("empty recipient SQLCipher Store snapshot before pointer seed = items %d markers %+v error %v; want no source or recipient records", len(targetSnapshot.Items), targetSnapshotMarkers, err)
	}
	if err := targetStore.Close(); err != nil {
		t.Fatalf("close synthetic recipient store before checkpoint setup: %v", err)
	}
	if err := targetConnector.Close(); err != nil {
		t.Fatalf("close synthetic recipient connector before setup: %v", err)
	}
	targetKey := bytes.Repeat([]byte{0x7e}, sqlcipher.RequiredKeyBytes)
	defer wipe(targetKey)
	targetOwnerID := portableRehearsalReplacementOwnerID
	targetProtector := portableRehearsalOwnerBoundProtector{}
	targetOpener := &Opener{ownerSID: targetOwnerID, protector: targetProtector}
	protectedTargetKey, err := targetProtector.ProtectForOwner(ctx, targetOwnerID, targetKey)
	if err != nil {
		t.Fatalf("bind empty recipient SQLCipher key to replacement-device owner: %v", err)
	}
	defer wipe(protectedTargetKey)
	if err := writeKeyEnvelope(filepath.Join(targetVault, keyFileName), protectedTargetKey); err != nil {
		t.Fatalf("write synthetic recipient SQLCipher key envelope: %v", err)
	}
	targetDatabasePath := filepath.Join(targetVault, databaseFileName)
	targetSHA, _, err := hashRestoreExchangeFile(targetDatabasePath, maxRestoreExchangeFileBytes)
	if err != nil || targetSHA == activeSHA || targetSHA == checkpointB.VaultSHA256 {
		t.Fatalf("recipient SQLCipher digest = %s, error %v; want independently initialized digest distinct from source and B", targetSHA, err)
	}
	targetBootstrapRoot := t.TempDir()
	targetBootstrapAuthority, err := newPortableRehearsalAuthority(targetBootstrapRoot)
	if err != nil {
		t.Fatalf("create recipient-only synthetic bootstrap authority: %v", err)
	}
	if err := targetBootstrapAuthority.initialize(ctx, vaultID, targetSHA, checkpointA.Sequence); err != nil {
		t.Fatalf("provision recipient-only synthetic bootstrap checkpoint: %v", err)
	}
	targetBootstrapService, _ := newPortableRehearsalWorkspace(t, targetRoot, targetOpener, targetBootstrapAuthority, vaultID)
	if err := targetBootstrapService.SeedInitialActiveFromCheckpoint(ctx, vaultID); err != nil {
		t.Fatalf("seed separately initialized synthetic recipient: %v", err)
	}
	targetService, targetWorkspace := newPortableRehearsalWorkspace(t, targetRoot, targetOpener, authorityAfterLostResponse, vaultID)
	activeBeforeA, err := inspectPortableRehearsalActive(t, targetService)
	if err != nil {
		t.Fatalf("inspect target before testing stale A: %v", err)
	}
	recipientGenerationDirectory := portableRehearsalActiveGenerationDirectory(t, targetService)
	generationBeforeStaleA, err := snapshotPortableRehearsalGeneration(recipientGenerationDirectory)
	if err != nil || generationBeforeStaleA.Entries != portableRehearsalExpectedGenerationEntries() || generationBeforeStaleA.DatabaseSHA256 != targetSHA ||
		generationBeforeStaleA.KeyEnvelopeSHA256 != activeBeforeA.KeyEnvelopeSHA256 {
		t.Fatalf("seeded recipient generation before stale A = %+v, error %v; want exact three-file prior DB/key", generationBeforeStaleA, err)
	}
	authorityBeforeStaleA, err := authorityAfterLostResponse.readStateForTest(ctx)
	if err != nil || !samePortableRehearsalCheckpoint(authorityBeforeStaleA.Current, checkpointB) {
		t.Fatalf("current B authority state before stale A = %+v, error %v", authorityBeforeStaleA.Current, err)
	}
	staleA, err := targetWorkspace.PreviewPortableArchive(ctx, exportA.Archive, exportA.RecoveryKey)
	if err != nil || staleA.State != "stale" || staleA.Archive.ID != exportA.Metadata.ID ||
		staleA.Archive.ArchiveSHA256 != exportA.Metadata.ArchiveSHA256 || staleA.Archive.FreshnessStatus != "stale-by-current-checkpoint" ||
		staleA.OlderArchivesStatus != "invalidated-by-newer-independent-checkpoint" || staleA.ActivationAllowed ||
		staleA.Preview.QuarantineID != "" || staleA.Preview.State != "" || staleA.Preview.DatabaseIntegrity != "" ||
		staleA.Preview.Backup.ID != "" || staleA.Preview.ActivationAllowed || staleA.Preview.Restored || staleA.Preview.SyntheticOnly ||
		len(staleA.Preview.Blockers) != 0 {
		t.Fatalf("archive A under checkpoint B = state %q archive=%+v preview=%+v older=%q activation=%t error %v (digest-mismatch=%t exchange-state-invalid=%t); want authenticated stale metadata and empty local preview", staleA.State, staleA.Archive, staleA.Preview, staleA.OlderArchivesStatus, staleA.ActivationAllowed, err, errors.Is(err, ErrRestoreDigestMismatch), errors.Is(err, ErrRestoreExchangeStateInvalid))
	}
	generationAfterStaleA, generationSnapshotErr := snapshotPortableRehearsalGeneration(recipientGenerationDirectory)
	authorityAfterStaleA, authorityStateErr := authorityAfterLostResponse.readStateForTest(ctx)
	releaseStaleA, leaseErr := targetService.journal.AcquireExclusive(ctx)
	if leaseErr != nil || releaseStaleA == nil {
		t.Fatalf("acquire recipient exchange lease after stale A preview: %v", leaseErr)
	}
	_, journalExistsAfterStaleA, journalErr := targetService.journal.ReadJournal(ctx)
	_, candidateErr := targetService.files.InspectCandidateVault(ctx, exportA.Metadata.ID)
	releaseStaleA()
	if generationSnapshotErr != nil || generationAfterStaleA != generationBeforeStaleA ||
		authorityStateErr != nil || !samePortableRehearsalCheckpoint(authorityAfterStaleA.Current, authorityBeforeStaleA.Current) ||
		len(authorityAfterStaleA.History) != len(authorityBeforeStaleA.History) ||
		len(authorityAfterStaleA.ApprovalReceipts) != len(authorityBeforeStaleA.ApprovalReceipts) ||
		len(authorityAfterStaleA.Pending) != len(authorityBeforeStaleA.Pending) ||
		journalErr != nil || journalExistsAfterStaleA || !errors.Is(candidateErr, ErrRestoreExchangeCandidate) {
		t.Fatalf("stale A changed recipient/checkpoint state: generation before=%+v after=%+v snapshot-error=%v checkpoint-before=%+v after=%+v history=%d/%d approvals=%d/%d pending=%d/%d journal=%t journal-error=%v candidate-error=%v", generationBeforeStaleA, generationAfterStaleA, generationSnapshotErr, authorityBeforeStaleA.Current, authorityAfterStaleA.Current, len(authorityBeforeStaleA.History), len(authorityAfterStaleA.History), len(authorityBeforeStaleA.ApprovalReceipts), len(authorityAfterStaleA.ApprovalReceipts), len(authorityBeforeStaleA.Pending), len(authorityAfterStaleA.Pending), journalExistsAfterStaleA, journalErr, candidateErr)
	}
	activeAfterA, err := inspectPortableRehearsalActive(t, targetService)
	if err != nil || activeAfterA != activeBeforeA {
		t.Fatalf("rejecting stale A changed the active target: before=%+v after=%+v error=%v", activeBeforeA, activeAfterA, err)
	}
	quarantinePath := filepath.Join(targetVault, restoreQuarantineDirectoryName)
	if _, err := os.Lstat(quarantinePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale A rejection wrote quarantine data (stat %v)", err)
	}

	// A signed but expired current checkpoint is not a trustworthy witness for
	// labeling A stale. Keep the active recipient and durable authority intact.
	serviceNow := targetService.now
	targetService.now = func() time.Time { return checkpointB.ExpiresAt.Add(time.Second) }
	expiredCurrentB, expiredCurrentBErr := targetWorkspace.PreviewPortableArchive(ctx, exportA.Archive, exportA.RecoveryKey)
	targetService.now = serviceNow
	if !errors.Is(expiredCurrentBErr, ErrRestoreCheckpointStale) || expiredCurrentB.State != "" ||
		expiredCurrentB.Archive.ID != "" || expiredCurrentB.Preview.QuarantineID != "" {
		t.Fatalf("archive A with expired current B checkpoint = state %q archive=%+v preview=%+v error %v; want stale-checkpoint error and no preview", expiredCurrentB.State, expiredCurrentB.Archive, expiredCurrentB.Preview, expiredCurrentBErr)
	}
	generationAfterExpiredB, generationExpiredErr := snapshotPortableRehearsalGeneration(recipientGenerationDirectory)
	authorityAfterExpiredB, authorityExpiredErr := authorityAfterLostResponse.readStateForTest(ctx)
	releaseExpiredB, leaseExpiredErr := targetService.journal.AcquireExclusive(ctx)
	if leaseExpiredErr != nil || releaseExpiredB == nil {
		t.Fatalf("acquire recipient exchange lease after expired-current-checkpoint denial: %v", leaseExpiredErr)
	}
	_, journalExistsAfterExpiredB, journalExpiredErr := targetService.journal.ReadJournal(ctx)
	_, candidateExpiredErr := targetService.files.InspectCandidateVault(ctx, exportA.Metadata.ID)
	releaseExpiredB()
	activeAfterExpiredB, activeExpiredErr := inspectPortableRehearsalActive(t, targetService)
	if generationExpiredErr != nil || generationAfterExpiredB != generationBeforeStaleA ||
		authorityExpiredErr != nil || !samePortableRehearsalCheckpoint(authorityAfterExpiredB.Current, authorityBeforeStaleA.Current) ||
		len(authorityAfterExpiredB.History) != len(authorityBeforeStaleA.History) ||
		len(authorityAfterExpiredB.ApprovalReceipts) != len(authorityBeforeStaleA.ApprovalReceipts) ||
		len(authorityAfterExpiredB.Pending) != len(authorityBeforeStaleA.Pending) ||
		journalExpiredErr != nil || journalExistsAfterExpiredB || !errors.Is(candidateExpiredErr, ErrRestoreExchangeCandidate) ||
		activeExpiredErr != nil || activeAfterExpiredB != activeBeforeA {
		t.Fatalf("expired-current-checkpoint denial changed recipient/authority: generation before=%+v after=%+v snapshot-error=%v checkpoint before=%+v after=%+v history=%d/%d approvals=%d/%d pending=%d/%d journal=%t journal-error=%v candidate-error=%v active before=%+v after=%+v active-error=%v", generationBeforeStaleA, generationAfterExpiredB, generationExpiredErr, authorityBeforeStaleA.Current, authorityAfterExpiredB.Current, len(authorityBeforeStaleA.History), len(authorityAfterExpiredB.History), len(authorityBeforeStaleA.ApprovalReceipts), len(authorityAfterExpiredB.ApprovalReceipts), len(authorityBeforeStaleA.Pending), len(authorityAfterExpiredB.Pending), journalExistsAfterExpiredB, journalExpiredErr, candidateExpiredErr, activeBeforeA, activeAfterExpiredB, activeExpiredErr)
	}
	if _, err := os.Lstat(quarantinePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired-current-checkpoint denial wrote quarantine data (stat %v)", err)
	}

	// Expiry can occur while the authority lease is being acquired. The check
	// must sample the clock after the lease is held, without sleeping.
	leaseTime := checkpointB.IssuedAt.Add(time.Second)
	targetService.now = func() time.Time { return leaseTime }
	authorityAfterLostResponse.afterActivationLease = func() {
		leaseTime = checkpointB.ExpiresAt.Add(time.Second)
	}
	expiredDuringLease, expiredDuringLeaseErr := targetWorkspace.PreviewPortableArchive(ctx, exportA.Archive, exportA.RecoveryKey)
	authorityAfterLostResponse.afterActivationLease = nil
	targetService.now = serviceNow
	if !errors.Is(expiredDuringLeaseErr, ErrRestoreCheckpointStale) || expiredDuringLease.State != "" ||
		expiredDuringLease.Archive.ID != "" || expiredDuringLease.Preview.QuarantineID != "" {
		t.Fatalf("archive A when current B expires during checkpoint-lease acquisition = state %q archive=%+v preview=%+v error %v; want stale-checkpoint error and no preview", expiredDuringLease.State, expiredDuringLease.Archive, expiredDuringLease.Preview, expiredDuringLeaseErr)
	}
	generationAfterLeaseExpiry, generationLeaseExpiryErr := snapshotPortableRehearsalGeneration(recipientGenerationDirectory)
	authorityAfterLeaseExpiry, authorityLeaseExpiryErr := authorityAfterLostResponse.readStateForTest(ctx)
	releaseLeaseExpiry, leaseExpiryAcquireErr := targetService.journal.AcquireExclusive(ctx)
	if leaseExpiryAcquireErr != nil || releaseLeaseExpiry == nil {
		t.Fatalf("acquire recipient exchange lease after expiry-during-acquisition denial: %v", leaseExpiryAcquireErr)
	}
	_, journalExistsAfterLeaseExpiry, journalLeaseExpiryErr := targetService.journal.ReadJournal(ctx)
	_, candidateLeaseExpiryErr := targetService.files.InspectCandidateVault(ctx, exportA.Metadata.ID)
	releaseLeaseExpiry()
	activeAfterLeaseExpiry, activeLeaseExpiryErr := inspectPortableRehearsalActive(t, targetService)
	if generationLeaseExpiryErr != nil || generationAfterLeaseExpiry != generationBeforeStaleA ||
		authorityLeaseExpiryErr != nil || !samePortableRehearsalCheckpoint(authorityAfterLeaseExpiry.Current, authorityBeforeStaleA.Current) ||
		len(authorityAfterLeaseExpiry.History) != len(authorityBeforeStaleA.History) ||
		len(authorityAfterLeaseExpiry.ApprovalReceipts) != len(authorityBeforeStaleA.ApprovalReceipts) ||
		len(authorityAfterLeaseExpiry.Pending) != len(authorityBeforeStaleA.Pending) ||
		journalLeaseExpiryErr != nil || journalExistsAfterLeaseExpiry || !errors.Is(candidateLeaseExpiryErr, ErrRestoreExchangeCandidate) ||
		activeLeaseExpiryErr != nil || activeAfterLeaseExpiry != activeBeforeA {
		t.Fatalf("expiry-during-acquisition denial changed recipient/authority: generation before=%+v after=%+v snapshot-error=%v checkpoint before=%+v after=%+v history=%d/%d approvals=%d/%d pending=%d/%d journal=%t journal-error=%v candidate-error=%v active before=%+v after=%+v active-error=%v", generationBeforeStaleA, generationAfterLeaseExpiry, generationLeaseExpiryErr, authorityBeforeStaleA.Current, authorityAfterLeaseExpiry.Current, len(authorityBeforeStaleA.History), len(authorityAfterLeaseExpiry.History), len(authorityBeforeStaleA.ApprovalReceipts), len(authorityAfterLeaseExpiry.ApprovalReceipts), len(authorityBeforeStaleA.Pending), len(authorityAfterLeaseExpiry.Pending), journalExistsAfterLeaseExpiry, journalLeaseExpiryErr, candidateLeaseExpiryErr, activeBeforeA, activeAfterLeaseExpiry, activeLeaseExpiryErr)
	}
	if _, err := os.Lstat(quarantinePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expiry-during-acquisition denial wrote quarantine data (stat %v)", err)
	}

	// Equal sequence with a different authenticated digest is a conflict, not
	// proof that one archive was invalidated by a newer checkpoint.
	sameSequenceAuthority, err := newPortableRehearsalAuthority(t.TempDir())
	if err != nil {
		t.Fatalf("create synthetic same-sequence conflict authority: %v", err)
	}
	if err := sameSequenceAuthority.initialize(ctx, vaultID, targetSHA, checkpointA.Sequence); err != nil {
		t.Fatalf("initialize same-sequence conflict authority: %v", err)
	}
	sameSequenceConflict := sameSequenceAuthority.checkpoint(vaultID, targetSHA, "", checkpointA.Sequence, "same-sequence-conflict")
	if err := sameSequenceAuthority.update(ctx, func(state *portableRehearsalAuthorityState) error {
		state.Current = sameSequenceConflict
		state.History = append(state.History, checkpointA, sameSequenceConflict)
		return nil
	}); err != nil {
		t.Fatalf("persist synthetic same-sequence conflict witness: %v", err)
	}
	conflictService, conflictWorkspace := newPortableRehearsalWorkspace(t, targetRoot, targetOpener, sameSequenceAuthority, vaultID)
	conflictStateBefore, err := sameSequenceAuthority.readStateForTest(ctx)
	if err != nil {
		t.Fatalf("read same-sequence conflict witness: %v", err)
	}
	generationBeforeConflict, generationConflictErr := snapshotPortableRehearsalGeneration(recipientGenerationDirectory)
	conflictingA, conflictingAErr := conflictWorkspace.PreviewPortableArchive(ctx, exportA.Archive, exportA.RecoveryKey)
	if !errors.Is(conflictingAErr, ErrRestoreCheckpointInvalid) || conflictingA.State != "" ||
		conflictingA.Archive.ID != "" || conflictingA.Preview.QuarantineID != "" {
		t.Fatalf("archive A under equal-sequence digest conflict = state %q archive=%+v preview=%+v error %v; want conflict error and no stale/quarantine preview", conflictingA.State, conflictingA.Archive, conflictingA.Preview, conflictingAErr)
	}
	generationAfterConflict, generationConflictAfterErr := snapshotPortableRehearsalGeneration(recipientGenerationDirectory)
	conflictStateAfter, conflictStateAfterErr := sameSequenceAuthority.readStateForTest(ctx)
	releaseConflict, conflictLeaseErr := conflictService.journal.AcquireExclusive(ctx)
	if conflictLeaseErr != nil || releaseConflict == nil {
		t.Fatalf("acquire recipient exchange lease after same-sequence conflict: %v", conflictLeaseErr)
	}
	_, conflictJournalExists, conflictJournalErr := conflictService.journal.ReadJournal(ctx)
	_, conflictCandidateErr := conflictService.files.InspectCandidateVault(ctx, exportA.Metadata.ID)
	releaseConflict()
	conflictActiveAfter, conflictActiveErr := inspectPortableRehearsalActive(t, conflictService)
	if generationConflictErr != nil || generationConflictAfterErr != nil || generationAfterConflict != generationBeforeConflict ||
		conflictStateAfterErr != nil || !samePortableRehearsalCheckpoint(conflictStateAfter.Current, conflictStateBefore.Current) ||
		len(conflictStateAfter.History) != len(conflictStateBefore.History) ||
		conflictJournalErr != nil || conflictJournalExists || !errors.Is(conflictCandidateErr, ErrRestoreExchangeCandidate) ||
		conflictActiveErr != nil || conflictActiveAfter != activeBeforeA {
		t.Fatalf("same-sequence conflict changed recipient/authority: generation before=%+v after=%+v errors=%v/%v checkpoint before=%+v after=%+v history=%d/%d journal=%t journal-error=%v candidate-error=%v active before=%+v after=%+v active-error=%v", generationBeforeConflict, generationAfterConflict, generationConflictErr, generationConflictAfterErr, conflictStateBefore.Current, conflictStateAfter.Current, len(conflictStateBefore.History), len(conflictStateAfter.History), conflictJournalExists, conflictJournalErr, conflictCandidateErr, activeBeforeA, conflictActiveAfter, conflictActiveErr)
	}
	if _, err := os.Lstat(quarantinePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("same-sequence conflict wrote quarantine data (stat %v)", err)
	}

	replacementOwnerSession := gmail.OwnerSession{OwnerID: targetOwnerID, SessionID: "synthetic-replacement-device-owner-session"}
	replacementAPI, replacementSessions := newPortableRehearsalAPIHandler(t, targetWorkspace, targetOwnerID, replacementOwnerSession)
	if closeable, ok := replacementAPI.(interface{ Close() }); ok {
		defer closeable.Close()
	}
	sourceOwnerSession := gmail.OwnerSession{OwnerID: ownerID, SessionID: "synthetic-original-device-owner-session"}
	wrongOwnerPreview := portableRehearsalPreviewRequest(t, replacementAPI, replacementSessions, sourceOwnerSession, exportB.Archive, exportB.RecoveryKey)
	if wrongOwnerPreview.Code != http.StatusForbidden {
		t.Fatalf("replacement-device preview with the source-device owner session = %d %s, want 403 before preview", wrongOwnerPreview.Code, wrongOwnerPreview.Body.String())
	}
	responseB := portableRehearsalPreviewRequest(t, replacementAPI, replacementSessions, replacementOwnerSession, exportB.Archive, exportB.RecoveryKey)
	var previewB struct {
		Archive           privatepersonal.PortableArchiveMetadata `json:"archive"`
		Preview           *privatepersonal.LocalRestorePreview    `json:"preview"`
		State             string                                  `json:"state"`
		ActivationAllowed bool                                    `json:"activation_allowed"`
		Blockers          []string                                `json:"blockers"`
	}
	if decodeErr := json.Unmarshal(responseB.Body.Bytes(), &previewB); responseB.Code != http.StatusOK || decodeErr != nil ||
		previewB.State != "quarantined" || previewB.ActivationAllowed || previewB.Preview == nil ||
		previewB.Preview.DatabaseIntegrity != "verified-read-only" || previewB.Preview.ActivationAllowed {
		t.Fatalf("authenticated replacement-device preview B = %d state=%q preview=%+v activation=%t decode=%v body=%s; want exact read-only quarantine", responseB.Code, previewB.State, previewB.Preview, previewB.ActivationAllowed, decodeErr, responseB.Body.String())
	}
	if bytes.Contains(responseB.Body.Bytes(), exportB.RecoveryKey) {
		t.Fatal("replacement-device preview response disclosed the one-time recovery key")
	}
	candidateKeyPath := filepath.Join(targetVault, restoreQuarantineDirectoryName, restoreCandidatePrefix+exportB.Metadata.ID+restoreExchangeCandidateKeySuffix)
	wrappedCandidateKey, err := readKeyEnvelope(candidateKeyPath)
	if err != nil {
		t.Fatalf("read quarantined replacement-owner key envelope: %v", err)
	}
	recipientDatabaseKey, err := targetProtector.UnprotectForOwner(ctx, targetOwnerID, wrappedCandidateKey)
	if err != nil || len(recipientDatabaseKey) != sqlcipher.RequiredKeyBytes {
		wipe(recipientDatabaseKey)
		wipe(wrappedCandidateKey)
		t.Fatalf("replacement owner cannot open its quarantined candidate key: length=%d error=%v", len(recipientDatabaseKey), err)
	}
	wipe(recipientDatabaseKey)
	if _, err := targetProtector.UnprotectForOwner(ctx, ownerID, wrappedCandidateKey); err == nil {
		wipe(wrappedCandidateKey)
		t.Fatal("source-device owner unexpectedly opened the replacement-device candidate key envelope")
	}
	wipe(wrappedCandidateKey)
	if previewB.Archive.ID != exportB.Metadata.ID || previewB.Preview.QuarantineID != exportB.Metadata.ID {
		t.Fatalf("replacement-device preview binding = archive %q quarantine %q, want exact archive %q", previewB.Archive.ID, previewB.Preview.QuarantineID, exportB.Metadata.ID)
	}
	archiveIDB := exportB.Metadata.ID
	transactionB := "restore-B-transaction"
	approvalB := "restore-B-approval"
	reviewB, err := targetWorkspace.ReviewPortableRestore(ctx, archiveIDB, targetOwnerID, transactionB, approvalB, RestoreRetentionKeepDisplaced)
	if err != nil || reviewB.ActivationAllowed || reviewB.ActionSHA256 == "" || reviewB.PriorVaultSHA256 != activeBeforeA.SHA256 ||
		checkpointB.Sequence < activeBeforeA.DeletionSequence || reviewB.CheckpointSequence != checkpointB.Sequence {
		t.Fatalf("review B = %+v, error %v", reviewB, err)
	}
	requestB, err := targetWorkspace.activationRequest(ctx, archiveIDB, targetOwnerID, transactionB, approvalB, RestoreRetentionKeepDisplaced)
	if err != nil {
		t.Fatalf("build exact B activation request for recipient binding check: %v", err)
	}
	preparedB, err := targetService.ReviewActivation(ctx, requestB)
	if err != nil || preparedB.Prior.SHA256 != activeBeforeA.SHA256 || preparedB.Prior.KeyEnvelopeSHA256 != activeBeforeA.KeyEnvelopeSHA256 ||
		preparedB.Candidate.SHA256 != checkpointB.VaultSHA256 || preparedB.Checkpoint.SHA256 != checkpointB.SHA256 ||
		preparedB.Candidate.KeyEnvelopeSHA256 == activeBeforeA.KeyEnvelopeSHA256 ||
		reviewB.ActionSHA256 != RestoreApprovalActionDigest(requestB, preparedB.Prior, preparedB.Candidate, preparedB.Checkpoint) {
		t.Fatalf("B approval did not bind the distinct recipient prior DB/key envelope, imported B key envelope, and checkpoint: prior=%+v candidate=%+v checkpoint=%+v action=%s error=%v", preparedB.Prior, preparedB.Candidate, preparedB.Checkpoint, reviewB.ActionSHA256, err)
	}
	actionB, err := privatepersonal.PortableRestoreOwnerAction(targetOwnerID, transactionB, reviewB)
	if err != nil {
		t.Fatalf("build exact synthetic owner action for B: %v", err)
	}
	proofB := portableRehearsalVerifiedOwnerAction(t, actionB)
	if err := targetWorkspace.RecordPortableRestoreOwnerAuthorization(ctx, archiveIDB, targetOwnerID, transactionB,
		approvalB, RestoreRetentionKeepDisplaced, actionB, proofB); err != nil {
		t.Fatalf("persist exact verified synthetic owner authorization for B: %v", err)
	}
	activationB, err := targetWorkspace.ActivatePortableRestore(ctx, archiveIDB, targetOwnerID, transactionB, approvalB, RestoreRetentionKeepDisplaced)
	if err != nil || activationB.State != restoreJournalCommitted || activationB.SnapshotSHA256 != exportB.Metadata.SnapshotSHA256 || activationB.ActivationAvailableInProduct {
		t.Fatalf("activate B = %+v, error %v; want committed synthetic restore and closed product gate", activationB, err)
	}
	runPortableRehearsalDeliverySubprocess(t, "verify-recipient", targetRoot, authorityRoot, ownerFiles, vaultID, targetOwnerID,
		len(stateAfterReconcile.History), exportB.Metadata.ID, exportB.Metadata.ArchiveSHA256, "")
	reopenedTarget := reopenPortableRehearsalService(t, targetRoot, targetOpener, authorityAfterLostResponse, vaultID)
	priorLease, err := reopenedTarget.journal.AcquireExclusive(ctx)
	if err != nil || priorLease == nil {
		t.Fatalf("acquire recipient exchange lease to inspect retained prior generation: %v", err)
	}
	retainedPrior, priorErr := reopenedTarget.files.InspectCandidateVault(ctx, archiveIDB)
	priorLease()
	if priorErr != nil || retainedPrior.SHA256 != targetSHA || retainedPrior.KeyEnvelopeSHA256 != activeBeforeA.KeyEnvelopeSHA256 ||
		retainedPrior.DeletionSequence != activeBeforeA.DeletionSequence {
		t.Fatalf("B restore retained prior recipient generation = %+v error %v; want exact prior digest, key envelope and sequence", retainedPrior, priorErr)
	}

	// A restored owner can immediately create a new archive from the active
	// recipient generation. The exact owner-saved pair must be reselected and
	// verified before checkpoint C invalidates archive B for future restores.
	postRestoreService, postRestoreWorkspace := newPortableRehearsalWorkspace(t, targetRoot, targetOpener, authorityAfterLostResponse, vaultID)
	recoveredB, err := postRestoreService.Recover(ctx)
	if err != nil || recoveredB.State != restoreJournalCommitted || recoveredB.ActiveVault.BackupID != archiveIDB ||
		recoveredB.ActiveVault.SHA256 != exportB.Metadata.SnapshotSHA256 {
		t.Fatalf("reopen restored B before fresh C export = %+v, error %v; want the exact active B generation", recoveredB, err)
	}
	if recoveredB.ActiveVault.KeyEnvelopeSHA256 != preparedB.Candidate.KeyEnvelopeSHA256 ||
		recoveredB.ActiveVault.KeyEnvelopeSHA256 == activeBeforeA.KeyEnvelopeSHA256 {
		t.Fatalf("restored B active key envelope = %s, candidate envelope %s, prior recipient envelope %s; want imported B envelope to replace the distinct recipient envelope", recoveredB.ActiveVault.KeyEnvelopeSHA256, preparedB.Candidate.KeyEnvelopeSHA256, activeBeforeA.KeyEnvelopeSHA256)
	}
	recoveredMarkers, readOnlyActive, readErr := readActivePortableRehearsalMarkers(
		ctx, postRestoreService, targetOpener, portableRehearsalSourceMarker, portableRehearsalRecipientMarker,
	)
	if readErr != nil || readOnlyActive.BackupID != recoveredB.ActiveVault.BackupID ||
		readOnlyActive.SHA256 != recoveredB.ActiveVault.SHA256 ||
		readOnlyActive.KeyEnvelopeSHA256 != recoveredB.ActiveVault.KeyEnvelopeSHA256 ||
		!recoveredMarkers[portableRehearsalSourceMarker] || recoveredMarkers[portableRehearsalRecipientMarker] {
		t.Fatalf("read exact restored SQLCipher state through read-only connector: active=%+v recovered=%+v markers=%+v error=%v", readOnlyActive, recoveredB.ActiveVault, recoveredMarkers, readErr)
	}
	unchangedB, err := postRestoreService.Recover(ctx)
	if err != nil || unchangedB.ActiveVault.SHA256 != recoveredB.ActiveVault.SHA256 ||
		unchangedB.ActiveVault.KeyEnvelopeSHA256 != recoveredB.ActiveVault.KeyEnvelopeSHA256 {
		t.Fatalf("read-only restored-state verification changed the immutable active generation: before=%+v after=%+v error=%v", recoveredB.ActiveVault, unchangedB.ActiveVault, err)
	}
	exportC, err := postRestoreWorkspace.CreatePortableArchive(ctx)
	if err != nil {
		t.Fatalf("create archive C through the reopened restored owner workspace: %v", err)
	}
	defer wipe(exportC.Archive)
	defer wipe(exportC.RecoveryKey)
	if exportC.Metadata.ID == exportB.Metadata.ID || bytes.Equal(exportC.RecoveryKey, exportB.RecoveryKey) ||
		!exportC.Metadata.OwnerConfirmationRequired || exportC.Metadata.FreshnessStatus != "awaiting-owner-confirmation" {
		t.Fatalf("archive C after restoring B has lifecycle metadata/key %+v; want a distinct key and pending owner confirmation", exportC.Metadata)
	}
	decodedC, err := decodePortableArchive(exportC.Archive, exportC.RecoveryKey)
	if err != nil || decodedC.Manifest.ID != exportC.Metadata.ID || decodedC.Manifest.SnapshotSHA256 != exportC.Metadata.SnapshotSHA256 {
		t.Fatalf("decode fresh owner-held archive C: id=%s snapshot=%s error=%v", decodedC.Manifest.ID, decodedC.Manifest.SnapshotSHA256, err)
	}
	defer wipe(decodedC.Snapshot)
	defer wipe(decodedC.DatabaseKey)
	checkpointC := decodedC.Manifest.Checkpoint
	checkpointBeforeCConfirmation, err := authorityAfterLostResponse.FreshCheckpoint(ctx, vaultID)
	if err != nil || !samePortableRehearsalCheckpoint(checkpointBeforeCConfirmation, checkpointB) ||
		checkpointC.Sequence <= checkpointB.Sequence || checkpointC.SourceVaultSHA256 != recoveredB.ActiveVault.SHA256 ||
		checkpointC.VaultSHA256 != exportC.Metadata.SnapshotSHA256 {
		t.Fatalf("pending archive C checkpoint/current state = C:%+v current:%+v error:%v; want staged C without advancing B", checkpointC, checkpointBeforeCConfirmation, err)
	}
	ownerFilesC := filepath.Join(t.TempDir(), "owner-held-recovery-pair-C")
	if err := os.Mkdir(ownerFilesC, 0o700); err != nil {
		t.Fatalf("create synthetic owner-held C directory outside BHG: %v", err)
	}
	archiveCPath := filepath.Join(ownerFilesC, "archive-C.bhgpr")
	keyCPath := filepath.Join(ownerFilesC, "archive-C.key")
	if err := os.WriteFile(archiveCPath, exportC.Archive, 0o600); err != nil {
		t.Fatalf("save synthetic owner-held C archive outside BHG: %v", err)
	}
	if err := os.WriteFile(keyCPath, exportC.RecoveryKey, 0o600); err != nil {
		t.Fatalf("save synthetic owner-held C key outside BHG: %v", err)
	}
	ownerArchiveC, err := os.ReadFile(archiveCPath)
	if err != nil {
		t.Fatalf("reselect exact owner-held C archive: %v", err)
	}
	defer wipe(ownerArchiveC)
	ownerKeyC, err := os.ReadFile(keyCPath)
	if err != nil || len(ownerKeyC) != sqlcipher.RequiredKeyBytes {
		wipe(ownerKeyC)
		t.Fatalf("reselect separate owner-held C key: length %d error %v", len(ownerKeyC), err)
	}
	defer wipe(ownerKeyC)
	ownerDecodedC, err := decodePortableArchive(ownerArchiveC, ownerKeyC)
	if err != nil || ownerDecodedC.Manifest.ID != exportC.Metadata.ID || ownerDecodedC.Metadata.ArchiveSHA256 != exportC.Metadata.ArchiveSHA256 {
		wipe(ownerDecodedC.Snapshot)
		wipe(ownerDecodedC.DatabaseKey)
		t.Fatalf("authenticate reselected C pair: id=%s digest=%s error=%v", ownerDecodedC.Manifest.ID, ownerDecodedC.Metadata.ArchiveSHA256, err)
	}
	wipe(ownerDecodedC.Snapshot)
	wipe(ownerDecodedC.DatabaseKey)
	ownerSessionC := gmail.OwnerSession{OwnerID: targetOwnerID, SessionID: "synthetic-restored-c-session"}
	apiHandlerC, sessionResolverC := newPortableRehearsalAPIHandler(t, postRestoreWorkspace, targetOwnerID, ownerSessionC)
	if closeable, ok := apiHandlerC.(interface{ Close() }); ok {
		defer closeable.Close()
	}
	verifyResponseC := portableRehearsalVerifyRequest(t, apiHandlerC, sessionResolverC, ownerSessionC,
		exportC.Metadata.ID, ownerArchiveC, ownerKeyC)
	var verificationC struct {
		VerificationToken string `json:"verification_token"`
	}
	if err := json.Unmarshal(verifyResponseC.Body.Bytes(), &verificationC); verifyResponseC.Code != http.StatusOK || err != nil || verificationC.VerificationToken == "" {
		t.Fatalf("verify reselected post-restore C pair = %d %s, decode error %v; want an exact short-lived owner proof", verifyResponseC.Code, verifyResponseC.Body.String(), err)
	}
	checkpointAfterCVerification, err := authorityAfterLostResponse.FreshCheckpoint(ctx, vaultID)
	if err != nil || !samePortableRehearsalCheckpoint(checkpointAfterCVerification, checkpointB) {
		t.Fatalf("verifying saved C advanced freshness before owner confirmation: current=%+v error=%v; want B %+v", checkpointAfterCVerification, err, checkpointB)
	}
	confirmResponseC := portableRehearsalConfirmRequest(t, apiHandlerC, sessionResolverC, ownerSessionC,
		exportC.Metadata.ID, exportC.Metadata.ArchiveSHA256, verificationC.VerificationToken)
	checkpointAfterCConfirmation, err := authorityAfterLostResponse.FreshCheckpoint(ctx, vaultID)
	if confirmResponseC.Code != http.StatusNoContent || err != nil || !samePortableRehearsalCheckpoint(checkpointAfterCConfirmation, checkpointC) {
		t.Fatalf("confirm exact owner-saved C pair = %d %s current=%+v error=%v; want one durable B-to-C freshness advance", confirmResponseC.Code, confirmResponseC.Body.String(), checkpointAfterCConfirmation, err)
	}
	activeBeforeStaleB, err := inspectPortableRehearsalActive(t, postRestoreService)
	if err != nil || activeBeforeStaleB.BackupID != archiveIDB || activeBeforeStaleB.SHA256 != exportB.Metadata.SnapshotSHA256 {
		t.Fatalf("active restored B before stale-B refusal = %+v error %v", activeBeforeStaleB, err)
	}
	staleB, staleBErr := postRestoreWorkspace.PreviewPortableArchive(ctx, exportB.Archive, exportB.RecoveryKey)
	if staleBErr != nil || staleB.State != "stale" || staleB.Archive.ID != exportB.Metadata.ID ||
		staleB.Archive.FreshnessStatus != "stale-by-current-checkpoint" ||
		staleB.OlderArchivesStatus != "invalidated-by-newer-independent-checkpoint" || staleB.ActivationAllowed ||
		staleB.Preview.QuarantineID != "" || staleB.Preview.State != "" || staleB.Preview.DatabaseIntegrity != "" {
		t.Fatalf("archive B after confirmed C = state %q archive=%+v preview=%+v older=%q activation=%t error %v; want authenticated stale metadata and no quarantine", staleB.State, staleB.Archive, staleB.Preview, staleB.OlderArchivesStatus, staleB.ActivationAllowed, staleBErr)
	}
	activeAfterStaleB, activeStaleBErr := inspectPortableRehearsalActive(t, postRestoreService)
	checkpointAfterStaleB, checkpointStaleBErr := authorityAfterLostResponse.FreshCheckpoint(ctx, vaultID)
	if activeStaleBErr != nil || activeAfterStaleB != activeBeforeStaleB || checkpointStaleBErr != nil ||
		!samePortableRehearsalCheckpoint(checkpointAfterStaleB, checkpointC) {
		t.Fatalf("stale B denial changed restored active vault or C checkpoint: active before=%+v after=%+v errors=%v/%v checkpoint=%+v error=%v", activeBeforeStaleB, activeAfterStaleB, activeStaleBErr, checkpointStaleBErr, checkpointAfterStaleB, checkpointStaleBErr)
	}
	decodedOldB, err := decodePortableArchive(exportB.Archive, exportB.RecoveryKey)
	if err != nil || decodedOldB.Manifest.ID != exportB.Metadata.ID {
		t.Fatalf("owner-held B remains decryptable after BHG marks it stale: %v", err)
	}
	wipe(decodedOldB.Snapshot)
	wipe(decodedOldB.DatabaseKey)
	assertPortableRehearsalKeysAbsent(t, authorityRoot, exportA.RecoveryKey, exportB.RecoveryKey, exportC.RecoveryKey)
	assertPortableRehearsalKeysAbsent(t, dataRoot, exportA.RecoveryKey, exportB.RecoveryKey, exportC.RecoveryKey)
	assertPortableRehearsalKeysAbsent(t, targetRoot, exportA.RecoveryKey, exportB.RecoveryKey, exportC.RecoveryKey)

	// The freshness checkpoint lets BHG reject A; it cannot erase or revoke an
	// external archive and key retained by its owner.
	decodedOld, err := decodePortableArchive(exportA.Archive, exportA.RecoveryKey)
	if err != nil || decodedOld.Manifest.ID != exportA.Metadata.ID {
		t.Fatalf("old owner-held archive A cannot decrypt independently: %v", err)
	}
	wipe(decodedOld.Snapshot)
	wipe(decodedOld.DatabaseKey)
	assertPortableRehearsalKeysAbsent(t, authorityRoot, exportA.RecoveryKey, exportB.RecoveryKey)
	assertPortableRehearsalKeysAbsent(t, dataRoot, exportA.RecoveryKey, exportB.RecoveryKey)
	assertPortableRehearsalKeysAbsent(t, targetRoot, exportA.RecoveryKey, exportB.RecoveryKey)

	// No authority read means no positive current-status or restore result.
	authorityAfterLostResponse.unavailable = true
	status, statusErr := targetWorkspace.ReadPortableRecoveryCheckpointStatus(ctx)
	if statusErr == nil || status.State != "unverified" || status.Sequence != 0 || status.SHA256 != "" {
		t.Fatalf("unavailable checkpoint status = %+v, error %v; want unverified", status, statusErr)
	}
	if _, err := targetWorkspace.PreviewPortableArchive(ctx, exportB.Archive, exportB.RecoveryKey); err == nil {
		t.Fatal("B preview succeeded while the current checkpoint authority was unavailable")
	}
	if activeAfterOutage, inspectErr := inspectPortableRehearsalActive(t, reopenedTarget); inspectErr != nil || activeAfterOutage.BackupID != archiveIDB {
		t.Fatalf("authority outage changed recovered B: active=%+v error=%v", activeAfterOutage, inspectErr)
	}

	// The synthetic dependency injection cannot change the normal LocalService
	// identity boundary.
	if _, _, err := opener.openVaultForBackupWithServiceIdentity(ctx, dataRoot, service.journal, true); !errors.Is(err, ErrWrongIdentity) {
		t.Fatalf("product backup opener identity check = %v; want ErrWrongIdentity", err)
	}
}

type portableRehearsalSessionResolver struct {
	session gmail.OwnerSession
}

func (resolver *portableRehearsalSessionResolver) ResolveGmailOwnerSession(context.Context, *http.Request) (gmail.OwnerSession, error) {
	if resolver == nil || resolver.session.OwnerID == "" || resolver.session.SessionID == "" {
		return gmail.OwnerSession{}, errors.New("synthetic owner session is unavailable")
	}
	return resolver.session, nil
}

type portableRehearsalSensitiveAuthorizer struct{}

func (portableRehearsalSensitiveAuthorizer) SecurityBoundaryStatus() experienceapi.SecurityBoundaryStatus {
	return experienceapi.SecurityBoundaryStatus{
		RuntimeMode: "windows-packaged-broker", SameUserProcessIsolation: "qualified", OwnerVerification: "qualified",
		SensitiveAuthorizationAvailable: true, ProviderWritesEnabled: false,
		Disclosure: "synthetic test-only API authorizer; not a product qualification",
	}
}

func (portableRehearsalSensitiveAuthorizer) AuthorizeSensitiveAction(context.Context, *http.Request) error {
	return nil
}

func newPortableRehearsalAPIHandler(
	t *testing.T,
	workspace privatepersonal.PortableRecoveryOwner,
	ownerID string,
	session gmail.OwnerSession,
) (http.Handler, *portableRehearsalSessionResolver) {
	t.Helper()
	handler, err := experienceapi.NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualificationAndOwnerActionAuthorizer(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(),
		nil, nil, nil, nil, nil, portableRehearsalSensitiveAuthorizer{},
		"127.0.0.1:8787", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("create synthetic portable recovery API handler: %v", err)
	}
	resolver := &portableRehearsalSessionResolver{session: session}
	if err := experienceapi.ConfigureGmailUnavailable(handler, resolver, "synthetic portable recovery owner-session fixture"); err != nil {
		t.Fatalf("configure synthetic owner-session resolver: %v", err)
	}
	_, _, statusConnector, statusStore := openSyntheticBackupSource(t)
	t.Cleanup(func() {
		_ = statusStore.Close()
		_ = statusConnector.Close()
	})
	if err := experienceapi.ConfigurePassportAPI(handler, statusStore, ownerID); err != nil {
		t.Fatalf("configure synthetic Passport status boundary: %v", err)
	}
	if err := experienceapi.ConfigurePortableRecoveryOwner(handler, workspace); err != nil {
		t.Fatalf("bind real portable recovery workspace to API handler: %v", err)
	}
	return handler, resolver
}

func portableRehearsalVerifyRequest(
	t *testing.T,
	handler http.Handler,
	resolver *portableRehearsalSessionResolver,
	session gmail.OwnerSession,
	archiveID string,
	archive, recoveryKey []byte,
) *httptest.ResponseRecorder {
	t.Helper()
	resolver.session = session
	request := httptest.NewRequest(http.MethodPost,
		"http://127.0.0.1:8787/api/v1/storage/portable-archives/"+archiveID+"/verify-delivery", bytes.NewReader(archive))
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/vnd.bhg.portable-recovery")
	request.Header.Set("X-BHG-Recovery-Key", hex.EncodeToString(recoveryKey))
	request.Header.Set("X-BHG-Synthetic-Only", "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func portableRehearsalPreviewRequest(
	t *testing.T,
	handler http.Handler,
	resolver *portableRehearsalSessionResolver,
	session gmail.OwnerSession,
	archive []byte,
	recoveryKey []byte,
) *httptest.ResponseRecorder {
	t.Helper()
	resolver.session = session
	request := httptest.NewRequest(http.MethodPost,
		"http://127.0.0.1:8787/api/v1/storage/portable-restore/preview", bytes.NewReader(archive))
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/vnd.bhg.portable-recovery")
	request.Header.Set("X-BHG-Recovery-Key", hex.EncodeToString(recoveryKey))
	request.Header.Set("X-BHG-Synthetic-Only", "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func portableRehearsalConfirmRequest(
	t *testing.T,
	handler http.Handler,
	resolver *portableRehearsalSessionResolver,
	session gmail.OwnerSession,
	archiveID, archiveSHA256, verificationToken string,
) *httptest.ResponseRecorder {
	return portableRehearsalConfirmRequestWithAttestation(
		t, handler, resolver, session, archiveID, archiveSHA256, verificationToken, true,
	)
}

func portableRehearsalConfirmRequestWithAttestation(
	t *testing.T,
	handler http.Handler,
	resolver *portableRehearsalSessionResolver,
	session gmail.OwnerSession,
	archiveID, archiveSHA256, verificationToken string,
	confirmSavedArchiveAndKey bool,
) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	portableRehearsalConfirmRequestTo(
		t, handler, resolver, session, archiveID, archiveSHA256, verificationToken,
		confirmSavedArchiveAndKey, response,
	)
	return response
}

func portableRehearsalConfirmRequestTo(
	t *testing.T,
	handler http.Handler,
	resolver *portableRehearsalSessionResolver,
	session gmail.OwnerSession,
	archiveID, archiveSHA256, verificationToken string,
	confirmSavedArchiveAndKey bool,
	response http.ResponseWriter,
) {
	t.Helper()
	resolver.session = session
	body, err := json.Marshal(struct {
		ArchiveSHA256             string `json:"archive_sha256"`
		ConfirmSavedArchiveAndKey bool   `json:"confirm_saved_archive_and_key"`
		VerificationToken         string `json:"verification_token"`
	}{ArchiveSHA256: archiveSHA256, ConfirmSavedArchiveAndKey: confirmSavedArchiveAndKey, VerificationToken: verificationToken})
	if err != nil {
		t.Fatalf("encode synthetic archive confirmation request: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost,
		"http://127.0.0.1:8787/api/v1/storage/portable-archives/"+archiveID+"/confirm-delivery", bytes.NewReader(body))
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(response, request)
}

type portableRehearsalLostReplyWriter struct {
	header http.Header
	status int
}

func (writer *portableRehearsalLostReplyWriter) Header() http.Header {
	if writer.header == nil {
		writer.header = make(http.Header)
	}
	return writer.header
}

func (writer *portableRehearsalLostReplyWriter) WriteHeader(status int) {
	writer.status = status
}

func (*portableRehearsalLostReplyWriter) Write(body []byte) (int, error) {
	return len(body), nil
}

func newPortableRehearsalWorkspace(t *testing.T, root string, opener *Opener, authority *portableRehearsalAuthority, vaultID string) (*RestoreTransactionService, *PortableRecoveryWorkspace) {
	t.Helper()
	service := reopenPortableRehearsalService(t, root, opener, authority, vaultID)
	workspace, err := newPortableRecoveryWorkspace(service, portableRehearsalStatusStore{status: privatepersonal.Status{
		State: "synthetic-only-unqualified", RealDataImportAllowed: false,
	}}, vaultID)
	if err != nil {
		t.Fatalf("create synthetic portable recovery workspace: %v", err)
	}
	return service, workspace
}

type portableRehearsalStatusStore struct {
	privatepersonal.Store
	status privatepersonal.Status
}

func (store portableRehearsalStatusStore) Status(context.Context) (privatepersonal.Status, error) {
	return store.status, nil
}

func reopenPortableRehearsalService(t *testing.T, root string, opener *Opener, authority *portableRehearsalAuthority, vaultID string) *RestoreTransactionService {
	t.Helper()
	journal, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatalf("open synthetic restore journal: %v", err)
	}
	files, err := newFileRestoreExchangeOperations(root, journal, nil)
	if err != nil {
		t.Fatalf("open synthetic immutable exchange: %v", err)
	}
	service, err := newRestoreTransactionService(opener, root, RestoreTransactionDependencies{
		Files: files, Journal: journal, Checkpoints: authority, Approvals: authority,
		Retention: portableRehearsalRetention{}, Now: func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		t.Fatalf("create synthetic service for %s: %v", vaultID, err)
	}
	return service
}

func runPortableRehearsalDeliverySubprocess(
	t *testing.T,
	mode, dataRoot, authorityRoot, ownerFiles, vaultID, ownerID string,
	historyBefore int,
	archiveID, archiveSHA256, staleToken string,
) string {
	t.Helper()
	command := exec.Command(os.Args[0], "-test.run=^TestPortableRecoveryDec4SyntheticDurableRehearsal$", "-test.v")
	environment := make([]string, 0, len(os.Environ())+10)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "BHG_PORTABLE_REHEARSAL_") {
			continue
		}
		environment = append(environment, entry)
	}
	environment = append(environment,
		portableRehearsalProcessModeEnv+"="+mode,
		portableRehearsalDataRootEnv+"="+dataRoot,
		portableRehearsalAuthorityRootEnv+"="+authorityRoot,
		portableRehearsalOwnerFilesEnv+"="+ownerFiles,
		portableRehearsalVaultIDEnv+"="+vaultID,
		portableRehearsalOwnerIDEnv+"="+ownerID,
		portableRehearsalHistoryCountEnv+"="+strconv.Itoa(historyBefore),
		portableRehearsalArchiveIDEnv+"="+archiveID,
		portableRehearsalArchiveSHAEnv+"="+archiveSHA256,
		portableRehearsalStaleTokenEnv+"="+staleToken,
	)
	command.Env = environment
	output, err := command.CombinedOutput()
	proof := ""
	const proofPrefix = "BHG_PORTABLE_REHEARSAL_PROOF="
	for _, line := range strings.Split(string(output), "\n") {
		if position := strings.Index(line, proofPrefix); position >= 0 {
			proof = strings.TrimSpace(line[position+len(proofPrefix):])
			break
		}
	}
	sanitized := strings.TrimSpace(string(output))
	if proof != "" {
		sanitized = strings.ReplaceAll(sanitized, proof, "[ephemeral proof redacted]")
	}
	if staleToken != "" {
		sanitized = strings.ReplaceAll(sanitized, staleToken, "[stale proof redacted]")
	}
	if err != nil {
		t.Fatalf("portable recovery helper PID mode %q failed: %v\n%s", mode, err, sanitized)
		return ""
	}
	if mode == "lost-response" && len(proof) != 64 {
		t.Fatalf("portable recovery lost-response PID did not return its ephemeral proof through the test pipe")
		return ""
	}
	t.Logf("portable recovery helper PID mode %q passed: %s", mode, sanitized)
	return proof
}

func runPortableRehearsalDeliveryProcess(t *testing.T, mode string) {
	t.Helper()
	ctx := context.Background()
	dataRoot := os.Getenv(portableRehearsalDataRootEnv)
	authorityRoot := os.Getenv(portableRehearsalAuthorityRootEnv)
	ownerFiles := os.Getenv(portableRehearsalOwnerFilesEnv)
	vaultID := os.Getenv(portableRehearsalVaultIDEnv)
	ownerID := os.Getenv(portableRehearsalOwnerIDEnv)
	archiveID := os.Getenv(portableRehearsalArchiveIDEnv)
	archiveSHA256 := os.Getenv(portableRehearsalArchiveSHAEnv)
	staleToken := os.Getenv(portableRehearsalStaleTokenEnv)
	historyBefore, err := strconv.Atoi(os.Getenv(portableRehearsalHistoryCountEnv))
	if err != nil || dataRoot == "" || authorityRoot == "" || ownerFiles == "" || vaultID == "" || ownerID == "" ||
		!restoreBackupIDPattern.MatchString(archiveID) || !isRestoreSHA256(archiveSHA256) || historyBefore < 0 {
		t.Fatalf("helper process environment is incomplete: mode=%q history=%d error=%v", mode, historyBefore, err)
	}
	if mode == "verify-recipient" {
		archive, recoveryKey, decoded := readPortableRehearsalOwnerPair(t, ownerFiles, archiveID, archiveSHA256)
		defer wipe(archive)
		defer wipe(recoveryKey)
		defer wipe(decoded.Snapshot)
		defer wipe(decoded.DatabaseKey)
		authority, err := newPortableRehearsalAuthority(authorityRoot)
		if err != nil {
			t.Fatalf("open durable B checkpoint authority in recipient PID: %v", err)
		}
		opener := &Opener{ownerSID: ownerID, protector: portableRehearsalOwnerBoundProtector{}}
		service, _ := newPortableRehearsalWorkspace(t, dataRoot, opener, authority, vaultID)
		recovered, err := service.Recover(ctx)
		if err != nil || recovered.State != restoreJournalCommitted || recovered.ActiveVault.BackupID != decoded.Manifest.ID ||
			recovered.ActiveVault.SHA256 != decoded.Manifest.SnapshotSHA256 {
			t.Fatalf("normal Recover() in fresh recipient PID = %+v error %v; want active B", recovered, err)
		}
		generationDirectory := portableRehearsalActiveGenerationDirectory(t, service)
		generationBeforeReadback, err := snapshotPortableRehearsalGeneration(generationDirectory)
		if err != nil || generationBeforeReadback.Entries != portableRehearsalExpectedGenerationEntries() {
			t.Fatalf("B generation before fresh-PID SQLCipher readback = %+v error %v; want exact three-file generation", generationBeforeReadback, err)
		}
		markers, active, err := readActivePortableRehearsalMarkers(ctx, service, opener, portableRehearsalSourceMarker, portableRehearsalRecipientMarker)
		if err != nil || active.BackupID != decoded.Manifest.ID || active.SHA256 != decoded.Manifest.SnapshotSHA256 ||
			!markers[portableRehearsalSourceMarker] || markers[portableRehearsalRecipientMarker] {
			t.Fatalf("lease-bound read-only active B open in fresh recipient PID = state %+v markers %+v error %v; want B digest/source row and no recipient-only row", active, markers, err)
		}
		generationAfterReadback, inventoryErr := snapshotPortableRehearsalGeneration(generationDirectory)
		if inventoryErr != nil || generationAfterReadback != generationBeforeReadback {
			t.Fatalf("fresh-PID B marker read changed immutable generation: before=%+v after=%+v error=%v", generationBeforeReadback, generationAfterReadback, inventoryErr)
		}
		recoveredAfterReadback, err := service.Recover(ctx)
		if err != nil || recoveredAfterReadback.State != restoreJournalCommitted ||
			recoveredAfterReadback.ActiveVault.BackupID != decoded.Manifest.ID ||
			recoveredAfterReadback.ActiveVault.SHA256 != decoded.Manifest.SnapshotSHA256 {
			t.Fatalf("Recover() after fresh-PID B readback = %+v error %v; want the same exact active B generation", recoveredAfterReadback, err)
		}
		return
	}
	if mode != "lost-response" && mode != "reconcile" {
		t.Fatalf("unsupported portable recovery helper mode %q", mode)
	}
	if len(staleToken) != 64 || staleToken == strings.Repeat("0", 64) {
		t.Fatalf("fresh helper PID requires the prior process's memory-only verification token")
	}
	authority, err := newPortableRehearsalAuthority(authorityRoot)
	if err != nil {
		t.Fatalf("open durable B checkpoint authority in delivery PID: %v", err)
	}
	opener := &Opener{ownerSID: ownerID, protector: portableRehearsalProtector{}}
	service, workspace := newPortableRehearsalWorkspace(t, dataRoot, opener, authority, vaultID)
	recovered, err := service.Recover(ctx)
	if err != nil || recovered.State != restoreJournalCommitted || recovered.ActiveVault.BackupID == "" {
		t.Fatalf("Recover() before B owner delivery in fresh PID = %+v error %v", recovered, err)
	}
	session := gmail.OwnerSession{OwnerID: ownerID, SessionID: "synthetic-process-session"}
	handler, resolver := newPortableRehearsalAPIHandler(t, workspace, ownerID, session)
	defer func() {
		if closeable, ok := handler.(interface{ Close() }); ok {
			closeable.Close()
		}
	}()
	{
		beforeStaleProof, beforeErr := authority.FreshCheckpoint(ctx, vaultID)
		staleResponse := portableRehearsalConfirmRequest(t, handler, resolver, session, archiveID, archiveSHA256, staleToken)
		afterStaleProof, afterErr := authority.FreshCheckpoint(ctx, vaultID)
		if staleResponse.Code != http.StatusConflict || beforeErr != nil || afterErr != nil ||
			!samePortableRehearsalCheckpoint(afterStaleProof, beforeStaleProof) {
			t.Fatalf("fresh PID accepted old memory-only proof before archive/key reselection: response=%d %s checkpoint before=%+v after=%+v errors=%v/%v; want rejection and unchanged checkpoint", staleResponse.Code, staleResponse.Body.String(), beforeStaleProof, afterStaleProof, beforeErr, afterErr)
		}
	}
	archive, recoveryKey, decoded := readPortableRehearsalOwnerPair(t, ownerFiles, archiveID, archiveSHA256)
	defer wipe(archive)
	defer wipe(recoveryKey)
	defer wipe(decoded.Snapshot)
	defer wipe(decoded.DatabaseKey)
	verificationResponse := portableRehearsalVerifyRequest(t, handler, resolver, session, decoded.Manifest.ID, archive, recoveryKey)
	var verification struct {
		VerificationToken string `json:"verification_token"`
	}
	if err := json.Unmarshal(verificationResponse.Body.Bytes(), &verification); verificationResponse.Code != http.StatusOK || err != nil || verification.VerificationToken == "" {
		t.Fatalf("fresh PID reverify saved B pair = %d %s decode error %v", verificationResponse.Code, verificationResponse.Body.String(), err)
	}
	if verification.VerificationToken == staleToken {
		t.Fatalf("fresh PID reverified owner pair with same token (length %d); want a newly generated in-memory proof", len(verification.VerificationToken))
	}
	if mode == "lost-response" {
		t.Logf("BHG_PORTABLE_REHEARSAL_PROOF=%s", verification.VerificationToken)
	}
	confirmation := portableRehearsalConfirmRequest(t, handler, resolver, session, decoded.Manifest.ID, decoded.Metadata.ArchiveSHA256, verification.VerificationToken)
	if confirmation.Code != http.StatusNoContent || confirmation.Body.Len() != 0 {
		t.Fatalf("fresh PID exact owner confirmation = %d %s; want successful 204", confirmation.Code, confirmation.Body.String())
	}
	state, err := authority.readStateForTest(ctx)
	if err != nil || !samePortableRehearsalCheckpoint(state.Current, decoded.Manifest.Checkpoint) || len(state.History) != historyBefore+1 {
		t.Fatalf("fresh PID checkpoint after B confirmation/reconciliation = %+v history %d error %v; want B and one advance", state.Current, len(state.History), err)
	}
	// The caller intentionally receives no response artifact from this helper;
	// exiting the PID discards the successful 204 from the simulated owner.
}

func readPortableRehearsalOwnerPair(
	t *testing.T,
	ownerFiles, archiveID, archiveSHA256 string,
) ([]byte, []byte, decodedPortableArchive) {
	t.Helper()
	archive, err := os.ReadFile(filepath.Join(ownerFiles, "archive-B.bhgpr"))
	if err != nil {
		t.Fatalf("reselect owner-held synthetic B archive in fresh PID: %v", err)
	}
	recoveryKey, err := os.ReadFile(filepath.Join(ownerFiles, "archive-B.key"))
	if err != nil || len(recoveryKey) != sqlcipher.RequiredKeyBytes {
		wipe(archive)
		wipe(recoveryKey)
		t.Fatalf("reselect owner-held synthetic B key in fresh PID: length %d error %v", len(recoveryKey), err)
	}
	decoded, err := decodePortableArchive(archive, recoveryKey)
	if err != nil || decoded.Manifest.ID != archiveID || decoded.Metadata.ArchiveSHA256 != archiveSHA256 {
		wipe(archive)
		wipe(recoveryKey)
		wipe(decoded.Snapshot)
		wipe(decoded.DatabaseKey)
		t.Fatalf("authenticate owner-held B pair in fresh PID: archive ID %s, digest %s, error %v", decoded.Manifest.ID, decoded.Metadata.ArchiveSHA256, err)
	}
	return archive, recoveryKey, decoded
}

func readActivePortableRehearsalMarkers(
	ctx context.Context,
	service *RestoreTransactionService,
	opener *Opener,
	markers ...string,
) (found map[string]bool, active RestoreVaultState, resultErr error) {
	found = make(map[string]bool, len(markers))
	for _, marker := range markers {
		found[marker] = false
	}
	verifiedVault, err := service.acquireVerifiedPortableExportVault(ctx)
	if err != nil {
		return found, RestoreVaultState{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, verifiedVault.close()) }()
	active = verifiedVault.active
	digest, _, err := hashRestoreExchangeFile(verifiedVault.paths.databasePath, maxRestoreExchangeFileBytes)
	if err != nil || digest != active.SHA256 {
		return found, active, errors.Join(ErrRestoreDigestMismatch, err)
	}
	keyEnvelope, err := readKeyEnvelope(verifiedVault.paths.keyPath)
	if err != nil {
		return found, active, err
	}
	defer wipe(keyEnvelope)
	databaseKey, err := opener.protector.UnprotectForOwner(ctx, opener.ownerSID, keyEnvelope)
	if err != nil {
		return found, active, err
	}
	defer wipe(databaseKey)
	connector, err := sqlcipher.OpenReadOnlyConnector(verifiedVault.paths.databasePath, databaseKey)
	if err != nil {
		return found, active, err
	}
	database := sql.OpenDB(connector)
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	_, verifyErr := verifyPrivatePersonalDatabase(ctx, database)
	if verifyErr == nil {
		rows, queryErr := database.QueryContext(ctx, `SELECT payload FROM bhg_private_personal_continuity ORDER BY item_id`)
		if queryErr != nil {
			verifyErr = queryErr
		} else {
			for rows.Next() {
				var payload []byte
				if scanErr := rows.Scan(&payload); scanErr != nil {
					verifyErr = scanErr
					break
				}
				for _, marker := range markers {
					if bytes.Contains(payload, []byte(marker)) {
						found[marker] = true
					}
				}
			}
			verifyErr = errors.Join(verifyErr, rows.Err(), rows.Close())
		}
	}
	return found, active, errors.Join(verifyErr, database.Close(), connector.Close())
}

type portableRehearsalGenerationSnapshot struct {
	Entries           string
	DatabaseSHA256    string
	KeyEnvelopeSHA256 string
}

func snapshotPortableRehearsalGeneration(directory string) (portableRehearsalGenerationSnapshot, error) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return portableRehearsalGenerationSnapshot{}, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return portableRehearsalGenerationSnapshot{}, ErrRestoreExchangeStateInvalid
		}
		names = append(names, entry.Name())
	}
	databaseSHA256, _, databaseErr := hashRestoreExchangeFile(filepath.Join(directory, restoreExchangeDatabaseName), maxRestoreExchangeFileBytes)
	keyEnvelopeSHA256, _, keyErr := hashRestoreExchangeFile(filepath.Join(directory, restoreExchangeKeyName), restoreExchangeKeyEnvelopeLimit)
	return portableRehearsalGenerationSnapshot{
		Entries: strings.Join(names, "\x00"), DatabaseSHA256: databaseSHA256, KeyEnvelopeSHA256: keyEnvelopeSHA256,
	}, errors.Join(databaseErr, keyErr)
}

func portableRehearsalActiveGenerationDirectory(t *testing.T, service *RestoreTransactionService) string {
	t.Helper()
	verified, err := service.acquireVerifiedPortableExportVault(context.Background())
	if err != nil {
		t.Fatalf("resolve active generation under shared lease for inventory probe: %v", err)
	}
	directory := filepath.Dir(verified.paths.databasePath)
	if err := verified.close(); err != nil {
		t.Fatalf("release active generation inventory probe lease: %v", err)
	}
	return directory
}

func portableRehearsalExpectedGenerationEntries() string {
	return strings.Join([]string{restoreExchangeManifestName, restoreExchangeKeyName, restoreExchangeDatabaseName}, "\x00")
}

func portableRehearsalSnapshotMarkers(snapshot privatepersonal.Snapshot, markers ...string) map[string]bool {
	found := make(map[string]bool, len(markers))
	for _, marker := range markers {
		found[marker] = false
	}
	for _, item := range snapshot.Items {
		for _, version := range item.Versions {
			for _, marker := range markers {
				if bytes.Contains([]byte(version.Body), []byte(marker)) {
					found[marker] = true
				}
			}
		}
	}
	return found
}

func portableRehearsalJournalMode(ctx context.Context, connector *sqlcipher.Connector) (string, error) {
	if ctx == nil || connector == nil {
		return "", ErrRestoreAuthorityUnavailable
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(0)
	var mode string
	queryErr := database.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode)
	closeErr := database.Close()
	return strings.ToLower(mode), errors.Join(queryErr, closeErr)
}

func newPortableRehearsalArchiveID(t *testing.T) string {
	t.Helper()
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		t.Fatalf("generate synthetic archive ID: %v", err)
	}
	return hex.EncodeToString(value[:])
}

func inspectPortableRehearsalActive(t *testing.T, service *RestoreTransactionService) (RestoreVaultState, error) {
	t.Helper()
	if service == nil || service.journal == nil || service.files == nil {
		return RestoreVaultState{}, ErrRestoreAuthorityUnavailable
	}
	release, err := service.journal.AcquireExclusive(context.Background())
	if err != nil || release == nil {
		return RestoreVaultState{}, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	active, inspectErr := service.files.InspectActiveVault(context.Background())
	release()
	return active, inspectErr
}

func assertPortableRehearsalKeysAbsent(t *testing.T, root string, keys ...[]byte) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		contents, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for index, key := range keys {
			if len(key) > 0 && bytes.Contains(contents, key) {
				return fmt.Errorf("recovery key %d was persisted in %s", index+1, path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
