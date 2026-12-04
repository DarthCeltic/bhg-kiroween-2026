package privatepersonal

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestFamilyCopyDispositionV2BindsAndRecoversExactPostExitOperation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-copy-disposition-v2.db")
	now := time.Date(2026, time.November, 7, 17, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepository(firstStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(first) error = %v", err)
	}
	sharer, err := first.Overview(ctx, "adult-synth-copy-sharer")
	if err != nil {
		t.Fatalf("Overview(sharer) error = %v", err)
	}
	recipient, err := first.Overview(ctx, "adult-synth-copy-recipient")
	if err != nil || sharer.CompartmentID == recipient.CompartmentID {
		t.Fatalf("separate synthetic overviews = %+v / %+v, error %v", sharer, recipient, err)
	}
	sourceItem, err := first.CreateItem(ctx, sharer.AdultID, "SYNTHETIC_COPY_OWNER_SOURCE", "Owner's exact source remains untouched after recipient panel clear.", true)
	if err != nil {
		t.Fatalf("CreateItem(sharer) error = %v", err)
	}
	recipientItem, err := first.CreateItem(ctx, recipient.AdultID, "SYNTHETIC_COPY_RECIPIENT_PRIVATE", "Recipient private source is distinct from the accepted shared panel view.", true)
	if err != nil {
		t.Fatalf("CreateItem(recipient) error = %v", err)
	}
	invitation, err := first.CreateInvitation(ctx, sharer.AdultID, recipient.AdultID, sourceItem.ID, sourceItem.Version,
		sourceItem.ContentSHA256, "Review one exact synthetic item", 3600, true)
	if err != nil {
		t.Fatalf("CreateInvitation() error = %v", err)
	}
	grant, err := first.AcceptInvitation(ctx, recipient.AdultID, invitation.ID, true)
	if err != nil {
		t.Fatalf("AcceptInvitation() error = %v", err)
	}
	exitRepository, ok := first.(FamilySharingHouseholdExitRepository)
	if !ok {
		t.Fatal("family-sharing candidate repository does not expose household exit")
	}
	impact, err := exitRepository.PreviewHouseholdExit(ctx, recipient.AdultID)
	if err != nil {
		t.Fatalf("PreviewHouseholdExit(recipient) error = %v", err)
	}
	exit, err := exitRepository.ExitAdult(ctx, recipient.AdultID, impact.Revision, true)
	if err != nil || exit.CompartmentID != recipient.CompartmentID {
		t.Fatalf("ExitAdult() = %+v, error %v; want recipient compartment exit", exit, err)
	}
	recipient, err = first.Overview(ctx, recipient.AdultID)
	if err != nil || recipient.Revision != exit.Revision || recipient.CompartmentID != exit.CompartmentID {
		t.Fatalf("Overview(recipient after exit) = %+v, error %v; want exit revision/compartment", recipient, err)
	}
	v2, ok := first.(FamilySharingCopyDispositionV2Repository)
	if !ok {
		t.Fatal("family-sharing candidate repository does not expose copy-disposition v2")
	}
	operationID := "fcopyop_" + strings.Repeat("a", 32)
	acknowledge := func(repo FamilySharingCopyDispositionV2Repository, reviewRevision uint64) (agentcontext.FamilySharingCopyDispositionReceipt, bool, error) {
		return repo.AcknowledgeRecipientPanelCopyClearV2(ctx, recipient.AdultID, grant.ID,
			sourceItem.CompartmentID, recipient.CompartmentID, sourceItem.ID, sourceItem.Version,
			sourceItem.ContentSHA256, reviewRevision, operationID, true)
	}
	ownerSourceBefore, err := first.ReadItem(ctx, sharer.AdultID, sourceItem.CompartmentID, sourceItem.ID)
	if err != nil {
		t.Fatalf("ReadItem(owner before copy clear) error = %v", err)
	}
	receipt, created, err := acknowledge(v2, recipient.Revision)
	if err != nil || !created || receipt.RecipientCompartmentID != recipient.CompartmentID ||
		receipt.CompartmentID != sourceItem.CompartmentID || receipt.ItemVersion != sourceItem.Version ||
		receipt.ContentSHA256 != sourceItem.ContentSHA256 || receipt.ReviewedRevision != recipient.Revision ||
		receipt.OperationID != operationID || receipt.GrantStateAtClear != "revoked" ||
		receipt.SecureErasure != "not_claimed_or_verified" || receipt.RemoteDeletion != "not_claimed_or_verified" {
		t.Fatalf("AcknowledgeRecipientPanelCopyClearV2() = %+v, created %v, err %v; want exact post-exit recipient report", receipt, created, err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close before candidate reopen: %v", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer reopenedStore.Close()
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(reopened) error = %v", err)
	}
	reopenedV2, ok := reopened.(FamilySharingCopyDispositionV2Repository)
	if !ok {
		t.Fatal("reopened candidate repository does not expose copy-disposition v2")
	}
	recovered, err := reopenedV2.ReadRecipientPanelCopyDispositionV2(ctx, recipient.AdultID, grant.ID, operationID)
	if err != nil || recovered != receipt {
		t.Fatalf("ReadRecipientPanelCopyDispositionV2(after reopen) = %+v, error %v; want exact receipt %+v", recovered, err, receipt)
	}
	replayed, created, err := acknowledge(reopenedV2, recipient.Revision)
	if err != nil || created || replayed != receipt {
		t.Fatalf("same-operation replay after reopen = %+v, created %v, error %v; want unchanged receipt", replayed, created, err)
	}
	if _, _, err := reopenedV2.AcknowledgeRecipientPanelCopyClearV2(ctx, recipient.AdultID, grant.ID,
		sourceItem.CompartmentID, recipient.CompartmentID, sourceItem.ID, sourceItem.Version,
		sourceItem.ContentSHA256, recipient.Revision, "fcopyop_"+strings.Repeat("b", 32), true); err == nil {
		t.Fatal("changed operation ID replay succeeded; want fail-closed conflict")
	}
	ownerSourceAfter, err := reopened.ReadItem(ctx, sharer.AdultID, sourceItem.CompartmentID, sourceItem.ID)
	if err != nil || ownerSourceAfter != ownerSourceBefore {
		t.Fatalf("owner source after reopen = %+v, error %v; want unchanged owner item %+v", ownerSourceAfter, err, ownerSourceBefore)
	}
	recipientPrivateAfter, err := reopened.ReadItem(ctx, recipient.AdultID, recipientItem.CompartmentID, recipientItem.ID)
	if err != nil || recipientPrivateAfter != recipientItem {
		t.Fatalf("recipient private item after exit/reopen = %+v, error %v; want retained recipient item %+v", recipientPrivateAfter, err, recipientItem)
	}
	if _, err := reopened.ReadGrantedItem(ctx, recipient.AdultID, grant.ID, sourceItem.ID); err != agentcontext.ErrFamilySharingAccessDenied {
		t.Fatalf("recipient shared-item read after exit/reopen error = %v; want access denied", err)
	}
}
