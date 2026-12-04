package privatepersonal

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	familySharingSchemaVersion = 1
	maxFamilySharingStateBytes = 4 << 20
	maxFamilySharingRevision   = uint64(1<<63 - 1)
)

// FamilySharingRepository is the synthetic family-compartment consumer of the
// service-owned privatepersonal store. It does not qualify real adult identity,
// Windows isolation, SQLCipher, backup/restore, or installed restart behavior.
type FamilySharingRepository interface {
	Overview(context.Context, string) (agentcontext.FamilySharingOverview, error)
	CreateItem(context.Context, string, string, string, bool) (agentcontext.FamilySharingItem, error)
	RegisterDevice(context.Context, string, string, bool) (agentcontext.FamilySharingDevice, error)
	RevokeDevice(context.Context, string, string, bool) (agentcontext.FamilySharingDevice, error)
	SyncDeviceItem(context.Context, string, string, string, string, int, string, string, bool) (agentcontext.FamilyDeviceSyncResult, error)
	ReadDeviceSyncOperation(context.Context, string, string, string) (agentcontext.FamilyDeviceSyncOperationReceipt, error)
	PrepareDeviceActionApproval(context.Context, string, agentcontext.FamilyDeviceActionApprovalRequest, bool) (agentcontext.FamilyDeviceActionApproval, error)
	ReadDeviceActionApproval(context.Context, string, string) (agentcontext.FamilyDeviceActionApproval, error)
	ReadDeviceActionApprovalByOperation(context.Context, string, string) (agentcontext.FamilyDeviceActionApproval, error)
	ApproveDeviceAction(context.Context, string, string, string, string, bool) (agentcontext.FamilyDeviceActionApproval, error)
	RevokeDeviceActionApproval(context.Context, string, string, string, string, bool) (agentcontext.FamilyDeviceActionApproval, error)
	ExecuteDeviceActionApproval(context.Context, string, string, string, string, bool) (agentcontext.FamilyDeviceSyncResult, error)
	ReadDeviceChanges(context.Context, string, string) (agentcontext.FamilyDeviceSyncBatch, error)
	AcknowledgeDeviceChanges(context.Context, string, string, uint64, uint64, string, bool) (agentcontext.FamilyDeviceSyncAckResult, error)
	ReadDeviceAckReceipt(context.Context, string, string, string, uint64, uint64, string) (agentcontext.FamilyDeviceSyncAckResult, error)
	CreateInvitation(context.Context, string, string, string, int, string, string, int, bool) (agentcontext.FamilySharingInvitation, error)
	AcceptInvitation(context.Context, string, string, bool) (agentcontext.FamilySharingGrant, error)
	DeclineInvitation(context.Context, string, string, bool) (agentcontext.FamilySharingInvitation, error)
	CancelInvitation(context.Context, string, string, bool) (agentcontext.FamilySharingInvitation, error)
	RevokeGrant(context.Context, string, string, bool) (agentcontext.FamilySharingGrant, error)
	SurrenderGrant(context.Context, string, string, bool) (agentcontext.FamilySharingGrant, error)
	AcknowledgeRecipientPanelCopyClear(context.Context, string, string, string, string, string, bool) (agentcontext.FamilySharingCopyDispositionReceipt, bool, error)
	ReadItem(context.Context, string, string, string) (agentcontext.FamilySharingItem, error)
	ReadGrantedItem(context.Context, string, string, string) (agentcontext.FamilySharingItem, error)
}

// FamilySharingSourceLinkedRepository is a synthetic citation-capable extension
// of the existing family repository. Product routing must separately prove the
// source and owner boundary before exposing it to a real user.
type FamilySharingSourceLinkedRepository interface {
	CreateSourceLinkedItem(context.Context, string, string, string, FamilySharingSourceSelection, bool) (agentcontext.FamilySharingItem, error)
}

// FamilySharingSourceSelection names one exact span without supplying bytes.
// The repository gets those bytes from its independent custody reader.
type FamilySharingSourceSelection struct {
	SourceID  string
	SourceRef string
	StartByte int
	EndByte   int
}

// FamilySharingSourceRecord is returned by an independent synthetic source
// reader. Compartment and references are checked again before using its bytes.
type FamilySharingSourceRecord struct {
	CompartmentID string
	SourceID      string
	SourceRef     string
	Bytes         []byte
}

// FamilySharingSourceCustodyReader is an injected exact-byte source boundary.
// No real Gmail or installed source adapter is attached to this port yet.
type FamilySharingSourceCustodyReader interface {
	LoadSyntheticFamilySource(context.Context, string, string, string) (FamilySharingSourceRecord, error)
}

// FamilySharingCopyDispositionV2Repository exposes the versioned recipient
// acknowledgement through the same already-open candidate store. The receipt
// remains synthetic and does not qualify identity or secure erasure.
type FamilySharingCopyDispositionV2Repository interface {
	AcknowledgeRecipientPanelCopyClearV2(context.Context, string, string, string, string, string, int, string, uint64, string, bool) (agentcontext.FamilySharingCopyDispositionReceipt, bool, error)
	ReadRecipientPanelCopyDispositionV2(context.Context, string, string, string) (agentcontext.FamilySharingCopyDispositionReceipt, error)
}

// FamilySharingPrincipalBindingRepository binds the currently authenticated
// synthetic Passport principal before family operations are dispatched. It is
// separate from the invitation/grant methods: the identity binding grants no
// cross-adult item access.
type FamilySharingPrincipalBindingRepository interface {
	BindPassportOwnerToAdult(context.Context, agentcontext.FamilySharingPrincipalIdentity) (agentcontext.FamilySharingPrincipalBinding, error)
}

type familySharingRepository struct {
	store        *store
	now          func() time.Time
	sourceReader FamilySharingSourceCustodyReader
}

var _ FamilySharingRepository = (*familySharingRepository)(nil)
var _ FamilySharingSourceLinkedRepository = (*familySharingRepository)(nil)
var _ FamilySharingPrincipalBindingRepository = (*familySharingRepository)(nil)
var _ FamilySharingHouseholdExitRepository = (*familySharingRepository)(nil)

// NewFamilySharingRepository binds the synthetic family API and its separate
// durable source custody table to the already-open service-owned store. The
// repository never opens a database or accepts a path, key, credential, or
// real family identity.
func NewFamilySharingRepository(candidate Store) (FamilySharingRepository, error) {
	reader, err := NewSyntheticFamilySourceCustody(candidate)
	if err != nil {
		return nil, err
	}
	return newFamilySharingRepositoryWithSourceReader(candidate, time.Now, reader)
}

// NewFamilySharingRepositoryWithSourceReader uses an explicitly supplied
// independent synthetic reader instead of the store's durable source table.
func NewFamilySharingRepositoryWithSourceReader(candidate Store, reader FamilySharingSourceCustodyReader) (FamilySharingRepository, error) {
	if reader == nil {
		return nil, ErrUnavailable
	}
	return newFamilySharingRepositoryWithSourceReader(candidate, time.Now, reader)
}

func newFamilySharingRepository(candidate Store, now func() time.Time) (FamilySharingRepository, error) {
	return newFamilySharingRepositoryWithSourceReader(candidate, now, nil)
}

func newFamilySharingRepositoryWithSourceReader(candidate Store, now func() time.Time, reader FamilySharingSourceCustodyReader) (FamilySharingRepository, error) {
	concrete, ok := candidate.(*store)
	if !ok || concrete == nil || concrete.closed.Load() {
		return nil, ErrUnavailable
	}
	if durable, ok := reader.(*durableSyntheticFamilySourceCustody); ok && (durable == nil || durable.store != concrete) {
		return nil, ErrStoreMismatch
	}
	if now == nil {
		now = time.Now
	}
	return &familySharingRepository{store: concrete, now: now, sourceReader: reader}, nil
}

func (r *familySharingRepository) Overview(ctx context.Context, adultID string) (agentcontext.FamilySharingOverview, error) {
	result, err := familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilySharingOverview, error) {
		return state.Overview(adultID)
	})
	if err == nil {
		result.Retention = agentcontext.FamilySharingRetentionStoreCandidate
		result.Recovery = agentcontext.FamilySharingRecoveryStoreCandidate
	}
	return result, err
}

func (r *familySharingRepository) BindPassportOwnerToAdult(
	ctx context.Context,
	identity agentcontext.FamilySharingPrincipalIdentity,
) (agentcontext.FamilySharingPrincipalBinding, error) {
	return familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilySharingPrincipalBinding, error) {
		return state.BindPassportOwnerToAdult(identity)
	})
}

func (r *familySharingRepository) CreateItem(ctx context.Context, adultID, title, body string, confirmed bool) (agentcontext.FamilySharingItem, error) {
	return familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilySharingItem, error) {
		return state.CreateItem(adultID, title, body, confirmed)
	})
}

func (r *familySharingRepository) CreateSourceLinkedItem(ctx context.Context, adultID, title, body string, source FamilySharingSourceSelection, confirmed bool) (agentcontext.FamilySharingItem, error) {
	if r.sourceReader == nil {
		return agentcontext.FamilySharingItem{}, ErrUnavailable
	}
	return familySharingCallWithTx(r, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (agentcontext.FamilySharingItem, error) {
		overview, err := state.Overview(adultID)
		if err != nil {
			return agentcontext.FamilySharingItem{}, err
		}
		bytes, err := r.loadFamilySource(ctx, tx, overview.CompartmentID, source.SourceID, source.SourceRef)
		if err != nil {
			return agentcontext.FamilySharingItem{}, err
		}
		return state.CreateSourceLinkedItem(adultID, title, body, agentcontext.FamilySharingSyntheticSourceInput{
			SourceID: source.SourceID, SourceRef: source.SourceRef, SourceBytes: bytes,
			StartByte: source.StartByte, EndByte: source.EndByte,
		}, confirmed)
	})
}

func (r *familySharingRepository) loadFamilySource(ctx context.Context, tx *sql.Tx, compartmentID, sourceID, sourceRef string) ([]byte, error) {
	if r.sourceReader == nil {
		return nil, ErrUnavailable
	}
	var record FamilySharingSourceRecord
	var err error
	if durable, ok := r.sourceReader.(*durableSyntheticFamilySourceCustody); ok {
		// The protected store reserves one connection. Read its separate source
		// table in this family transaction to avoid a nested connection wait.
		record, err = durable.loadSyntheticFamilySourceTx(ctx, tx, compartmentID, sourceID, sourceRef)
	} else {
		record, err = r.sourceReader.LoadSyntheticFamilySource(ctx, compartmentID, sourceID, sourceRef)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, ErrCorruptStore) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: synthetic family source is unavailable", ErrUnavailable)
	}
	if record.CompartmentID != compartmentID || record.SourceID != sourceID || record.SourceRef != sourceRef {
		return nil, fmt.Errorf("%w: synthetic family source custody binding is invalid", ErrCorruptStore)
	}
	if len(record.Bytes) == 0 || len(record.Bytes) > agentcontext.FamilySharingMaxSyntheticSourceBytes {
		return nil, fmt.Errorf("%w: synthetic family source byte length is invalid", ErrCorruptStore)
	}
	return append([]byte(nil), record.Bytes...), nil
}

func (r *familySharingRepository) verifyFamilyItemSource(ctx context.Context, tx *sql.Tx, item agentcontext.FamilySharingItem) error {
	if item.SourceID == "" {
		return nil
	}
	bytes, err := r.loadFamilySource(ctx, tx, item.CompartmentID, item.SourceID, item.SourceRef)
	if err != nil {
		return err
	}
	if !agentcontext.FamilySharingCitationMatchesSourceBytes(item.FamilySharingSourceCitation, bytes) {
		return fmt.Errorf("%w: synthetic family source does not match item citation", ErrCorruptStore)
	}
	return nil
}

func (r *familySharingRepository) verifyFamilyApprovalSource(ctx context.Context, tx *sql.Tx, approval agentcontext.FamilyDeviceActionApproval) error {
	if approval.Result == nil {
		return nil
	}
	return r.verifyFamilyItemSource(ctx, tx, approval.Result.Item)
}

func (r *familySharingRepository) RegisterDevice(ctx context.Context, adultID, label string, confirmed bool) (agentcontext.FamilySharingDevice, error) {
	return familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilySharingDevice, error) {
		return state.RegisterDevice(adultID, label, confirmed)
	})
}

func (r *familySharingRepository) RevokeDevice(ctx context.Context, adultID, deviceID string, confirmed bool) (agentcontext.FamilySharingDevice, error) {
	return familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilySharingDevice, error) {
		return state.RevokeDevice(adultID, deviceID, confirmed)
	})
}

func (r *familySharingRepository) SyncDeviceItem(ctx context.Context, adultID, deviceID, operationID, itemID string, baseVersion int, title, body string, confirmed bool) (agentcontext.FamilyDeviceSyncResult, error) {
	return familySharingCallWithTx(r, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (agentcontext.FamilyDeviceSyncResult, error) {
		result, err := state.SyncDeviceItem(adultID, deviceID, operationID, itemID, baseVersion, title, body, confirmed)
		if err != nil {
			return agentcontext.FamilyDeviceSyncResult{}, err
		}
		return result, r.verifyFamilyItemSource(ctx, tx, result.Item)
	})
}

func (r *familySharingRepository) ReadDeviceSyncOperation(ctx context.Context, adultID, deviceID, operationID string) (agentcontext.FamilyDeviceSyncOperationReceipt, error) {
	return familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilyDeviceSyncOperationReceipt, error) {
		return state.ReadDeviceSyncOperation(adultID, deviceID, operationID)
	})
}

func (r *familySharingRepository) PrepareDeviceActionApproval(ctx context.Context, adultID string, request agentcontext.FamilyDeviceActionApprovalRequest, confirmed bool) (agentcontext.FamilyDeviceActionApproval, error) {
	return familySharingCallWithTx(r, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (agentcontext.FamilyDeviceActionApproval, error) {
		approval, err := state.PrepareDeviceActionApproval(adultID, request, confirmed)
		if err != nil {
			return agentcontext.FamilyDeviceActionApproval{}, err
		}
		return approval, r.verifyFamilyApprovalSource(ctx, tx, approval)
	})
}

func (r *familySharingRepository) ReadDeviceActionApproval(ctx context.Context, adultID, approvalID string) (agentcontext.FamilyDeviceActionApproval, error) {
	return familySharingCallWithTx(r, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (agentcontext.FamilyDeviceActionApproval, error) {
		approval, err := state.ReadDeviceActionApproval(adultID, approvalID)
		if err != nil {
			return agentcontext.FamilyDeviceActionApproval{}, err
		}
		return approval, r.verifyFamilyApprovalSource(ctx, tx, approval)
	})
}

func (r *familySharingRepository) ReadDeviceActionApprovalByOperation(ctx context.Context, adultID, operationID string) (agentcontext.FamilyDeviceActionApproval, error) {
	return familySharingCallWithTx(r, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (agentcontext.FamilyDeviceActionApproval, error) {
		approval, err := state.ReadDeviceActionApprovalByOperation(adultID, operationID)
		if err != nil {
			return agentcontext.FamilyDeviceActionApproval{}, err
		}
		return approval, r.verifyFamilyApprovalSource(ctx, tx, approval)
	})
}

func (r *familySharingRepository) ApproveDeviceAction(ctx context.Context, adultID, approvalID, approverDeviceID, actionSHA256 string, confirmed bool) (agentcontext.FamilyDeviceActionApproval, error) {
	return familySharingCallWithTx(r, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (agentcontext.FamilyDeviceActionApproval, error) {
		approval, err := state.ApproveDeviceAction(adultID, approvalID, approverDeviceID, actionSHA256, confirmed)
		if err != nil {
			return agentcontext.FamilyDeviceActionApproval{}, err
		}
		return approval, r.verifyFamilyApprovalSource(ctx, tx, approval)
	})
}

func (r *familySharingRepository) RevokeDeviceActionApproval(ctx context.Context, adultID, approvalID, actorDeviceID, actionSHA256 string, confirmed bool) (agentcontext.FamilyDeviceActionApproval, error) {
	return familySharingCallWithTx(r, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (agentcontext.FamilyDeviceActionApproval, error) {
		approval, err := state.RevokeDeviceActionApproval(adultID, approvalID, actorDeviceID, actionSHA256, confirmed)
		if err != nil {
			return agentcontext.FamilyDeviceActionApproval{}, err
		}
		return approval, r.verifyFamilyApprovalSource(ctx, tx, approval)
	})
}

func (r *familySharingRepository) ExecuteDeviceActionApproval(ctx context.Context, adultID, approvalID, requesterDeviceID, actionSHA256 string, confirmed bool) (agentcontext.FamilyDeviceSyncResult, error) {
	return familySharingCallWithTx(r, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (agentcontext.FamilyDeviceSyncResult, error) {
		result, err := state.ExecuteDeviceActionApproval(adultID, approvalID, requesterDeviceID, actionSHA256, confirmed)
		if err != nil {
			return agentcontext.FamilyDeviceSyncResult{}, err
		}
		return result, r.verifyFamilyItemSource(ctx, tx, result.Item)
	})
}

func (r *familySharingRepository) ReadDeviceChanges(ctx context.Context, adultID, deviceID string) (agentcontext.FamilyDeviceSyncBatch, error) {
	return familySharingCallWithTx(r, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (agentcontext.FamilyDeviceSyncBatch, error) {
		batch, err := state.ReadDeviceChanges(adultID, deviceID)
		if err != nil {
			return agentcontext.FamilyDeviceSyncBatch{}, err
		}
		for _, event := range batch.Events {
			if err := r.verifyFamilyItemSource(ctx, tx, event.Item); err != nil {
				return agentcontext.FamilyDeviceSyncBatch{}, err
			}
		}
		return batch, nil
	})
}

func (r *familySharingRepository) AcknowledgeDeviceChanges(ctx context.Context, adultID, deviceID string, afterCursor, nextCursor uint64, batchSHA256 string, confirmed bool) (agentcontext.FamilyDeviceSyncAckResult, error) {
	return familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilyDeviceSyncAckResult, error) {
		return state.AcknowledgeDeviceChanges(adultID, deviceID, afterCursor, nextCursor, batchSHA256, confirmed)
	})
}

func (r *familySharingRepository) ReadDeviceAckReceipt(ctx context.Context, adultID, deviceID, compartmentID string, afterCursor, nextCursor uint64, batchSHA256 string) (agentcontext.FamilyDeviceSyncAckResult, error) {
	return familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilyDeviceSyncAckResult, error) {
		return state.ReadDeviceAckReceipt(adultID, deviceID, compartmentID, afterCursor, nextCursor, batchSHA256)
	})
}

func (r *familySharingRepository) CreateInvitation(ctx context.Context, adultID, recipientID, itemID string, expectedItemVersion int, expectedItemDigest, purpose string, expiresInSeconds int, confirmed bool) (agentcontext.FamilySharingInvitation, error) {
	return familySharingCallWithTx(r, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (agentcontext.FamilySharingInvitation, error) {
		invitation, err := state.CreateInvitation(adultID, recipientID, itemID, expectedItemVersion, expectedItemDigest, purpose, expiresInSeconds, confirmed)
		if err != nil {
			return agentcontext.FamilySharingInvitation{}, err
		}
		item, err := state.ReadItem(adultID, invitation.CompartmentID, invitation.ItemID)
		if err != nil {
			return agentcontext.FamilySharingInvitation{}, err
		}
		return invitation, r.verifyFamilyItemSource(ctx, tx, item)
	})
}

func (r *familySharingRepository) AcceptInvitation(ctx context.Context, adultID, invitationID string, confirmed bool) (agentcontext.FamilySharingGrant, error) {
	return familySharingCallWithTx(r, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (agentcontext.FamilySharingGrant, error) {
		grant, err := state.AcceptInvitation(adultID, invitationID, confirmed)
		if err != nil {
			return agentcontext.FamilySharingGrant{}, err
		}
		item, err := state.ReadGrantedItem(adultID, grant.ID, grant.ItemID)
		if err != nil {
			return agentcontext.FamilySharingGrant{}, err
		}
		return grant, r.verifyFamilyItemSource(ctx, tx, item)
	})
}

func (r *familySharingRepository) DeclineInvitation(ctx context.Context, adultID, invitationID string, confirmed bool) (agentcontext.FamilySharingInvitation, error) {
	return familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilySharingInvitation, error) {
		return state.DeclineInvitation(adultID, invitationID, confirmed)
	})
}

func (r *familySharingRepository) CancelInvitation(ctx context.Context, adultID, invitationID string, confirmed bool) (agentcontext.FamilySharingInvitation, error) {
	return familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilySharingInvitation, error) {
		return state.CancelInvitation(adultID, invitationID, confirmed)
	})
}

func (r *familySharingRepository) RevokeGrant(ctx context.Context, adultID, grantID string, confirmed bool) (agentcontext.FamilySharingGrant, error) {
	return familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilySharingGrant, error) {
		return state.RevokeGrant(adultID, grantID, confirmed)
	})
}

func (r *familySharingRepository) SurrenderGrant(ctx context.Context, adultID, grantID string, confirmed bool) (agentcontext.FamilySharingGrant, error) {
	return familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilySharingGrant, error) {
		return state.SurrenderGrant(adultID, grantID, confirmed)
	})
}

func (r *familySharingRepository) AcknowledgeRecipientPanelCopyClear(
	ctx context.Context,
	adultID, grantID, compartmentID, itemID, contentSHA256 string,
	confirmed bool,
) (agentcontext.FamilySharingCopyDispositionReceipt, bool, error) {
	type result struct {
		receipt agentcontext.FamilySharingCopyDispositionReceipt
		created bool
	}
	value, err := familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (result, error) {
		receipt, created, callErr := state.AcknowledgeRecipientPanelCopyClear(
			adultID, grantID, compartmentID, itemID, contentSHA256, confirmed,
		)
		return result{receipt: receipt, created: created}, callErr
	})
	return value.receipt, value.created, err
}

func (r *familySharingRepository) AcknowledgeRecipientPanelCopyClearV2(
	ctx context.Context,
	adultID, grantID, sourceCompartmentID, recipientCompartmentID, itemID string,
	itemVersion int,
	contentSHA256 string,
	reviewedRevision uint64,
	operationID string,
	confirmed bool,
) (agentcontext.FamilySharingCopyDispositionReceipt, bool, error) {
	type result struct {
		receipt agentcontext.FamilySharingCopyDispositionReceipt
		created bool
	}
	value, err := familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (result, error) {
		receipt, created, callErr := state.AcknowledgeRecipientPanelCopyClearV2(
			adultID, grantID, sourceCompartmentID, recipientCompartmentID, itemID,
			itemVersion, contentSHA256, reviewedRevision, operationID, confirmed,
		)
		return result{receipt: receipt, created: created}, callErr
	})
	return value.receipt, value.created, err
}

func (r *familySharingRepository) ReadRecipientPanelCopyDispositionV2(
	ctx context.Context,
	adultID, grantID, operationID string,
) (agentcontext.FamilySharingCopyDispositionReceipt, error) {
	return familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilySharingCopyDispositionReceipt, error) {
		return state.ReadRecipientPanelCopyDispositionV2(adultID, grantID, operationID)
	})
}

func (r *familySharingRepository) PreviewHouseholdExit(ctx context.Context, adultID string) (agentcontext.FamilySharingHouseholdExitImpact, error) {
	return familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilySharingHouseholdExitImpact, error) {
		return state.PreviewHouseholdExit(adultID)
	})
}

func (r *familySharingRepository) ExitAdult(ctx context.Context, adultID string, reviewedRevision uint64, confirmed bool) (agentcontext.FamilySharingHouseholdExitReceipt, error) {
	return familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilySharingHouseholdExitReceipt, error) {
		return state.ExitAdult(adultID, reviewedRevision, confirmed)
	})
}

func (r *familySharingRepository) ReadHouseholdExitReceipt(ctx context.Context, adultID string) (agentcontext.FamilySharingHouseholdExitReceipt, error) {
	return familySharingCall(r, ctx, func(state *agentcontext.FamilySharingStore) (agentcontext.FamilySharingHouseholdExitReceipt, error) {
		return state.ReadHouseholdExitReceipt(adultID)
	})
}

func (r *familySharingRepository) ReadItem(ctx context.Context, adultID, compartmentID, itemID string) (agentcontext.FamilySharingItem, error) {
	return familySharingCallWithTx(r, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (agentcontext.FamilySharingItem, error) {
		item, err := state.ReadItem(adultID, compartmentID, itemID)
		if err != nil {
			return agentcontext.FamilySharingItem{}, err
		}
		return item, r.verifyFamilyItemSource(ctx, tx, item)
	})
}

func (r *familySharingRepository) ReadGrantedItem(ctx context.Context, adultID, grantID, itemID string) (agentcontext.FamilySharingItem, error) {
	return familySharingCallWithTx(r, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (agentcontext.FamilySharingItem, error) {
		item, err := state.ReadGrantedItem(adultID, grantID, itemID)
		if err != nil {
			return agentcontext.FamilySharingItem{}, err
		}
		return item, r.verifyFamilyItemSource(ctx, tx, item)
	})
}

func familySharingCall[T any](repository *familySharingRepository, ctx context.Context, operation func(*agentcontext.FamilySharingStore) (T, error)) (T, error) {
	if operation == nil {
		var zero T
		return zero, ErrUnavailable
	}
	return familySharingCallWithTx(repository, ctx, func(state *agentcontext.FamilySharingStore, _ *sql.Tx) (T, error) {
		return operation(state)
	})
}

func familySharingCallWithTx[T any](repository *familySharingRepository, ctx context.Context, operation func(*agentcontext.FamilySharingStore, *sql.Tx) (T, error)) (T, error) {
	var zero T
	if repository == nil || repository.store == nil || operation == nil {
		return zero, ErrUnavailable
	}
	s := repository.store
	if err := s.ensureOpen(ctx); err != nil {
		return zero, err
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return zero, fmt.Errorf("%w: begin family-sharing transaction: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, _, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return zero, err
	}
	createdTable, err := ensureFamilySharingSchema(ctx, tx, storeID)
	if err != nil {
		return zero, err
	}
	state, storedRevision, originalPayload, err := loadFamilySharingState(ctx, tx, storeID, repository.now, createdTable)
	if err != nil {
		return zero, err
	}
	result, err := operation(state, tx)
	if err != nil {
		return zero, err
	}
	snapshot := state.SnapshotState()
	if snapshot.Version != agentcontext.FamilySharingStateVersion || snapshot.Revision > maxFamilySharingRevision {
		return zero, fmt.Errorf("%w: family-sharing revision is invalid", ErrCorruptStore)
	}
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return zero, fmt.Errorf("%w: encode family-sharing state: %v", ErrUnavailable, err)
	}
	if len(payload) > maxFamilySharingStateBytes {
		return zero, agentcontext.ErrFamilySharingLimit
	}
	if !bytes.Equal(payload, originalPayload) {
		update, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_family_sharing
			SET revision = ?, payload = ? WHERE singleton = 1 AND store_id = ? AND revision = ?`,
			snapshot.Revision, payload, storeID, storedRevision)
		if err != nil {
			return zero, fmt.Errorf("%w: persist family-sharing state: %v", ErrUnavailable, err)
		}
		changed, err := update.RowsAffected()
		if err != nil {
			return zero, fmt.Errorf("%w: verify family-sharing revision update: %v", ErrUnavailable, err)
		}
		if changed != 1 {
			return zero, agentcontext.ErrFamilySharingConflict
		}
	}
	if err := tx.Commit(); err != nil {
		return zero, fmt.Errorf("%w: commit family-sharing transaction: %v", ErrUnavailable, err)
	}
	return result, nil
}

func ensureFamilySharingSchema(ctx context.Context, tx *sql.Tx, storeID string) (bool, error) {
	familyExists, familyType, err := familySharingObject(ctx, tx, "bhg_private_personal_family_sharing")
	if err != nil {
		return false, err
	}
	anchorExists, anchorType, err := familySharingObject(ctx, tx, "bhg_private_personal_family_sharing_anchor")
	if err != nil {
		return false, err
	}
	if familyExists != anchorExists || familyExists && (familyType != "table" || anchorType != "table") {
		return false, fmt.Errorf("%w: family-sharing state and its initialization anchor are incomplete", ErrCorruptStore)
	}
	created := !familyExists
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS bhg_private_personal_family_sharing_anchor (
		singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
		schema_version INTEGER NOT NULL,
		store_id TEXT NOT NULL
	)`); err != nil {
		return false, fmt.Errorf("%w: create family-sharing candidate anchor: %v", ErrUnavailable, err)
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS bhg_private_personal_family_sharing (
		singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
		schema_version INTEGER NOT NULL,
		store_id TEXT NOT NULL,
		revision INTEGER NOT NULL CHECK (revision >= 0),
		payload BLOB NOT NULL
	)`); err != nil {
		return false, fmt.Errorf("%w: create family-sharing candidate state table: %v", ErrUnavailable, err)
	}
	if created {
		if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_family_sharing_anchor(singleton, schema_version, store_id) VALUES (1, ?, ?)`, familySharingSchemaVersion, storeID); err != nil {
			return false, fmt.Errorf("%w: initialize family-sharing candidate anchor: %v", ErrUnavailable, err)
		}
	} else {
		var schemaVersion int
		var anchoredStoreID string
		if err := tx.QueryRowContext(ctx, `SELECT schema_version, store_id FROM bhg_private_personal_family_sharing_anchor WHERE singleton = 1`).Scan(&schemaVersion, &anchoredStoreID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return false, fmt.Errorf("%w: family-sharing initialization anchor is missing", ErrCorruptStore)
			}
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			return false, fmt.Errorf("%w: read family-sharing initialization anchor: %v", ErrCorruptStore, err)
		}
		if schemaVersion != familySharingSchemaVersion || anchoredStoreID != storeID {
			return false, fmt.Errorf("%w: family-sharing initialization anchor does not match this store", ErrCorruptStore)
		}
	}
	return created, nil
}

func familySharingObject(ctx context.Context, tx *sql.Tx, name string) (bool, string, error) {
	var objectType string
	err := tx.QueryRowContext(ctx, `SELECT type FROM sqlite_master WHERE name = ?`, name).Scan(&objectType)
	if errors.Is(err, sql.ErrNoRows) {
		return false, "", nil
	}
	if err != nil {
		if ctx.Err() != nil {
			return false, "", ctx.Err()
		}
		return false, "", fmt.Errorf("%w: inspect family-sharing candidate object: %v", ErrUnavailable, err)
	}
	return true, objectType, nil
}

func loadFamilySharingState(ctx context.Context, tx *sql.Tx, storeID string, now func() time.Time, allowInitialize bool) (*agentcontext.FamilySharingStore, int64, []byte, error) {
	var schemaVersion int
	var persistedStoreID string
	var revision int64
	var payload []byte
	err := tx.QueryRowContext(ctx, `SELECT schema_version, store_id, revision, payload FROM bhg_private_personal_family_sharing WHERE singleton = 1`).
		Scan(&schemaVersion, &persistedStoreID, &revision, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		if !allowInitialize {
			return nil, 0, nil, fmt.Errorf("%w: family-sharing state row is missing from an initialized table", ErrCorruptStore)
		}
		empty := agentcontext.NewFamilySharingStoreWithClock(now).SnapshotState()
		encoded, encodeErr := json.Marshal(empty)
		if encodeErr != nil {
			return nil, 0, nil, fmt.Errorf("%w: encode empty family-sharing state: %v", ErrUnavailable, encodeErr)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_family_sharing(singleton, schema_version, store_id, revision, payload) VALUES (1, ?, ?, 0, ?)`, familySharingSchemaVersion, storeID, encoded); err != nil {
			return nil, 0, nil, fmt.Errorf("%w: initialize family-sharing candidate state: %v", ErrUnavailable, err)
		}
		state, err := agentcontext.NewFamilySharingStoreFromSnapshot(empty, now)
		if err != nil {
			return nil, 0, nil, fmt.Errorf("%w: restore empty family-sharing state: %v", ErrCorruptStore, err)
		}
		return state, 0, append([]byte(nil), encoded...), nil
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, 0, nil, ctx.Err()
		}
		return nil, 0, nil, fmt.Errorf("%w: read family-sharing candidate state: %v", ErrCorruptStore, err)
	}
	if schemaVersion != familySharingSchemaVersion || persistedStoreID != storeID || revision < 0 || len(payload) == 0 || len(payload) > maxFamilySharingStateBytes {
		return nil, 0, nil, fmt.Errorf("%w: family-sharing state metadata is invalid", ErrCorruptStore)
	}
	var snapshot agentcontext.FamilySharingStoreSnapshot
	if err := strictjson.Decode(payload, &snapshot); err != nil {
		return nil, 0, nil, fmt.Errorf("%w: decode family-sharing candidate state: %v", ErrCorruptStore, err)
	}
	// Older snapshots lack fields added to nested records. Preserve those
	// upgrades while refusing case variants that encoding/json would fold onto
	// the same authority field during restore.
	var document any
	if err := json.Unmarshal(payload, &document); err != nil {
		return nil, 0, nil, fmt.Errorf("%w: inspect family-sharing candidate state: %v", ErrCorruptStore, err)
	}
	if hasCaseVariantFamilyJSONKeys(document) {
		return nil, 0, nil, fmt.Errorf("%w: family-sharing candidate state has ambiguous keys", ErrCorruptStore)
	}
	if snapshot.Revision != uint64(revision) {
		return nil, 0, nil, fmt.Errorf("%w: family-sharing payload revision does not match its row", ErrCorruptStore)
	}
	state, err := agentcontext.NewFamilySharingStoreFromSnapshot(snapshot, now)
	if err != nil {
		return nil, 0, nil, fmt.Errorf("%w: family-sharing payload failed validation", ErrCorruptStore)
	}
	return state, revision, append([]byte(nil), payload...), nil
}

func hasCaseVariantFamilyJSONKeys(value any) bool {
	switch value := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(value))
		for key, child := range value {
			for _, previous := range keys {
				if strings.EqualFold(previous, key) {
					return true
				}
			}
			keys = append(keys, key)
			if hasCaseVariantFamilyJSONKeys(child) {
				return true
			}
		}
	case []any:
		for _, child := range value {
			if hasCaseVariantFamilyJSONKeys(child) {
				return true
			}
		}
	}
	return false
}
