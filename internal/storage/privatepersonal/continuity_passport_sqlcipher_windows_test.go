//go:build windows && cgo && bhg_sqlcipher

package privatepersonal

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestSyntheticPassportCitationCorrectionSurvivesPinnedSQLCipherReopens(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-passport.sqlcipher")
	key := bytes.Repeat([]byte{0x63}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	store, connector := openPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertPassportSQLCipherSyntheticStatus(t, ctx, store)
	repository, err := NewSyntheticContinuityRepositoryAdapter(store)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter() error = %v", err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil || initial.StoreID == "" || initial.Revision != 0 || len(initial.Items) != 0 {
		t.Fatalf("Snapshot(initial) = %+v, error %v; want an identified empty synthetic store", initial, err)
	}

	input := syntheticPassportInput(t)
	created, revision, err := repository.Create(ctx, initial.StoreID, initial.Revision, input)
	if err != nil || revision != 1 || created.ID == "" || len(created.Versions) != 1 ||
		created.Versions[0].Provenance == nil || *created.Versions[0].Provenance != *input.Provenance {
		t.Fatalf("Create(source-linked synthetic item) = %+v revision %d error %v; want exact citation at revision 1", created, revision, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("store.Close(before first reopen) error = %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(before first reopen) error = %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x63}, sqlcipher.RequiredKeyBytes)
	firstReopen, firstReopenConnector := openPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	clear(reopenKey)
	assertPassportSQLCipherSyntheticStatus(t, ctx, firstReopen)
	firstRepository, err := NewSyntheticContinuityRepositoryAdapter(firstReopen)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(first reopen) error = %v", err)
	}
	firstReadback, err := firstRepository.Snapshot(ctx)
	if err != nil || firstReadback.StoreID != initial.StoreID || firstReadback.Revision != 1 || len(firstReadback.Items) != 1 ||
		!sameSyntheticPassportItem(firstReadback.Items[0], created) {
		t.Fatalf("Snapshot(first reopen) = %+v, error %v; want exact source-linked item, version, and citation", firstReadback, err)
	}

	corrected, correctedRevision, err := firstRepository.Correct(ctx, firstReadback.StoreID, firstReadback.Revision, created.ID, 1, true,
		agentcontext.ContinuityVersionInput{Title: "Synthetic corrected Passport title", Body: "Owner corrected synthetic wording after SQLCipher reopen."})
	wantCorrectedProvenance := *input.Provenance
	wantCorrectedProvenance.ReviewState = "owner_corrected"
	if err != nil || correctedRevision != 2 || len(corrected.Versions) != 2 ||
		!sameSyntheticPassportVersion(corrected.Versions[0], created.Versions[0]) ||
		corrected.Versions[1].Number != 2 || corrected.Versions[1].Title != "Synthetic corrected Passport title" ||
		corrected.Versions[1].Body != "Owner corrected synthetic wording after SQLCipher reopen." ||
		corrected.Versions[1].Provenance == nil || *corrected.Versions[1].Provenance != wantCorrectedProvenance {
		t.Fatalf("Correct(exact version after reopen) = %+v revision %d error %v; want immutable original and cited owner-corrected version", corrected, correctedRevision, err)
	}
	if err := firstReopen.Close(); err != nil {
		t.Fatalf("store.Close(before correction reopen) error = %v", err)
	}
	if err := firstReopenConnector.Close(); err != nil {
		t.Fatalf("connector.Close(before correction reopen) error = %v", err)
	}

	correctionReopenKey := bytes.Repeat([]byte{0x63}, sqlcipher.RequiredKeyBytes)
	finalStore, finalConnector := openPassportSQLCipherStore(t, ctx, databasePath, correctionReopenKey, true)
	clear(correctionReopenKey)
	assertPassportSQLCipherSyntheticStatus(t, ctx, finalStore)
	finalRepository, err := NewSyntheticContinuityRepositoryAdapter(finalStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(correction reopen) error = %v", err)
	}
	final, err := finalRepository.Snapshot(ctx)
	if err != nil || final.StoreID != initial.StoreID || final.Revision != 2 || len(final.Items) != 1 ||
		!sameSyntheticPassportItem(final.Items[0], corrected) || len(final.Items[0].Versions) != 2 ||
		final.Items[0].Versions[0].Provenance == nil || *final.Items[0].Versions[0].Provenance != *input.Provenance ||
		final.Items[0].Versions[1].Provenance == nil || *final.Items[0].Versions[1].Provenance != wantCorrectedProvenance {
		t.Fatalf("Snapshot(correction reopen) = %+v, error %v; want both exact versions and their independent review-state citations", final, err)
	}
	if err := finalStore.Close(); err != nil {
		t.Fatalf("store.Close(after correction reopen) error = %v", err)
	}
	if err := finalConnector.Close(); err != nil {
		t.Fatalf("connector.Close(after correction reopen) error = %v", err)
	}
}

func TestFixedSyntheticContinuityDemoSurvivesCorrectionForgetAndSQLCipherReopens(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-continuity-demo.sqlcipher")
	key := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	privateStore, connector := openPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertPassportSQLCipherSyntheticStatus(t, ctx, privateStore)
	repository, err := NewSyntheticContinuityDemoRepository(privateStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityDemoRepository() error = %v", err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil || initial.StoreID == "" || initial.Revision != 0 || len(initial.Items) != 0 {
		t.Fatalf("Snapshot(initial) = %+v, error %v; want identified empty demo store", initial, err)
	}

	fixture := syntheticContinuityDemoInput()
	if fixture.Provenance == nil || fixture.Provenance.SourceSHA256 != "a18f82daa9af8e6ef1f1daad6860806d2ff65374c4d5ef1cd3033b333c46d3f2" ||
		fixture.Provenance.MessageSHA256 != "3acb501d27cddfd9fa50eb2a71fa36e8321384b6b4d0dc9f4b1e66db8485737f" ||
		fixture.Provenance.QuoteSHA256 != "d0de7626323d2607ff240bbfc28ffaf30ca485c31bbaadc250c60fb4167baab2" ||
		fixture.Provenance.StartByte != 25 || fixture.Provenance.EndByte != 100 || fixture.Provenance.ReviewState != "owner_reviewed" {
		t.Fatalf("synthetic provenance = %+v; want exact bundled source digest, quote digest, byte offsets, and owner review state", fixture.Provenance)
	}
	if _, _, err := repository.Create(ctx, initial.StoreID, initial.Revision, agentcontext.ContinuityInput{
		Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{Title: "Private note", Body: "This must not be retained."},
	}); !errors.Is(err, agentcontext.ErrContinuityInvalid) {
		t.Fatalf("Create(arbitrary note) error = %v; want exact synthetic-only rejection", err)
	}
	created, revision, err := repository.Create(ctx, initial.StoreID, initial.Revision, fixture)
	if err != nil || revision != 1 || created.ID == "" || len(created.Versions) != 1 ||
		created.Versions[0].Title != continuityDemoTitle || created.Versions[0].Body != continuityDemoV1Body ||
		created.Versions[0].Provenance == nil || *created.Versions[0].Provenance != *fixture.Provenance {
		t.Fatalf("Create(fixed source-linked note) = %+v revision %d error %v; want exact V1", created, revision, err)
	}
	backing := privateStore.(*store)
	var marker int
	if err := backing.conn.QueryRowContext(ctx, `SELECT synthetic_only FROM bhg_private_synthetic_continuity_demo WHERE item_id = ?`, created.ID).Scan(&marker); err != nil || marker != 1 {
		t.Fatalf("synthetic-only marker = %d, error %v; want enforced marker 1", marker, err)
	}
	if err := privateStore.Close(); err != nil {
		t.Fatalf("store.Close(before first reopen) error = %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(before first reopen) error = %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	firstStore, firstConnector := openPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	clear(reopenKey)
	assertPassportSQLCipherSyntheticStatus(t, ctx, firstStore)
	firstRepository, err := NewSyntheticContinuityDemoRepository(firstStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityDemoRepository(first reopen) error = %v", err)
	}
	firstReadback, err := firstRepository.Snapshot(ctx)
	if err != nil || firstReadback.StoreID != initial.StoreID || firstReadback.Revision != 1 || len(firstReadback.Items) != 1 ||
		!sameSyntheticPassportItem(firstReadback.Items[0], created) {
		t.Fatalf("Snapshot(first reopen) = %+v, error %v; want exact saved citation and wording", firstReadback, err)
	}
	if _, _, err := firstRepository.Correct(ctx, firstReadback.StoreID, firstReadback.Revision, created.ID, 1, true,
		agentcontext.ContinuityVersionInput{Title: continuityDemoTitle, Body: "changed agreement"}); !errors.Is(err, agentcontext.ErrContinuityInvalid) {
		t.Fatalf("Correct(non-fixture wording) error = %v; want fixed correction rejection", err)
	}
	corrected, correctedRevision, err := firstRepository.Correct(ctx, firstReadback.StoreID, firstReadback.Revision, created.ID, 1, true,
		agentcontext.ContinuityVersionInput{Title: continuityDemoTitle, Body: continuityDemoV2Body})
	wantCorrectedProvenance := *fixture.Provenance
	wantCorrectedProvenance.ReviewState = "owner_corrected"
	if err != nil || correctedRevision != 2 || len(corrected.Versions) != 2 ||
		!sameSyntheticPassportVersion(corrected.Versions[0], created.Versions[0]) ||
		corrected.Versions[1].Number != 2 || corrected.Versions[1].Title != continuityDemoTitle || corrected.Versions[1].Body != continuityDemoV2Body ||
		corrected.Versions[1].Provenance == nil || *corrected.Versions[1].Provenance != wantCorrectedProvenance {
		t.Fatalf("Correct(exact V1) = %+v revision %d error %v; want append-only fixed V2 with corrected citation", corrected, correctedRevision, err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("store.Close(before corrected reopen) error = %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("connector.Close(before corrected reopen) error = %v", err)
	}

	correctedKey := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	secondStore, secondConnector := openPassportSQLCipherStore(t, ctx, databasePath, correctedKey, true)
	clear(correctedKey)
	assertPassportSQLCipherSyntheticStatus(t, ctx, secondStore)
	secondRepository, err := NewSyntheticContinuityDemoRepository(secondStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityDemoRepository(corrected reopen) error = %v", err)
	}
	secondReadback, err := secondRepository.Snapshot(ctx)
	if err != nil || secondReadback.StoreID != initial.StoreID || secondReadback.Revision != 2 || len(secondReadback.Items) != 1 ||
		!sameSyntheticPassportItem(secondReadback.Items[0], corrected) {
		t.Fatalf("Snapshot(corrected reopen) = %+v, error %v; want exact V1/V2 history and citation", secondReadback, err)
	}
	forgotten, err := secondRepository.Forget(ctx, secondReadback.StoreID, secondReadback.Revision, created.ID, 2, true)
	if err != nil || !forgotten.Removed || !forgotten.AbsentFromStore || forgotten.Revision != 3 ||
		forgotten.Retention != agentcontext.ContinuityRetentionPersistentCandidate || forgotten.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate ||
		forgotten.Erasure != agentcontext.ContinuityForgetErasure {
		t.Fatalf("Forget(exact V2) = %+v, error %v; want repository absence without secure-erasure claim", forgotten, err)
	}
	if err := secondStore.Close(); err != nil {
		t.Fatalf("store.Close(before forget reopen) error = %v", err)
	}
	if err := secondConnector.Close(); err != nil {
		t.Fatalf("connector.Close(before forget reopen) error = %v", err)
	}

	forgetKey := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	finalStore, finalConnector := openPassportSQLCipherStore(t, ctx, databasePath, forgetKey, true)
	clear(forgetKey)
	defer finalStore.Close()
	defer finalConnector.Close()
	assertPassportSQLCipherSyntheticStatus(t, ctx, finalStore)
	finalRepository, err := NewSyntheticContinuityDemoRepository(finalStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityDemoRepository(forget reopen) error = %v", err)
	}
	final, err := finalRepository.Snapshot(ctx)
	if err != nil || final.StoreID != initial.StoreID || final.Revision != 3 || len(final.Items) != 0 {
		t.Fatalf("Snapshot(after forget reopen) = %+v, error %v; want empty repository at advanced revision", final, err)
	}
}

func openPassportSQLCipherStore(t *testing.T, ctx context.Context, databasePath string, key []byte, existing bool) (Store, *sqlcipher.Connector) {
	t.Helper()
	var connector *sqlcipher.Connector
	var err error
	if existing {
		connector, err = sqlcipher.OpenExistingConnector(databasePath, key)
	} else {
		connector, err = sqlcipher.NewConnector(databasePath, key)
	}
	if err != nil {
		t.Fatalf("create SQLCipher connector(existing=%t): %v", existing, err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := Open(ctx, StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		_ = database.Close()
		_ = connector.Close()
		t.Fatalf("Open(synthetic-only SQLCipher store, existing=%t): %v", existing, err)
	}
	t.Cleanup(func() {
		_ = store.Close()
		_ = connector.Close()
	})
	return store, connector
}

func assertPassportSQLCipherSyntheticStatus(t *testing.T, ctx context.Context, store Store) {
	t.Helper()
	status, err := store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed ||
		!strings.HasPrefix(status.EngineVersion, RequiredSQLCipherVersion) {
		t.Fatalf("Status() = %+v, error %v; want SQLCipher %s, synthetic-only state, and real-data import disabled", status, err, RequiredSQLCipherVersion)
	}
}
