package privatepersonal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestForgetCapturedGmailSourceRemovesOnlyExactBoundData(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "synthetic-source-forget.db")))
	targetAccount := syntheticGmailAccount(strings.Repeat("a", 64))
	if err := store.SaveConnectedAccount(ctx, syntheticOwner, targetAccount); err != nil {
		t.Fatalf("SaveConnectedAccount(target synthetic): %v", err)
	}
	targetSource := syntheticGmailSource(targetAccount.Fingerprint, "thread-forget-target", "message-forget-target", []byte(`{"body":"target synthetic"}`))
	targetRef := saveForgetSource(t, store, syntheticOwner, targetSource)
	otherSource := syntheticGmailSource(targetAccount.Fingerprint, "thread-forget-other", "message-forget-other", []byte(`{"body":"other synthetic"}`))
	otherRef := saveForgetSource(t, store, syntheticOwner, otherSource)
	matchingItem := createForgetContinuityItem(t, store, targetRef, targetSource, 2, nil)
	unrelatedItem := createForgetContinuityItem(t, store, otherRef, otherSource, 1, nil)
	ownerNote := createForgetPlainContinuityItem(t, store, "Unrelated owner note")
	snapshot, err := store.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot(before source forget): %v", err)
	}

	result, err := store.ForgetCapturedGmailSource(ctx, snapshot.StoreID, snapshot.Revision, syntheticOwner, targetAccount.Fingerprint, targetRef)
	if err != nil {
		t.Fatalf("ForgetCapturedGmailSource(exact target): %v, want nil", err)
	}
	if result.SourceRef != targetRef || !result.SourceRemoved || !result.SourceAbsentFromActiveStore ||
		result.ContinuityVersionsRemoved != 2 || result.ContinuityItemsRemoved != 1 || result.Revision != snapshot.Revision+1 ||
		result.Scope != "active_store_only" || result.ProviderMessageDeleted ||
		result.BackupClaim != "not_managed_or_verified" || result.ErasureClaim != "not_securely_erased" {
		t.Fatalf("ForgetCapturedGmailSource(result) = %+v, want exact active-store-only removal and explicit non-claims", result)
	}
	if _, err := store.LoadCapturedSource(ctx, syntheticOwner, targetAccount.Fingerprint, targetRef); !errors.Is(err, gmail.ErrSourceNotFound) {
		t.Errorf("LoadCapturedSource(forgotten target) error = %v, want ErrSourceNotFound", err)
	}
	if _, err := store.LoadCapturedSource(ctx, syntheticOwner, targetAccount.Fingerprint, otherRef); err != nil {
		t.Errorf("LoadCapturedSource(unrelated account source) error = %v, want retained source", err)
	}
	after, err := store.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot(after source forget): %v", err)
	}
	if after.StoreID != snapshot.StoreID || after.Revision != result.Revision || len(after.Items) != 2 {
		t.Fatalf("Snapshot(after source forget) = store=%q revision=%d items=%d, want store=%q revision=%d and two unrelated items", after.StoreID, after.Revision, len(after.Items), snapshot.StoreID, result.Revision)
	}
	if !hasContinuityItem(after.Items, unrelatedItem.ID) || !hasContinuityItem(after.Items, ownerNote.ID) || hasContinuityItem(after.Items, matchingItem.ID) {
		t.Fatalf("Snapshot(after source forget) item IDs = %v, want unrelated items %q/%q retained and derived item %q removed", continuityItemIDs(after.Items), unrelatedItem.ID, ownerNote.ID, matchingItem.ID)
	}
}

func TestForgetCapturedGmailSourceRejectsWrongBindingStaleAndAbsent(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "synthetic-source-forget-binding.db")))
	account := syntheticGmailAccount(strings.Repeat("b", 64))
	if err := store.SaveConnectedAccount(ctx, syntheticOwner, account); err != nil {
		t.Fatalf("SaveConnectedAccount(synthetic): %v", err)
	}
	source := syntheticGmailSource(account.Fingerprint, "thread-binding", "message-binding", []byte(`{"body":"binding synthetic"}`))
	ref := saveForgetSource(t, store, syntheticOwner, source)
	item := createForgetContinuityItem(t, store, ref, source, 1, nil)
	snapshot, err := store.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot(before rejected forgets): %v", err)
	}
	wrongBindings := []struct {
		name        string
		ownerID     string
		fingerprint string
	}{
		{name: "wrong owner", ownerID: "sid:S-1-5-21-999-999-999-999", fingerprint: account.Fingerprint},
		{name: "wrong account", ownerID: syntheticOwner, fingerprint: strings.Repeat("c", 64)},
	}
	for _, test := range wrongBindings {
		t.Run(test.name, func(t *testing.T) {
			_, err := store.ForgetCapturedGmailSource(ctx, snapshot.StoreID, snapshot.Revision, test.ownerID, test.fingerprint, ref)
			if !errors.Is(err, gmail.ErrSourceNotFound) {
				t.Fatalf("ForgetCapturedGmailSource(%s) error = %v, want indistinguishable ErrSourceNotFound", test.name, err)
			}
		})
	}
	if _, err := store.ForgetCapturedGmailSource(ctx, "pp-00000000000000000000000000000000", snapshot.Revision, syntheticOwner, account.Fingerprint, ref); !errors.Is(err, ErrStoreMismatch) {
		t.Fatalf("ForgetCapturedGmailSource(wrong store identity) error = %v, want ErrStoreMismatch", err)
	}
	if _, err := store.ForgetCapturedGmailSource(ctx, snapshot.StoreID, snapshot.Revision-1, syntheticOwner, account.Fingerprint, ref); !errors.Is(err, agentcontext.ErrContinuityStale) {
		t.Fatalf("ForgetCapturedGmailSource(stale revision) error = %v, want ErrContinuityStale", err)
	}
	if _, err := store.ForgetCapturedGmailSource(ctx, snapshot.StoreID, snapshot.Revision, syntheticOwner, account.Fingerprint, "absent-source-reference"); !errors.Is(err, gmail.ErrSourceNotFound) {
		t.Fatalf("ForgetCapturedGmailSource(absent source) error = %v, want ErrSourceNotFound", err)
	}
	after, err := store.Snapshot(ctx)
	if err != nil || after.StoreID != snapshot.StoreID || after.Revision != snapshot.Revision || !hasContinuityItem(after.Items, item.ID) {
		t.Fatalf("Snapshot(after rejected forgets) = %+v, error %v; want unchanged source-linked state", after, err)
	}
	if _, err := store.LoadCapturedSource(ctx, syntheticOwner, account.Fingerprint, ref); err != nil {
		t.Fatalf("LoadCapturedSource(after rejected forgets) = %v, want source retained", err)
	}
}

func TestForgetCapturedGmailSourceMixedProvenanceIsOwnerConflict(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "synthetic-source-forget-mixed.db")))
	account := syntheticGmailAccount(strings.Repeat("d", 64))
	if err := store.SaveConnectedAccount(ctx, syntheticOwner, account); err != nil {
		t.Fatalf("SaveConnectedAccount(synthetic): %v", err)
	}
	target := syntheticGmailSource(account.Fingerprint, "thread-mixed-target", "message-mixed-target", []byte(`{"body":"target synthetic"}`))
	targetRef := saveForgetSource(t, store, syntheticOwner, target)
	other := syntheticGmailSource(account.Fingerprint, "thread-mixed-other", "message-mixed-other", []byte(`{"body":"other synthetic"}`))
	otherRef := saveForgetSource(t, store, syntheticOwner, other)
	otherProvenance := forgetProvenance(otherRef, other)
	item := createForgetContinuityItem(t, store, targetRef, target, 2, otherProvenance)
	snapshot, err := store.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot(before mixed-source forget): %v", err)
	}
	_, err = store.ForgetCapturedGmailSource(ctx, snapshot.StoreID, snapshot.Revision, syntheticOwner, account.Fingerprint, targetRef)
	var conflict *GmailSourceForgetConflictError
	if !errors.Is(err, ErrGmailSourceForgetConflict) || !errors.As(err, &conflict) || conflict.ContinuityItemID != item.ID {
		t.Fatalf("ForgetCapturedGmailSource(mixed provenance) error = %#v, want typed conflict for item %q", err, item.ID)
	}
	after, err := store.Snapshot(ctx)
	if err != nil || after.StoreID != snapshot.StoreID || after.Revision != snapshot.Revision || len(after.Items) != 1 || !hasContinuityItem(after.Items, item.ID) {
		t.Fatalf("Snapshot(after mixed-source conflict) = %+v, error %v; want unchanged mixed item", after, err)
	}
	if _, err := store.LoadCapturedSource(ctx, syntheticOwner, account.Fingerprint, targetRef); err != nil {
		t.Fatalf("LoadCapturedSource(after mixed-source conflict) = %v, want source retained", err)
	}
}

func TestForgetCapturedGmailSourceFailureRollsBackSourceAndContext(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "synthetic-source-forget-rollback.db")))
	account := syntheticGmailAccount(strings.Repeat("e", 64))
	if err := store.SaveConnectedAccount(ctx, syntheticOwner, account); err != nil {
		t.Fatalf("SaveConnectedAccount(synthetic): %v", err)
	}
	source := syntheticGmailSource(account.Fingerprint, "thread-rollback", "message-rollback", []byte(`{"body":"rollback synthetic"}`))
	ref := saveForgetSource(t, store, syntheticOwner, source)
	item := createForgetContinuityItem(t, store, ref, source, 1, nil)
	snapshot, err := store.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot(before injected failure): %v", err)
	}
	if _, err := store.conn.ExecContext(ctx, `CREATE TRIGGER synthetic_fail_source_forget BEFORE DELETE ON bhg_private_personal_continuity
		BEGIN SELECT RAISE(ABORT, 'synthetic source-forget failure'); END`); err != nil {
		t.Fatalf("create synthetic rollback trigger: %v", err)
	}
	if _, err := store.ForgetCapturedGmailSource(ctx, snapshot.StoreID, snapshot.Revision, syntheticOwner, account.Fingerprint, ref); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("ForgetCapturedGmailSource(injected Continuity delete failure) error = %v, want ErrUnavailable", err)
	}
	if _, err := store.LoadCapturedSource(ctx, syntheticOwner, account.Fingerprint, ref); err != nil {
		t.Errorf("LoadCapturedSource(after rolled-back forget) = %v, want source restored", err)
	}
	after, err := store.Snapshot(ctx)
	if err != nil || after.StoreID != snapshot.StoreID || after.Revision != snapshot.Revision || !hasContinuityItem(after.Items, item.ID) {
		t.Fatalf("Snapshot(after rolled-back forget) = %+v, error %v; want original context and revision", after, err)
	}
}

func TestForgetCapturedGmailSourceFailsClosedOnCorruptSourceOrContinuity(t *testing.T) {
	ctx := context.Background()
	t.Run("corrupt source", func(t *testing.T) {
		store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "synthetic-source-forget-corrupt-source.db")))
		account := syntheticGmailAccount(strings.Repeat("f", 64))
		if err := store.SaveConnectedAccount(ctx, syntheticOwner, account); err != nil {
			t.Fatalf("SaveConnectedAccount(synthetic): %v", err)
		}
		source := syntheticGmailSource(account.Fingerprint, "thread-corrupt-source", "message-corrupt-source", []byte(`{"body":"corrupt source fixture"}`))
		ref := saveForgetSource(t, store, syntheticOwner, source)
		snapshot, err := store.Snapshot(ctx)
		if err != nil {
			t.Fatalf("Snapshot(before corrupt-source forget): %v", err)
		}
		if _, err := store.conn.ExecContext(ctx, `UPDATE bhg_private_personal_gmail_sources SET raw_response = ? WHERE source_ref = ?`, []byte(`{"body":"tampered"}`), ref); err != nil {
			t.Fatalf("tamper synthetic source row: %v", err)
		}
		if _, err := store.ForgetCapturedGmailSource(ctx, snapshot.StoreID, snapshot.Revision, syntheticOwner, account.Fingerprint, ref); !errors.Is(err, ErrCorruptStore) {
			t.Fatalf("ForgetCapturedGmailSource(corrupt source) error = %v, want ErrCorruptStore", err)
		}
		var count int
		if err := store.conn.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_gmail_sources WHERE owner_id = ? AND account_fingerprint = ? AND source_ref = ?`, syntheticOwner, account.Fingerprint, ref).Scan(&count); err != nil || count != 1 {
			t.Fatalf("source rows after rejected corrupt-source forget = %d, error %v; want original corrupt row retained for recovery", count, err)
		}
	})

	t.Run("corrupt Continuity provenance", func(t *testing.T) {
		store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "synthetic-source-forget-corrupt-context.db")))
		account := syntheticGmailAccount(strings.Repeat("1", 64))
		if err := store.SaveConnectedAccount(ctx, syntheticOwner, account); err != nil {
			t.Fatalf("SaveConnectedAccount(synthetic): %v", err)
		}
		source := syntheticGmailSource(account.Fingerprint, "thread-corrupt-context", "message-corrupt-context", []byte(`{"body":"corrupt context fixture"}`))
		ref := saveForgetSource(t, store, syntheticOwner, source)
		item := createForgetContinuityItem(t, store, ref, source, 1, nil)
		snapshot, err := store.Snapshot(ctx)
		if err != nil {
			t.Fatalf("Snapshot(before corrupt-context forget): %v", err)
		}
		var payload []byte
		if err := store.conn.QueryRowContext(ctx, `SELECT payload FROM bhg_private_personal_continuity WHERE item_id = ?`, item.ID).Scan(&payload); err != nil {
			t.Fatalf("read synthetic continuity payload: %v", err)
		}
		corrupt, err := decodeContinuityItem(payload)
		if err != nil {
			t.Fatalf("decode synthetic continuity payload: %v", err)
		}
		wrongSourceDigest := strings.Repeat("0", 64)
		if wrongSourceDigest == source.SHA256 {
			wrongSourceDigest = strings.Repeat("1", 64)
		}
		corrupt.Versions[0].Provenance.SourceSHA256 = wrongSourceDigest
		corruptPayload, err := encodeContinuityItem(corrupt)
		if err != nil {
			t.Fatalf("encode synthetic mismatched provenance: %v", err)
		}
		if _, err := store.conn.ExecContext(ctx, `UPDATE bhg_private_personal_continuity SET payload = ? WHERE item_id = ?`, corruptPayload, item.ID); err != nil {
			t.Fatalf("inject mismatched synthetic provenance: %v", err)
		}
		if _, err := store.ForgetCapturedGmailSource(ctx, snapshot.StoreID, snapshot.Revision, syntheticOwner, account.Fingerprint, ref); !errors.Is(err, ErrCorruptStore) {
			t.Fatalf("ForgetCapturedGmailSource(mismatched Continuity provenance) error = %v, want ErrCorruptStore", err)
		}
		if _, err := store.LoadCapturedSource(ctx, syntheticOwner, account.Fingerprint, ref); err != nil {
			t.Errorf("LoadCapturedSource(after corrupt-context failure) = %v, want source retained", err)
		}
	})
}

func saveForgetSource(t *testing.T, store *store, ownerID string, source gmail.SourceRecord) string {
	t.Helper()
	ref, duplicate, err := store.SaveCapturedSource(context.Background(), ownerID, source)
	if err != nil || duplicate || !validHandle(ref) {
		t.Fatalf("SaveCapturedSource(%q) = ref %q duplicate %t error %v, want a new synthetic source", source.ProviderThreadID, ref, duplicate, err)
	}
	return ref
}

func createForgetContinuityItem(t *testing.T, store *store, sourceRef string, source gmail.SourceRecord, versionCount int, latestProvenance *agentcontext.ContinuityProvenance) agentcontext.ContinuityItem {
	t.Helper()
	snapshot, err := store.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot(before create source-derived item): %v", err)
	}
	input := agentcontext.ContinuityInput{
		Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic source-derived note", Body: "Synthetic reviewed source text", Topic: "test",
			Provenance: forgetProvenance(sourceRef, source),
		},
	}
	item, revision, err := store.CreateBound(context.Background(), snapshot.StoreID, snapshot.Revision, input)
	if err != nil {
		t.Fatalf("CreateBound(source-derived synthetic item) = revision %d error %v, want created item", revision, err)
	}
	if versionCount < 1 {
		t.Fatalf("createForgetContinuityItem(versionCount=%d), want at least one version", versionCount)
	}
	for version := 2; version <= versionCount; version++ {
		provenance := (*agentcontext.ContinuityProvenance)(nil)
		if version == versionCount && latestProvenance != nil {
			provenance = latestProvenance
		}
		item, revision, err = store.Revise(context.Background(), snapshot.StoreID, revision, item.ID, agentcontext.ContinuityVersionInput{
			Title: "Synthetic source-derived revision", Body: "Synthetic reviewed source revision", Topic: "test", Provenance: provenance,
		})
		if err != nil {
			t.Fatalf("Revise(source-derived synthetic item, version=%d) error = %v, want appended version", version, err)
		}
	}
	return item
}

func createForgetPlainContinuityItem(t *testing.T, store *store, body string) agentcontext.ContinuityItem {
	t.Helper()
	snapshot, err := store.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot(before create unrelated item): %v", err)
	}
	item, _, err := store.CreateBound(context.Background(), snapshot.StoreID, snapshot.Revision, agentcontext.ContinuityInput{
		Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{Title: "Unrelated synthetic note", Body: body},
	})
	if err != nil {
		t.Fatalf("CreateBound(unrelated synthetic item) error = %v", err)
	}
	return item
}

func forgetProvenance(sourceRef string, source gmail.SourceRecord) *agentcontext.ContinuityProvenance {
	body := source.DisplayMessages[0].BodyText
	messageDigest := sha256.Sum256([]byte(body))
	quoteDigest := sha256.Sum256([]byte(body))
	return &agentcontext.ContinuityProvenance{
		SourceID: "src:" + sourceRef, SourceKind: "gmail", SourceRef: sourceRef,
		MessageRef: source.DisplayMessages[0].MessageRef, SourceSHA256: source.SHA256,
		MessageSHA256: hex.EncodeToString(messageDigest[:]), StartByte: 0, EndByte: len(body),
		QuoteSHA256: hex.EncodeToString(quoteDigest[:]), CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
	}
}

func TestValidSourceForgetProvenanceChecksModelMetadata(t *testing.T) {
	base := &agentcontext.ContinuityProvenance{
		SourceID: "source-1", SourceKind: "gmail", SourceRef: "source-1", MessageRef: "message-1",
		SourceSHA256: strings.Repeat("a", 64), MessageSHA256: strings.Repeat("d", 64), StartByte: 0, EndByte: 1,
		QuoteSHA256: strings.Repeat("b", 64), CaptureMode: "model_reviewed", ReviewState: "owner_reviewed",
	}
	tests := []struct {
		name      string
		mutate    func(*agentcontext.ContinuityProvenance)
		wantValid bool
	}{
		{name: "legacy without model metadata", wantValid: true},
		{name: "complete unqualified model metadata", wantValid: true, mutate: func(value *agentcontext.ContinuityProvenance) {
			value.ModelName = "synthetic-qwen"
			value.ModelDigest = strings.Repeat("c", 64)
			value.ModelQualificationStatus = "not_qualified"
		}},
		{name: "partial model metadata", mutate: func(value *agentcontext.ContinuityProvenance) {
			value.ModelName = "synthetic-qwen"
		}},
		{name: "model metadata on manual capture", mutate: func(value *agentcontext.ContinuityProvenance) {
			value.CaptureMode = "owner_selected"
			value.ModelName = "synthetic-qwen"
			value.ModelDigest = strings.Repeat("c", 64)
			value.ModelQualificationStatus = "not_qualified"
		}},
		{name: "unknown model qualification", mutate: func(value *agentcontext.ContinuityProvenance) {
			value.ModelName = "synthetic-qwen"
			value.ModelDigest = strings.Repeat("c", 64)
			value.ModelQualificationStatus = "unknown"
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			provenance := *base
			if test.mutate != nil {
				test.mutate(&provenance)
			}
			if got := validSourceForgetProvenance(&provenance); got != test.wantValid {
				t.Fatalf("validSourceForgetProvenance() = %t, want %t for %+v", got, test.wantValid, provenance)
			}
		})
	}
}

func hasContinuityItem(items []agentcontext.ContinuityItem, itemID string) bool {
	for _, item := range items {
		if item.ID == itemID {
			return true
		}
	}
	return false
}

func continuityItemIDs(items []agentcontext.ContinuityItem) []string {
	result := make([]string, len(items))
	for index, item := range items {
		result[index] = item.ID
	}
	return result
}
