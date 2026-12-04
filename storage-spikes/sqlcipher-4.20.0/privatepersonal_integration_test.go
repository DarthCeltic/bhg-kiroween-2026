package sqlcipher

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

const integrationSyntheticOwner = "sid:S-1-5-21-111-222-333-1001"

func TestDatabaseSQLConnectorPersistsProtectedSyntheticSourceAndContinuity(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic-private-personal.db")
	key := randomTestKey(t)
	defer wipe(key)

	store, connector := openPrivatePersonalSyntheticStore(t, ctx, path, key)
	status, err := store.Status(ctx)
	if err != nil || status.RealDataImportAllowed || status.State != "synthetic-only-unqualified" {
		t.Fatalf("Status() = %+v, error %v; expected synthetic-only and real-data import disabled", status, err)
	}

	fingerprint := strings.Repeat("a", 64)
	account := gmail.StoredAccount{
		Email: "synthetic-owner@example.test", Fingerprint: fingerprint,
		History:    gmail.HistoryState{StartHistoryID: "synthetic-history-1"},
		Permission: gmail.PermissionConnected, ConnectedAt: time.Now().UTC().Truncate(time.Second),
	}
	if err := store.SaveConnectedAccount(ctx, integrationSyntheticOwner, account); err != nil {
		t.Fatalf("SaveConnectedAccount(synthetic): %v", err)
	}

	body := "Synthetic captured source text for SQLCipher persistence."
	raw := []byte(`{"fixture":"synthetic source only"}`)
	sourceDigest := sha256.Sum256(raw)
	source := gmail.SourceRecord{
		ProviderID: gmail.ProviderID, AccountFingerprint: fingerprint,
		ProviderThreadID: "thread-synthetic-1", ProviderMessageIDs: []string{"message-synthetic-1"},
		RetrievedAt: time.Now().UTC().Truncate(time.Second), SHA256: hex.EncodeToString(sourceDigest[:]),
		RawResponse: raw,
		DisplayMessages: []gmail.MessageView{{
			From: "synthetic-sender@example.test", Subject: "Synthetic source fixture",
			Date: time.Now().UTC().Truncate(time.Second), BodyText: body,
		}},
	}
	sourceRef, duplicate, err := store.SaveCapturedSource(ctx, integrationSyntheticOwner, source)
	if err != nil || duplicate {
		t.Fatalf("SaveCapturedSource(synthetic) = ref=%q duplicate=%v error=%v; expected a new source", sourceRef, duplicate, err)
	}
	storedSource, err := store.LoadCapturedSource(ctx, integrationSyntheticOwner, fingerprint, sourceRef)
	if err != nil {
		t.Fatalf("LoadCapturedSource(synthetic): %v", err)
	}
	if storedSource.SHA256 != source.SHA256 || string(storedSource.RawResponse) != string(raw) || len(storedSource.DisplayMessages) != 1 {
		t.Fatalf("LoadCapturedSource() = %+v; expected exact synthetic source readback", storedSource)
	}

	message := storedSource.DisplayMessages[0]
	messageDigest := sha256.Sum256([]byte(message.BodyText))
	quoteDigest := sha256.Sum256([]byte(body))
	item, revision, err := store.Create(ctx, 0, agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic Passport context", Body: body, Topic: "synthetic",
			Provenance: &agentcontext.ContinuityProvenance{
				SourceID: "gmail:" + sourceRef, SourceKind: "gmail", SourceRef: sourceRef,
				MessageRef: message.MessageRef, SourceSHA256: source.SHA256,
				MessageSHA256: hex.EncodeToString(messageDigest[:]), StartByte: 0, EndByte: len(body),
				QuoteSHA256: hex.EncodeToString(quoteDigest[:]), CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
			},
		},
	})
	if err != nil || revision != 1 {
		t.Fatalf("Create(synthetic Continuity) = revision %d, error %v; want revision 1", revision, err)
	}
	snapshot, err := store.Snapshot(ctx)
	if err != nil || snapshot.Revision != 1 || len(snapshot.Items) != 1 || snapshot.Items[0].ID != item.ID {
		t.Fatalf("Snapshot(before restart) = %+v, error %v; want one persisted synthetic item", snapshot, err)
	}
	storeID := snapshot.StoreID
	if err := store.Close(); err != nil {
		t.Fatalf("close first SQLCipher-backed store: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopened, reopenedConnector := openPrivatePersonalSyntheticStore(t, ctx, path, key)
	reopenedStatus, err := reopened.Status(ctx)
	if err != nil || reopenedStatus.RealDataImportAllowed || reopenedStatus.State != "synthetic-only-unqualified" {
		t.Fatalf("Status(after reopen) = %+v, error %v; expected synthetic-only gate to remain closed", reopenedStatus, err)
	}
	recoveredSource, err := reopened.LoadCapturedSource(ctx, integrationSyntheticOwner, fingerprint, sourceRef)
	if err != nil || string(recoveredSource.RawResponse) != string(raw) || recoveredSource.DisplayMessages[0].MessageRef != message.MessageRef {
		t.Fatalf("LoadCapturedSource(after reopen) = %+v, error %v; want exact source/message reference recovery", recoveredSource, err)
	}
	recoveredSnapshot, err := reopened.Snapshot(ctx)
	if err != nil || recoveredSnapshot.StoreID != storeID || recoveredSnapshot.Revision != 1 ||
		len(recoveredSnapshot.Items) != 1 || recoveredSnapshot.Items[0].ID != item.ID ||
		recoveredSnapshot.Items[0].Versions[0].Body != body {
		t.Fatalf("Snapshot(after reopen) = %+v, error %v; want exact synthetic Continuity recovery", recoveredSnapshot, err)
	}
	recoveredProvenance := recoveredSnapshot.Items[0].Versions[0].Provenance
	if recoveredProvenance == nil || recoveredProvenance.SourceRef != sourceRef ||
		recoveredProvenance.MessageRef != message.MessageRef || recoveredProvenance.SourceSHA256 != source.SHA256 ||
		recoveredProvenance.MessageSHA256 != hex.EncodeToString(messageDigest[:]) ||
		recoveredProvenance.StartByte != 0 || recoveredProvenance.EndByte != len(body) ||
		recoveredProvenance.QuoteSHA256 != hex.EncodeToString(quoteDigest[:]) {
		t.Fatalf("Snapshot(after reopen) provenance = %+v; want exact synthetic source binding", recoveredProvenance)
	}

	forgotten, err := reopened.Forget(ctx, storeID, recoveredSnapshot.Revision, item.ID, 1)
	if err != nil || !forgotten.Removed || !forgotten.AbsentFromStore || forgotten.Revision != 2 ||
		forgotten.RemainingItems != 0 || forgotten.Retention != "persistent_database_candidate_unqualified" ||
		forgotten.Recovery != "restart_readback_unqualified" || forgotten.Vault != agentcontext.ContinuityVaultUnqualified ||
		forgotten.Erasure != agentcontext.ContinuityForgetErasure {
		t.Fatalf("Forget(synthetic Continuity) = %+v, error %v; want logical removal with explicit unqualified recovery and no secure-erasure claim", forgotten, err)
	}
	forgottenSnapshot, err := reopened.Snapshot(ctx)
	if err != nil || forgottenSnapshot.StoreID != storeID || forgottenSnapshot.Revision != 2 || len(forgottenSnapshot.Items) != 0 {
		t.Fatalf("Snapshot(after synthetic forget) = %+v, error %v; want empty store at revision 2", forgottenSnapshot, err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("close reopened SQLCipher-backed store: %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("close reopened SQLCipher connector: %v", err)
	}

	afterForget, afterForgetConnector := openPrivatePersonalSyntheticStore(t, ctx, path, key)
	afterForgetSnapshot, err := afterForget.Snapshot(ctx)
	if err != nil || afterForgetSnapshot.StoreID != storeID || afterForgetSnapshot.Revision != 2 || len(afterForgetSnapshot.Items) != 0 {
		t.Fatalf("Snapshot(after forget and restart) = %+v, error %v; want forgotten item to remain absent", afterForgetSnapshot, err)
	}
	if retainedSource, err := afterForget.LoadCapturedSource(ctx, integrationSyntheticOwner, fingerprint, sourceRef); err != nil ||
		retainedSource.SHA256 != source.SHA256 || string(retainedSource.RawResponse) != string(raw) {
		t.Fatalf("LoadCapturedSource(after forgetting Passport context) = %+v, error %v; source retention changed unexpectedly", retainedSource, err)
	}
	if err := afterForget.Close(); err != nil {
		t.Fatalf("close SQLCipher store after forget recovery: %v", err)
	}
	if err := afterForgetConnector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector after forget recovery: %v", err)
	}

	wrongKey := append([]byte(nil), key...)
	wrongKey[0] ^= 0xff
	defer wipe(wrongKey)
	if bytes.Equal(wrongKey, key) {
		t.Fatal("synthetic wrong-key fixture unexpectedly matched the accepted test key")
	}
	wrongConnector, err := NewConnector(path, wrongKey)
	if err != nil {
		t.Fatalf("NewConnector(wrong synthetic key): %v", err)
	}
	wrongDB := sql.OpenDB(wrongConnector)
	_, err = privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: wrongDB, SyntheticOnly: true})
	if !errors.Is(err, privatepersonal.ErrLocked) {
		t.Fatalf("Open(wrong synthetic key) error = %v, want fail-closed ErrLocked", err)
	}
	if err := wrongDB.Close(); err != nil {
		t.Fatalf("close wrong-key SQLCipher database: %v", err)
	}
	if err := wrongConnector.Close(); err != nil {
		t.Fatalf("close wrong-key SQLCipher connector: %v", err)
	}
}

func openPrivatePersonalSyntheticStore(t *testing.T, ctx context.Context, path string, key []byte) (privatepersonal.Store, *Connector) {
	t.Helper()
	connector, err := NewConnector(path, key)
	if err != nil {
		t.Fatalf("NewConnector(synthetic privatepersonal): %v", err)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	store, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: db, SyntheticOnly: true})
	if err != nil {
		_ = db.Close()
		_ = connector.Close()
		t.Fatalf("privatepersonal.Open(synthetic SQLCipher connector): %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close synthetic privatepersonal store: %v", err)
		}
		if err := connector.Close(); err != nil {
			t.Errorf("close synthetic SQLCipher connector: %v", err)
		}
	})
	return store, connector
}
