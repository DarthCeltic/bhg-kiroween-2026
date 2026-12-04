package privatepersonal

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
	_ "modernc.org/sqlite"
)

func TestOpenRejectsUnencryptedSQLiteBeforeMigration(t *testing.T) {
	db := openTestDatabase(t, filepath.Join(t.TempDir(), "plain.db"))
	if _, err := Open(context.Background(), StoreConfig{DB: db}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Open(without synthetic gate) error = %v, want ErrUnavailable", err)
	}
	if _, err := Open(context.Background(), StoreConfig{DB: db, SyntheticOnly: true}); !errors.Is(err, ErrEngineUnqualified) {
		t.Fatalf("Open(plain SQLite) error = %v, want ErrEngineUnqualified", err)
	}
	var tableCount int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name LIKE 'bhg_private_personal_%'`).Scan(&tableCount); err != nil {
		t.Fatalf("count schema tables after rejected open: %v", err)
	}
	if tableCount != 0 {
		t.Fatalf("rejected unencrypted database gained %d private-store tables", tableCount)
	}
}

func TestHasRequiredTempStoreOptionMatchesSQLitePragmaNames(t *testing.T) {
	tests := []struct {
		name    string
		options []string
		want    bool
	}{
		{name: "SQLite PRAGMA name omits SQLITE prefix", options: []string{"THREADSAFE=1", RequiredTempStorePragma}, want: true},
		{name: "C compile-option spelling", options: []string{RequiredTempStoreOption}, want: true},
		{name: "missing", options: []string{"THREADSAFE=1"}, want: false},
		{name: "temp store mode 2", options: []string{"TEMP_STORE=2"}, want: false},
		{name: "temp store mode 0", options: []string{"TEMP_STORE=0"}, want: false},
		{name: "wrong prefixed mode", options: []string{"SQLITE_TEMP_STORE=2"}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasRequiredTempStoreOption(tt.options); got != tt.want {
				t.Errorf("hasRequiredTempStoreOption(%q) = %t, want %t", tt.options, got, tt.want)
			}
		})
	}
}

func TestKeyCheckErrorsFailClosedWithDistinctLockedAndCorruptClasses(t *testing.T) {
	if err := classifyKeyCheckFailure(testSQLiteError{code: 26}); !errors.Is(err, ErrLocked) {
		t.Fatalf("classify SQLITE_NOTADB = %v, want ErrLocked", err)
	}
	if err := classifyKeyCheckFailure(testSQLiteError{code: 11}); !errors.Is(err, ErrCorruptStore) {
		t.Fatalf("classify SQLITE_CORRUPT = %v, want ErrCorruptStore", err)
	}
	if err := classifyKeyCheckFailure(testSQLiteError{code: 5}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("classify SQLITE_BUSY = %v, want ErrUnavailable", err)
	}
}

func TestContinuityPersistsAcrossReopenAndUsesRevisionBoundWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "synthetic-private.db")
	db := openTestDatabase(t, path)
	store := openSyntheticStore(t, db)
	status, err := store.Status(context.Background())
	if err != nil || status.RealDataImportAllowed || status.State != "synthetic-only-unqualified" || !strings.Contains(status.Reason, "synthetic") {
		t.Fatalf("Status() = %+v, error %v; want unqualified synthetic-only status", status, err)
	}

	item, revision, err := store.Create(context.Background(), 0, agentcontext.ContinuityInput{
		Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic source", Body: "Reviewed fixture text", Topic: "test",
			Provenance: &agentcontext.ContinuityProvenance{
				SourceID:   "bhg-gmail-review-transcript-v1:synthetic-source:" + strings.Repeat("a", 64),
				SourceKind: "gmail", SourceRef: "synthetic-source",
				MessageRef: "gm-msg-" + strings.Repeat("b", 64), SourceSHA256: strings.Repeat("a", 64),
				MessageSHA256: strings.Repeat("d", 64),
				StartByte:     0, EndByte: len("Reviewed fixture text"), QuoteSHA256: strings.Repeat("c", 64),
				CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
			},
		},
	})
	if err != nil || revision != 1 || !validItemID(item.ID) {
		t.Fatalf("Create() = item=%+v revision=%d error=%v; want revision 1", item, revision, err)
	}
	if _, _, err := store.Create(context.Background(), 0, agentcontext.ContinuityInput{
		Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{Title: "Stale", Body: "Must not write"},
	}); !errors.Is(err, agentcontext.ErrContinuityStale) {
		t.Fatalf("Create(stale revision) error = %v, want ErrContinuityStale", err)
	}
	snapshot, err := store.Snapshot(context.Background())
	if err != nil || snapshot.StoreID == "" || snapshot.Revision != 1 || len(snapshot.Items) != 1 || snapshot.Items[0].ID != item.ID {
		t.Fatalf("Snapshot() = %+v, error %v; want one item at revision 1", snapshot, err)
	}
	storeID := snapshot.StoreID
	if err := store.Close(); err != nil {
		t.Fatalf("Close(first store): %v", err)
	}

	reopened := openSyntheticStore(t, openTestDatabase(t, path))
	recovered, err := reopened.Snapshot(context.Background())
	if err != nil || recovered.StoreID != storeID || recovered.Revision != 1 || len(recovered.Items) != 1 || recovered.Items[0].Versions[0].Body != "Reviewed fixture text" {
		t.Fatalf("Snapshot(after reopen) = %+v, error %v; want exact persisted synthetic item", recovered, err)
	}
	recoveredProvenance := recovered.Items[0].Versions[0].Provenance
	if recoveredProvenance == nil || recoveredProvenance.SourceKind != "gmail" || recoveredProvenance.SourceRef != "synthetic-source" ||
		recoveredProvenance.MessageRef != "gm-msg-"+strings.Repeat("b", 64) || recoveredProvenance.SourceSHA256 != strings.Repeat("a", 64) || recoveredProvenance.MessageSHA256 != strings.Repeat("d", 64) ||
		recoveredProvenance.StartByte != 0 || recoveredProvenance.EndByte != len("Reviewed fixture text") || recoveredProvenance.QuoteSHA256 != strings.Repeat("c", 64) {
		t.Fatalf("Snapshot(after reopen) provenance = %+v, want exact source and message binding", recoveredProvenance)
	}

	updated, revision, err := reopened.Revise(context.Background(), storeID, 1, item.ID, agentcontext.ContinuityVersionInput{Title: "Corrected", Body: "Owner reviewed wording"})
	if err != nil || revision != 2 || len(updated.Versions) != 2 || updated.Versions[1].Number != 2 {
		t.Fatalf("Revise() = item=%+v revision=%d error=%v; want a second version at revision 2", updated, revision, err)
	}
	if updated.Versions[1].Provenance == nil || updated.Versions[1].Provenance.SourceRef != "synthetic-source" || updated.Versions[1].Provenance.MessageRef != recoveredProvenance.MessageRef || updated.Versions[1].Provenance.ReviewState != "owner_corrected" {
		t.Fatalf("Revise() provenance = %+v, want retained exact source and message binding marked owner-corrected", updated.Versions[1].Provenance)
	}
	if _, _, err := reopened.Revise(context.Background(), "pp-00000000000000000000000000000000", 2, item.ID, agentcontext.ContinuityVersionInput{Title: "Wrong store", Body: "Must not write"}); !errors.Is(err, ErrStoreMismatch) {
		t.Fatalf("Revise(wrong store) error = %v, want ErrStoreMismatch", err)
	}
	if _, err := reopened.Forget(context.Background(), storeID, 2, item.ID, 1); !errors.Is(err, agentcontext.ErrContinuityStale) {
		t.Fatalf("Forget(stale version) error = %v, want ErrContinuityStale", err)
	}
	forgotten, err := reopened.Forget(context.Background(), storeID, 2, item.ID, 2)
	if err != nil || !forgotten.Removed || !forgotten.AbsentFromStore || forgotten.Revision != 3 || forgotten.RemainingItems != 0 || forgotten.Erasure != agentcontext.ContinuityForgetErasure {
		t.Fatalf("Forget(current version) = %+v, error %v; want logical removal with no erasure claim", forgotten, err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("Close(reopened store): %v", err)
	}
	last := openSyntheticStore(t, openTestDatabase(t, path))
	defer last.Close()
	finalSnapshot, err := last.Snapshot(context.Background())
	if err != nil || finalSnapshot.StoreID != storeID || finalSnapshot.Revision != 3 || len(finalSnapshot.Items) != 0 {
		t.Fatalf("Snapshot(after forget and restart) = %+v, error %v; want empty revision 3", finalSnapshot, err)
	}
}

func TestCreateBoundRejectsWrongStoreAndStaleSnapshot(t *testing.T) {
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "create-bound.db")))
	defer store.Close()
	snapshot, err := store.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() before create: %v", err)
	}
	input := agentcontext.ContinuityInput{Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{Title: "Synthetic", Body: "Bound to this store."}}
	created, revision, err := store.CreateBound(context.Background(), snapshot.StoreID, snapshot.Revision, input)
	if err != nil || !validItemID(created.ID) || revision != snapshot.Revision+1 {
		t.Fatalf("CreateBound(valid snapshot) = item=%+v revision=%d error=%v, want one item at revision %d", created, revision, err, snapshot.Revision+1)
	}
	if _, gotRevision, err := store.CreateBound(context.Background(), "pp-00000000000000000000000000000000", revision, input); !errors.Is(err, ErrStoreMismatch) || gotRevision != revision {
		t.Errorf("CreateBound(wrong store) revision=%d error=%v, want unchanged %d and ErrStoreMismatch", gotRevision, err, revision)
	}
	if _, gotRevision, err := store.CreateBound(context.Background(), snapshot.StoreID, snapshot.Revision, input); !errors.Is(err, agentcontext.ErrContinuityStale) || gotRevision != revision {
		t.Errorf("CreateBound(stale snapshot) revision=%d error=%v, want unchanged %d and ErrContinuityStale", gotRevision, err, revision)
	}
	final, err := store.Snapshot(context.Background())
	if err != nil || final.Revision != revision || len(final.Items) != 1 || final.Items[0].ID != created.ID {
		t.Errorf("Snapshot() after rejected writes = %+v error=%v, want one unchanged accepted item", final, err)
	}
}

func TestOpenAppliesFailClosedConnectionPragmas(t *testing.T) {
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "pragmas.db")))
	defer store.Close()
	checks := []struct {
		pragma string
		want   string
	}{
		{pragma: "foreign_keys", want: "1"},
		{pragma: "trusted_schema", want: "0"},
		{pragma: "secure_delete", want: "1"},
		{pragma: "journal_mode", want: "wal"},
	}
	for _, check := range checks {
		t.Run(check.pragma, func(t *testing.T) {
			var actual string
			if err := store.conn.QueryRowContext(context.Background(), "PRAGMA "+check.pragma).Scan(&actual); err != nil {
				t.Fatalf("read PRAGMA %s: %v", check.pragma, err)
			}
			if actual != check.want {
				t.Fatalf("PRAGMA %s = %q, want %q", check.pragma, actual, check.want)
			}
		})
	}
}

func TestOpenRejectsJournalModeWhenReadbackCannotEnterWAL(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory test database: %v", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	defer db.Close()
	if _, err := openStore(context.Background(), db, engineInfo{}, true); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("openStore(in-memory journal mode) error = %v, want ErrUnavailable", err)
	}
}

func TestCredentialStoreBindsOpaqueOwnerAccountPurposeAndCopiesValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credentials.db")
	store := openSyntheticStore(t, openTestDatabase(t, path))
	binding := credentialvault.Binding{
		OwnerID: "sid:S-1-5-21-100-200-300-1001", ProviderID: "google_gmail",
		AccountFingerprint: strings.Repeat("a", 64), Purpose: "gmail_oauth_token_bundle",
	}
	secret := []byte("SYNTHETIC-ACCESS-AND-REFRESH-TOKENS")
	if err := store.Save(context.Background(), binding, secret); err != nil {
		t.Fatalf("Save(synthetic credential): %v", err)
	}
	secret[0] = 'X'
	loaded, err := store.Load(context.Background(), binding)
	if err != nil || string(loaded) != "SYNTHETIC-ACCESS-AND-REFRESH-TOKENS" {
		t.Fatalf("Load(synthetic credential) = %q, error %v", loaded, err)
	}
	loaded[0] = 'Y'
	again, err := store.Load(context.Background(), binding)
	if err != nil || string(again) != "SYNTHETIC-ACCESS-AND-REFRESH-TOKENS" {
		t.Fatalf("Load(after caller mutation) = %q, error %v; stored copy changed", again, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close(before credential recovery): %v", err)
	}
	store = openSyntheticStore(t, openTestDatabase(t, path))
	recovered, err := store.Load(context.Background(), binding)
	if err != nil || string(recovered) != "SYNTHETIC-ACCESS-AND-REFRESH-TOKENS" {
		t.Fatalf("Load(after reopen) = %q, error %v; want persisted synthetic value", recovered, err)
	}
	otherAccount := binding
	otherAccount.AccountFingerprint = strings.Repeat("b", 64)
	if _, err := store.Load(context.Background(), otherAccount); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("Load(other account) error = %v, want ErrNotFound", err)
	}
	if err := store.Delete(context.Background(), binding); err != nil {
		t.Fatalf("Delete(synthetic credential): %v", err)
	}
	if _, err := store.Load(context.Background(), binding); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("Load(after delete) error = %v, want ErrNotFound", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close(after credential deletion): %v", err)
	}
	store = openSyntheticStore(t, openTestDatabase(t, path))
	defer store.Close()
	if _, err := store.Load(context.Background(), binding); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("Load(after deletion and reopen) error = %v, want ErrNotFound", err)
	}
}

func TestCredentialStoreRejectsInvalidBindingAndValue(t *testing.T) {
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "invalid-credentials.db")))
	defer store.Close()
	if err := store.Save(context.Background(), credentialvault.Binding{}, []byte("synthetic")); !errors.Is(err, credentialvault.ErrBindingInvalid) {
		t.Fatalf("Save(empty binding) error = %v, want ErrBindingInvalid", err)
	}
	if err := store.Save(context.Background(), credentialvault.Binding{
		OwnerID: "sid:S-1-5-21-100-200-300-1001", ProviderID: "google_gmail",
		AccountFingerprint: strings.Repeat("a", 64), Purpose: "gmail_oauth_token_bundle",
	}, nil); !errors.Is(err, ErrCredentialInvalid) {
		t.Fatalf("Save(empty value) error = %v, want ErrCredentialInvalid", err)
	}
}

func TestContinuityUnknownPayloadFieldsFailClosed(t *testing.T) {
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "tampered-payload.db")))
	defer store.Close()
	item, _, err := store.Create(context.Background(), 0, agentcontext.ContinuityInput{
		Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{Title: "Synthetic", Body: "Source marker"},
	})
	if err != nil {
		t.Fatalf("Create(): %v", err)
	}
	_, err = store.conn.ExecContext(context.Background(), `UPDATE bhg_private_personal_continuity SET payload = ? WHERE item_id = ?`,
		[]byte(`{"format_version":1,"reviewed_source":{"source_id":"synthetic"},"item":{}}`), item.ID)
	if err != nil {
		t.Fatalf("inject unknown future field: %v", err)
	}
	if _, err := store.Snapshot(context.Background()); !errors.Is(err, ErrCorruptStore) {
		t.Fatalf("Snapshot(unknown provenance shape) error = %v, want ErrCorruptStore", err)
	}
}

func TestContinuityWriteRollbackDoesNotExposePartialItem(t *testing.T) {
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "rollback.db")))
	defer store.Close()
	if _, err := store.conn.ExecContext(context.Background(), `CREATE TRIGGER fail_revision BEFORE UPDATE OF revision ON bhg_private_personal_meta BEGIN SELECT RAISE(ABORT, 'synthetic revision failure'); END`); err != nil {
		t.Fatalf("install synthetic abort trigger: %v", err)
	}
	if _, _, err := store.Create(context.Background(), 0, agentcontext.ContinuityInput{
		Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{Title: "Rollback", Body: "Must stay absent"},
	}); err == nil {
		t.Fatal("Create() error = nil with forced revision failure, want transaction failure")
	}
	var count int
	if err := store.conn.QueryRowContext(context.Background(), `SELECT count(*) FROM bhg_private_personal_continuity`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("continuity count after rollback = %d, error %v; want zero", count, err)
	}
	var revision int
	if err := store.conn.QueryRowContext(context.Background(), `SELECT revision FROM bhg_private_personal_meta WHERE singleton = 1`).Scan(&revision); err != nil || revision != 0 {
		t.Fatalf("revision after rollback = %d, error %v; want zero", revision, err)
	}
}

func TestMigrationRefusesUnrecognizedAndOrphanedData(t *testing.T) {
	t.Run("unrecognized table", func(t *testing.T) {
		db := openTestDatabase(t, filepath.Join(t.TempDir(), "unknown.db"))
		if _, err := db.Exec(`CREATE TABLE unrelated_data(value TEXT)`); err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := openStore(context.Background(), db, engineInfo{}, true); !errors.Is(err, ErrCorruptStore) {
			t.Fatalf("openStore(unrecognized table) error = %v, want ErrCorruptStore", err)
		}
	})
	t.Run("orphaned rows", func(t *testing.T) {
		db := openTestDatabase(t, filepath.Join(t.TempDir(), "orphan.db"))
		if _, err := db.Exec(`CREATE TABLE bhg_private_personal_continuity(item_id TEXT PRIMARY KEY, kind TEXT NOT NULL, payload BLOB NOT NULL, updated_revision INTEGER NOT NULL)`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO bhg_private_personal_continuity VALUES ('ctx-00000000000000000000000000000000','note',x'01',1)`); err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := openStore(context.Background(), db, engineInfo{}, true); !errors.Is(err, ErrCorruptStore) {
			t.Fatalf("openStore(orphaned rows) error = %v, want ErrCorruptStore", err)
		}
	})
}

func TestCancelledContextDoesNotMutateStore(t *testing.T) {
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "cancel.db")))
	defer store.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := store.Create(ctx, 0, agentcontext.ContinuityInput{
		Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{Title: "Cancelled", Body: "Must not write"},
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Create(cancelled context) error = %v, want context.Canceled", err)
	}
	snapshot, err := store.Snapshot(context.Background())
	if err != nil || snapshot.Revision != 0 || len(snapshot.Items) != 0 {
		t.Fatalf("Snapshot(after cancellation) = %+v, error %v; want unchanged empty store", snapshot, err)
	}
}

func openSyntheticStore(t *testing.T, db *sql.DB) *store {
	t.Helper()
	result, err := openStore(context.Background(), db, engineInfo{}, true)
	if err != nil {
		t.Fatalf("open synthetic test backend: %v", err)
	}
	t.Cleanup(func() {
		if err := result.Close(); err != nil {
			t.Errorf("close synthetic store: %v", err)
		}
	})
	return result
}

type testSQLiteError struct{ code int }

func (err testSQLiteError) Error() string { return "synthetic SQLite result" }
func (err testSQLiteError) Code() int     { return err.code }

func openTestDatabase(t *testing.T, path string) *sql.DB {
	t.Helper()
	absolute, err := filepath.Abs(path)
	if err != nil {
		t.Fatalf("resolve test database path: %v", err)
	}
	uriPath := filepath.ToSlash(absolute)
	if filepath.VolumeName(absolute) != "" {
		uriPath = "/" + uriPath
	}
	uri := (&url.URL{Scheme: "file", Path: uriPath}).String()
	query := url.Values{}
	query.Add("_pragma", "busy_timeout(5000)")
	query.Add("_pragma", "journal_mode(WAL)")
	uri += "?" + query.Encode()
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		t.Fatalf("open synthetic test database: %v", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close synthetic test database: %v", err)
		}
	})
	if err := db.Ping(); err != nil {
		db.Close()
		t.Fatalf("ping synthetic test database: %v", err)
	}
	return db
}
