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
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

type syntheticFamilySourceCustody struct {
	records map[string]FamilySharingSourceRecord
	calls   int
}

func newSyntheticFamilySourceCustody() *syntheticFamilySourceCustody {
	return &syntheticFamilySourceCustody{records: make(map[string]FamilySharingSourceRecord)}
}

func syntheticFamilySourceKey(compartmentID, sourceID, sourceRef string) string {
	return compartmentID + "\x00" + sourceID + "\x00" + sourceRef
}

func (s *syntheticFamilySourceCustody) put(compartmentID, sourceID, sourceRef string, sourceBytes []byte) {
	s.records[syntheticFamilySourceKey(compartmentID, sourceID, sourceRef)] = FamilySharingSourceRecord{
		CompartmentID: compartmentID, SourceID: sourceID, SourceRef: sourceRef,
		Bytes: append([]byte(nil), sourceBytes...),
	}
}

func (s *syntheticFamilySourceCustody) remove(compartmentID, sourceID, sourceRef string) {
	delete(s.records, syntheticFamilySourceKey(compartmentID, sourceID, sourceRef))
}

func (s *syntheticFamilySourceCustody) LoadSyntheticFamilySource(ctx context.Context, compartmentID, sourceID, sourceRef string) (FamilySharingSourceRecord, error) {
	s.calls++
	if err := ctx.Err(); err != nil {
		return FamilySharingSourceRecord{}, err
	}
	record, ok := s.records[syntheticFamilySourceKey(compartmentID, sourceID, sourceRef)]
	if !ok {
		return FamilySharingSourceRecord{}, ErrUnavailable
	}
	record.Bytes = append([]byte(nil), record.Bytes...)
	return record, nil
}

func TestFamilySharingCandidatePersistsPrivateCompartmentsAndExactGrantAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-sharing-candidate.db")
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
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
	adultB, err := first.Overview(ctx, "adult-synth-b")
	if err != nil {
		t.Fatal(err)
	}
	if adultA.AdultID == adultB.AdultID || adultA.CompartmentID == adultB.CompartmentID ||
		adultA.Retention != agentcontext.FamilySharingRetentionStoreCandidate ||
		adultA.Recovery != agentcontext.FamilySharingRecoveryStoreCandidate || adultA.DevicePairing != agentcontext.FamilySharingDevicePairingStatus {
		t.Fatalf("overviews = %#v / %#v; want distinct compartments and explicit unqualified store recovery/pairing", adultA, adultB)
	}
	item, err := first.CreateItem(ctx, "adult-synth-a", "SYNTHETIC_FAMILY_ITEM", "Synthetic private body", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.ReadItem(ctx, "adult-synth-b", item.CompartmentID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("direct cross-compartment read before grant error = %v; want denied", err)
	}
	invite, err := first.CreateInvitation(ctx, "adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review one synthetic item", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := first.AcceptInvitation(ctx, "adult-synth-b", invite.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if grant.Scope != agentcontext.FamilySharingScopePassportItemRead || grant.ItemID != item.ID || grant.CompartmentID != adultA.CompartmentID {
		t.Fatalf("accepted grant = %#v; want only the exact invited item and scope", grant)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(reopened) error = %v", err)
	}
	reopenedB, err := reopened.Overview(ctx, "adult-synth-b")
	if err != nil || reopenedB.CompartmentID != adultB.CompartmentID || len(reopenedB.IncomingGrants) != 1 || reopenedB.IncomingGrants[0].ID != grant.ID ||
		reopenedB.IncomingGrants[0].State != "active" {
		t.Fatalf("overview after close/reopen = %#v, error %v; want persisted recipient compartment and active exact grant", reopenedB, err)
	}
	readback, err := reopened.ReadGrantedItem(ctx, "adult-synth-b", grant.ID, item.ID)
	if err != nil || readback.Body != item.Body || readback.ContentSHA256 != item.ContentSHA256 {
		t.Fatalf("granted item after close/reopen = %#v, error %v; want persisted item content and digest", readback, err)
	}
	if _, err := reopened.ReadItem(ctx, "adult-synth-b", item.CompartmentID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("direct cross-compartment read after reopen error = %v; want denied", err)
	}
	if _, err := reopened.ReadGrantedItem(ctx, "adult-synth-b", grant.ID, "fitem_00000000000000000000000000000000"); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("grant reused for another item error = %v; want denied", err)
	}

	if _, err := reopened.RevokeGrant(ctx, "adult-synth-a", grant.ID, true); err != nil {
		t.Fatalf("revoke grant: %v", err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("close store after revoke: %v", err)
	}
	finalStore := openSyntheticStore(t, openTestDatabase(t, path))
	final, err := newFamilySharingRepository(finalStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(after revoke reopen) error = %v", err)
	}
	finalB, err := final.Overview(ctx, "adult-synth-b")
	if err != nil || len(finalB.IncomingGrants) != 1 || finalB.IncomingGrants[0].State != "revoked" {
		t.Fatalf("overview after persisted revoke = %#v, error %v; want revoked status", finalB, err)
	}
	if _, err := final.ReadGrantedItem(ctx, "adult-synth-b", grant.ID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("read after persisted revoke error = %v; want denied", err)
	}
}

func TestFamilySharingSourceCitationExactGrantRecovery(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-source-citation.db")
	now := time.Date(2026, time.November, 7, 17, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	sourceBytes := []byte("Synthetic agreement: café passage grants review of one note. Other text stays private.")
	quote := []byte("café passage grants review of one note")
	start := bytes.Index(sourceBytes, quote)
	if start < 0 {
		t.Fatal("synthetic citation fixture missing")
	}
	source := FamilySharingSourceSelection{
		SourceID: "synth-family-source-001", SourceRef: "synth-family-ref-001",
		StartByte: start, EndByte: start + len(quote),
	}
	reader := newSyntheticFamilySourceCustody()
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepositoryWithSourceReader(firstStore, clock, reader)
	if err != nil {
		t.Fatal(err)
	}
	linked, ok := first.(FamilySharingSourceLinkedRepository)
	if !ok {
		t.Fatal("candidate repository lacks synthetic source-linked creation")
	}
	owner, err := first.Overview(ctx, "adult-synth-source-owner")
	if err != nil {
		t.Fatal(err)
	}
	reader.put(owner.CompartmentID, source.SourceID, source.SourceRef, sourceBytes)
	recipient, err := first.Overview(ctx, "adult-synth-source-recipient")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewFamilySharingRepositoryWithSourceReader(firstStore, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("explicit source-reader constructor with nil reader = %v, want unavailable", err)
	}
	withoutReader, err := newFamilySharingRepository(firstStore, clock)
	if err != nil {
		t.Fatal(err)
	}
	withoutReaderLinked := withoutReader.(FamilySharingSourceLinkedRepository)
	if denied, err := withoutReaderLinked.CreateSourceLinkedItem(ctx, owner.AdultID, "Uncustodied synthetic item", "Must not persist", source, true); !errors.Is(err, ErrUnavailable) || denied.ID != "" {
		t.Fatalf("source-linked create without custody reader = %+v, %v; want no item", denied, err)
	}
	reader.records[syntheticFamilySourceKey(owner.CompartmentID, source.SourceID, source.SourceRef)] = FamilySharingSourceRecord{
		CompartmentID: recipient.CompartmentID, SourceID: source.SourceID, SourceRef: source.SourceRef, Bytes: sourceBytes,
	}
	if denied, err := linked.CreateSourceLinkedItem(ctx, owner.AdultID, "Wrong-compartment source", "Must not persist", source, true); !errors.Is(err, ErrCorruptStore) || denied.ID != "" {
		t.Fatalf("source-linked create with another adult's source = %+v, %v; want corrupt-binding denial", denied, err)
	}
	reader.put(owner.CompartmentID, source.SourceID, source.SourceRef, bytes.Repeat([]byte("x"), agentcontext.FamilySharingMaxSyntheticSourceBytes+1))
	if denied, err := linked.CreateSourceLinkedItem(ctx, owner.AdultID, "Oversized source", "Must not persist", source, true); !errors.Is(err, ErrCorruptStore) || denied.ID != "" {
		t.Fatalf("source-linked create with oversized reader result = %+v, %v; want bounded refusal", denied, err)
	}
	reader.put(owner.CompartmentID, source.SourceID, source.SourceRef, sourceBytes)
	beforeLinkedCreate, err := first.Overview(ctx, owner.AdultID)
	if err != nil || len(beforeLinkedCreate.Items) != 0 {
		t.Fatalf("owner items after rejected source-linked creates = %+v, %v; want no item", beforeLinkedCreate.Items, err)
	}
	shared, err := linked.CreateSourceLinkedItem(ctx, owner.AdultID, "Synthetic cited note", "Synthetic interpretation for one recipient", source, true)
	if err != nil {
		t.Fatal(err)
	}
	sourceDigest := sha256.Sum256(sourceBytes)
	quoteDigest := sha256.Sum256(quote)
	if shared.SourceID != source.SourceID || shared.SourceRef != source.SourceRef || shared.StartByte != start || shared.EndByte != start+len(quote) ||
		shared.Quote != string(quote) || shared.CitationSHA256 == "" || shared.QuoteSHA256 != hex.EncodeToString(quoteDigest[:]) ||
		shared.SourceSHA256 != hex.EncodeToString(sourceDigest[:]) {
		t.Fatalf("created source citation = %+v; want exact synthetic reference, bytes, and digests", shared.FamilySharingSourceCitation)
	}
	siblingSource := source
	siblingSource.StartByte = bytes.Index(sourceBytes, []byte("Other text stays private"))
	siblingSource.EndByte = siblingSource.StartByte + len("Other text stays private")
	sibling, err := linked.CreateSourceLinkedItem(ctx, owner.AdultID, "Synthetic private sibling", "Synthetic second item", siblingSource, true)
	if err != nil {
		t.Fatal(err)
	}
	if denied, err := first.ReadItem(ctx, "adult-synth-source-recipient", shared.CompartmentID, shared.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.SourceID != "" {
		t.Fatalf("recipient direct read before grant = %+v, %v; want content-free denial", denied, err)
	}
	if _, err := linked.CreateSourceLinkedItem(ctx, owner.AdultID, "Invalid UTF-8 span", "Synthetic text", FamilySharingSourceSelection{
		SourceID: source.SourceID, SourceRef: source.SourceRef,
		StartByte: start + 4, EndByte: start + len(quote),
	}, true); !errors.Is(err, agentcontext.ErrFamilySharingInvalid) {
		t.Fatalf("split UTF-8 citation boundary = %v, want invalid", err)
	}
	reader.remove(owner.CompartmentID, source.SourceID, source.SourceRef)
	if _, err := first.CreateInvitation(ctx, owner.AdultID, "adult-synth-source-recipient", shared.ID, shared.Version,
		shared.ContentSHA256, "Must not invite without source", 3600, true); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("invitation after independent source removal = %v, want fail-closed refusal", err)
	}
	reader.put(owner.CompartmentID, source.SourceID, source.SourceRef, sourceBytes)
	invitation, err := first.CreateInvitation(ctx, owner.AdultID, "adult-synth-source-recipient", shared.ID, shared.Version,
		shared.ContentSHA256, "Review only this cited synthetic note", 3600, true)
	if err != nil || invitation.ItemCitationSHA256 != shared.CitationSHA256 {
		t.Fatalf("source-bound invitation = %+v, %v; want exact citation digest", invitation, err)
	}
	preview, err := first.Overview(ctx, "adult-synth-source-recipient")
	if err != nil || len(preview.IncomingInvites) != 1 || preview.IncomingInvites[0].ID != invitation.ID {
		t.Fatalf("recipient invites after rejected uncustodied attempt = %+v, %v; want only accepted invitation", preview.IncomingInvites, err)
	}
	reader.remove(owner.CompartmentID, source.SourceID, source.SourceRef)
	if _, err := first.AcceptInvitation(ctx, "adult-synth-source-recipient", invitation.ID, true); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("acceptance after independent source removal = %v, want fail-closed refusal", err)
	}
	reader.put(owner.CompartmentID, source.SourceID, source.SourceRef, sourceBytes)
	grant, err := first.AcceptInvitation(ctx, "adult-synth-source-recipient", invitation.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	assertShared := func(label string, item agentcontext.FamilySharingItem, readErr error) {
		t.Helper()
		if readErr != nil || item.ID != shared.ID || item.Body != shared.Body || item.ContentSHA256 != shared.ContentSHA256 ||
			item.FamilySharingSourceCitation != shared.FamilySharingSourceCitation {
			t.Fatalf("%s = %+v, %v; want exact item and source citation", label, item, readErr)
		}
	}
	got, err := first.ReadGrantedItem(ctx, "adult-synth-source-recipient", grant.ID, shared.ID)
	assertShared("recipient granted read", got, err)
	if denied, err := first.ReadGrantedItem(ctx, "adult-synth-source-recipient", grant.ID, sibling.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.SourceID != "" {
		t.Fatalf("sibling read with exact grant = %+v, %v; want content-free denial", denied, err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	reopened, err := newFamilySharingRepositoryWithSourceReader(reopenedStore, clock, reader)
	if err != nil {
		t.Fatal(err)
	}
	got, err = reopened.ReadGrantedItem(ctx, "adult-synth-source-recipient", grant.ID, shared.ID)
	assertShared("recipient read after reopen", got, err)
	if denied, err := reopened.ReadGrantedItem(ctx, "adult-synth-source-recipient", grant.ID, sibling.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.SourceID != "" {
		t.Fatalf("sibling read after reopen = %+v, %v; want content-free denial", denied, err)
	}
	withoutReader, err = newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatal(err)
	}
	if denied, err := withoutReader.ReadGrantedItem(ctx, "adult-synth-source-recipient", grant.ID, shared.ID); !errors.Is(err, ErrUnavailable) || denied.SourceID != "" {
		t.Fatalf("granted read without source reader = %+v, %v; want fail-closed denial", denied, err)
	}
	reader.remove(owner.CompartmentID, source.SourceID, source.SourceRef)
	if denied, err := reopened.ReadItem(ctx, owner.AdultID, shared.CompartmentID, shared.ID); !errors.Is(err, ErrUnavailable) || denied.SourceID != "" {
		t.Fatalf("owner read after independent source removal = %+v, %v; want fail-closed denial", denied, err)
	}
	if denied, err := reopened.ReadGrantedItem(ctx, "adult-synth-source-recipient", grant.ID, shared.ID); !errors.Is(err, ErrUnavailable) || denied.SourceID != "" {
		t.Fatalf("granted read after independent source removal = %+v, %v; want fail-closed denial", denied, err)
	}
	loadsBeforeForeignRead := reader.calls
	if denied, err := reopened.ReadItem(ctx, "adult-synth-source-recipient", shared.CompartmentID, shared.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.SourceID != "" || reader.calls != loadsBeforeForeignRead {
		t.Fatalf("foreign direct read with source unavailable = %+v, %v; want denial before source lookup", denied, err)
	}
	reader.put(owner.CompartmentID, source.SourceID, source.SourceRef, []byte("Changed synthetic source with the same reference."))
	if denied, err := reopened.ReadGrantedItem(ctx, "adult-synth-source-recipient", grant.ID, shared.ID); !errors.Is(err, ErrCorruptStore) || denied.SourceID != "" {
		t.Fatalf("granted read after source digest drift = %+v, %v; want corrupt-source denial", denied, err)
	}
	reader.records[syntheticFamilySourceKey(owner.CompartmentID, source.SourceID, source.SourceRef)] = FamilySharingSourceRecord{
		CompartmentID: recipient.CompartmentID, SourceID: source.SourceID, SourceRef: source.SourceRef, Bytes: sourceBytes,
	}
	if denied, err := reopened.ReadGrantedItem(ctx, "adult-synth-source-recipient", grant.ID, shared.ID); !errors.Is(err, ErrCorruptStore) || denied.SourceID != "" {
		t.Fatalf("granted read with another adult's source binding = %+v, %v; want corrupt-binding denial", denied, err)
	}
	reader.remove(owner.CompartmentID, source.SourceID, source.SourceRef)
	if _, err := reopened.RevokeGrant(ctx, owner.AdultID, grant.ID, true); err != nil {
		t.Fatalf("revocation must remain available after source removal: %v", err)
	}
	reader.put(owner.CompartmentID, source.SourceID, source.SourceRef, sourceBytes)
	if err := reopenedStore.Close(); err != nil {
		t.Fatal(err)
	}

	finalStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer finalStore.Close()
	final, err := newFamilySharingRepositoryWithSourceReader(finalStore, clock, reader)
	if err != nil {
		t.Fatal(err)
	}
	if denied, err := final.ReadGrantedItem(ctx, "adult-synth-source-recipient", grant.ID, shared.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.SourceID != "" {
		t.Fatalf("recipient read after revocation/reopen = %+v, %v; want content-free denial", denied, err)
	}
	got, err = final.ReadItem(ctx, owner.AdultID, shared.CompartmentID, shared.ID)
	assertShared("owner read after revocation/reopen", got, err)
	if denied, err := final.ReadItem(ctx, "adult-synth-source-recipient", shared.CompartmentID, shared.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.SourceID != "" {
		t.Fatalf("recipient direct read after revocation/reopen = %+v, %v; want content-free denial", denied, err)
	}
	var payload []byte
	if err := finalStore.conn.QueryRowContext(ctx, `SELECT payload FROM bhg_private_personal_family_sharing WHERE singleton = 1`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Replace(payload, quote, []byte("café passage grants review of two note"), 1)
	if bytes.Equal(tampered, payload) {
		t.Fatal("persisted exact citation quote was not found")
	}
	if _, err := finalStore.conn.ExecContext(ctx, `UPDATE bhg_private_personal_family_sharing SET payload = ? WHERE singleton = 1`, tampered); err != nil {
		t.Fatal(err)
	}
	if err := finalStore.Close(); err != nil {
		t.Fatal(err)
	}
	corruptStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer corruptStore.Close()
	corrupt, err := newFamilySharingRepositoryWithSourceReader(corruptStore, clock, reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := corrupt.ReadItem(ctx, owner.AdultID, shared.CompartmentID, shared.ID); !errors.Is(err, ErrCorruptStore) {
		t.Fatalf("owner read after persisted citation tamper = %v, want corrupt-store denial", err)
	}
}

func TestFamilySharingSourceCitationDeviceRevisionSurvivesStoreReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-cited-device-revision.db")
	now := time.Date(2026, time.November, 7, 17, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	reader := newSyntheticFamilySourceCustody()
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepositoryWithSourceReader(firstStore, clock, reader)
	if err != nil {
		t.Fatal(err)
	}
	linked, ok := first.(FamilySharingSourceLinkedRepository)
	if !ok {
		t.Fatal("candidate repository lacks synthetic source-linked creation")
	}
	var owner agentcontext.FamilySharingOverview
	for _, adultID := range []string{"adult-synth-cited-owner", "adult-synth-cited-recipient"} {
		overview, err := first.Overview(ctx, adultID)
		if err != nil {
			t.Fatal(err)
		}
		if adultID == "adult-synth-cited-owner" {
			owner = overview
		}
	}
	deviceA, err := first.RegisterDevice(ctx, "adult-synth-cited-owner", "Synthetic device A", true)
	if err != nil {
		t.Fatal(err)
	}
	deviceB, err := first.RegisterDevice(ctx, "adult-synth-cited-owner", "Synthetic device B", true)
	if err != nil {
		t.Fatal(err)
	}
	sourceBytes := []byte("Synthetic source links one exact café passage to a private note.")
	start := bytes.Index(sourceBytes, []byte("café passage"))
	reader.put(owner.CompartmentID, "synth-device-source-002", "synth-device-ref-002", sourceBytes)
	item, err := linked.CreateSourceLinkedItem(ctx, "adult-synth-cited-owner", "Synthetic cited note", "Initial synthetic wording",
		FamilySharingSourceSelection{
			SourceID: "synth-device-source-002", SourceRef: "synth-device-ref-002",
			StartByte: start, EndByte: start + len("café passage"),
		}, true)
	if err != nil {
		t.Fatal(err)
	}
	invitation, err := first.CreateInvitation(ctx, "adult-synth-cited-owner", "adult-synth-cited-recipient", item.ID, item.Version,
		item.ContentSHA256, "Review this cited synthetic item", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := first.AcceptInvitation(ctx, "adult-synth-cited-recipient", invitation.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	const operationID = "fsyncop_22222222222222222222222222222222"
	updated, err := first.SyncDeviceItem(ctx, "adult-synth-cited-owner", deviceA.ID, operationID, item.ID, item.Version,
		item.Title, "Corrected synthetic wording", true)
	if err != nil || updated.Item.FamilySharingSourceCitation != item.FamilySharingSourceCitation || updated.Item.Version != item.Version+1 {
		t.Fatalf("source-linked device revision = %+v, %v; want exact citation retained at new version", updated, err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer reopenedStore.Close()
	reopened, err := newFamilySharingRepositoryWithSourceReader(reopenedStore, clock, reader)
	if err != nil {
		t.Fatal(err)
	}
	ownerRead, err := reopened.ReadItem(ctx, "adult-synth-cited-owner", item.CompartmentID, item.ID)
	if err != nil || ownerRead.Body != updated.Item.Body || ownerRead.Version != updated.Item.Version ||
		ownerRead.FamilySharingSourceCitation != item.FamilySharingSourceCitation {
		t.Fatalf("owner item after device revision/reopen = %+v, %v; want exact correction and citation", ownerRead, err)
	}
	if denied, err := reopened.ReadGrantedItem(ctx, "adult-synth-cited-recipient", grant.ID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingConflict) || denied.SourceID != "" {
		t.Fatalf("old grant after device revision/reopen = %+v, %v; want content-free conflict", denied, err)
	}
	batch, err := reopened.ReadDeviceChanges(ctx, "adult-synth-cited-owner", deviceB.ID)
	if err != nil || len(batch.Events) != 2 || batch.Events[1].Item.FamilySharingSourceCitation != item.FamilySharingSourceCitation {
		t.Fatalf("second-device batch after store reopen = %+v, %v; want cited revision", batch, err)
	}
	reader.remove(owner.CompartmentID, item.SourceID, item.SourceRef)
	if denied, err := reopened.ReadDeviceChanges(ctx, "adult-synth-cited-owner", deviceB.ID); !errors.Is(err, ErrUnavailable) || len(denied.Events) != 0 {
		t.Fatalf("second-device read after source removal = %+v, %v; want content-free denial", denied, err)
	}
	if denied, err := reopened.SyncDeviceItem(ctx, "adult-synth-cited-owner", deviceA.ID, operationID, item.ID, item.Version,
		item.Title, "Corrected synthetic wording", true); !errors.Is(err, ErrUnavailable) || denied.Item.ID != "" {
		t.Fatalf("device replay after source removal = %+v, %v; want content-free denial", denied, err)
	}
	reader.put(owner.CompartmentID, item.SourceID, item.SourceRef, sourceBytes)
	beforeReplay, err := reopened.Overview(ctx, "adult-synth-cited-owner")
	if err != nil {
		t.Fatal(err)
	}
	replay, err := reopened.SyncDeviceItem(ctx, "adult-synth-cited-owner", deviceA.ID, operationID, item.ID, item.Version,
		item.Title, "Corrected synthetic wording", true)
	if err != nil || !replay.Replayed || replay.Item.FamilySharingSourceCitation != item.FamilySharingSourceCitation {
		t.Fatalf("device operation replay after reopen = %+v, %v; want exact cited result", replay, err)
	}
	afterReplay, err := reopened.Overview(ctx, "adult-synth-cited-owner")
	if err != nil || afterReplay.Revision != beforeReplay.Revision {
		t.Fatalf("revision after cited operation replay = %d, %v; want unchanged %d", afterReplay.Revision, err, beforeReplay.Revision)
	}
}

func TestFamilySharingCandidateRejectsAmbiguousGrantStateAfterReopen(t *testing.T) {
	for _, test := range []struct {
		name       string
		grantState []byte
	}{
		{name: "duplicate exact key", grantState: []byte(`"state":"revoked","state":"active","granted_at":`)},
		{name: "case variant key", grantState: []byte(`"State":"revoked","state":"active","granted_at":`)},
	} {
		t.Run(test.name, func(t *testing.T) {
			checkAmbiguousFamilyGrantStateAfterReopen(t, test.grantState)
		})
	}
}

func checkAmbiguousFamilyGrantStateAfterReopen(t *testing.T, grantState []byte) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-duplicate-grant-state.db")
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepository(firstStore, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Overview(ctx, "adult-synth-share-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Overview(ctx, "adult-synth-share-b"); err != nil {
		t.Fatal(err)
	}
	item, err := first.CreateItem(ctx, "adult-synth-share-a", "Synthetic exact item", "Synthetic private wording", true)
	if err != nil {
		t.Fatal(err)
	}
	invitation, err := first.CreateInvitation(ctx, "adult-synth-share-a", "adult-synth-share-b", item.ID, item.Version,
		item.ContentSHA256, "Review this one synthetic item", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := first.AcceptInvitation(ctx, "adult-synth-share-b", invitation.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.ReadGrantedItem(ctx, "adult-synth-share-b", grant.ID, item.ID); err != nil {
		t.Fatalf("read before payload tamper: %v", err)
	}

	var payload []byte
	if err := firstStore.conn.QueryRowContext(ctx, `SELECT payload FROM bhg_private_personal_family_sharing WHERE singleton = 1`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	activeGrantState := []byte(`"state":"active","granted_at":`)
	if count := bytes.Count(payload, activeGrantState); count != 1 {
		t.Fatalf("active grant state occurrences = %d, want exactly one", count)
	}
	// The previous decoder accepted the last key and reopened this as active.
	tampered := bytes.Replace(payload, activeGrantState, grantState, 1)
	if _, err := firstStore.conn.ExecContext(ctx, `UPDATE bhg_private_personal_family_sharing SET payload = ? WHERE singleton = 1`, tampered); err != nil {
		t.Fatal(err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer reopenedStore.Close()
	reopened, err := newFamilySharingRepository(reopenedStore, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.ReadGrantedItem(ctx, "adult-synth-share-b", grant.ID, item.ID); !errors.Is(err, ErrCorruptStore) {
		t.Fatalf("recipient read after ambiguous grant state = %v, want corrupt-store denial", err)
	}
	if _, err := reopened.Overview(ctx, "adult-synth-share-a"); !errors.Is(err, ErrCorruptStore) {
		t.Fatalf("sharer overview after ambiguous grant state = %v, want corrupt-store denial without a reset", err)
	}
}

func TestFamilySharingCandidateReopensVersionOneSerializedPrivateItem(t *testing.T) {
	// These fields and their order match the v1 snapshot schema. In particular,
	// v1 items had no version or updated_at fields to re-marshal on load.
	type versionOneItem struct {
		ID            string    `json:"id"`
		CompartmentID string    `json:"compartment_id"`
		Title         string    `json:"title"`
		Body          string    `json:"body"`
		ContentSHA256 string    `json:"content_sha256"`
		CreatedAt     time.Time `json:"created_at"`
	}
	type versionOneCompartment struct {
		ID      string           `json:"id"`
		AdultID string           `json:"adult_id"`
		Items   []versionOneItem `json:"items"`
	}
	type versionOneSnapshot struct {
		Version      int                     `json:"version"`
		Revision     uint64                  `json:"revision"`
		Compartments []versionOneCompartment `json:"compartments"`
		Invitations  []json.RawMessage       `json:"invitations"`
		Grants       []json.RawMessage       `json:"grants"`
	}

	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-version-one.db")
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepository(firstStore, clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Overview(ctx, "adult-synth-legacy-a"); err != nil {
		t.Fatal(err)
	}
	var storeID string
	if err := firstStore.conn.QueryRowContext(ctx, `SELECT store_id FROM bhg_private_personal_family_sharing WHERE singleton = 1`).Scan(&storeID); err != nil {
		t.Fatal(err)
	}

	source := agentcontext.NewFamilySharingStoreWithClock(clock)
	for _, adultID := range []string{"adult-synth-legacy-a", "adult-synth-legacy-b"} {
		if _, err := source.Overview(adultID); err != nil {
			t.Fatal(err)
		}
	}
	item, err := source.CreateItem("adult-synth-legacy-a", "Synthetic legacy item", "Synthetic private legacy wording", true)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := source.SnapshotState()
	legacy := versionOneSnapshot{Version: 1, Revision: snapshot.Revision, Invitations: []json.RawMessage{}, Grants: []json.RawMessage{}}
	for _, compartment := range snapshot.Compartments {
		prior := versionOneCompartment{ID: compartment.ID, AdultID: compartment.AdultID, Items: make([]versionOneItem, 0, len(compartment.Items))}
		for _, record := range compartment.Items {
			prior.Items = append(prior.Items, versionOneItem{
				ID: record.ID, CompartmentID: record.CompartmentID, Title: record.Title, Body: record.Body,
				ContentSHA256: record.ContentSHA256, CreatedAt: record.CreatedAt,
			})
		}
		legacy.Compartments = append(legacy.Compartments, prior)
	}
	payload, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	var decoded agentcontext.FamilySharingStoreSnapshot
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	modernEncoding, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(payload, modernEncoding) {
		t.Fatal("v1 fixture unexpectedly matches current serialization; it must exercise the upgrade path")
	}
	if _, err := firstStore.conn.ExecContext(ctx, `UPDATE bhg_private_personal_family_sharing SET revision = ?, payload = ? WHERE singleton = 1 AND store_id = ?`, legacy.Revision, payload, storeID); err != nil {
		t.Fatal(err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatal(err)
	}
	readback, err := reopened.ReadItem(ctx, "adult-synth-legacy-a", item.CompartmentID, item.ID)
	if err != nil || readback.Body != item.Body || readback.ContentSHA256 != item.ContentSHA256 || readback.Version != 1 || !readback.UpdatedAt.Equal(item.CreatedAt) {
		t.Fatalf("owner read after v1 reopen = %#v, %v; want exact private wording and upgraded item metadata", readback, err)
	}
	if _, err := reopened.ReadItem(ctx, "adult-synth-legacy-b", item.CompartmentID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("other adult read after v1 reopen = %v, want denied", err)
	}
	var upgradedPayload []byte
	if err := reopenedStore.conn.QueryRowContext(ctx, `SELECT payload FROM bhg_private_personal_family_sharing WHERE singleton = 1`).Scan(&upgradedPayload); err != nil {
		t.Fatal(err)
	}
	var upgraded agentcontext.FamilySharingStoreSnapshot
	if err := json.Unmarshal(upgradedPayload, &upgraded); err != nil || upgraded.Version != agentcontext.FamilySharingStateVersion {
		t.Fatalf("persisted version after v1 reopen = %d, decode error = %v; want %d", upgraded.Version, err, agentcontext.FamilySharingStateVersion)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatal(err)
	}

	finalStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer finalStore.Close()
	final, err := newFamilySharingRepository(finalStore, clock)
	if err != nil {
		t.Fatal(err)
	}
	finalItem, err := final.ReadItem(ctx, "adult-synth-legacy-a", item.CompartmentID, item.ID)
	if err != nil || finalItem.Body != item.Body || finalItem.ContentSHA256 != item.ContentSHA256 {
		t.Fatalf("owner read after upgraded reopen = %#v, %v; want preserved private item", finalItem, err)
	}
}

func TestFamilySharingCandidatePersistsPassportOwnerCompartmentBindingsAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-owner-bindings-candidate.db")
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepository(firstStore, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	binder, ok := first.(FamilySharingPrincipalBindingRepository)
	if !ok {
		t.Fatal("family repository does not expose the principal-binding consumer")
	}
	identityA := agentcontext.FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-a", AdultID: "adult-synth-a", IdentityRevision: 7}
	identityB := agentcontext.FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-b", AdultID: "adult-synth-b", IdentityRevision: 13}
	bindingA, err := binder.BindPassportOwnerToAdult(ctx, identityA)
	if err != nil {
		t.Fatalf("bind owner A: %v", err)
	}
	bindingB, err := binder.BindPassportOwnerToAdult(ctx, identityB)
	if err != nil {
		t.Fatalf("bind owner B: %v", err)
	}
	if bindingA.CompartmentID == bindingB.CompartmentID {
		t.Fatalf("owner bindings share compartment %q; want separate private compartments", bindingA.CompartmentID)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer reopenedStore.Close()
	reopened, err := newFamilySharingRepository(reopenedStore, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	reopenedBinder := reopened.(FamilySharingPrincipalBindingRepository)
	if got, err := reopenedBinder.BindPassportOwnerToAdult(ctx, identityA); err != nil || got != bindingA {
		t.Fatalf("owner A binding after candidate close/reopen = %#v, %v; want exact persisted binding", got, err)
	}
	if got, err := reopenedBinder.BindPassportOwnerToAdult(ctx, identityB); err != nil || got != bindingB {
		t.Fatalf("owner B binding after candidate close/reopen = %#v, %v; want exact persisted binding", got, err)
	}
	if _, err := reopenedBinder.BindPassportOwnerToAdult(ctx, agentcontext.FamilySharingPrincipalIdentity{
		PassportOwnerID: identityA.PassportOwnerID, AdultID: identityA.AdultID, IdentityRevision: identityA.IdentityRevision + 1,
	}); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Fatalf("stale owner identity after candidate reopen error = %v; want conflict", err)
	}
}

func TestFamilySharingCandidateExpirySurvivesStoreReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-sharing-expiry.db")
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepository(firstStore, clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Overview(ctx, "adult-synth-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Overview(ctx, "adult-synth-b"); err != nil {
		t.Fatal(err)
	}
	item, err := first.CreateItem(ctx, "adult-synth-a", "SYNTHETIC_EXPIRING_ITEM", "Synthetic expiry body", true)
	if err != nil {
		t.Fatal(err)
	}
	invite, err := first.CreateInvitation(ctx, "adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Short synthetic grant", agentcontext.FamilySharingMinInviteSeconds, true)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := first.AcceptInvitation(ctx, "adult-synth-b", invite.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}

	now = now.Add(time.Duration(agentcontext.FamilySharingMinInviteSeconds) * time.Second)
	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer reopenedStore.Close()
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatal(err)
	}
	overview, err := reopened.Overview(ctx, "adult-synth-b")
	if err != nil || len(overview.IncomingGrants) != 1 || overview.IncomingGrants[0].State != "expired" {
		t.Fatalf("overview after expiry and reopen = %#v, error %v; want persisted grant shown expired", overview, err)
	}
	if _, err := reopened.ReadGrantedItem(ctx, "adult-synth-b", grant.ID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("read after expiry and reopen error = %v; want denied", err)
	}
	if _, err := reopened.RevokeGrant(ctx, "adult-synth-a", grant.ID, true); !errors.Is(err, agentcontext.ErrFamilySharingExpired) {
		t.Fatalf("revoke after expiry and reopen error = %v; want expired", err)
	}
}

func TestFamilySharingCandidatePersistsStaleInvitationAfterItemEdit(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-sharing-stale-invitation.db")
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepository(firstStore, clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Overview(ctx, "adult-synth-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Overview(ctx, "adult-synth-b"); err != nil {
		t.Fatal(err)
	}
	item, err := first.CreateItem(ctx, "adult-synth-a", "SYNTHETIC_INVITED_TITLE", "Original synthetic item", true)
	if err != nil {
		t.Fatal(err)
	}
	invitation, err := first.CreateInvitation(ctx, "adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review this exact synthetic item", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	device, err := first.RegisterDevice(ctx, "adult-synth-a", "Synthetic invitation editor", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.SyncDeviceItem(ctx, "adult-synth-a", device.ID, "fsyncop_00000000000000000000000000000031",
		item.ID, item.Version, "SYNTHETIC_REVISED_TITLE", "Revised synthetic item", true); err != nil {
		t.Fatalf("SyncDeviceItem(edit invited item) error = %v", err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close store with stale invitation: %v", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(reopen stale invitation) error = %v", err)
	}
	adultB, err := reopened.Overview(ctx, "adult-synth-b")
	if err != nil || len(adultB.IncomingInvites) != 1 || adultB.IncomingInvites[0].ID != invitation.ID ||
		adultB.IncomingInvites[0].State != "stale" || len(adultB.IncomingGrants) != 0 {
		t.Fatalf("Overview(adult B after reopen) = %#v, error %v; want stale invitation without grant", adultB, err)
	}
	if _, err := reopened.AcceptInvitation(ctx, "adult-synth-b", invitation.ID, true); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Fatalf("AcceptInvitation(after reopen) error = %v; want conflict", err)
	}
	if _, err := reopened.ReadItem(ctx, "adult-synth-b", item.CompartmentID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("ReadItem(direct cross-compartment after reopen) error = %v; want denied", err)
	}
}

func TestFamilySharingCandidatePersistsDeclinedInvitationAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-sharing-declined-invitation.db")
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepository(firstStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(first) error = %v, want nil", err)
	}
	if _, err := first.Overview(ctx, "adult-synth-a"); err != nil {
		t.Fatalf("Overview(adult-synth-a) error = %v, want nil", err)
	}
	if _, err := first.Overview(ctx, "adult-synth-b"); err != nil {
		t.Fatalf("Overview(adult-synth-b) error = %v, want nil", err)
	}
	item, err := first.CreateItem(ctx, "adult-synth-a", "SYNTHETIC_DECLINED_TITLE", "Synthetic declined invitation body", true)
	if err != nil {
		t.Fatalf("CreateItem() error = %v, want nil", err)
	}
	invitation, err := first.CreateInvitation(ctx, "adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review one synthetic item", 3600, true)
	if err != nil {
		t.Fatalf("CreateInvitation() error = %v, want nil", err)
	}
	declined, err := first.DeclineInvitation(ctx, "adult-synth-b", invitation.ID, true)
	if err != nil || declined.State != agentcontext.FamilySharingInvitationStateDeclined || declined.GrantID != "" {
		t.Fatalf("DeclineInvitation(recipient) = %#v, %v, want declined state without grant", declined, err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close store after decline: %v", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer reopenedStore.Close()
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(reopened) error = %v, want nil", err)
	}
	for _, adultID := range []string{"adult-synth-a", "adult-synth-b"} {
		overview, err := reopened.Overview(ctx, adultID)
		if err != nil {
			t.Fatalf("Overview(%s after reopen) error = %v, want nil", adultID, err)
		}
		var invitations []agentcontext.FamilySharingInvitation
		if adultID == "adult-synth-a" {
			invitations = overview.OutgoingInvites
		} else {
			invitations = overview.IncomingInvites
		}
		if len(invitations) != 1 || invitations[0].ID != invitation.ID ||
			invitations[0].State != agentcontext.FamilySharingInvitationStateDeclined || invitations[0].GrantID != "" ||
			len(overview.IncomingGrants) != 0 || len(overview.OutgoingGrants) != 0 {
			t.Errorf("Overview(%s after reopen) = %#v, want persisted declined invitation and no grant", adultID, overview)
		}
	}
	replayed, err := reopened.DeclineInvitation(ctx, "adult-synth-b", invitation.ID, true)
	if err != nil || replayed.State != agentcontext.FamilySharingInvitationStateDeclined || replayed.GrantID != "" {
		t.Errorf("DeclineInvitation(replay after reopen) = %#v, %v, want same declined receipt", replayed, err)
	}
	if _, err := reopened.AcceptInvitation(ctx, "adult-synth-b", invitation.ID, true); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Errorf("AcceptInvitation(after persisted decline) error = %v, want conflict", err)
	}
	if _, err := reopened.ReadItem(ctx, "adult-synth-b", item.CompartmentID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Errorf("ReadItem(after declined invite reopen) error = %v, want denied", err)
	}
}

func TestFamilySharingCandidatePersistsCancelledInvitationAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-sharing-cancelled-invitation.db")
	clock := func() time.Time { return time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC) }
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepository(firstStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(first) error = %v, want nil", err)
	}
	if _, err := first.Overview(ctx, "adult-synth-a"); err != nil {
		t.Fatalf("Overview(adult-synth-a) error = %v, want nil", err)
	}
	if _, err := first.Overview(ctx, "adult-synth-b"); err != nil {
		t.Fatalf("Overview(adult-synth-b) error = %v, want nil", err)
	}
	item, err := first.CreateItem(ctx, "adult-synth-a", "SYNTHETIC_CANCELLED_TITLE", "Synthetic cancelled item", true)
	if err != nil {
		t.Fatalf("CreateItem() error = %v, want nil", err)
	}
	invitation, err := first.CreateInvitation(ctx, "adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review one synthetic item", 3600, true)
	if err != nil {
		t.Fatalf("CreateInvitation() error = %v, want nil", err)
	}
	cancelled, err := first.CancelInvitation(ctx, "adult-synth-a", invitation.ID, true)
	if err != nil || cancelled.State != agentcontext.FamilySharingInvitationStateCancelled || cancelled.GrantID != "" {
		t.Fatalf("CancelInvitation(sharer) = %#v, %v, want cancelled state without grant", cancelled, err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close store after cancellation: %v", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer reopenedStore.Close()
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(reopened) error = %v, want nil", err)
	}
	for _, adultID := range []string{"adult-synth-a", "adult-synth-b"} {
		overview, err := reopened.Overview(ctx, adultID)
		if err != nil {
			t.Fatalf("Overview(%s after reopen) error = %v, want nil", adultID, err)
		}
		var invitations []agentcontext.FamilySharingInvitation
		if adultID == "adult-synth-a" {
			invitations = overview.OutgoingInvites
		} else {
			invitations = overview.IncomingInvites
		}
		if len(invitations) != 1 || invitations[0].ID != invitation.ID ||
			invitations[0].State != agentcontext.FamilySharingInvitationStateCancelled || invitations[0].GrantID != "" ||
			len(overview.IncomingGrants) != 0 || len(overview.OutgoingGrants) != 0 {
			t.Errorf("Overview(%s after reopen) = %#v, want persisted cancelled invitation and no grant", adultID, overview)
		}
	}
	replayed, err := reopened.CancelInvitation(ctx, "adult-synth-a", invitation.ID, true)
	if err != nil || replayed.State != agentcontext.FamilySharingInvitationStateCancelled || replayed.GrantID != "" {
		t.Errorf("CancelInvitation(replay after reopen) = %#v, %v, want same cancelled receipt", replayed, err)
	}
	if _, err := reopened.AcceptInvitation(ctx, "adult-synth-b", invitation.ID, true); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Errorf("AcceptInvitation(after persisted cancellation) error = %v, want conflict", err)
	}
	if _, err := reopened.ReadItem(ctx, "adult-synth-b", item.CompartmentID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Errorf("ReadItem(after cancelled invite reopen) error = %v, want denied", err)
	}
}

func TestFamilySharingCandidatePersistsRecipientSurrenderAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-sharing-recipient-surrender.db")
	clock := func() time.Time { return time.Date(2026, time.November, 4, 22, 0, 0, 0, time.UTC) }
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepository(firstStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(first) error = %v, want nil", err)
	}
	if _, err := first.Overview(ctx, "adult-synth-a"); err != nil {
		t.Fatalf("Overview(adult-synth-a) error = %v, want nil", err)
	}
	if _, err := first.Overview(ctx, "adult-synth-b"); err != nil {
		t.Fatalf("Overview(adult-synth-b) error = %v, want nil", err)
	}
	item, err := first.CreateItem(ctx, "adult-synth-a", "SYNTHETIC_SURRENDER_TITLE", "Synthetic shared item", true)
	if err != nil {
		t.Fatalf("CreateItem() error = %v, want nil", err)
	}
	invitation, err := first.CreateInvitation(ctx, "adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review one synthetic item", 3600, true)
	if err != nil {
		t.Fatalf("CreateInvitation() error = %v, want nil", err)
	}
	grant, err := first.AcceptInvitation(ctx, "adult-synth-b", invitation.ID, true)
	if err != nil {
		t.Fatalf("AcceptInvitation() error = %v, want nil", err)
	}
	surrendered, err := first.SurrenderGrant(ctx, "adult-synth-b", grant.ID, true)
	if err != nil || surrendered.State != agentcontext.FamilySharingGrantStateSurrendered || surrendered.SurrenderedAt == nil {
		t.Fatalf("SurrenderGrant(recipient) = %#v, %v; want surrendered receipt", surrendered, err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close store after surrender: %v", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer reopenedStore.Close()
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(reopened) error = %v, want nil", err)
	}
	for _, adultID := range []string{"adult-synth-a", "adult-synth-b"} {
		overview, err := reopened.Overview(ctx, adultID)
		if err != nil {
			t.Fatalf("Overview(%s after reopen) error = %v, want nil", adultID, err)
		}
		grants := overview.OutgoingGrants
		if adultID == "adult-synth-b" {
			grants = overview.IncomingGrants
		}
		if len(grants) != 1 || grants[0].ID != grant.ID || grants[0].State != agentcontext.FamilySharingGrantStateSurrendered ||
			grants[0].SurrenderedAt == nil || !grants[0].SurrenderedAt.Equal(*surrendered.SurrenderedAt) || grants[0].RevokedAt != nil {
			t.Errorf("Overview(%s after reopen) grants = %#v, want persisted surrender receipt", adultID, grants)
		}
	}
	if _, err := reopened.ReadGrantedItem(ctx, "adult-synth-b", grant.ID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Errorf("ReadGrantedItem(after surrender reopen) error = %v, want access denied", err)
	}
	if _, err := reopened.SurrenderGrant(ctx, "adult-synth-a", grant.ID, true); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Errorf("SurrenderGrant(sharer after reopen) error = %v, want access denied", err)
	}
}

func TestFamilySharingCandidateUpgradesVersionThreeCancelledSnapshot(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-sharing-version-three-cancel.db")
	now := time.Date(2026, time.November, 4, 23, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepository(firstStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(first) error = %v, want nil", err)
	}
	if _, err := first.Overview(ctx, "adult-synth-a"); err != nil {
		t.Fatalf("Overview(adult-synth-a) initialization error = %v, want nil", err)
	}
	var storeID string
	if err := firstStore.conn.QueryRowContext(ctx, `SELECT store_id FROM bhg_private_personal_family_sharing WHERE singleton = 1`).Scan(&storeID); err != nil {
		t.Fatalf("read initialized family store ID: %v", err)
	}
	synthetic := agentcontext.NewFamilySharingStoreWithClock(clock)
	for _, adultID := range []string{"adult-synth-a", "adult-synth-b"} {
		if _, err := synthetic.Overview(adultID); err != nil {
			t.Fatalf("synthetic Overview(%s) error = %v, want nil", adultID, err)
		}
	}
	item, err := synthetic.CreateItem("adult-synth-a", "SYNTHETIC_V3_TITLE", "Synthetic v3 item", true)
	if err != nil {
		t.Fatalf("synthetic CreateItem() error = %v, want nil", err)
	}
	invitation, err := synthetic.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review one synthetic item", 3600, true)
	if err != nil {
		t.Fatalf("synthetic CreateInvitation() error = %v, want nil", err)
	}
	if _, err := synthetic.CancelInvitation("adult-synth-a", invitation.ID, true); err != nil {
		t.Fatalf("synthetic CancelInvitation() error = %v, want nil", err)
	}
	snapshot := synthetic.SnapshotState()
	snapshot.Version = agentcontext.FamilySharingStateVersion - 1
	payload, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("marshal prior version family snapshot: %v", err)
	}
	if _, err := firstStore.conn.ExecContext(ctx, `UPDATE bhg_private_personal_family_sharing SET revision = ?, payload = ? WHERE singleton = 1 AND store_id = ?`, snapshot.Revision, payload, storeID); err != nil {
		t.Fatalf("write prior version synthetic snapshot: %v", err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close store with version 3 snapshot: %v", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer reopenedStore.Close()
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(reopened) error = %v, want nil", err)
	}
	overview, err := reopened.Overview(ctx, "adult-synth-b")
	if err != nil || len(overview.IncomingInvites) != 1 || overview.IncomingInvites[0].State != agentcontext.FamilySharingInvitationStateCancelled {
		t.Fatalf("Overview(adult-synth-b after version upgrade) = %#v, %v; want cancelled invitation retained", overview, err)
	}
	var upgradedPayload []byte
	if err := reopenedStore.conn.QueryRowContext(ctx, `SELECT payload FROM bhg_private_personal_family_sharing WHERE singleton = 1`).Scan(&upgradedPayload); err != nil {
		t.Fatalf("read upgraded family snapshot: %v", err)
	}
	var upgraded agentcontext.FamilySharingStoreSnapshot
	if err := json.Unmarshal(upgradedPayload, &upgraded); err != nil || upgraded.Version != agentcontext.FamilySharingStateVersion {
		t.Fatalf("persisted upgraded snapshot version = %d, decode error = %v; want version %d", upgraded.Version, err, agentcontext.FamilySharingStateVersion)
	}
}

func TestFamilyDeviceSyncConflictReplayRevokeAndRecovery(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-device-sync.db")
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepository(firstStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(first) error = %v, want nil", err)
	}
	owner, err := first.Overview(ctx, "adult-synth-device-owner")
	if err != nil {
		t.Fatalf("Overview(owner) error = %v, want nil", err)
	}
	other, err := first.Overview(ctx, "adult-synth-device-other")
	if err != nil {
		t.Fatalf("Overview(other adult) error = %v, want nil", err)
	}
	item, err := first.CreateItem(ctx, owner.AdultID, "SYNTHETIC_DEVICE_ITEM", "Synthetic v1", true)
	if err != nil {
		t.Fatalf("CreateItem() error = %v, want nil", err)
	}
	deviceA, err := first.RegisterDevice(ctx, owner.AdultID, "Synthetic workstation A", true)
	if err != nil {
		t.Fatalf("RegisterDevice(A) error = %v, want nil", err)
	}
	deviceB, err := first.RegisterDevice(ctx, owner.AdultID, "Synthetic workstation B", true)
	if err != nil || deviceA.ID == deviceB.ID || deviceA.CompartmentID != deviceB.CompartmentID {
		t.Fatalf("RegisterDevice(B) = %#v, error %v; want distinct device in same owner compartment", deviceB, err)
	}
	wrongAdultSync, err := first.SyncDeviceItem(ctx, other.AdultID, deviceA.ID, "fsyncop_00000000000000000000000000000001", item.ID, 1, item.Title, "Synthetic cross-adult attempt", true)
	if err == nil || wrongAdultSync.Item.ID != "" || !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("SyncDeviceItem(wrong authenticated adult) = %#v, error %v; want content-free cross-adult denial", wrongAdultSync, err)
	}
	otherItem, err := first.CreateItem(ctx, other.AdultID, "SYNTHETIC_OTHER_ADULT_ITEM", "Private to another synthetic adult", true)
	if err != nil {
		t.Fatalf("CreateItem(other adult) error = %v, want nil", err)
	}
	crossCompartmentSync, err := first.SyncDeviceItem(ctx, owner.AdultID, deviceA.ID, "fsyncop_00000000000000000000000000000002", otherItem.ID, 1, otherItem.Title, "Cross-compartment attempt", true)
	if err == nil || crossCompartmentSync.Item.ID != "" || !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("SyncDeviceItem(other adult item) = %#v, error %v; want cross-compartment denial", crossCompartmentSync, err)
	}
	for _, device := range []agentcontext.FamilySharingDevice{deviceA, deviceB} {
		batch, err := first.ReadDeviceChanges(ctx, owner.AdultID, device.ID)
		if err != nil || batch.AfterCursor != 0 || batch.NextCursor == 0 || len(batch.Events) == 0 {
			t.Fatalf("ReadDeviceChanges(%s) = %#v, error %v; want initial item event since cursor zero", device.ID, batch, err)
		}
		acked, err := first.AcknowledgeDeviceChanges(ctx, owner.AdultID, device.ID, batch.AfterCursor, batch.NextCursor, batch.BatchSHA256, true)
		if err != nil || acked.Device.Cursor != batch.NextCursor || acked.Receipt.BatchSHA256 != batch.BatchSHA256 || acked.Replayed {
			t.Fatalf("AcknowledgeDeviceChanges(%s, %d, %s) = %#v, error %v; want exact persisted batch receipt", device.ID, batch.NextCursor, batch.BatchSHA256, acked, err)
		}
	}
	operationID := "fsyncop_00000000000000000000000000000003"
	updated, err := first.SyncDeviceItem(ctx, owner.AdultID, deviceA.ID, operationID, item.ID, 1, item.Title, "Synthetic v2 from device A", true)
	if err != nil || updated.Item.Version != 2 || updated.Replayed {
		t.Fatalf("SyncDeviceItem(A, base version 1) = %#v, error %v; want new version 2", updated, err)
	}
	firstReceipt, err := first.ReadDeviceSyncOperation(ctx, owner.AdultID, deviceA.ID, operationID)
	if err != nil || firstReceipt.ItemID != item.ID || firstReceipt.ItemVersion != 2 || firstReceipt.Cursor != updated.Cursor || firstReceipt.ContentSHA256 != updated.Item.ContentSHA256 {
		t.Fatalf("ReadDeviceSyncOperation(before reopen) = %#v, %v; want redacted committed v2 receipt", firstReceipt, err)
	}
	replay, err := first.SyncDeviceItem(ctx, owner.AdultID, deviceA.ID, operationID, item.ID, 1, item.Title, "Synthetic v2 from device A", true)
	if err != nil || !replay.Replayed || replay.Cursor != updated.Cursor || replay.Item.Version != updated.Item.Version {
		t.Fatalf("SyncDeviceItem(replay) = %#v, error %v; want same committed version and cursor", replay, err)
	}
	changedReplay, err := first.SyncDeviceItem(ctx, owner.AdultID, deviceA.ID, operationID, item.ID, 1, item.Title, "Changed payload under same operation ID", true)
	if !errors.Is(err, agentcontext.ErrFamilySharingConflict) || changedReplay.Item.ID != "" {
		t.Fatalf("SyncDeviceItem(changed replay) = %#v, error %v; want conflict and no item result", changedReplay, err)
	}
	_, staleErr := first.SyncDeviceItem(ctx, owner.AdultID, deviceB.ID, "fsyncop_00000000000000000000000000000004", item.ID, 1, item.Title, "Synthetic conflicting offline edit", true)
	if !errors.Is(staleErr, agentcontext.ErrFamilyDeviceSyncConflict) {
		t.Fatalf("SyncDeviceItem(B, stale base version 1) error = %v; want explicit offline conflict", staleErr)
	}
	batchB, err := first.ReadDeviceChanges(ctx, owner.AdultID, deviceB.ID)
	if err != nil || batchB.AfterCursor != 1 || batchB.NextCursor != updated.Cursor || len(batchB.Events) != 1 || batchB.Events[0].Item.Version != 2 {
		t.Fatalf("ReadDeviceChanges(B after offline conflict) = %#v, error %v; want one v2 event to reconcile", batchB, err)
	}
	ackedB, err := first.AcknowledgeDeviceChanges(ctx, owner.AdultID, deviceB.ID, batchB.AfterCursor, batchB.NextCursor, batchB.BatchSHA256, true)
	if err != nil || ackedB.Device.Cursor != updated.Cursor || ackedB.Receipt.BatchSHA256 != batchB.BatchSHA256 {
		t.Fatalf("AcknowledgeDeviceChanges(B, %d, %s) = %#v, error %v; want reconciled cursor receipt", batchB.NextCursor, batchB.BatchSHA256, ackedB, err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first device-sync store: %v", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(reopened) error = %v, want nil", err)
	}
	recovered, err := reopened.ReadItem(ctx, owner.AdultID, item.CompartmentID, item.ID)
	if err != nil || recovered.Version != 2 || recovered.Body != "Synthetic v2 from device A" {
		t.Fatalf("ReadItem(after reopen) = %#v, error %v; want exact persisted v2", recovered, err)
	}
	devices, err := reopened.Overview(ctx, owner.AdultID)
	if err != nil || len(devices.Devices) != 2 || devices.Devices[0].Cursor == 0 || devices.Devices[1].Cursor == 0 {
		t.Fatalf("Overview(after reopen) = %#v, error %v; want both device identities and acknowledged cursors", devices, err)
	}
	replayAfterReopen, err := reopened.SyncDeviceItem(ctx, owner.AdultID, deviceA.ID, operationID, item.ID, 1, item.Title, "Synthetic v2 from device A", true)
	if err != nil || !replayAfterReopen.Replayed || replayAfterReopen.Cursor != updated.Cursor {
		t.Fatalf("SyncDeviceItem(replay after reopen) = %#v, error %v; want same idempotent receipt", replayAfterReopen, err)
	}
	receiptAfterReopen, err := reopened.ReadDeviceSyncOperation(ctx, owner.AdultID, deviceA.ID, operationID)
	if err != nil || receiptAfterReopen.OperationID != operationID || receiptAfterReopen.ItemVersion != 2 || receiptAfterReopen.Cursor != updated.Cursor || receiptAfterReopen.ContentSHA256 != updated.Item.ContentSHA256 {
		t.Fatalf("ReadDeviceSyncOperation(after reopen) = %#v, %v; want the original committed receipt without body", receiptAfterReopen, err)
	}
	revoked, err := reopened.RevokeDevice(ctx, owner.AdultID, deviceB.ID, true)
	if err != nil || revoked.State != "revoked" {
		t.Fatalf("RevokeDevice(B) = %#v, error %v; want revoked receipt", revoked, err)
	}
	if _, err := reopened.ReadDeviceChanges(ctx, owner.AdultID, deviceB.ID); !errors.Is(err, agentcontext.ErrFamilyDeviceRevoked) {
		t.Errorf("ReadDeviceChanges(revoked B) error = %v; want revoked-device denial", err)
	}
	if _, err := reopened.SyncDeviceItem(ctx, owner.AdultID, deviceB.ID, "fsyncop_00000000000000000000000000000005", item.ID, 2, item.Title, "Must not write after revocation", true); !errors.Is(err, agentcontext.ErrFamilyDeviceRevoked) {
		t.Errorf("SyncDeviceItem(revoked B) error = %v; want revoked-device denial", err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("close reopened device-sync store: %v", err)
	}

	finalStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer finalStore.Close()
	final, err := newFamilySharingRepository(finalStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(final) error = %v, want nil", err)
	}
	finalOverview, err := final.Overview(ctx, owner.AdultID)
	if err != nil || len(finalOverview.Devices) != 2 {
		t.Fatalf("Overview(after revoke reopen) = %#v, error %v; want persisted device list", finalOverview, err)
	}
	for _, device := range finalOverview.Devices {
		if device.ID == deviceB.ID && device.State != "revoked" {
			t.Errorf("Overview().Devices[B] = %#v; want persisted revocation", device)
		}
	}
	if _, err := final.ReadDeviceChanges(ctx, owner.AdultID, deviceB.ID); !errors.Is(err, agentcontext.ErrFamilyDeviceRevoked) {
		t.Errorf("ReadDeviceChanges(B after revoke reopen) error = %v; want revoked-device denial", err)
	}
}

func TestFamilyDeviceApprovalCandidatePersistsPendingApprovalAndExecutionAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-device-approval.db")
	now := time.Date(2026, time.November, 4, 21, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepository(firstStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(first) error = %v", err)
	}
	item, err := first.CreateItem(ctx, "adult-synth-device-approval", "SYNTHETIC_APPROVAL_BASE", "Synthetic persisted base", true)
	if err != nil {
		t.Fatalf("CreateItem() error = %v", err)
	}
	requester, err := first.RegisterDevice(ctx, "adult-synth-device-approval", "Synthetic requester", true)
	if err != nil {
		t.Fatalf("RegisterDevice(requester) error = %v", err)
	}
	approver, err := first.RegisterDevice(ctx, "adult-synth-device-approval", "Synthetic approver", true)
	if err != nil {
		t.Fatalf("RegisterDevice(approver) error = %v", err)
	}
	challenge, err := first.PrepareDeviceActionApproval(ctx, "adult-synth-device-approval", agentcontext.FamilyDeviceActionApprovalRequest{
		RequesterDeviceID: requester.ID, ApproverDeviceID: approver.ID,
		OperationID: "fsyncop_00000000000000000000000000000041", ItemID: item.ID, BaseVersion: item.Version,
		Title: "SYNTHETIC_PERSISTED_APPROVAL", Body: "Synthetic text approved before restart",
	}, true)
	if err != nil {
		t.Fatalf("PrepareDeviceActionApproval() error = %v", err)
	}
	if _, err := first.ApproveDeviceAction(ctx, "adult-synth-device-approval", challenge.ID, approver.ID, challenge.ActionSHA256, true); err != nil {
		t.Fatalf("ApproveDeviceAction() error = %v", err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close store after approval: %v", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(after approval reopen) error = %v", err)
	}
	recovered, err := reopened.ReadDeviceActionApproval(ctx, "adult-synth-device-approval", challenge.ID)
	if err != nil || recovered.State != "approved" || recovered.ActionSHA256 != challenge.ActionSHA256 || recovered.ProposedBody != challenge.ProposedBody {
		t.Fatalf("ReadDeviceActionApproval(after reopen) = %#v, %v; want exact persisted approved challenge", recovered, err)
	}
	result, err := reopened.ExecuteDeviceActionApproval(ctx, "adult-synth-device-approval", challenge.ID, requester.ID, challenge.ActionSHA256, true)
	if err != nil || result.Item.Version != 2 || result.Item.Body != challenge.ProposedBody || result.Replayed {
		t.Fatalf("ExecuteDeviceActionApproval(after reopen) = %#v, %v; want one exact version-2 result", result, err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("close store after execution: %v", err)
	}

	finalStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer finalStore.Close()
	final, err := newFamilySharingRepository(finalStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(after execute reopen) error = %v", err)
	}
	consumed, err := final.ReadDeviceActionApproval(ctx, "adult-synth-device-approval", challenge.ID)
	if err != nil || consumed.State != "consumed" || consumed.Result == nil || consumed.Result.Cursor != result.Cursor || consumed.Result.Item.ContentSHA256 != result.Item.ContentSHA256 {
		t.Fatalf("ReadDeviceActionApproval(after execute reopen) = %#v, %v; want consumed durable receipt", consumed, err)
	}
	replay, err := final.ExecuteDeviceActionApproval(ctx, "adult-synth-device-approval", challenge.ID, requester.ID, challenge.ActionSHA256, true)
	if err != nil || !replay.Replayed || replay.Cursor != result.Cursor {
		t.Fatalf("ExecuteDeviceActionApproval(replay after reopen) = %#v, %v; want same committed operation without second write", replay, err)
	}
}

func TestFamilySharingCandidateFailsClosedWhenInitializedStateIsMissingOrCorrupt(t *testing.T) {
	for _, test := range []struct {
		name string
		sql  string
		args []any
	}{
		{name: "missing row", sql: `DELETE FROM bhg_private_personal_family_sharing WHERE singleton = 1`},
		{name: "missing table", sql: `DROP TABLE bhg_private_personal_family_sharing`},
		{name: "corrupt payload", sql: `UPDATE bhg_private_personal_family_sharing SET payload = ? WHERE singleton = 1`, args: []any{[]byte("not-json")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "family-sharing-corrupt.db")))
			repository, err := newFamilySharingRepository(store, time.Now)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := repository.Overview(context.Background(), "adult-synth-a"); err != nil {
				t.Fatal(err)
			}
			if _, err := store.conn.ExecContext(context.Background(), test.sql, test.args...); err != nil {
				t.Fatalf("tamper candidate state: %v", err)
			}
			if _, err := repository.Overview(context.Background(), "adult-synth-a"); !errors.Is(err, ErrCorruptStore) {
				t.Fatalf("Overview with %s state error = %v; want ErrCorruptStore and no empty-state reset", test.name, err)
			}
		})
	}
}
