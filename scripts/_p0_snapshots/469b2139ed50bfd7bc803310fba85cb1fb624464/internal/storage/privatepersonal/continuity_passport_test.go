package privatepersonal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestSyntheticPassportCitationSurvivesCloseReopenAndCorrection(t *testing.T) {
	t.Parallel()
	databasePath := filepath.Join(t.TempDir(), "synthetic-passport.db")
	ctx := context.Background()
	db := openTestDatabase(t, databasePath)
	store := openSyntheticStore(t, db)
	repository, err := NewSyntheticContinuityRepositoryAdapter(store)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter() error = %v", err)
	}

	initial, err := repository.Snapshot(ctx)
	if err != nil || initial.StoreID == "" || initial.Revision != 0 {
		t.Fatalf("initial snapshot = %+v, error %v; want identified empty store", initial, err)
	}
	input := syntheticPassportInput(t)
	created, revision, err := repository.Create(ctx, initial.StoreID, initial.Revision, input)
	if err != nil || revision != 1 || created.ID == "" || len(created.Versions) != 1 {
		t.Fatalf("Create(source-linked synthetic note) = %+v revision %d error %v; want revision 1", created, revision, err)
	}
	if _, _, err := repository.Create(ctx, initial.StoreID, initial.Revision, input); !errors.Is(err, agentcontext.ErrContinuityStale) {
		t.Fatalf("Create(stale snapshot) error = %v, want ErrContinuityStale", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close first database: %v", err)
	}

	// The test-only engine hook exercises repository persistence semantics. It
	// deliberately does not qualify the production SQLCipher/Windows boundary.
	reopenedDB := openTestDatabase(t, databasePath)
	reopenedStore := openSyntheticStore(t, reopenedDB)
	reopened, err := NewSyntheticContinuityRepositoryAdapter(reopenedStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(reopened) error = %v", err)
	}
	readback, err := reopened.Snapshot(ctx)
	if err != nil || readback.StoreID != initial.StoreID || readback.Revision != 1 || len(readback.Items) != 1 {
		t.Fatalf("Snapshot(after close/reopen) = %+v, error %v; want exact persisted item at revision 1", readback, err)
	}
	readback = roundTripSyntheticPassportConsumerSnapshot(t, readback)
	if !sameSyntheticPassportItem(readback.Items[0], created) {
		t.Fatalf("readback item = %+v; want exact ID, version, content, citation, and source/message/quote digests from Create(%+v)", readback.Items[0], created)
	}

	if _, _, err := reopened.Correct(ctx, readback.StoreID, 0, created.ID, 1, true, agentcontext.ContinuityVersionInput{Title: "Stale correction", Body: "Must not be written."}); !errors.Is(err, agentcontext.ErrContinuityStale) {
		t.Fatalf("Correct(stale store revision) error = %v, want ErrContinuityStale", err)
	}
	corrected, revision, err := reopened.Correct(ctx, readback.StoreID, readback.Revision, created.ID, 1, true,
		agentcontext.ContinuityVersionInput{Title: "Synthetic corrected title", Body: "Owner corrected wording; synthetic fixture only."})
	if err != nil || revision != 2 || len(corrected.Versions) != 2 {
		t.Fatalf("Correct(exact current version) = %+v revision %d error %v; want two versions at revision 2", corrected, revision, err)
	}
	first, second := corrected.Versions[0], corrected.Versions[1]
	if !sameSyntheticPassportVersion(first, readback.Items[0].Versions[0]) ||
		second.Title != "Synthetic corrected title" || second.Body != "Owner corrected wording; synthetic fixture only." || second.Provenance == nil {
		t.Fatalf("correction history = %+v; want immutable original and source-linked corrected version", corrected.Versions)
	}
	if first.Provenance.ReviewState != "owner_reviewed" {
		t.Errorf("original citation review state after correction = %q, want preserved owner_reviewed state", first.Provenance.ReviewState)
	}
	wantCorrectedProvenance := *input.Provenance
	wantCorrectedProvenance.ReviewState = "owner_corrected"
	if *second.Provenance != wantCorrectedProvenance {
		t.Fatalf("corrected provenance = %+v, want citation unchanged and owner_corrected review state", *second.Provenance)
	}
	if _, _, err := reopened.Correct(ctx, readback.StoreID, readback.Revision, created.ID, 1, true,
		agentcontext.ContinuityVersionInput{Title: "Stale citation overwrite", Body: "Must not replace either retained version."}); !errors.Is(err, agentcontext.ErrContinuityStale) {
		t.Fatalf("Correct(stale pre-correction snapshot) error = %v, want ErrContinuityStale", err)
	}
	afterStaleCorrection, err := reopened.Snapshot(ctx)
	if err != nil || afterStaleCorrection.Revision != revision || len(afterStaleCorrection.Items) != 1 ||
		!sameSyntheticPassportItem(afterStaleCorrection.Items[0], corrected) {
		t.Fatalf("Snapshot(after stale correction) = %+v, error %v; want unchanged version history and per-version citation state", afterStaleCorrection, err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("close corrected store: %v", err)
	}
	if err := reopenedDB.Close(); err != nil {
		t.Fatalf("close corrected database: %v", err)
	}

	finalDB := openTestDatabase(t, databasePath)
	finalStore := openSyntheticStore(t, finalDB)
	finalRepository, err := NewSyntheticContinuityRepositoryAdapter(finalStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(final reopen) error = %v", err)
	}
	final, err := finalRepository.Snapshot(ctx)
	if err != nil || final.StoreID != readback.StoreID || final.Revision != 2 || len(final.Items) != 1 || len(final.Items[0].Versions) != 2 {
		t.Fatalf("Snapshot(after correction reopen) = %+v, error %v; want both versions at revision 2", final, err)
	}
	final = roundTripSyntheticPassportConsumerSnapshot(t, final)
	if *final.Items[0].Versions[1].Provenance != wantCorrectedProvenance {
		t.Fatalf("final citation = %+v, want exact source/message digests, byte range, quote digest, and correction state", final.Items[0].Versions[1].Provenance)
	}
	if !sameSyntheticPassportVersion(final.Items[0].Versions[0], readback.Items[0].Versions[0]) ||
		!sameSyntheticPassportVersion(final.Items[0].Versions[1], corrected.Versions[1]) {
		t.Fatalf("final versions after correction reopen = %+v; want unchanged original and exact corrected item/citation/digests", final.Items[0].Versions)
	}
	if *final.Items[0].Versions[0].Provenance != *input.Provenance || *final.Items[0].Versions[1].Provenance != wantCorrectedProvenance {
		t.Fatalf("final citation states = (%+v, %+v); want owner_reviewed original and owner_corrected version with exact source/message/quote digests", final.Items[0].Versions[0].Provenance, final.Items[0].Versions[1].Provenance)
	}
}

func TestSyntheticPassportRejectsMalformedProvenanceAndFailsClosedOnCorruptPayload(t *testing.T) {
	t.Parallel()
	db := openTestDatabase(t, filepath.Join(t.TempDir(), "synthetic-passport-corrupt.db"))
	store := openSyntheticStore(t, db)
	repository, err := NewSyntheticContinuityRepositoryAdapter(store)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter() error = %v", err)
	}
	initial, err := repository.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("initial snapshot: %v", err)
	}
	malformed := syntheticPassportInput(t)
	malformed.Provenance.SourceRef = "provider-live-source"
	if _, _, err := repository.Create(context.Background(), initial.StoreID, initial.Revision, malformed); !errors.Is(err, agentcontext.ErrContinuityInvalid) {
		t.Fatalf("Create(non-synthetic source reference) error = %v, want ErrContinuityInvalid", err)
	}
	if _, _, err := repository.Create(context.Background(), initial.StoreID, initial.Revision, syntheticPassportInput(t)); err != nil {
		t.Fatalf("Create(valid synthetic note): %v", err)
	}
	var payload continuityPayload
	var itemID string
	var encoded []byte
	if err := store.conn.QueryRowContext(context.Background(), `SELECT item_id, payload FROM bhg_private_personal_continuity`).Scan(&itemID, &encoded); err != nil {
		t.Fatalf("read synthetic row for provenance-corruption case: %v", err)
	}
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatalf("decode valid synthetic row before corruption: %v", err)
	}
	payload.Item.Versions[0].Provenance.QuoteSHA256 = "not-a-digest"
	invalidCitation, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal malformed-citation payload: %v", err)
	}
	if _, err := store.conn.ExecContext(context.Background(), `UPDATE bhg_private_personal_continuity SET payload = ? WHERE item_id = ?`, invalidCitation, itemID); err != nil {
		t.Fatalf("write malformed-citation payload: %v", err)
	}
	if _, err := repository.Snapshot(context.Background()); !errors.Is(err, agentcontext.ErrContinuityRepositoryCorrupt) {
		t.Fatalf("Snapshot(malformed persisted citation) error = %v, want ErrContinuityRepositoryCorrupt", err)
	}
	if _, err := store.conn.ExecContext(context.Background(), `UPDATE bhg_private_personal_continuity SET payload = ?`, []byte(`{"format_version":1,"unexpected":true}`)); err != nil {
		t.Fatalf("corrupt synthetic row payload: %v", err)
	}
	if _, err := repository.Snapshot(context.Background()); !errors.Is(err, agentcontext.ErrContinuityRepositoryCorrupt) {
		t.Fatalf("Snapshot(corrupt payload) error = %v, want ErrContinuityRepositoryCorrupt", err)
	}
}

func syntheticPassportInput(t *testing.T) agentcontext.ContinuityInput {
	t.Helper()
	source := []byte("Synthetic source fixture: context is not a real mailbox.")
	message := []byte("Prefix: keep the exact selected synthetic passage. Suffix.")
	quote := []byte("keep the exact selected synthetic passage")
	start := bytes.Index(message, quote)
	if start < 0 {
		t.Fatal("synthetic quote is absent from fixture")
	}
	return agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic Passport title",
			Body:  "Owner-reviewed synthetic context wording.",
			Provenance: &agentcontext.ContinuityProvenance{
				SourceID: "synth-passport-source-001", SourceKind: "synthetic", SourceRef: "synth-passport-ref-001", MessageRef: "synth-message-ref-001",
				SourceSHA256: syntheticPassportDigest(source), MessageSHA256: syntheticPassportDigest(message),
				StartByte: start, EndByte: start + len(quote), QuoteSHA256: syntheticPassportDigest(quote),
				CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
			},
		},
	}
}

func sameSyntheticPassportItem(got, want agentcontext.ContinuityItem) bool {
	if got.ID != want.ID || got.Kind != want.Kind || len(got.Versions) != len(want.Versions) {
		return false
	}
	for index := range got.Versions {
		if !sameSyntheticPassportVersion(got.Versions[index], want.Versions[index]) {
			return false
		}
	}
	return true
}

func sameSyntheticPassportVersion(got, want agentcontext.ContinuityVersion) bool {
	if got.Number != want.Number || got.Title != want.Title || got.Body != want.Body || got.Topic != want.Topic ||
		got.ValidFrom != want.ValidFrom || got.ValidUntil != want.ValidUntil || !got.SavedAt.Equal(want.SavedAt) {
		return false
	}
	if got.Provenance == nil || want.Provenance == nil {
		return got.Provenance == nil && want.Provenance == nil
	}
	return *got.Provenance == *want.Provenance
}

func roundTripSyntheticPassportConsumerSnapshot(t *testing.T, snapshot agentcontext.ContinuityRepositorySnapshot) agentcontext.ContinuityRepositorySnapshot {
	t.Helper()
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("marshal Passport consumer snapshot: %v", err)
	}
	for _, field := range []string{
		`"store_id"`, `"revision"`, `"items"`, `"versions"`, `"source_id"`, `"source_ref"`, `"message_ref"`,
		`"source_sha256"`, `"message_sha256"`, `"start_byte"`, `"end_byte"`, `"quote_sha256"`, `"capture_mode"`, `"review_state"`,
	} {
		if !bytes.Contains(encoded, []byte(field)) {
			t.Fatalf("serialized Passport consumer snapshot is missing field %s: %s", field, encoded)
		}
	}
	if bytes.Contains(encoded, []byte("Synthetic source fixture:")) || bytes.Contains(encoded, []byte("Prefix: keep the exact selected synthetic passage.")) {
		t.Fatalf("serialized Passport consumer snapshot contains source/message bytes instead of references and digests: %s", encoded)
	}
	var decoded agentcontext.ContinuityRepositorySnapshot
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("decode Passport consumer snapshot: %v", err)
	}
	return decoded
}

func syntheticPassportDigest(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}
