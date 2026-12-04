//go:build windows && cgo && bhg_sqlcipher

package sqlcipher

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

func TestPrivatePersonalContinuityCitationRevisionAndForgetSurviveSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-private-personal.db")
	key := bytes.Repeat([]byte{0x5a}, RequiredKeyBytes)
	defer wipeKey(key)

	store, connector := openSyntheticPrivatePersonalSQLCipher(t, ctx, databasePath, key, false)
	status, err := store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed ||
		!strings.HasPrefix(status.EngineVersion, privatepersonal.RequiredSQLCipherVersion) {
		t.Fatalf("Status() = %+v, error %v; want SQLCipher %s, synthetic-only, unqualified, and real-data import disabled", status, err, privatepersonal.RequiredSQLCipherVersion)
	}
	initial, err := store.Snapshot(ctx)
	if err != nil || initial.Revision != 0 || len(initial.Items) != 0 {
		t.Fatalf("Snapshot(initial) = %+v, error %v; want empty synthetic store at revision 0", initial, err)
	}

	source := []byte("Synthetic source fixture for a source-linked Passport item.")
	message := []byte("Prefix: the exact synthetic passage is retained. Suffix.")
	quote := []byte("the exact synthetic passage is retained")
	start := bytes.Index(message, quote)
	if start < 0 {
		t.Fatal("synthetic quote is absent from its source message")
	}
	sourceDigest := sha256.Sum256(source)
	messageDigest := sha256.Sum256(message)
	quoteDigest := sha256.Sum256(quote)
	provenance := &agentcontext.ContinuityProvenance{
		SourceID: "synth-sqlcipher-source-001", SourceKind: "synthetic",
		SourceRef: "synth-sqlcipher-source-ref-001", MessageRef: "synth-sqlcipher-message-ref-001",
		SourceSHA256: hex.EncodeToString(sourceDigest[:]), MessageSHA256: hex.EncodeToString(messageDigest[:]),
		StartByte: start, EndByte: start + len(quote), QuoteSHA256: hex.EncodeToString(quoteDigest[:]),
		CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
	}
	item, revision, err := store.CreateBound(ctx, initial.StoreID, initial.Revision, agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title:      "Synthetic protected note",
			Body:       "Synthetic text for the SQLCipher reopen test.",
			Topic:      "qualification-fixture",
			Provenance: provenance,
		},
	})
	if err != nil || revision != 1 {
		t.Fatalf("CreateBound(synthetic note) = revision %d, error %v; want revision 1", revision, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("store.Close(before restart) error = %v, want nil", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(before restart) error = %v, want nil", err)
	}

	// Recreate the synthetic key material in a new byte slice and open a fresh
	// connector/database handle after closing the first store and connector.
	restartKey := bytes.Repeat([]byte{0x5a}, RequiredKeyBytes)
	reopened, reopenedConnector := openSyntheticPrivatePersonalSQLCipher(t, ctx, databasePath, restartKey, true)
	wipeKey(restartKey)
	reopenedStatus, err := reopened.Status(ctx)
	if err != nil || reopenedStatus.State != "synthetic-only-unqualified" || reopenedStatus.RealDataImportAllowed ||
		!strings.HasPrefix(reopenedStatus.EngineVersion, privatepersonal.RequiredSQLCipherVersion) {
		t.Fatalf("Status(after restart) = %+v, error %v; want SQLCipher %s and real-data import disabled", reopenedStatus, err, privatepersonal.RequiredSQLCipherVersion)
	}
	recovered, err := reopened.Snapshot(ctx)
	if err != nil || recovered.StoreID != initial.StoreID || recovered.Revision != 1 || len(recovered.Items) != 1 ||
		recovered.Items[0].ID != item.ID || len(recovered.Items[0].Versions) != 1 ||
		recovered.Items[0].Versions[0].Number != 1 ||
		recovered.Items[0].Versions[0].Body != "Synthetic text for the SQLCipher reopen test." {
		t.Fatalf("Snapshot(after restart) = %+v, error %v; want exact nonempty synthetic note recovery", recovered, err)
	}
	if recoveredProvenance := recovered.Items[0].Versions[0].Provenance; recoveredProvenance == nil || *recoveredProvenance != *provenance {
		t.Fatalf("provenance(after restart) = %+v, want exact synthetic source/message digests, byte range, quote digest and review state", recoveredProvenance)
	}

	stale, staleRevision, err := reopened.Revise(ctx, recovered.StoreID, recovered.Revision-1, item.ID,
		agentcontext.ContinuityVersionInput{Title: "Stale edit", Body: "Must not replace persisted wording."})
	if !errors.Is(err, agentcontext.ErrContinuityStale) || staleRevision != recovered.Revision || len(stale.Versions) != 0 {
		t.Fatalf("Revise(stale SQLCipher snapshot) = %+v revision %d error %v; want stale denial and no item", stale, staleRevision, err)
	}
	corrected, correctedRevision, err := reopened.Revise(ctx, recovered.StoreID, recovered.Revision, item.ID,
		agentcontext.ContinuityVersionInput{Title: "Synthetic corrected note", Body: "Corrected synthetic wording after restart."})
	if err != nil || correctedRevision != 2 || len(corrected.Versions) != 2 {
		t.Fatalf("Revise(after restart) = %+v revision %d error %v; want append-only version 2", corrected, correctedRevision, err)
	}
	correctedProvenance := *provenance
	correctedProvenance.ReviewState = "owner_corrected"
	firstVersion, secondVersion := corrected.Versions[0], corrected.Versions[1]
	if firstVersion.Number != 1 || firstVersion.Title != "Synthetic protected note" || firstVersion.Body != "Synthetic text for the SQLCipher reopen test." ||
		firstVersion.Provenance == nil || *firstVersion.Provenance != *provenance ||
		secondVersion.Number != 2 || secondVersion.Title != "Synthetic corrected note" ||
		secondVersion.Body != "Corrected synthetic wording after restart." || secondVersion.Provenance == nil ||
		*secondVersion.Provenance != correctedProvenance {
		t.Fatalf("revision history after correction = %+v; want immutable original and source-linked corrected version", corrected.Versions)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("store.Close(after correction) error = %v, want nil", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("connector.Close(after correction) error = %v, want nil", err)
	}

	correctedKey := bytes.Repeat([]byte{0x5a}, RequiredKeyBytes)
	defer wipeKey(correctedKey)
	correctedStore, correctedConnector := openSyntheticPrivatePersonalSQLCipher(t, ctx, databasePath, correctedKey, true)
	correctedSnapshot, err := correctedStore.Snapshot(ctx)
	if err != nil || correctedSnapshot.StoreID != initial.StoreID || correctedSnapshot.Revision != 2 ||
		len(correctedSnapshot.Items) != 1 || correctedSnapshot.Items[0].ID != item.ID || len(correctedSnapshot.Items[0].Versions) != 2 ||
		correctedSnapshot.Items[0].Versions[0].Body != "Synthetic text for the SQLCipher reopen test." ||
		correctedSnapshot.Items[0].Versions[1].Body != "Corrected synthetic wording after restart." ||
		correctedSnapshot.Items[0].Versions[1].Provenance == nil || *correctedSnapshot.Items[0].Versions[1].Provenance != correctedProvenance {
		t.Fatalf("Snapshot(after correction restart) = %+v, error %v; want both versions and exact corrected provenance", correctedSnapshot, err)
	}
	forgotten, err := correctedStore.Forget(ctx, correctedSnapshot.StoreID, correctedSnapshot.Revision, item.ID, 2)
	if err != nil || !forgotten.Removed || !forgotten.AbsentFromStore || forgotten.Revision != 3 || forgotten.RemainingItems != 0 ||
		forgotten.Retention != "persistent_database_candidate_unqualified" || forgotten.Recovery != "restart_readback_unqualified" ||
		forgotten.Vault != agentcontext.ContinuityVaultUnqualified || forgotten.Erasure != agentcontext.ContinuityForgetErasure {
		t.Fatalf("Forget(after correction) = %+v, error %v; want logical removal, revision 3 and unqualified erasure/recovery markers", forgotten, err)
	}
	postForget, err := correctedStore.Snapshot(ctx)
	if err != nil || postForget.StoreID != initial.StoreID || postForget.Revision != 3 || len(postForget.Items) != 0 {
		t.Fatalf("Snapshot(after forget) = %+v, error %v; want empty store at revision 3", postForget, err)
	}
	if err := correctedStore.Close(); err != nil {
		t.Fatalf("store.Close(after forget) error = %v, want nil", err)
	}
	if err := correctedConnector.Close(); err != nil {
		t.Fatalf("connector.Close(after forget) error = %v, want nil", err)
	}

	forgottenKey := bytes.Repeat([]byte{0x5a}, RequiredKeyBytes)
	defer wipeKey(forgottenKey)
	afterForget, afterForgetConnector := openSyntheticPrivatePersonalSQLCipher(t, ctx, databasePath, forgottenKey, true)
	forgottenSnapshot, err := afterForget.Snapshot(ctx)
	if err != nil || forgottenSnapshot.StoreID != initial.StoreID || forgottenSnapshot.Revision != 3 || len(forgottenSnapshot.Items) != 0 {
		t.Fatalf("Snapshot(after forget restart) = %+v, error %v; want forgotten source-linked item absent after reopen", forgottenSnapshot, err)
	}
	if err := afterForget.Close(); err != nil {
		t.Fatalf("store.Close(after forget reopen) error = %v, want nil", err)
	}
	if err := afterForgetConnector.Close(); err != nil {
		t.Fatalf("connector.Close(after forget reopen) error = %v, want nil", err)
	}

	wrongKey := append([]byte(nil), forgottenKey...)
	wrongKey[0] ^= 0xff
	defer wipeKey(wrongKey)
	wrongConnector, err := OpenExistingConnector(databasePath, wrongKey)
	if err != nil {
		t.Fatalf("OpenExistingConnector(wrong key) error = %v, want nil before the first encrypted page read", err)
	}
	wrongDatabase := sql.OpenDB(wrongConnector)
	wrongDatabase.SetMaxOpenConns(1)
	t.Cleanup(func() {
		_ = wrongDatabase.Close()
		_ = wrongConnector.Close()
	})
	_, err = privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: wrongDatabase, SyntheticOnly: true})
	if !errors.Is(err, privatepersonal.ErrLocked) {
		t.Fatalf("privatepersonal.Open(wrong key) error = %v, want ErrLocked", err)
	}
	if closeErr := wrongDatabase.Close(); closeErr != nil {
		t.Errorf("wrong-key database close error = %v, want nil", closeErr)
	}
	if closeErr := wrongConnector.Close(); closeErr != nil {
		t.Errorf("wrong-key connector close error = %v, want nil", closeErr)
	}
}

func TestPaperlessReferenceWakeCheckpointPersistsAcrossSQLCipherReopenAndFailsClosedOnTamper(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-paperless-wake.db")
	key := bytes.Repeat([]byte{0x6b}, RequiredKeyBytes)
	defer wipeKey(key)

	store, connector := openSyntheticPrivatePersonalSQLCipher(t, ctx, databasePath, key, false)
	repository, err := privatepersonal.NewPaperlessReferenceWakeRepository(store)
	if err != nil {
		t.Fatalf("NewPaperlessReferenceWakeRepository() error = %v", err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil || initial.Revision != 0 || initial.ConnectorID != connectors.PaperlessSyntheticID || initial.EventSource != connectors.PaperlessSyntheticSource {
		t.Fatalf("initial synthetic checkpoint = %+v, error %v", initial, err)
	}
	checkpoint := initial
	checkpoint.Cursor = "paperless-synthetic-change-page-v1"
	checkpoint.CursorHistory = []string{checkpoint.Cursor}
	checkpoint.Accepted = 1
	checkpoint.Seen = []connectors.ReferenceWakeCheckpointEntry{{
		ExternalID: "paperless-change:" + strings.Repeat("a", 64),
		Digest:     strings.Repeat("b", 64),
		Receipt: connectors.EventReceipt{
			EventID: "evt_00000000000000000000000000000001", PayloadSHA256: strings.Repeat("c", 64),
			OccurredAt: time.Date(2026, time.November, 5, 20, 0, 0, 0, time.UTC), WakeCount: 1,
		},
	}}
	committed, err := repository.Commit(ctx, initial.StoreID, initial.Revision, checkpoint)
	if err != nil || committed.Revision != 1 || connectors.ValidatePaperlessReferenceWakeCheckpoint(committed) != nil {
		t.Fatalf("Commit(synthetic checkpoint) = %+v, error %v", committed, err)
	}
	if _, err := repository.Commit(ctx, initial.StoreID, initial.Revision, initial); !errors.Is(err, connectors.ErrReferenceWakeRepositoryConflict) {
		t.Fatalf("Commit(stale checkpoint) error = %v; want revision conflict", err)
	}
	foreign := committed
	foreign.ConnectorID = connectors.SyntheticMailboxID
	foreign.EventSource = connectors.SyntheticEventSource
	if _, err := repository.Commit(ctx, committed.StoreID, committed.Revision, foreign); !errors.Is(err, connectors.ErrReferenceWakeRepositoryCorrupt) {
		t.Fatalf("Commit(non-Paperless checkpoint) error = %v; want fail-closed rejection", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("store.Close(before reopen) error = %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(before reopen) error = %v", err)
	}

	restartKey := bytes.Repeat([]byte{0x6b}, RequiredKeyBytes)
	reopened, reopenedConnector := openSyntheticPrivatePersonalSQLCipher(t, ctx, databasePath, restartKey, true)
	wipeKey(restartKey)
	reopenedRepository, err := privatepersonal.NewPaperlessReferenceWakeRepository(reopened)
	if err != nil {
		t.Fatalf("NewPaperlessReferenceWakeRepository(after reopen) error = %v", err)
	}
	recovered, err := reopenedRepository.Snapshot(ctx)
	if err != nil || recovered.StoreID != initial.StoreID || recovered.Revision != committed.Revision ||
		recovered.Cursor != committed.Cursor || len(recovered.Seen) != 1 || recovered.Seen[0] != committed.Seen[0] || recovered.Accepted != 1 {
		t.Fatalf("Snapshot(after reopen) = %+v, error %v; want exact synthetic cursor and replay receipt", recovered, err)
	}
	encoded, err := json.Marshal(recovered)
	if err != nil || bytes.Contains(encoded, []byte("Café")) || bytes.Contains(encoded, []byte("technicians")) || bytes.Contains(encoded, []byte("$17")) {
		t.Fatalf("persisted checkpoint contains document content or failed to encode: %s, %v", encoded, err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("store.Close(before tamper) error = %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("connector.Close(before tamper) error = %v", err)
	}

	tamperConnector, err := OpenExistingConnector(databasePath, key)
	if err != nil {
		t.Fatalf("OpenExistingConnector(for tamper probe) error = %v", err)
	}
	tamperDB := sql.OpenDB(tamperConnector)
	tamperDB.SetMaxOpenConns(1)
	if _, err := tamperDB.ExecContext(ctx, `UPDATE bhg_private_personal_reference_wake SET payload = CAST(payload || X'00' AS BLOB) WHERE singleton = 1`); err != nil {
		t.Fatalf("tamper synthetic checkpoint payload: %v", err)
	}
	if err := tamperDB.Close(); err != nil {
		t.Fatalf("close tamper database: %v", err)
	}
	if err := tamperConnector.Close(); err != nil {
		t.Fatalf("close tamper connector: %v", err)
	}

	refuseConnector, err := OpenExistingConnector(databasePath, key)
	if err != nil {
		t.Fatalf("OpenExistingConnector(after tamper) error = %v", err)
	}
	refuseDB := sql.OpenDB(refuseConnector)
	refuseDB.SetMaxOpenConns(1)
	_, err = privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: refuseDB, SyntheticOnly: true})
	if !errors.Is(err, connectors.ErrReferenceWakeRepositoryCorrupt) {
		t.Fatalf("privatepersonal.Open(tampered checkpoint) error = %v; want corruption refusal", err)
	}
	if closeErr := refuseDB.Close(); closeErr != nil {
		t.Errorf("close refused tampered database: %v", closeErr)
	}
	if closeErr := refuseConnector.Close(); closeErr != nil {
		t.Errorf("close refused tampered connector: %v", closeErr)
	}
}

func TestPrivatePersonalUpgradeAddsSyntheticReferenceWakeWithoutChangingPassport(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-private-personal-upgrade.db")
	key := bytes.Repeat([]byte{0x4d}, RequiredKeyBytes)
	defer wipeKey(key)

	store, connector := openSyntheticPrivatePersonalSQLCipher(t, ctx, databasePath, key, false)
	initial, err := store.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot(initial): %v", err)
	}
	item, revision, err := store.CreateBound(ctx, initial.StoreID, initial.Revision, agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic Passport item before extension upgrade",
			Body:  "Exact pre-upgrade Passport content must survive the additive schema migration.",
		},
	})
	if err != nil || revision != 1 {
		t.Fatalf("CreateBound(pre-upgrade synthetic Passport item) revision=%d error=%v; want revision 1", revision, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("store.Close(before legacy-schema preparation): %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(before legacy-schema preparation): %v", err)
	}

	legacyConnector, err := OpenExistingConnector(databasePath, key)
	if err != nil {
		t.Fatalf("OpenExistingConnector(legacy schema): %v", err)
	}
	legacyDB := sql.OpenDB(legacyConnector)
	legacyDB.SetMaxOpenConns(1)
	for _, statement := range []string{
		`DROP TABLE bhg_private_personal_reference_wake`,
		`ALTER TABLE bhg_private_personal_meta DROP COLUMN reference_wake_schema_version`,
	} {
		if _, err := legacyDB.ExecContext(ctx, statement); err != nil {
			_ = legacyDB.Close()
			_ = legacyConnector.Close()
			t.Fatalf("prepare prior-schema fixture with %q: %v", statement, err)
		}
	}
	if err := legacyDB.Close(); err != nil {
		t.Fatalf("close prior-schema database: %v", err)
	}
	if err := legacyConnector.Close(); err != nil {
		t.Fatalf("close prior-schema connector: %v", err)
	}

	upgraded, upgradedConnector := openSyntheticPrivatePersonalSQLCipher(t, ctx, databasePath, key, true)
	defer func() {
		_ = upgraded.Close()
		_ = upgradedConnector.Close()
	}()
	recovered, err := upgraded.Snapshot(ctx)
	if err != nil || recovered.StoreID != initial.StoreID || recovered.Revision != revision || len(recovered.Items) != 1 ||
		recovered.Items[0].ID != item.ID || recovered.Items[0].Versions[0].Title != "Synthetic Passport item before extension upgrade" ||
		recovered.Items[0].Versions[0].Body != "Exact pre-upgrade Passport content must survive the additive schema migration." {
		t.Fatalf("Snapshot(after additive upgrade) = %+v, error %v; want exact existing Passport item preserved", recovered, err)
	}
	repository, err := privatepersonal.NewPaperlessReferenceWakeRepository(upgraded)
	if err != nil {
		t.Fatalf("NewPaperlessReferenceWakeRepository(after additive upgrade): %v", err)
	}
	checkpoint, err := repository.Snapshot(ctx)
	if err != nil || checkpoint.StoreID != initial.StoreID || checkpoint.Revision != 0 || checkpoint.ConnectorID != connectors.PaperlessSyntheticID {
		t.Fatalf("synthetic checkpoint(after additive upgrade) = %+v, error %v; want clean checkpoint bound to existing store", checkpoint, err)
	}
}

func openSyntheticPrivatePersonalSQLCipher(t *testing.T, ctx context.Context, databasePath string, key []byte, existing bool) (privatepersonal.Store, *Connector) {
	t.Helper()
	var connector *Connector
	var err error
	if existing {
		connector, err = OpenExistingConnector(databasePath, key)
	} else {
		connector, err = NewConnector(databasePath, key)
	}
	if err != nil {
		t.Fatalf("open SQLCipher connector (existing=%t): %v", existing, err)
	}
	database := sql.OpenDB(connector)
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		_ = database.Close()
		_ = connector.Close()
		t.Fatalf("privatepersonal.Open(synthetic SQLCipher database, existing=%t): %v", existing, err)
	}
	t.Cleanup(func() {
		_ = store.Close()
		_ = connector.Close()
	})
	return store, connector
}
