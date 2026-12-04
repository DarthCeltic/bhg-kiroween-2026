package privatepersonal

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestSyntheticLifePulsePreferencesSaveReadbackEditForgetAndReopen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-life-pulse-preferences.db")
	db := openTestDatabase(t, databasePath)
	privateStore := openSyntheticStore(t, db)
	ownerID := householdPlanTestOwnerID("life-pulse-preferences-owner")
	otherOwnerID := householdPlanTestOwnerID("life-pulse-preferences-other-owner")
	repository, err := newLifePulsePreferencesRepositoryAdapterForOwner(privateStore, ownerID)
	if err != nil {
		t.Fatalf("new preference repository: %v", err)
	}
	otherRepository, err := newLifePulsePreferencesRepositoryAdapterForOwner(privateStore, otherOwnerID)
	if err != nil {
		t.Fatalf("new other-owner preference repository: %v", err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil || initial.StoreID == "" || initial.StoreRevision != 0 || initial.PreferenceRevision != 0 || initial.Preferences != nil {
		t.Fatalf("initial preferences = %+v, error %v; want empty identified record", initial, err)
	}

	preferences := syntheticLifePulsePreferencesFixture()
	first, err := repository.Save(ctx, initial.StoreID, initial.StoreRevision, initial.PreferenceRevision, preferences)
	if err != nil {
		t.Fatalf("Save(first preferences): %v", err)
	}
	if first.Snapshot.OwnerBinding != initial.OwnerBinding || first.Snapshot.StoreRevision != 1 || first.Snapshot.PreferenceRevision != 1 ||
		first.Snapshot.Preferences == nil || first.Receipt.OwnerBinding != initial.OwnerBinding || first.Receipt.CommittedStoreRevision != 1 ||
		first.Receipt.PreferenceRevision != 1 || first.Receipt.Digest == "" || first.Receipt.Digest != first.Snapshot.Digest {
		t.Fatalf("first preference readback = %+v; want owner-bound exact save receipt", first)
	}
	if _, err := repository.Save(ctx, initial.StoreID, initial.StoreRevision, initial.PreferenceRevision, preferences); !errors.Is(err, agentcontext.ErrLifePulsePreferencesStale) {
		t.Fatalf("Save(stale preferences) error = %v; want ErrLifePulsePreferencesStale", err)
	}

	edited := preferences
	edited.Topics = append([]agentcontext.LifePulsePreferenceTopic(nil), preferences.Topics...)
	edited.Topics[0].Term = "Synthetic community soccer"
	second, err := repository.Save(ctx, first.Snapshot.StoreID, first.Snapshot.StoreRevision, first.Snapshot.PreferenceRevision, edited)
	if err != nil || second.Snapshot.StoreRevision != 2 || second.Snapshot.PreferenceRevision != 2 || second.Snapshot.Preferences.Topics[0].Term != edited.Topics[0].Term {
		t.Fatalf("Save(edited preferences) = %+v, %v; want next exact current revision", second, err)
	}
	otherOwner, err := otherRepository.Snapshot(ctx)
	if err != nil || otherOwner.Preferences != nil || otherOwner.OwnerBinding == second.Snapshot.OwnerBinding {
		t.Fatalf("other owner's preferences = %+v, %v; want no disclosure", otherOwner, err)
	}

	if err := privateStore.Close(); err != nil {
		t.Fatalf("close synthetic store: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close synthetic database: %v", err)
	}
	reopenedDB := openTestDatabase(t, databasePath)
	reopenedStore := openSyntheticStore(t, reopenedDB)
	reopenedRepository, err := newLifePulsePreferencesRepositoryAdapterForOwner(reopenedStore, ownerID)
	if err != nil {
		t.Fatalf("new repository after reopen: %v", err)
	}
	reopened, err := reopenedRepository.Snapshot(ctx)
	if err != nil || reopened.StoreRevision != second.Snapshot.StoreRevision || reopened.PreferenceRevision != second.Snapshot.PreferenceRevision ||
		reopened.Digest != second.Snapshot.Digest || reopened.Preferences == nil || reopened.Preferences.Topics[0].Term != edited.Topics[0].Term {
		t.Fatalf("Snapshot after reopen = %+v, %v; want exact current preference readback", reopened, err)
	}

	forgotten, err := reopenedRepository.Forget(ctx, reopened.StoreID, reopened.StoreRevision, reopened.PreferenceRevision)
	if err != nil || !forgotten.Removed || !forgotten.AbsentFromStore || forgotten.BackupsInspected || forgotten.Complete {
		t.Fatalf("Forget(preferences) = %+v, %v; want current-store removal with backup scope incomplete", forgotten, err)
	}
	afterForget, err := reopenedRepository.Snapshot(ctx)
	if err != nil || afterForget.StoreRevision != forgotten.StoreRevision || afterForget.PreferenceRevision != 0 || afterForget.Preferences != nil {
		t.Fatalf("Snapshot after forget = %+v, %v; want empty current-store record", afterForget, err)
	}
}

func TestLifePulsePreferencesMigrationMarkerAndSchemaAreRequired(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDatabase(t, filepath.Join(t.TempDir(), "synthetic-life-pulse-preferences-schema.db"))
	privateStore := openSyntheticStore(t, db)
	defer privateStore.Close()
	defer db.Close()
	var marker int
	if err := privateStore.conn.QueryRowContext(ctx, `SELECT life_pulse_preferences_schema_version FROM bhg_private_personal_meta WHERE singleton = 1`).Scan(&marker); err != nil || marker != lifePulsePreferencesCurrentSchemaVersion {
		t.Fatalf("Life Pulse preference schema marker = %d, error %v; want %d", marker, err, lifePulsePreferencesCurrentSchemaVersion)
	}
	var tableCount int
	if err := privateStore.conn.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, lifePulsePreferencesTable).Scan(&tableCount); err != nil || tableCount != 1 {
		t.Fatalf("Life Pulse preference table count = %d, error %v; want one", tableCount, err)
	}
}

func syntheticLifePulsePreferencesFixture() agentcontext.LifePulsePreferences {
	return agentcontext.LifePulsePreferences{SchemaVersion: agentcontext.LifePulsePreferencesSchemaVersion, Topics: []agentcontext.LifePulsePreferenceTopic{
		{Category: "sports", Term: "Synthetic Seattle Storm"},
		{Category: "politics", Term: "Synthetic city council"},
		{Category: "other", Term: "Synthetic ceramics"},
	}}
}
