package privatepersonal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

func TestProtectedMailboxStorePersistsScopesAndDisconnectPreservesSources(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic-mailbox.db")
	store := openSyntheticStore(t, openTestDatabase(t, path))
	account := syntheticGmailAccount(strings.Repeat("a", 64))
	if err := store.SaveConnectedAccount(ctx, syntheticOwner, account); err != nil {
		t.Fatalf("SaveConnectedAccount(synthetic): %v", err)
	}
	if got, err := store.LoadConnectedAccount(ctx, syntheticOwner); err != nil || !reflect.DeepEqual(got, account) {
		t.Fatalf("LoadConnectedAccount() = %+v, error %v; want %+v", got, err, account)
	}
	status, err := store.Status(ctx)
	if err != nil || status.RealDataImportAllowed {
		t.Fatalf("Status() = %+v, error %v; want real-data import disabled", status, err)
	}

	cursor := syntheticGmailCursor(account.Fingerprint)
	if err := store.SavePageCursor(ctx, syntheticOwner, cursor); err != nil {
		t.Fatalf("SavePageCursor(synthetic): %v", err)
	}
	gotCursor, err := store.LoadPageCursor(ctx, syntheticOwner, cursor.OwnerSessionID, account.Fingerprint, cursor.Handle)
	if err != nil || !reflect.DeepEqual(gotCursor, cursor) {
		t.Fatalf("LoadPageCursor() = %+v, error %v; want %+v", gotCursor, err, cursor)
	}
	reboundCursor := cursor
	reboundCursor.ProviderPageToken = "different-page-token"
	if err := store.SavePageCursor(ctx, syntheticOwner, reboundCursor); !errors.Is(err, gmail.ErrSelectionHandleInvalid) {
		t.Fatalf("SavePageCursor(reused handle with changed token) error = %v, want ErrSelectionHandleInvalid", err)
	}
	expiredCursor := cursor
	expiredCursor.Handle = "expired-page-handle"
	expiredCursor.ExpiresAt = time.Now().Add(-time.Minute)
	expiredPayload, err := encodeGmailPayload(expiredCursor)
	if err != nil {
		t.Fatalf("encode expired synthetic cursor: %v", err)
	}
	if _, err := store.conn.ExecContext(ctx, "INSERT INTO bhg_private_personal_gmail_page_cursors(owner_id, session_id, account_fingerprint, handle, payload) VALUES (?, ?, ?, ?, ?)", syntheticOwner, expiredCursor.OwnerSessionID, account.Fingerprint, expiredCursor.Handle, expiredPayload); err != nil {
		t.Fatalf("seed expired synthetic cursor: %v", err)
	}
	if _, err := store.LoadPageCursor(ctx, syntheticOwner, expiredCursor.OwnerSessionID, account.Fingerprint, expiredCursor.Handle); !errors.Is(err, gmail.ErrHistoryCursorExpired) {
		t.Fatalf("LoadPageCursor(expired) error = %v, want ErrHistoryCursorExpired", err)
	}

	selected := gmail.SelectedThread{
		OwnerSessionID: cursor.OwnerSessionID, AccountFingerprint: account.Fingerprint,
		ProviderThreadID: "thread-synthetic-1", Selection: cursor.Selection, ExpiresAt: cursor.ExpiresAt,
	}
	if err := store.SaveThreadSelection(ctx, syntheticOwner, cursor.OwnerSessionID, account.Fingerprint, "thread-handle-1", selected); err != nil {
		t.Fatalf("SaveThreadSelection(synthetic): %v", err)
	}
	gotSelected, err := store.LoadThreadSelection(ctx, syntheticOwner, cursor.OwnerSessionID, account.Fingerprint, "thread-handle-1")
	if err != nil || !reflect.DeepEqual(gotSelected, selected) {
		t.Fatalf("LoadThreadSelection() = %+v, error %v; want %+v", gotSelected, err, selected)
	}
	reboundSelection := selected
	reboundSelection.ProviderThreadID = "another-thread"
	if err := store.SaveThreadSelection(ctx, syntheticOwner, cursor.OwnerSessionID, account.Fingerprint, "thread-handle-1", reboundSelection); !errors.Is(err, gmail.ErrSelectionHandleInvalid) {
		t.Fatalf("SaveThreadSelection(reused handle for another thread) error = %v, want ErrSelectionHandleInvalid", err)
	}

	source := syntheticGmailSource(account.Fingerprint, "thread-synthetic-1", "message-synthetic-1", []byte(`{"thread":"synthetic","body":"fixture only"}`))
	if err := store.SetAccountPermission(ctx, syntheticOwner, account.Fingerprint, gmail.PermissionReconsentRequired); err != nil {
		t.Fatalf("SetAccountPermission(reconsent): %v", err)
	}
	revokedAccount, err := store.LoadConnectedAccount(ctx, syntheticOwner)
	if err != nil || revokedAccount.Permission != gmail.PermissionReconsentRequired || !reflect.DeepEqual(revokedAccount.History, gmail.HistoryState{}) {
		t.Fatalf("LoadConnectedAccount(after reconsent required) = %+v, error %v; want permission state with provider history withheld", revokedAccount, err)
	}
	if _, err := store.LoadHistoryState(ctx, syntheticOwner, account.Fingerprint); !errors.Is(err, gmail.ErrPermissionDenied) {
		t.Fatalf("LoadHistoryState(after permission revocation) error = %v, want ErrPermissionDenied", err)
	}
	if _, err := store.LoadPageCursor(ctx, syntheticOwner, cursor.OwnerSessionID, account.Fingerprint, cursor.Handle); !errors.Is(err, gmail.ErrPermissionDenied) {
		t.Fatalf("LoadPageCursor(after permission revocation) error = %v, want ErrPermissionDenied", err)
	}
	if _, err := store.LoadThreadSelection(ctx, syntheticOwner, cursor.OwnerSessionID, account.Fingerprint, "thread-handle-1"); !errors.Is(err, gmail.ErrPermissionDenied) {
		t.Fatalf("LoadThreadSelection(after permission revocation) error = %v, want ErrPermissionDenied", err)
	}
	if _, _, err := store.SaveCapturedSource(ctx, syntheticOwner, source); !errors.Is(err, gmail.ErrPermissionDenied) {
		t.Fatalf("SaveCapturedSource(after permission revocation) error = %v, want ErrPermissionDenied", err)
	}
	if err := store.SetAccountPermission(ctx, syntheticOwner, account.Fingerprint, gmail.PermissionConnected); err != nil {
		t.Fatalf("SetAccountPermission(restore synthetic fixture): %v", err)
	}
	sourceRef, duplicate, err := store.SaveCapturedSource(ctx, syntheticOwner, source)
	if err != nil || duplicate || !validHandle(sourceRef) {
		t.Fatalf("SaveCapturedSource(first) = ref %q duplicate %t error %v; want new opaque reference", sourceRef, duplicate, err)
	}
	repeatedRef, duplicate, err := store.SaveCapturedSource(ctx, syntheticOwner, source)
	if err != nil || !duplicate || repeatedRef != sourceRef {
		t.Fatalf("SaveCapturedSource(duplicate) = ref %q duplicate %t error %v; want same ref and duplicate=true", repeatedRef, duplicate, err)
	}
	changedProjection := source
	changedProjection.DisplayMessages = cloneGmailMessages(source.DisplayMessages)
	changedProjection.DisplayMessages[0].BodyText = "changed projection must not replace immutable record"
	projectionRef, duplicate, err := store.SaveCapturedSource(ctx, syntheticOwner, changedProjection)
	if err != nil || !duplicate || projectionRef != sourceRef {
		t.Fatalf("SaveCapturedSource(changed duplicate projection) = ref %q duplicate %t error %v; want existing immutable ref", projectionRef, duplicate, err)
	}
	summaries, err := store.ListCapturedSources(ctx, syntheticOwner, 10)
	if err != nil || len(summaries) != 1 || summaries[0].SourceRef != sourceRef ||
		summaries[0].AccountFingerprint != account.Fingerprint || summaries[0].SHA256 != source.SHA256 ||
		summaries[0].ByteLength != int64(len(source.RawResponse)) || summaries[0].MessageCount != 1 {
		t.Fatalf("ListCapturedSources() = %+v, error %v; want one bounded text-free summary", summaries, err)
	}
	summaryJSON, err := json.Marshal(summaries[0])
	if err != nil {
		t.Fatalf("marshal captured-source summary: %v", err)
	}
	for _, privateValue := range []string{"synthetic@example.test", "thread-synthetic-1", "message-synthetic-1", "fixture only"} {
		if bytes.Contains(summaryJSON, []byte(privateValue)) {
			t.Errorf("ListCapturedSources() exposed private value %q in summary JSON %s", privateValue, summaryJSON)
		}
	}
	loaded, err := store.LoadCapturedSource(ctx, syntheticOwner, account.Fingerprint, sourceRef)
	if err != nil || !reflect.DeepEqual(loaded, source) {
		t.Fatalf("LoadCapturedSource() = %+v, error %v; want exact source bytes and metadata", loaded, err)
	}
	loaded.RawResponse[0] = 'X'
	loaded.DisplayMessages[0].BodyText = "caller mutation"
	again, err := store.LoadCapturedSource(ctx, syntheticOwner, account.Fingerprint, sourceRef)
	if err != nil || !bytes.Equal(again.RawResponse, source.RawResponse) || again.DisplayMessages[0].BodyText != source.DisplayMessages[0].BodyText {
		t.Fatalf("LoadCapturedSource(after caller mutation) = %+v, error %v; persisted source changed", again, err)
	}
	if _, err := store.LoadCapturedSource(ctx, "sid:S-1-5-21-9-8-7-1002", account.Fingerprint, sourceRef); !errors.Is(err, gmail.ErrSourceNotFound) {
		t.Fatalf("LoadCapturedSource(other owner) error = %v, want ErrSourceNotFound", err)
	}
	if _, err := store.LoadCapturedSource(ctx, syntheticOwner, strings.Repeat("b", 64), sourceRef); !errors.Is(err, gmail.ErrSourceNotFound) {
		t.Fatalf("LoadCapturedSource(other account) error = %v, want ErrSourceNotFound", err)
	}
	if _, err := store.LoadPageCursor(ctx, syntheticOwner, "other-session", account.Fingerprint, cursor.Handle); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("LoadPageCursor(other session) error = %v, want ErrNotFound", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close(before restart recovery): %v", err)
	}

	reopened := openSyntheticStore(t, openTestDatabase(t, path))
	recoveredAccount, err := reopened.LoadConnectedAccount(ctx, syntheticOwner)
	if err != nil || !reflect.DeepEqual(recoveredAccount, account) {
		t.Fatalf("LoadConnectedAccount(after reopen) = %+v, error %v; want persisted account and history", recoveredAccount, err)
	}
	if recovered, err := reopened.LoadPageCursor(ctx, syntheticOwner, cursor.OwnerSessionID, account.Fingerprint, cursor.Handle); err != nil || !reflect.DeepEqual(recovered, cursor) {
		t.Fatalf("LoadPageCursor(after reopen) = %+v, error %v; want persisted cursor", recovered, err)
	}
	if recovered, err := reopened.LoadThreadSelection(ctx, syntheticOwner, cursor.OwnerSessionID, account.Fingerprint, "thread-handle-1"); err != nil || !reflect.DeepEqual(recovered, selected) {
		t.Fatalf("LoadThreadSelection(after reopen) = %+v, error %v; want persisted selection", recovered, err)
	}
	if recovered, err := reopened.LoadCapturedSource(ctx, syntheticOwner, account.Fingerprint, sourceRef); err != nil || !reflect.DeepEqual(recovered, source) {
		t.Fatalf("LoadCapturedSource(after reopen) = %+v, error %v; want exact persisted source", recovered, err)
	}

	if err := reopened.ClearConnectionState(ctx, syntheticOwner, account.Fingerprint); err != nil {
		t.Fatalf("ClearConnectionState(synthetic disconnect): %v", err)
	}
	if _, err := reopened.LoadConnectedAccount(ctx, syntheticOwner); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("LoadConnectedAccount(after disconnect) error = %v, want ErrNotFound", err)
	}
	if _, err := reopened.LoadPageCursor(ctx, syntheticOwner, cursor.OwnerSessionID, account.Fingerprint, cursor.Handle); !errors.Is(err, gmail.ErrNotConnected) {
		t.Fatalf("LoadPageCursor(after disconnect) error = %v, want ErrNotConnected", err)
	}
	for _, table := range []string{"bhg_private_personal_gmail_accounts", "bhg_private_personal_gmail_history", "bhg_private_personal_gmail_page_cursors", "bhg_private_personal_gmail_thread_selections"} {
		var rows int
		if err := reopened.conn.QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE owner_id = ? AND account_fingerprint = ?", syntheticOwner, account.Fingerprint).Scan(&rows); err != nil || rows != 0 {
			t.Errorf("disconnect retained %d rows in %s, error %v; want zero connector-state rows", rows, table, err)
		}
	}
	if recovered, err := reopened.LoadCapturedSource(ctx, syntheticOwner, account.Fingerprint, sourceRef); err != nil || !reflect.DeepEqual(recovered, source) {
		t.Fatalf("LoadCapturedSource(after disconnect) = %+v, error %v; disconnect must preserve captured sources", recovered, err)
	}
}

func TestProtectedMailboxStoreRejectsMessageReferenceTamperingOnReadback(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "synthetic-message-ref.db")))
	account := syntheticGmailAccount(strings.Repeat("e", 64))
	if err := store.SaveConnectedAccount(ctx, syntheticOwner, account); err != nil {
		t.Fatalf("SaveConnectedAccount(synthetic): %v", err)
	}
	source := syntheticGmailSource(account.Fingerprint, "thread-ref-1", "message-ref-1", []byte(`{"thread":"synthetic-ref","body":"fixture only"}`))
	ref, _, err := store.SaveCapturedSource(ctx, syntheticOwner, source)
	if err != nil {
		t.Fatalf("SaveCapturedSource(synthetic): %v", err)
	}
	var payload []byte
	if err := store.conn.QueryRowContext(ctx, "SELECT metadata FROM bhg_private_personal_gmail_sources WHERE source_ref = ?", ref).Scan(&payload); err != nil {
		t.Fatalf("read synthetic stored source metadata: %v", err)
	}
	metadata, err := decodeGmailPayload[gmailSourceMetadata](payload)
	if err != nil {
		t.Fatalf("decode synthetic stored metadata: %v", err)
	}
	metadata.DisplayMessages[0].MessageRef = "gm-msg-" + strings.Repeat("0", 64)
	tampered, err := encodeGmailPayload(metadata)
	if err != nil {
		t.Fatalf("encode tampered synthetic metadata: %v", err)
	}
	if _, err := store.conn.ExecContext(ctx, "UPDATE bhg_private_personal_gmail_sources SET metadata = ? WHERE source_ref = ?", tampered, ref); err != nil {
		t.Fatalf("inject mismatched synthetic message reference: %v", err)
	}
	if _, err := store.LoadCapturedSource(ctx, syntheticOwner, account.Fingerprint, ref); !errors.Is(err, ErrCorruptStore) {
		t.Fatalf("LoadCapturedSource(tampered message ref) error = %v, want ErrCorruptStore", err)
	}
}

func TestProtectedMailboxStoreDerivesLegacyMessageRefsWithoutRewritingSource(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "synthetic-message-ref-legacy.db")))
	account := syntheticGmailAccount(strings.Repeat("f", 64))
	if err := store.SaveConnectedAccount(ctx, syntheticOwner, account); err != nil {
		t.Fatalf("SaveConnectedAccount(synthetic): %v", err)
	}
	source := syntheticGmailSource(account.Fingerprint, "thread-legacy-ref-1", "message-legacy-ref-1", []byte(`{"thread":"legacy-synthetic","body":"fixture only"}`))
	ref, _, err := store.SaveCapturedSource(ctx, syntheticOwner, source)
	if err != nil {
		t.Fatalf("SaveCapturedSource(synthetic): %v", err)
	}

	var payload []byte
	if err := store.conn.QueryRowContext(ctx, "SELECT metadata FROM bhg_private_personal_gmail_sources WHERE source_ref = ?", ref).Scan(&payload); err != nil {
		t.Fatalf("read synthetic stored source metadata: %v", err)
	}
	metadata, err := decodeGmailPayload[gmailSourceMetadata](payload)
	if err != nil {
		t.Fatalf("decode synthetic stored metadata: %v", err)
	}
	for index := range metadata.DisplayMessages {
		metadata.DisplayMessages[index].MessageRef = ""
	}
	legacyPayload, err := encodeGmailPayload(metadata)
	if err != nil {
		t.Fatalf("encode legacy synthetic metadata: %v", err)
	}
	if _, err := store.conn.ExecContext(ctx, "UPDATE bhg_private_personal_gmail_sources SET metadata = ? WHERE source_ref = ?", legacyPayload, ref); err != nil {
		t.Fatalf("seed legacy synthetic metadata: %v", err)
	}

	loaded, err := store.LoadCapturedSource(ctx, syntheticOwner, account.Fingerprint, ref)
	if err != nil {
		t.Fatalf("LoadCapturedSource(legacy synthetic row): %v", err)
	}
	if len(loaded.DisplayMessages) != 1 || loaded.DisplayMessages[0].MessageRef == "" ||
		loaded.DisplayMessages[0].MessageRef != source.DisplayMessages[0].MessageRef {
		t.Fatalf("LoadCapturedSource(legacy synthetic row) reference = %+v, want deterministic source-bound ref %q", loaded.DisplayMessages, source.DisplayMessages[0].MessageRef)
	}

	var unchangedPayload []byte
	if err := store.conn.QueryRowContext(ctx, "SELECT metadata FROM bhg_private_personal_gmail_sources WHERE source_ref = ?", ref).Scan(&unchangedPayload); err != nil {
		t.Fatalf("read legacy metadata after projection load: %v", err)
	}
	unchanged, err := decodeGmailPayload[gmailSourceMetadata](unchangedPayload)
	if err != nil {
		t.Fatalf("decode stored legacy metadata after projection load: %v", err)
	}
	if unchanged.DisplayMessages[0].MessageRef != "" {
		t.Fatal("LoadCapturedSource rewrote the immutable legacy metadata instead of deriving a read projection")
	}
}

func TestProtectedMailboxHistoryCommitIsAtomicAndOptimistic(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "synthetic-history.db")))
	account := syntheticGmailAccount(strings.Repeat("c", 64))
	if err := store.SaveConnectedAccount(ctx, syntheticOwner, account); err != nil {
		t.Fatalf("SaveConnectedAccount(synthetic): %v", err)
	}
	source := syntheticGmailSource(account.Fingerprint, "thread-history-1", "message-history-1", []byte(`{"thread":"history-synthetic","body":"fixture only"}`))
	malformed := account.History
	malformed.SelectionSHA256 = "not-a-sha256"
	if _, err := store.CommitHistoryPage(ctx, syntheticOwner, account.Fingerprint, account.History, malformed, nil); !errors.Is(err, gmail.ErrProviderResponseInvalid) {
		t.Fatalf("CommitHistoryPage(malformed selection digest) error = %v, want provider-response validation error", err)
	}
	next := gmail.HistoryState{StartHistoryID: "history-2", TargetHistoryID: "history-2", SelectionSHA256: strings.Repeat("a", 64)}
	stale := account.History
	stale.PageToken = "different-page"
	if _, err := store.CommitHistoryPage(ctx, syntheticOwner, account.Fingerprint, stale, next, []gmail.SourceRecord{source}); !errors.Is(err, gmail.ErrHistoryCursorMissing) {
		t.Fatalf("CommitHistoryPage(stale expected state) error = %v, want ErrHistoryCursorMissing", err)
	}
	if got, err := store.LoadHistoryState(ctx, syntheticOwner, account.Fingerprint); err != nil || !reflect.DeepEqual(got, account.History) {
		t.Fatalf("LoadHistoryState(after stale commit) = %+v, error %v; want unchanged state", got, err)
	}
	if got, err := store.ListCapturedSources(ctx, syntheticOwner, 10); err != nil || len(got) != 0 {
		t.Fatalf("ListCapturedSources(after stale commit) = %+v, error %v; want no source writes", got, err)
	}

	_, err := store.conn.ExecContext(ctx, "CREATE TRIGGER synthetic_fail_gmail_history BEFORE UPDATE ON bhg_private_personal_gmail_history BEGIN SELECT RAISE(ABORT, 'synthetic history update failure'); END")
	if err != nil {
		t.Fatalf("install synthetic transaction failure trigger: %v", err)
	}
	if _, err := store.CommitHistoryPage(ctx, syntheticOwner, account.Fingerprint, account.History, next, []gmail.SourceRecord{source}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("CommitHistoryPage(triggered failure) error = %v, want ErrUnavailable", err)
	}
	if got, err := store.LoadHistoryState(ctx, syntheticOwner, account.Fingerprint); err != nil || !reflect.DeepEqual(got, account.History) {
		t.Fatalf("LoadHistoryState(after rolled-back page) = %+v, error %v; want unchanged state", got, err)
	}
	if got, err := store.ListCapturedSources(ctx, syntheticOwner, 10); err != nil || len(got) != 0 {
		t.Fatalf("ListCapturedSources(after rolled-back page) = %+v, error %v; want source insert rolled back", got, err)
	}
	if _, err := store.conn.ExecContext(ctx, "DROP TRIGGER synthetic_fail_gmail_history"); err != nil {
		t.Fatalf("remove synthetic transaction failure trigger: %v", err)
	}

	duplicates, err := store.CommitHistoryPage(ctx, syntheticOwner, account.Fingerprint, account.History, next, []gmail.SourceRecord{source})
	if err != nil || duplicates != 0 {
		t.Fatalf("CommitHistoryPage(valid page) duplicates=%d error=%v; want one committed new source", duplicates, err)
	}
	if got, err := store.LoadHistoryState(ctx, syntheticOwner, account.Fingerprint); err != nil || !reflect.DeepEqual(got, next) {
		t.Fatalf("LoadHistoryState(after valid page) = %+v, error %v; want next state", got, err)
	}
	advanced := gmail.HistoryState{StartHistoryID: "history-3", TargetHistoryID: "history-3", SelectionSHA256: strings.Repeat("a", 64)}
	duplicates, err = store.CommitHistoryPage(ctx, syntheticOwner, account.Fingerprint, next, advanced, []gmail.SourceRecord{source})
	if err != nil || duplicates != 1 {
		t.Fatalf("CommitHistoryPage(duplicate source) duplicates=%d error=%v; want duplicate count 1", duplicates, err)
	}
	if got, err := store.ListCapturedSources(ctx, syntheticOwner, 10); err != nil || len(got) != 1 {
		t.Fatalf("ListCapturedSources(after duplicate commit) = %+v, error %v; want one immutable source row", got, err)
	}
}

const syntheticOwner = "sid:S-1-5-21-100-200-300-1001"

func syntheticGmailAccount(fingerprint string) gmail.StoredAccount {
	return gmail.StoredAccount{
		Email: "synthetic@example.test", Fingerprint: fingerprint, Permission: gmail.PermissionConnected,
		ConnectedAt: time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC),
		History:     gmail.HistoryState{StartHistoryID: "history-1", TargetHistoryID: "history-1"},
	}
}

func syntheticGmailCursor(fingerprint string) gmail.PageCursor {
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	return gmail.PageCursor{
		Handle: "page-handle-1", OwnerSessionID: "session-synthetic-1", AccountFingerprint: fingerprint,
		Selection:         gmail.Selection{After: now.Add(-24 * time.Hour), Before: now, MaxThreads: gmail.DefaultPageSize, AttachmentPolicy: "excluded"},
		ProviderPageToken: "synthetic-page-token", ListedTotal: 1, ExpiresAt: time.Date(2099, 11, 3, 13, 0, 0, 0, time.UTC),
	}
}

func syntheticGmailSource(fingerprint, threadID, messageID string, raw []byte) gmail.SourceRecord {
	digest := sha256.Sum256(raw)
	source := gmail.SourceRecord{
		ProviderID: gmail.ProviderID, AccountFingerprint: fingerprint, ProviderThreadID: threadID,
		ProviderMessageIDs: []string{messageID}, RetrievedAt: time.Date(2026, 11, 3, 12, 1, 0, 0, time.UTC),
		SHA256: hex.EncodeToString(digest[:]), RawResponse: append([]byte(nil), raw...),
		DisplayMessages: []gmail.MessageView{{From: "synthetic sender", Subject: "Synthetic fixture", BodyText: "fixture only"}},
	}
	if err := gmail.BindMessageRefs(&source); err != nil {
		panic(err)
	}
	return source
}
