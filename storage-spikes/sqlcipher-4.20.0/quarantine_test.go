package sqlcipher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestQuarantineSnapshotCopiesVerifiedReadOnlySyntheticBackup(t *testing.T) {
	root, backupPath, quarantinePath, key, expectedStoreID, expectedRevision := makeQuarantineFixture(t)

	report, err := QuarantineSnapshot(root, backupPath, quarantinePath, key)
	if err != nil {
		t.Fatalf("QuarantineSnapshot(valid synthetic backup) error = %v, want nil", err)
	}
	wantSourceHash, err := hashCandidateFile(backupPath)
	if err != nil {
		t.Fatalf("hash synthetic backup: %v", err)
	}
	if report.State != "verified-quarantined" || report.SourceSnapshotSHA256 != wantSourceHash ||
		report.QuarantineSHA256 != wantSourceHash || report.SchemaVersion != 1 ||
		report.StoreID != expectedStoreID || report.Revision != int64(expectedRevision) ||
		report.GmailSourceCount != 1 || report.ContinuityItemCount != 1 ||
		!report.CipherIntegrityPassed || !report.ReadOnly || report.RecoveryComplete ||
		report.DeletionCheckpointState != "unavailable" || report.ActivationAllowed || len(report.ActivationBlockers) == 0 {
		t.Fatalf("QuarantineSnapshot(valid synthetic backup) report = %+v, want hash-matched read-only quarantine with activation blocked", report)
	}
	matchingCheckpoint := SyntheticDeletionCheckpointObservation{StoreID: report.StoreID, Revision: report.Revision}
	assessed := AssessSyntheticDeletionCheckpoint(report, &matchingCheckpoint)
	if assessed.DeletionCheckpointState != "matching-unqualified" || assessed.RecoveryComplete || assessed.ActivationAllowed {
		t.Fatalf("AssessSyntheticDeletionCheckpoint(valid candidate, matching observation) = %+v, want matching-unqualified and incomplete with activation blocked", assessed)
	}

	beforeWriteAttempt, err := hashCandidateFile(quarantinePath)
	if err != nil {
		t.Fatalf("hash quarantined database before write attempt: %v", err)
	}
	readOnly, err := OpenReadOnly(quarantinePath, key)
	if err != nil {
		t.Fatalf("OpenReadOnly(verified quarantine) error = %v, want nil", err)
	}
	if err := readOnly.Exec("INSERT INTO bhg_private_personal_continuity(item_id, kind, payload, updated_revision) VALUES ('synthetic-denied', 'note', X'00', 99)"); err == nil {
		t.Fatal("OpenReadOnly.Exec(insert) error = nil, want read-only denial")
	}
	if err := readOnly.Close(); err != nil {
		t.Fatalf("close read-only quarantine after denied write: %v", err)
	}
	afterWriteAttempt, err := hashCandidateFile(quarantinePath)
	if err != nil || afterWriteAttempt != beforeWriteAttempt {
		t.Fatalf("quarantine hash after denied write = %q, error %v; want unchanged hash %q", afterWriteAttempt, err, beforeWriteAttempt)
	}
}

func TestQuarantineSnapshotWrongKeyAndTamperingRemainUnverified(t *testing.T) {
	root, backupPath, quarantinePath, key, _, _ := makeQuarantineFixture(t)

	wrongKey := append([]byte(nil), key...)
	wrongKey[0] ^= 0xff
	defer wipe(wrongKey)
	wrongReport, wrongErr := QuarantineSnapshot(root, backupPath, quarantinePath, wrongKey)
	if wrongErr == nil || wrongReport.State != "quarantined-unverified" || wrongReport.CipherIntegrityPassed ||
		wrongReport.RecoveryComplete || wrongReport.DeletionCheckpointState != "unavailable" || wrongReport.ActivationAllowed {
		t.Fatalf("QuarantineSnapshot(wrong key) = report %+v, error %v; want unverified and activation disabled", wrongReport, wrongErr)
	}
	wrongKeyAssessment := AssessSyntheticDeletionCheckpoint(wrongReport, &SyntheticDeletionCheckpointObservation{StoreID: wrongReport.StoreID, Revision: wrongReport.Revision})
	if wrongKeyAssessment.DeletionCheckpointState != "candidate-unverified" || wrongKeyAssessment.RecoveryComplete || wrongKeyAssessment.ActivationAllowed {
		t.Fatalf("AssessSyntheticDeletionCheckpoint(wrong-key candidate) = %+v, want candidate-unverified and activation disabled", wrongKeyAssessment)
	}

	tamperedPath := filepath.Join(root, "tampered-backup.db")
	if err := copyCandidateFileForTest(backupPath, tamperedPath); err != nil {
		t.Fatalf("copy encrypted backup for tamper fixture: %v", err)
	}
	file, err := os.OpenFile(tamperedPath, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("open tamper fixture: %v", err)
	}
	var changed [1]byte
	if _, err := file.ReadAt(changed[:], 100); err != nil {
		_ = file.Close()
		t.Fatalf("read ciphertext tamper byte: %v", err)
	}
	changed[0] ^= 0x01
	if _, err := file.WriteAt(changed[:], 100); err != nil {
		_ = file.Close()
		t.Fatalf("write ciphertext tamper byte: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close tampered backup: %v", err)
	}
	tamperedReport, tamperedErr := QuarantineSnapshot(root, tamperedPath, filepath.Join(root, "quarantine", "tampered.db"), key)
	if tamperedErr == nil || tamperedReport.State != "quarantined-unverified" || tamperedReport.CipherIntegrityPassed ||
		tamperedReport.RecoveryComplete || tamperedReport.DeletionCheckpointState != "unavailable" || tamperedReport.ActivationAllowed {
		t.Fatalf("QuarantineSnapshot(tampered backup) = report %+v, error %v; want unverified and activation disabled", tamperedReport, tamperedErr)
	}
	tamperedAssessment := AssessSyntheticDeletionCheckpoint(tamperedReport, &SyntheticDeletionCheckpointObservation{StoreID: tamperedReport.StoreID, Revision: tamperedReport.Revision})
	if tamperedAssessment.DeletionCheckpointState != "candidate-unverified" || tamperedAssessment.RecoveryComplete || tamperedAssessment.ActivationAllowed {
		t.Fatalf("AssessSyntheticDeletionCheckpoint(tampered candidate) = %+v, want candidate-unverified and activation disabled", tamperedAssessment)
	}
}

func TestQuarantineSnapshotUnavailableSourceRemainsIncomplete(t *testing.T) {
	root, _, quarantinePath, key, _, _ := makeQuarantineFixture(t)
	missingSource := filepath.Join(root, "missing-synthetic-backup.db")

	report, err := QuarantineSnapshot(root, missingSource, quarantinePath, key)
	if err == nil || report.State != "quarantined-unverified" || report.RecoveryComplete ||
		report.DeletionCheckpointState != "unavailable" || report.ActivationAllowed {
		t.Fatalf("QuarantineSnapshot(missing synthetic backup) = report %+v, error %v; want unverified, incomplete, and activation disabled", report, err)
	}
	assessed := AssessSyntheticDeletionCheckpoint(report, nil)
	if assessed.DeletionCheckpointState != "candidate-unverified" || assessed.RecoveryComplete || assessed.ActivationAllowed {
		t.Fatalf("AssessSyntheticDeletionCheckpoint(missing candidate) = %+v, want candidate-unverified and activation disabled", assessed)
	}
}

func TestAssessSyntheticDeletionCheckpointRejectsRollbackAndIncompleteFreshness(t *testing.T) {
	root, backupPath, quarantinePath, key, _, _ := makeQuarantineFixture(t)
	report, err := QuarantineSnapshot(root, backupPath, quarantinePath, key)
	if err != nil {
		t.Fatalf("QuarantineSnapshot(valid synthetic backup) error = %v, want nil", err)
	}
	tests := []struct {
		name        string
		observation SyntheticDeletionCheckpointObservation
		wantState   string
	}{
		{
			name: "candidate revision predates checkpoint",
			observation: SyntheticDeletionCheckpointObservation{
				StoreID: report.StoreID, Revision: report.Revision + 1,
			},
			wantState: "candidate-behind-checkpoint",
		},
		{
			name: "checkpoint revision is stale",
			observation: SyntheticDeletionCheckpointObservation{
				StoreID: report.StoreID, Revision: report.Revision - 1,
			},
			wantState: "checkpoint-behind-candidate",
		},
		{
			name: "checkpoint belongs to another store",
			observation: SyntheticDeletionCheckpointObservation{
				StoreID: "pp-00000000000000000000000000000000", Revision: report.Revision,
			},
			wantState: "store-mismatch",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := AssessSyntheticDeletionCheckpoint(report, &tt.observation)
			if got.DeletionCheckpointState != tt.wantState || got.RecoveryComplete || got.ActivationAllowed {
				t.Errorf("AssessSyntheticDeletionCheckpoint(valid candidate, %+v) = %+v, want state %q with recovery incomplete and activation disabled", tt.observation, got, tt.wantState)
			}
		})
	}
}

func TestResolveQuarantinePathsRejectsOutsideAndExistingDestinations(t *testing.T) {
	root := t.TempDir()
	insideSource := filepath.Join(root, "source.db")
	if err := os.WriteFile(insideSource, []byte("synthetic encrypted snapshot bytes"), 0o600); err != nil {
		t.Fatalf("create source path fixture: %v", err)
	}
	insideDir := filepath.Join(root, "quarantine")
	if err := os.Mkdir(insideDir, 0o700); err != nil {
		t.Fatalf("create quarantine directory: %v", err)
	}
	outsideRoot := t.TempDir()
	outsideSource := filepath.Join(outsideRoot, "outside.db")
	if err := os.WriteFile(outsideSource, []byte("synthetic fixture"), 0o600); err != nil {
		t.Fatalf("create outside source fixture: %v", err)
	}
	outsideDestination := filepath.Join(outsideRoot, "quarantine.db")
	existingDestination := filepath.Join(insideDir, "existing.db")
	if err := os.WriteFile(existingDestination, []byte("pre-existing synthetic destination"), 0o600); err != nil {
		t.Fatalf("create existing destination fixture: %v", err)
	}
	tests := []struct {
		name        string
		source      string
		destination string
	}{
		{name: "source outside root", source: outsideSource, destination: filepath.Join(insideDir, "source-outside.db")},
		{name: "destination outside root", source: insideSource, destination: outsideDestination},
		{name: "destination equals source", source: insideSource, destination: insideSource},
		{name: "destination exists", source: insideSource, destination: existingDestination},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, _, err := resolveQuarantinePaths(root, tt.source, tt.destination); err == nil {
				t.Errorf("resolveQuarantinePaths(%q, %q) error = nil, want boundary rejection", tt.source, tt.destination)
			}
		})
	}
}

func makeQuarantineFixture(t *testing.T) (root, backupPath, quarantinePath string, key []byte, storeID string, revision uint64) {
	t.Helper()
	root = t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "quarantine"), 0o700); err != nil {
		t.Fatalf("create quarantine fixture directory: %v", err)
	}
	key = randomTestKey(t)
	activePath := filepath.Join(root, "active.db")
	store, connector := openPrivatePersonalSyntheticStore(t, context.Background(), activePath, key)
	status, err := store.Status(context.Background())
	if err != nil || status.RealDataImportAllowed {
		t.Fatalf("Status(synthetic quarantine fixture) = %+v, error %v; want real-data import disabled", status, err)
	}

	fingerprint := strings.Repeat("a", 64)
	account := gmail.StoredAccount{
		Email: "synthetic-owner@example.test", Fingerprint: fingerprint,
		History:    gmail.HistoryState{StartHistoryID: "synthetic-history-1"},
		Permission: gmail.PermissionConnected, ConnectedAt: time.Now().UTC().Truncate(time.Second),
	}
	if err := store.SaveConnectedAccount(context.Background(), integrationSyntheticOwner, account); err != nil {
		t.Fatalf("SaveConnectedAccount(synthetic quarantine fixture): %v", err)
	}
	raw := []byte(`{"fixture":"synthetic quarantine source"}`)
	digest := sha256.Sum256(raw)
	source := gmail.SourceRecord{
		ProviderID: gmail.ProviderID, AccountFingerprint: fingerprint,
		ProviderThreadID:   "thread-quarantine-synthetic",
		ProviderMessageIDs: []string{"message-quarantine-synthetic"},
		RetrievedAt:        time.Now().UTC().Truncate(time.Second), SHA256: hex.EncodeToString(digest[:]),
		RawResponse: raw,
		DisplayMessages: []gmail.MessageView{{
			From: "synthetic@example.test", Subject: "Synthetic quarantine test",
			Date: time.Now().UTC().Truncate(time.Second), BodyText: "synthetic source body",
		}},
	}
	if _, duplicate, err := store.SaveCapturedSource(context.Background(), integrationSyntheticOwner, source); err != nil || duplicate {
		t.Fatalf("SaveCapturedSource(synthetic fixture) duplicate=%t error=%v; want a new source", duplicate, err)
	}
	if _, revision, err := store.Create(context.Background(), 0, agentcontext.ContinuityInput{
		Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{Title: "Synthetic quarantine item", Body: "Synthetic retained context"},
	}); err != nil || revision != 1 {
		t.Fatalf("Create(synthetic quarantine item) revision=%d error=%v; want revision 1", revision, err)
	}
	snapshot, err := store.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot(synthetic quarantine fixture): %v", err)
	}
	storeID, revision = snapshot.StoreID, snapshot.Revision
	if err := store.Close(); err != nil {
		t.Fatalf("close synthetic private store before snapshot: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close synthetic connector before snapshot: %v", err)
	}

	backupPath = filepath.Join(root, "backup.db")
	active, err := Open(activePath, key)
	if err != nil {
		t.Fatalf("open synthetic active store for online backup: %v", err)
	}
	if err := active.BackupTo(backupPath, key); err != nil {
		_ = active.Close()
		t.Fatalf("create synthetic SQLCipher online backup: %v", err)
	}
	if err := active.Close(); err != nil {
		t.Fatalf("close synthetic active database: %v", err)
	}
	quarantinePath = filepath.Join(root, "quarantine", "candidate.db")
	t.Cleanup(func() { wipe(key) })
	return root, backupPath, quarantinePath, key, storeID, revision
}

func copyCandidateFileForTest(source, destination string) error {
	input, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	defer wipe(input)
	if len(input) <= 100 {
		return errors.New("encrypted test backup is too short for ciphertext mutation")
	}
	return os.WriteFile(destination, input, 0o600)
}
