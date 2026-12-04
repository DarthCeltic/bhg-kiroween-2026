package privatepersonal

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestFamilyCopyDispositionReceiptSurvivesSyntheticStoreReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-copy-disposition.db")
	now := time.Date(2026, time.November, 5, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepository(firstStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(first) error = %v", err)
	}
	adultA, err := first.Overview(ctx, "adult-synth-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Overview(ctx, "adult-synth-b"); err != nil {
		t.Fatal(err)
	}
	item, err := first.CreateItem(ctx, "adult-synth-a", "SYNTHETIC_COPY_RECEIPT", "Sharer-owned text remains in its original compartment.", true)
	if err != nil {
		t.Fatal(err)
	}
	invitation, err := first.CreateInvitation(ctx, "adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review one synthetic item", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := first.AcceptInvitation(ctx, "adult-synth-b", invitation.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.SurrenderGrant(ctx, "adult-synth-b", grant.ID, true); err != nil {
		t.Fatal(err)
	}
	before, err := first.ReadItem(ctx, "adult-synth-a", adultA.CompartmentID, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	receipt, created, err := first.AcknowledgeRecipientPanelCopyClear(ctx, "adult-synth-b", grant.ID, item.CompartmentID, item.ID, item.ContentSHA256, true)
	if err != nil || !created || receipt.GrantStateAtClear != agentcontext.FamilySharingGrantStateSurrendered {
		t.Fatalf("AcknowledgeRecipientPanelCopyClear() = %#v, created %v, error %v; want new surrendered receipt", receipt, created, err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close store with copy-disposition receipt: %v", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer reopenedStore.Close()
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(reopened) error = %v", err)
	}
	replayed, created, err := reopened.AcknowledgeRecipientPanelCopyClear(ctx, "adult-synth-b", grant.ID, item.CompartmentID, item.ID, item.ContentSHA256, true)
	if err != nil || created || replayed.ID != receipt.ID || !replayed.AcknowledgedAt.Equal(receipt.AcknowledgedAt) {
		t.Fatalf("replay after store reopen = %#v, created %v, error %v; want same stored receipt", replayed, created, err)
	}
	after, err := reopened.ReadItem(ctx, "adult-synth-a", adultA.CompartmentID, item.ID)
	if err != nil || after != before {
		t.Fatalf("sharer item after reopen = %#v, error %v; want unchanged original %#v", after, err, before)
	}
	if _, err := reopened.ReadGrantedItem(ctx, "adult-synth-b", grant.ID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("ReadGrantedItem(after reopen) error = %v; want denied", err)
	}
}
