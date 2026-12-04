package privatepersonal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestProtectorTwinHistoryForgetReviewedRemovesOnlyExactRecordAcrossReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "twin-history-forget.db")
	firstStore := openSyntheticStore(t, openTestDatabase(t, databasePath))
	repository, err := NewProtectorTwinHistoryRepository(ctx, firstStore)
	if err != nil {
		t.Fatalf("NewProtectorTwinHistoryRepository(first) = %v", err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot(initial) = %v", err)
	}
	target := syntheticTwinHistoryRecordForTest("assertion-forget-target", 1)
	other := syntheticTwinHistoryRecordForTest("assertion-forget-other", 1)
	current, err := repository.Append(ctx, initial.StoreID, initial.Revision, target)
	if err != nil {
		t.Fatalf("Append(target) = %v", err)
	}
	current, err = repository.Append(ctx, current.StoreID, current.Revision, other)
	if err != nil {
		t.Fatalf("Append(unrelated) = %v", err)
	}
	reviewDigest := twinHistoryRecordDigestForTest(t, target)

	for _, testCase := range []struct {
		name        string
		storeID     string
		revision    uint64
		assertionID string
		version     int
		digest      string
		confirmed   bool
		wantErr     error
	}{
		{name: "missing separate confirmation", storeID: current.StoreID, revision: current.Revision, assertionID: target.AssertionID, digest: reviewDigest, wantErr: ErrProtectorTwinHistoryReviewRequired},
		{name: "wrong store", storeID: "pp-" + strings.Repeat("f", 32), revision: current.Revision, assertionID: target.AssertionID, digest: reviewDigest, confirmed: true, wantErr: ErrStoreMismatch},
		{name: "stale revision", storeID: current.StoreID, revision: current.Revision - 1, assertionID: target.AssertionID, digest: reviewDigest, confirmed: true, wantErr: ErrProtectorTwinHistoryConflict},
		{name: "changed reviewed record", storeID: current.StoreID, revision: current.Revision, assertionID: target.AssertionID, digest: strings.Repeat("0", 64), confirmed: true, wantErr: ErrProtectorTwinHistoryConflict},
		{name: "unknown exact version", storeID: current.StoreID, revision: current.Revision, assertionID: target.AssertionID, digest: reviewDigest, confirmed: true, wantErr: ErrProtectorTwinHistoryNotFound, version: 2},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			version := target.AssertionVersion
			if testCase.version > 0 {
				version = testCase.version
			}
			_, err := repository.ForgetReviewed(ctx, testCase.storeID, testCase.revision, testCase.assertionID, version, testCase.digest, testCase.confirmed)
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("ForgetReviewed() error = %v, want %v", err, testCase.wantErr)
			}
			got, snapshotErr := repository.Snapshot(ctx)
			if snapshotErr != nil || !reflect.DeepEqual(got, current) {
				t.Fatalf("Snapshot after refused forget = (%+v,%v); want unchanged %+v", got, snapshotErr, current)
			}
		})
	}

	forgotten, err := repository.ForgetReviewed(ctx, current.StoreID, current.Revision, target.AssertionID, target.AssertionVersion, reviewDigest, true)
	if err != nil || forgotten.Revision != current.Revision+1 || len(forgotten.Records) != 1 || forgotten.Records[0].AssertionID != other.AssertionID {
		t.Fatalf("ForgetReviewed(exact target) = (%+v,%v); want target absent, unrelated history retained, revision advanced", forgotten, err)
	}
	for _, record := range forgotten.Records {
		if record.AssertionID == target.AssertionID && record.AssertionVersion == target.AssertionVersion {
			t.Fatalf("exact forgotten record remains visible: %+v", record)
		}
	}
	if _, err := repository.ForgetReviewed(ctx, forgotten.StoreID, forgotten.Revision, target.AssertionID, target.AssertionVersion, reviewDigest, true); !errors.Is(err, ErrProtectorTwinHistoryNotFound) {
		t.Fatalf("ForgetReviewed(exact retry after removal) error = %v; want not-found without another mutation", err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first synthetic store: %v", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, databasePath))
	reopenedRepository, err := NewProtectorTwinHistoryRepository(ctx, reopenedStore)
	if err != nil {
		t.Fatalf("NewProtectorTwinHistoryRepository(reopened) = %v", err)
	}
	recovered, err := reopenedRepository.Snapshot(ctx)
	if err != nil || !reflect.DeepEqual(recovered, forgotten) {
		t.Fatalf("Snapshot(after logical forget/reopen) = (%+v,%v); want exact active snapshot %+v", recovered, err, forgotten)
	}
	if recovered.StoreID != current.StoreID || recovered.Revision != current.Revision+1 || len(recovered.Records) != 1 || recovered.Records[0].AssertionID != other.AssertionID {
		t.Fatalf("recovered snapshot = %+v; want only unrelated record at advanced revision", recovered)
	}
	if status, err := reopenedStore.Status(ctx); err != nil || status.RealDataImportAllowed {
		t.Fatalf("Store.Status(after logical forget) = %+v, %v; real-data import must remain false", status, err)
	}
	encoded, err := json.Marshal(recovered)
	if err != nil {
		t.Fatalf("marshal recovered active snapshot: %v", err)
	}
	for _, forbidden := range []string{"synthetic quote body", "assertion wording", "live-model-grant", "credential"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("recovered active history contains %q: %s", forbidden, encoded)
		}
	}
}

func twinHistoryRecordDigestForTest(t *testing.T, record ProtectorTwinHistoryRecord) string {
	t.Helper()
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatalf("marshal reviewed Twin history record: %v", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}
