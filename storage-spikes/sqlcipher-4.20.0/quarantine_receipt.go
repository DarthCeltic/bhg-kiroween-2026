package sqlcipher

import (
	"errors"
	"sync"
)

var ErrDuplicateQuarantineSnapshot = errors.New("synthetic SQLCipher snapshot was already quarantined by this consumer")

// QuarantineReceiptView contains scalar, non-sensitive evidence about one
// verified synthetic SQLCipher snapshot. It is an in-memory candidate receipt,
// not a durable product receipt or an authenticated statement about origin.
type QuarantineReceiptView struct {
	State                   string
	SourceSnapshotSHA256    string
	QuarantineSHA256        string
	KeyCheckPassed          bool
	CipherIntegrityPassed   bool
	ReadOnly                bool
	SchemaVersion           int64
	StoreID                 string
	Revision                int64
	GmailSourceCount        int64
	ContinuityItemCount     int64
	DeletionCheckpointState string
	RecoveryComplete        bool
	ActivationAllowed       bool
}

// QuarantineReceipt is immutable to consumers: its metadata fields are
// private, and View returns a scalar copy. It intentionally has no activation
// or live-store replacement method.
type QuarantineReceipt struct {
	view QuarantineReceiptView
}

// View returns a copy of the receipt metadata. Changing the returned value
// cannot change the receipt held by the consumer.
func (receipt QuarantineReceipt) View() QuarantineReceiptView {
	return receipt.view
}

// SyntheticQuarantineConsumer composes the existing SQLCipher quarantine and
// checkpoint assessment. Its duplicate set is process-local and synthetic;
// it is not a managed-backup inventory or a persistent freshness authority.
type SyntheticQuarantineConsumer struct {
	mu             sync.Mutex
	acceptedSHA256 map[string]struct{}
}

// NewSyntheticQuarantineConsumer creates an in-memory synthetic candidate
// consumer. Each instance rejects the same verified snapshot digest at most
// once during its lifetime.
func NewSyntheticQuarantineConsumer() *SyntheticQuarantineConsumer {
	return &SyntheticQuarantineConsumer{acceptedSHA256: make(map[string]struct{})}
}

// Consume verifies one SQLCipher snapshot beneath the supplied synthetic root,
// then returns an immutable, permanently non-activatable receipt. It reuses
// QuarantineSnapshot for path, copy, digest, key, integrity, and schema checks,
// and AssessSyntheticDeletionCheckpoint for fail-closed checkpoint assessment.
func (consumer *SyntheticQuarantineConsumer) Consume(root, sourcePath, quarantinePath string, key []byte) (QuarantineReceipt, error) {
	if consumer == nil {
		return QuarantineReceipt{}, errors.New("synthetic quarantine consumer is required")
	}
	consumer.mu.Lock()
	defer consumer.mu.Unlock()

	report, err := QuarantineSnapshot(root, sourcePath, quarantinePath, key)
	if err != nil {
		return QuarantineReceipt{}, err
	}
	report = AssessSyntheticDeletionCheckpoint(report, nil)
	if report.State != "verified-quarantined" || report.SourceSnapshotSHA256 == "" ||
		report.SourceSnapshotSHA256 != report.QuarantineSHA256 || !report.CipherIntegrityPassed ||
		!report.ReadOnly || report.DeletionCheckpointState != "unavailable" ||
		report.RecoveryComplete || report.ActivationAllowed {
		return QuarantineReceipt{}, errors.New("SQLCipher snapshot did not remain verified and non-activatable in quarantine")
	}
	if consumer.acceptedSHA256 == nil {
		consumer.acceptedSHA256 = make(map[string]struct{})
	}
	if _, duplicate := consumer.acceptedSHA256[report.SourceSnapshotSHA256]; duplicate {
		return QuarantineReceipt{}, ErrDuplicateQuarantineSnapshot
	}
	consumer.acceptedSHA256[report.SourceSnapshotSHA256] = struct{}{}

	return QuarantineReceipt{view: QuarantineReceiptView{
		State:                   report.State,
		SourceSnapshotSHA256:    report.SourceSnapshotSHA256,
		QuarantineSHA256:        report.QuarantineSHA256,
		KeyCheckPassed:          report.CipherIntegrityPassed,
		CipherIntegrityPassed:   report.CipherIntegrityPassed,
		ReadOnly:                report.ReadOnly,
		SchemaVersion:           report.SchemaVersion,
		StoreID:                 report.StoreID,
		Revision:                report.Revision,
		GmailSourceCount:        report.GmailSourceCount,
		ContinuityItemCount:     report.ContinuityItemCount,
		DeletionCheckpointState: report.DeletionCheckpointState,
		RecoveryComplete:        report.RecoveryComplete,
		ActivationAllowed:       report.ActivationAllowed,
	}}, nil
}
