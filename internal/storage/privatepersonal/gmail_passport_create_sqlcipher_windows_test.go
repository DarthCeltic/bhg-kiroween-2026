//go:build windows && cgo && bhg_sqlcipher

package privatepersonal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestGmailPassportCreateKeySurvivesSQLCipherReopenAndDeniesChangedPayload(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic-gmail-passport-create.sqlcipher")
	keyBytes := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	defer clear(keyBytes)
	first, firstConnector := openPassportSQLCipherStore(t, ctx, path, keyBytes, false)
	assertPassportSQLCipherSyntheticStatus(t, ctx, first)
	initial, err := first.Snapshot(ctx)
	if err != nil || initial.Revision != 0 || len(initial.Items) != 0 {
		t.Fatalf("initial SQLCipher snapshot = %+v, error %v; want empty synthetic store", initial, err)
	}
	input := syntheticPassportInput(t)
	input.Provenance.SourceKind = "gmail"
	input.Provenance.SourceID = input.Provenance.SourceRef
	operationKey := sha256.Sum256([]byte("synthetic stable Gmail Passport operation"))
	requestDigest := sha256.Sum256([]byte("synthetic exact Gmail source, passage, and owner wording"))
	key := hex.EncodeToString(operationKey[:])
	requestSHA := hex.EncodeToString(requestDigest[:])
	created, revision, replayed, err := first.CreateGmailContextOnce(ctx, initial.StoreID, initial.Revision, key, requestSHA, input)
	if err != nil || replayed || revision != 1 || created.ID == "" || len(created.Versions) != 1 {
		t.Fatalf("first SQLCipher Gmail Passport create = item %+v revision %d replayed %t error %v; want one new item", created, revision, replayed, err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first SQLCipher store: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopened, reopenedConnector := openPassportSQLCipherStore(t, ctx, path, reopenKey, true)
	defer reopened.Close()
	defer reopenedConnector.Close()
	assertPassportSQLCipherSyntheticStatus(t, ctx, reopened)
	for _, reviewedRevision := range []uint64{initial.Revision, revision} {
		same, sameRevision, wasReplay, err := reopened.CreateGmailContextOnce(ctx, initial.StoreID, reviewedRevision, key, requestSHA, input)
		if err != nil || !wasReplay || sameRevision != revision || !sameSyntheticPassportItem(same, created) {
			t.Fatalf("SQLCipher replay after reopen with reviewed revision %d = item %+v revision %d replayed %t error %v; want exact original item/revision", reviewedRevision, same, sameRevision, wasReplay, err)
		}
	}
	changed := input
	changed.ContinuityVersionInput = agentcontext.ContinuityVersionInput{
		Title: "Changed synthetic title", Body: "Changed owner wording must not reuse the earlier key.", Provenance: input.Provenance,
	}
	if _, _, _, err := reopened.CreateGmailContextOnce(ctx, initial.StoreID, revision, key, hex.EncodeToString(operationKey[:]), changed); !errors.Is(err, ErrGmailPassportKeyConflict) {
		t.Fatalf("changed-payload key reuse error = %v; want ErrGmailPassportKeyConflict", err)
	}
	final, err := reopened.Snapshot(ctx)
	if err != nil || final.StoreID != initial.StoreID || final.Revision != revision || len(final.Items) != 1 || !sameSyntheticPassportItem(final.Items[0], created) {
		t.Fatalf("SQLCipher snapshot after replay/conflict = %+v, error %v; want exactly one unchanged cited item", final, err)
	}
}

func TestGmailPassportModelReviewedJournalReplaysReadOnlyAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic-model-reviewed-passport.sqlcipher")
	keyBytes := bytes.Repeat([]byte{0x72}, sqlcipher.RequiredKeyBytes)
	defer clear(keyBytes)
	first, firstConnector := openPassportSQLCipherStore(t, ctx, path, keyBytes, false)
	assertPassportSQLCipherSyntheticStatus(t, ctx, first)
	initial, err := first.Snapshot(ctx)
	if err != nil || initial.Revision != 0 {
		t.Fatalf("initial synthetic SQLCipher snapshot = %+v, error %v", initial, err)
	}
	input := syntheticPassportInput(t)
	input.Provenance.SourceKind = "gmail"
	input.Provenance.SourceID = input.Provenance.SourceRef
	input.Provenance.CaptureMode = "model_reviewed"
	input.Provenance.ReviewState = "owner_corrected"
	input.Provenance.ModelName = "synthetic-local-model"
	input.Provenance.ModelDigest = hex.EncodeToString(bytes.Repeat([]byte{0x34}, sha256.Size))
	input.Provenance.ModelQualificationStatus = "not_qualified"
	operationKey := sha256.Sum256([]byte("synthetic model-reviewed operation key"))
	requestDigest := sha256.Sum256([]byte("synthetic owner, account, source, passage, grant, model, proposal, and wording"))
	key := hex.EncodeToString(operationKey[:])
	requestSHA := hex.EncodeToString(requestDigest[:])
	if _, _, found, err := first.ReplayGmailContextCreate(ctx, initial.StoreID, key, requestSHA); err != nil || found {
		t.Fatalf("new model-reviewed journal lookup = found %t, error %v; want read-only miss", found, err)
	}
	created, revision, replayed, err := first.CreateGmailContextOnce(ctx, initial.StoreID, initial.Revision, key, requestSHA, input)
	if err != nil || replayed || revision != 1 || created.ID == "" {
		t.Fatalf("first model-reviewed create = item %+v revision %d replayed %t error %v", created, revision, replayed, err)
	}
	var journalKey, journalRequest, journalItem, journalItemSHA string
	var journalRevision int64
	if err := first.(*store).conn.QueryRowContext(ctx,
		`SELECT operation_key, request_sha256, item_id, created_revision, item_sha256 FROM bhg_private_personal_gmail_passport_creates WHERE operation_key = ?`, key).
		Scan(&journalKey, &journalRequest, &journalItem, &journalRevision, &journalItemSHA); err != nil ||
		journalKey != key || journalRequest != requestSHA || journalItem != created.ID || journalRevision != 1 || !gmailPassportHexDigest(journalItemSHA) {
		t.Fatalf("model-reviewed journal retained unexpected values: key %q request %q item %q revision %d digest %q error %v",
			journalKey, journalRequest, journalItem, journalRevision, journalItemSHA, err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first SQLCipher store: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x72}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopened, reopenedConnector := openPassportSQLCipherStore(t, ctx, path, reopenKey, true)
	defer reopened.Close()
	defer reopenedConnector.Close()
	assertPassportSQLCipherSyntheticStatus(t, ctx, reopened)
	for _, reviewedRevision := range []uint64{initial.Revision, revision} {
		same, sameRevision, found, err := reopened.ReplayGmailContextCreate(ctx, initial.StoreID, key, requestSHA)
		if err != nil || !found || sameRevision != revision || !sameSyntheticPassportItem(same, created) {
			t.Fatalf("read-only model journal replay after reopen = item %+v revision %d found %t error %v", same, sameRevision, found, err)
		}
		createdAgain, createdRevision, wasReplay, err := reopened.CreateGmailContextOnce(ctx, initial.StoreID, reviewedRevision, key, requestSHA, input)
		if err != nil || !wasReplay || createdRevision != revision || !sameSyntheticPassportItem(createdAgain, created) {
			t.Fatalf("model create key after reopen = item %+v revision %d replayed %t error %v", createdAgain, createdRevision, wasReplay, err)
		}
	}
	changedDigest := sha256.Sum256([]byte("different synthetic model proposal"))
	if _, _, _, err := reopened.ReplayGmailContextCreate(ctx, initial.StoreID, key, hex.EncodeToString(changedDigest[:])); !errors.Is(err, ErrGmailPassportKeyConflict) {
		t.Fatalf("changed model request digest under retained key = %v, want conflict", err)
	}
	missingKeyDigest := sha256.Sum256([]byte("different synthetic model key"))
	if _, _, found, err := reopened.ReplayGmailContextCreate(ctx, initial.StoreID, hex.EncodeToString(missingKeyDigest[:]), requestSHA); err != nil || found {
		t.Fatalf("unknown model key lookup = found %t error %v, want no create", found, err)
	}
	corrected, correctedRevision, err := reopened.Revise(ctx, initial.StoreID, revision, created.ID,
		agentcontext.ContinuityVersionInput{Title: "Corrected synthetic title", Body: "Owner correction after the model review."})
	if err != nil || correctedRevision != 2 || len(corrected.Versions) != 2 {
		t.Fatalf("synthetic correction = item %+v revision %d error %v", corrected, correctedRevision, err)
	}
	if _, _, _, err := reopened.ReplayGmailContextCreate(ctx, initial.StoreID, key, requestSHA); !errors.Is(err, ErrGmailPassportReplayStale) {
		t.Fatalf("corrected model-reviewed item replay = %v, want stale denial", err)
	}
	forgot, err := reopened.Forget(ctx, initial.StoreID, correctedRevision, created.ID, 2)
	if err != nil || !forgot.AbsentFromStore {
		t.Fatalf("forget corrected model-reviewed item = %+v error %v", forgot, err)
	}
	if _, _, _, err := reopened.ReplayGmailContextCreate(ctx, initial.StoreID, key, requestSHA); !errors.Is(err, ErrGmailPassportReplayStale) {
		t.Fatalf("tombstoned model-reviewed item replay = %v, want stale denial", err)
	}
}
