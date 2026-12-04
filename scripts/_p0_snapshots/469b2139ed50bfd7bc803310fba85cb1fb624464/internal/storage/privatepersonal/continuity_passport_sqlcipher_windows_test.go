//go:build windows && cgo && bhg_sqlcipher

package privatepersonal

import (
	"bytes"
	"context"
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
