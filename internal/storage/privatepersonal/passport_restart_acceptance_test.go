package privatepersonal

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestSyntheticPassportRestartAcceptancePersistsOnlyFixedItem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "passport-acceptance.db")

	db := openTestDatabase(t, databasePath)
	store := openSyntheticStore(t, db)
	status, err := store.Status(ctx)
	if err != nil || status.Locked || status.RealDataImportAllowed || status.State != "synthetic-only-unqualified" {
		t.Fatalf("candidate status = %+v, error %v; want unlocked synthetic-only and unqualified", status, err)
	}
	base, err := NewSyntheticContinuityRepositoryAdapter(store)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter() error = %v", err)
	}
	repository, err := NewSyntheticPassportRestartAcceptanceRepository(base)
	if err != nil {
		t.Fatalf("NewSyntheticPassportRestartAcceptanceRepository() error = %v", err)
	}

	initial, err := repository.Snapshot(ctx)
	if err != nil || initial.Revision != 0 || len(initial.Items) != 0 {
		t.Fatalf("initial snapshot = %+v, error %v; want empty revision 0", initial, err)
	}
	created, revision, err := repository.Create(ctx, initial.StoreID, initial.Revision, passportRestartAcceptanceInput())
	if err != nil || revision != 1 || !validPassportRestartAcceptanceItem(created) {
		t.Fatalf("Create(fixed synthetic note) = %+v, revision %d, error %v", created, revision, err)
	}
	provenance := *created.Versions[0].Provenance
	if provenance.StartByte != 26 || provenance.EndByte != 54 ||
		provenance.QuoteSHA256 != "18b89ce9eb147be668e3f0316271ec1a138b8ac26e8cea2c44ca048ec4f40262" {
		t.Fatalf("saved Passport citation = %+v; want the complete 28-byte reviewed quote at message bytes 26-54", provenance)
	}
	if _, _, err := repository.Create(ctx, initial.StoreID, initial.Revision, passportRestartAcceptanceInput()); !errors.Is(err, agentcontext.ErrContinuityStale) {
		t.Fatalf("Create(duplicate after exact save) error = %v; want stale-state refusal", err)
	}
	if _, _, err := repository.Create(ctx, initial.StoreID, revision, modifiedPassportRestartAcceptanceInput()); !errors.Is(err, agentcontext.ErrContinuityInvalid) {
		t.Fatalf("Create(modified body) error = %v; want fixed-fixture refusal", err)
	}
	if _, _, err := repository.Revise(ctx, initial.StoreID, revision, created.ID, agentcontext.ContinuityVersionInput{Title: "Other", Body: "Other"}); !errors.Is(err, agentcontext.ErrContinuityInvalid) {
		t.Fatalf("Revise() error = %v; want fixed-fixture refusal", err)
	}
	if _, _, err := repository.Correct(ctx, initial.StoreID, revision, created.ID, 1, true, agentcontext.ContinuityVersionInput{Title: "Other", Body: "Other"}); !errors.Is(err, agentcontext.ErrContinuityInvalid) {
		t.Fatalf("Correct() error = %v; want fixed-fixture refusal", err)
	}
	if _, err := repository.Forget(ctx, initial.StoreID, revision, created.ID, 1, true); !errors.Is(err, agentcontext.ErrContinuityInvalid) {
		t.Fatalf("Forget() error = %v; want fixed-fixture refusal", err)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("close first acceptance store: %v", err)
	}

	reopenedDB := openTestDatabase(t, databasePath)
	reopenedStore := openSyntheticStore(t, reopenedDB)
	reopenedBase, err := NewSyntheticContinuityRepositoryAdapter(reopenedStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(reopen) error = %v", err)
	}
	reopenedRepository, err := NewSyntheticPassportRestartAcceptanceRepository(reopenedBase)
	if err != nil {
		t.Fatalf("NewSyntheticPassportRestartAcceptanceRepository(reopen) error = %v", err)
	}
	recovered, err := reopenedRepository.Snapshot(ctx)
	if err != nil || recovered.StoreID != initial.StoreID || recovered.Revision != 1 || len(recovered.Items) != 1 {
		t.Fatalf("recovered snapshot = %+v, error %v; want same store, revision 1, one item", recovered, err)
	}
	if !sameAcceptanceItem(created, recovered.Items[0]) {
		t.Fatalf("recovered item = %+v; want byte-for-byte content and citation equality with saved item %+v", recovered.Items[0], created)
	}
}

func TestSyntheticPassportRestartAcceptanceRejectsUnexpectedExistingState(t *testing.T) {
	t.Parallel()
	db := openTestDatabase(t, filepath.Join(t.TempDir(), "unexpected-passport.db"))
	store := openSyntheticStore(t, db)
	base, err := NewSyntheticContinuityRepositoryAdapter(store)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter() error = %v", err)
	}
	initial, err := base.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("base Snapshot() error = %v", err)
	}
	unrelated := passportRestartAcceptanceInput()
	unrelated.Body = "An unexpected item must make acceptance readback fail closed."
	if _, _, err := base.Create(context.Background(), initial.StoreID, initial.Revision, unrelated); err != nil {
		t.Fatalf("write deliberately unexpected synthetic state: %v", err)
	}
	repository, err := NewSyntheticPassportRestartAcceptanceRepository(base)
	if err != nil {
		t.Fatalf("NewSyntheticPassportRestartAcceptanceRepository() error = %v", err)
	}
	if _, err := repository.Snapshot(context.Background()); !errors.Is(err, agentcontext.ErrContinuityRepositoryCorrupt) {
		t.Fatalf("Snapshot(unexpected existing item) error = %v; want corrupt-state refusal", err)
	}
}

func passportRestartAcceptanceInput() agentcontext.ContinuityInput {
	return agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: passportRestartAcceptanceTitle,
			Body:  passportRestartAcceptanceBody,
			Provenance: func() *agentcontext.ContinuityProvenance {
				provenance := passportRestartAcceptanceProvenance()
				return &provenance
			}(),
		},
	}
}

func modifiedPassportRestartAcceptanceInput() agentcontext.ContinuityInput {
	input := passportRestartAcceptanceInput()
	input.Body += " changed"
	return input
}

func sameAcceptanceItem(left, right agentcontext.ContinuityItem) bool {
	if left.ID != right.ID || left.Kind != right.Kind || len(left.Versions) != 1 || len(right.Versions) != 1 {
		return false
	}
	a, b := left.Versions[0], right.Versions[0]
	return a.Number == b.Number && a.Title == b.Title && a.Body == b.Body && a.Topic == b.Topic &&
		a.ValidFrom == b.ValidFrom && a.ValidUntil == b.ValidUntil && a.SavedAt.Equal(b.SavedAt) &&
		a.Provenance != nil && b.Provenance != nil && *a.Provenance == *b.Provenance
}
