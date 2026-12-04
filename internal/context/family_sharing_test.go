package context

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFamilySharingPassportOwnerBindingIsUniqueStableAndSnapshotBound(t *testing.T) {
	store := NewFamilySharingStore()
	identityA := FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-a", AdultID: "adult-synth-a", IdentityRevision: 1}
	identityB := FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-b", AdultID: "adult-synth-b", IdentityRevision: 4}

	bindingA, err := store.BindPassportOwnerToAdult(identityA)
	if err != nil {
		t.Fatalf("bind synthetic Passport owner A: %v", err)
	}
	bindingB, err := store.BindPassportOwnerToAdult(identityB)
	if err != nil {
		t.Fatalf("bind synthetic Passport owner B: %v", err)
	}
	if bindingA.CompartmentID == bindingB.CompartmentID || bindingA.AdultID == bindingB.AdultID ||
		bindingA.PassportOwnerID != identityA.PassportOwnerID || bindingB.PassportOwnerID != identityB.PassportOwnerID {
		t.Fatalf("bindings A/B = %#v / %#v; want distinct authenticated adults and private compartments", bindingA, bindingB)
	}
	if replay, err := store.BindPassportOwnerToAdult(identityA); err != nil || replay != bindingA {
		t.Fatalf("exact binding retry = %#v, %v; want the same stable binding", replay, err)
	}
	if _, err := store.BindPassportOwnerToAdult(FamilySharingPrincipalIdentity{
		PassportOwnerID: identityA.PassportOwnerID, AdultID: identityA.AdultID, IdentityRevision: identityA.IdentityRevision + 1,
	}); !errors.Is(err, ErrFamilySharingConflict) {
		t.Fatalf("stale owner identity revision error = %v; want conflict", err)
	}
	if _, err := store.BindPassportOwnerToAdult(FamilySharingPrincipalIdentity{
		PassportOwnerID: identityA.PassportOwnerID, AdultID: identityB.AdultID, IdentityRevision: identityA.IdentityRevision,
	}); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("owner A remapped to adult B error = %v; want denied", err)
	}
	if _, err := store.BindPassportOwnerToAdult(FamilySharingPrincipalIdentity{
		PassportOwnerID: "passport-owner-synth-c", AdultID: identityA.AdultID, IdentityRevision: 1,
	}); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("owner C claiming adult A compartment error = %v; want denied", err)
	}
	if _, err := store.BindPassportOwnerToAdult(FamilySharingPrincipalIdentity{
		PassportOwnerID: identityA.PassportOwnerID, AdultID: identityB.AdultID, IdentityRevision: identityB.IdentityRevision,
	}); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("cross-adult owner binding error = %v; want denied", err)
	}

	snapshot := store.SnapshotState()
	if snapshot.Version != FamilySharingStateVersion || len(snapshot.PrincipalBindings) != 2 {
		t.Fatalf("snapshot version/bindings = %d/%#v; want current version and both owner bindings", snapshot.Version, snapshot.PrincipalBindings)
	}
	reopened, err := NewFamilySharingStoreFromSnapshot(snapshot, nil)
	if err != nil {
		t.Fatalf("restore owner bindings: %v", err)
	}
	if replay, err := reopened.BindPassportOwnerToAdult(identityB); err != nil || replay != bindingB {
		t.Fatalf("owner B binding after candidate reopen = %#v, %v; want exact stored compartment binding", replay, err)
	}

	tampered := snapshot
	tampered.PrincipalBindings = append([]FamilySharingPrincipalBinding(nil), snapshot.PrincipalBindings...)
	tampered.PrincipalBindings[0].CompartmentID = "fcomp_00000000000000000000000000000000"
	if _, err := NewFamilySharingStoreFromSnapshot(tampered, nil); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Fatalf("restore owner binding to a different/missing compartment error = %v; want invalid state", err)
	}
}

func TestFamilySharingPassportOwnerBindingRejectsMissingIdentityFields(t *testing.T) {
	store := NewFamilySharingStore()
	tests := []struct {
		name     string
		identity FamilySharingPrincipalIdentity
	}{
		{name: "missing owner", identity: FamilySharingPrincipalIdentity{AdultID: "adult-synth-a", IdentityRevision: 1}},
		{name: "missing adult", identity: FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-a", IdentityRevision: 1}},
		{name: "missing revision", identity: FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-a", AdultID: "adult-synth-a"}},
		{name: "non synthetic owner", identity: FamilySharingPrincipalIdentity{PassportOwnerID: "owner-a", AdultID: "adult-synth-a", IdentityRevision: 1}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := store.BindPassportOwnerToAdult(test.identity); !errors.Is(err, ErrFamilySharingInvalid) {
				t.Fatalf("BindPassportOwnerToAdult(%#v) error = %v; want invalid/missing identity", test.identity, err)
			}
		})
	}
}

func TestFamilySharingKeepsAdultCompartmentsPrivateUntilExactInviteIsAccepted(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })

	adultA, err := store.Overview("adult-synth-a")
	if err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-a) error = %v, want nil", err)
	}
	adultB, err := store.Overview("adult-synth-b")
	if err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-b) error = %v, want nil", err)
	}
	if adultA.CompartmentID == adultB.CompartmentID || adultA.AdultID == adultB.AdultID ||
		adultA.ContractVersion != FamilySharingContractVersion || adultA.Retention != FamilySharingRetentionSessionOnly ||
		adultA.Recovery != FamilySharingRecoverySessionOnly || adultA.DevicePairing != FamilySharingDevicePairingStatus {
		t.Fatalf("FamilySharingStore.Overview() adult A/B = %#v / %#v; want distinct private session compartments and unqualified pairing", adultA, adultB)
	}

	itemA, err := store.CreateItem("adult-synth-a", "SYNTHETIC_A_TITLE", "SYNTHETIC_A_BODY", true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateItem(adult-synth-a) error = %v, want nil", err)
	}
	itemB, err := store.CreateItem("adult-synth-b", "SYNTHETIC_B_TITLE", "SYNTHETIC_B_BODY", true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateItem(adult-synth-b) error = %v, want nil", err)
	}
	if _, err := store.ReadItem("adult-synth-b", adultA.CompartmentID, itemA.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("FamilySharingStore.ReadItem(adult-synth-b, adult A item before grant) error = %v, want access denied", err)
	}
	if got, err := store.ReadItem("adult-synth-b", adultB.CompartmentID, itemB.ID); err != nil || got.Body != "SYNTHETIC_B_BODY" {
		t.Fatalf("FamilySharingStore.ReadItem(adult-synth-b, own item) = %#v, %v; want adult B's exact item", got, err)
	}

	invitation, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", itemA.ID, itemA.Version, itemA.ContentSHA256, "Review this one synthetic note", 3600, true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateInvitation(exact item) error = %v, want nil", err)
	}
	if invitation.Scope != FamilySharingScopePassportItemRead || invitation.State != "pending" || invitation.ItemVersion != itemA.Version || invitation.ItemContentSHA256 != itemA.ContentSHA256 ||
		invitation.ExpiresAt.Sub(now) != time.Hour {
		t.Fatalf("FamilySharingStore.CreateInvitation() = %#v, want one pending item-scoped invite bound to the exact version, digest, and expiry", invitation)
	}
	encodedInvitation, err := json.Marshal(invitation)
	if err != nil {
		t.Fatalf("json.Marshal(invitation) error = %v", err)
	}
	var invitationMetadata struct {
		ItemVersion       int    `json:"item_version"`
		ItemContentSHA256 string `json:"item_content_sha256"`
	}
	if err := json.Unmarshal(encodedInvitation, &invitationMetadata); err != nil || invitationMetadata.ItemVersion != itemA.Version || invitationMetadata.ItemContentSHA256 != itemA.ContentSHA256 {
		t.Errorf("invitation JSON version/digest = %#v, error %v; want captured item version and content digest", invitationMetadata, err)
	}
	if invitation.ItemTitle != itemA.Title {
		t.Errorf("FamilySharingStore.CreateInvitation().ItemTitle = %q, want metadata-only title %q", invitation.ItemTitle, itemA.Title)
	}
	if _, err := store.ReadItem("adult-synth-b", adultA.CompartmentID, itemA.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("FamilySharingStore.ReadItem(adult-synth-b, pending invitation) error = %v, want access denied before explicit acceptance", err)
	}
	if _, err := store.AcceptInvitation("adult-synth-a", invitation.ID, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("FamilySharingStore.AcceptInvitation(adult-synth-a, recipient invitation) error = %v, want access denied", err)
	}
	if _, err := store.AcceptInvitation("adult-synth-b", invitation.ID, false); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("FamilySharingStore.AcceptInvitation(unconfirmed exact scope) error = %v, want invalid request", err)
	}
	grant, err := store.AcceptInvitation("adult-synth-b", invitation.ID, true)
	if err != nil {
		t.Fatalf("FamilySharingStore.AcceptInvitation(adult-synth-b, exact scope) error = %v, want nil", err)
	}
	if grant.State != "active" || grant.Scope != FamilySharingScopePassportItemRead || grant.ItemID != itemA.ID || grant.CompartmentID != adultA.CompartmentID ||
		grant.RecipientAdultID != "adult-synth-b" || grant.ExpiresAt != invitation.ExpiresAt {
		t.Fatalf("FamilySharingStore.AcceptInvitation() = %#v, want exact recipient, compartment, item, scope and expiry", grant)
	}
	if _, err := store.AcceptInvitation("adult-synth-b", invitation.ID, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("FamilySharingStore.AcceptInvitation(replay) error = %v, want conflict", err)
	}
	if _, err := store.ReadItem("adult-synth-b", adultA.CompartmentID, itemA.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("FamilySharingStore.ReadItem(adult-synth-b, direct cross-compartment read after grant) error = %v, want access denied", err)
	}
	shared, err := store.ReadGrantedItem("adult-synth-b", grant.ID, itemA.ID)
	if err != nil || shared.Body != itemA.Body || shared.ContentSHA256 != itemA.ContentSHA256 {
		t.Fatalf("FamilySharingStore.ReadItem(adult-synth-b, granted exact item) = %#v, %v; want the authorized synthetic item", shared, err)
	}
	if _, err := store.ReadItem("adult-synth-b", adultA.CompartmentID, "fitem-not-in-grant"); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("FamilySharingStore.ReadItem(adult-synth-b, another adult compartment) error = %v, want access denied before item lookup", err)
	}
	if _, err := store.RevokeGrant("adult-synth-b", grant.ID, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("FamilySharingStore.RevokeGrant(adult-synth-b, sharer grant) error = %v, want access denied", err)
	}
	revoked, err := store.RevokeGrant("adult-synth-a", grant.ID, true)
	if err != nil || revoked.State != "revoked" || revoked.RevokedAt == nil {
		t.Fatalf("FamilySharingStore.RevokeGrant(adult-synth-a, exact grant) = %#v, %v; want revoked receipt", revoked, err)
	}
	if _, err := store.ReadGrantedItem("adult-synth-b", grant.ID, itemA.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("FamilySharingStore.ReadGrantedItem(adult-synth-b, after revocation) error = %v, want access denied", err)
	}
}

func newAcceptedFamilySharingReadFixture(t *testing.T) (*FamilySharingStore, FamilySharingItem, FamilySharingInvitation, FamilySharingGrant) {
	t.Helper()
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-a) error = %v, want nil", err)
	}
	if _, err := store.Overview("adult-synth-b"); err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-b) error = %v, want nil", err)
	}
	item, err := store.CreateItem("adult-synth-a", "SYNTHETIC_GRANTED_TITLE", "SYNTHETIC_GRANTED_BODY", true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateItem() error = %v, want nil", err)
	}
	invitation, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review one exact synthetic item", 3600, true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateInvitation() error = %v, want nil", err)
	}
	grant, err := store.AcceptInvitation("adult-synth-b", invitation.ID, true)
	if err != nil {
		t.Fatalf("FamilySharingStore.AcceptInvitation() error = %v, want nil", err)
	}
	return store, item, invitation, grant
}

func TestFamilySharingReadGrantedItemBindsAcceptedInvitationVersionAndDigest(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*testing.T, *FamilySharingStore, FamilySharingItem, FamilySharingInvitation, FamilySharingGrant)
		want   error
	}{
		{name: "exact captured version and digest"},
		{
			name: "same-content version drift",
			mutate: func(t *testing.T, store *FamilySharingStore, item FamilySharingItem, _ FamilySharingInvitation, _ FamilySharingGrant) {
				t.Helper()
				device, err := store.RegisterDevice("adult-synth-a", "Synthetic source version device", true)
				if err != nil {
					t.Fatalf("FamilySharingStore.RegisterDevice() error = %v, want nil", err)
				}
				updated, err := store.SyncDeviceItem("adult-synth-a", device.ID, "fsyncop_11111111111111111111111111111111", item.ID, item.Version, item.Title, item.Body, true)
				if err != nil || updated.Item.Version != item.Version+1 || updated.Item.ContentSHA256 != item.ContentSHA256 {
					t.Fatalf("FamilySharingStore.SyncDeviceItem(same content) = %#v, %v; want version %d with unchanged digest %q", updated.Item, err, item.Version+1, item.ContentSHA256)
				}
			},
			want: ErrFamilySharingConflict,
		},
		{
			name: "changed content digest",
			mutate: func(t *testing.T, store *FamilySharingStore, item FamilySharingItem, _ FamilySharingInvitation, _ FamilySharingGrant) {
				t.Helper()
				originalVersion := item.Version
				originalDigest := item.ContentSHA256
				item.Body = "SYNTHETIC_CHANGED_BODY"
				item.ContentSHA256 = familySharingDigest(item.Title, item.Body)
				store.mu.Lock()
				store.compartments[item.CompartmentID].Items[item.ID] = item
				store.mu.Unlock()
				if item.Version != originalVersion || item.ContentSHA256 == originalDigest {
					t.Fatalf("changed-digest fixture version/digest = %d/%q; want original version %d and a digest different from %q", item.Version, item.ContentSHA256, originalVersion, originalDigest)
				}
			},
			want: ErrFamilySharingConflict,
		},
		{
			name: "changed body with stale digest",
			mutate: func(t *testing.T, store *FamilySharingStore, item FamilySharingItem, _ FamilySharingInvitation, _ FamilySharingGrant) {
				item.Body = "SYNTHETIC_BODY_WITH_STALE_DIGEST"
				store.mu.Lock()
				store.compartments[item.CompartmentID].Items[item.ID] = item
				store.mu.Unlock()
			},
			want: ErrFamilySharingConflict,
		},
		{
			name: "revoked grant",
			mutate: func(t *testing.T, store *FamilySharingStore, _ FamilySharingItem, _ FamilySharingInvitation, grant FamilySharingGrant) {
				t.Helper()
				if _, err := store.RevokeGrant("adult-synth-a", grant.ID, true); err != nil {
					t.Fatalf("FamilySharingStore.RevokeGrant(%q) error = %v, want nil", grant.ID, err)
				}
			},
			want: ErrFamilySharingAccessDenied,
		},
		{
			name: "missing accepted invitation",
			mutate: func(t *testing.T, store *FamilySharingStore, _ FamilySharingItem, invitation FamilySharingInvitation, _ FamilySharingGrant) {
				store.mu.Lock()
				delete(store.invitations, invitation.ID)
				store.mu.Unlock()
			},
			want: ErrFamilySharingAccessDenied,
		},
	}

	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store, original, invitation, grant := newAcceptedFamilySharingReadFixture(t)
			if test.mutate != nil {
				test.mutate(t, store, original, invitation, grant)
			}
			got, err := store.ReadGrantedItem("adult-synth-b", grant.ID, original.ID)
			if test.want != nil {
				if !errors.Is(err, test.want) || got.ID != "" || got.Body != "" {
					t.Errorf("FamilySharingStore.ReadGrantedItem(%q, %q, %q) = %#v, %v; want error %v without item content", "adult-synth-b", grant.ID, original.ID, got, err, test.want)
				}
				return
			}
			if err != nil || got.ID != original.ID || got.Version != original.Version || got.ContentSHA256 != original.ContentSHA256 || got.Body != original.Body {
				t.Errorf("FamilySharingStore.ReadGrantedItem(%q, %q, %q) = %#v, %v; want captured item version %d and digest %q", "adult-synth-b", grant.ID, original.ID, got, err, original.Version, original.ContentSHA256)
			}
		})
	}
}

func TestFamilySharingSourceCitationGrantRejectsChangedReferenceAtSameItemVersion(t *testing.T) {
	now := time.Date(2026, time.November, 7, 17, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	store := NewFamilySharingStoreWithClock(clock)
	for _, adultID := range []string{"adult-synth-source-a", "adult-synth-source-b"} {
		if _, err := store.Overview(adultID); err != nil {
			t.Fatal(err)
		}
	}
	sourceBytes := []byte("Synthetic source contains café citation and an unselected sentence.")
	start := strings.Index(string(sourceBytes), "café citation")
	item, err := store.CreateSourceLinkedItem("adult-synth-source-a", "Synthetic note", "Synthetic interpretation",
		FamilySharingSyntheticSourceInput{
			SourceID: "synth-source-001", SourceRef: "synth-ref-001", SourceBytes: sourceBytes,
			StartByte: start, EndByte: start + len("café citation"),
		}, true)
	if err != nil {
		t.Fatal(err)
	}
	invitation, err := store.CreateInvitation("adult-synth-source-a", "adult-synth-source-b", item.ID, item.Version,
		item.ContentSHA256, "Review one cited synthetic item", 3600, true)
	if err != nil || invitation.ItemCitationSHA256 != item.CitationSHA256 {
		t.Fatalf("source-bound invitation = %+v, %v; want exact citation digest", invitation, err)
	}
	grant, err := store.AcceptInvitation("adult-synth-source-b", invitation.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadGrantedItem("adult-synth-source-b", grant.ID, item.ID); err != nil {
		t.Fatalf("exact source-bound read before reference change: %v", err)
	}
	changed := item
	changed.SourceRef = "synth-ref-002"
	changed.CitationSHA256 = familySourceCitationDigest(changed.FamilySharingSourceCitation)
	if !validFamilySourceCitation(changed.FamilySharingSourceCitation) || changed.CitationSHA256 == invitation.ItemCitationSHA256 {
		t.Fatal("changed-reference fixture must retain a valid citation with a different digest")
	}
	store.mu.Lock()
	store.compartments[item.CompartmentID].Items[item.ID] = changed
	store.mu.Unlock()
	if denied, err := store.ReadGrantedItem("adult-synth-source-b", grant.ID, item.ID); !errors.Is(err, ErrFamilySharingConflict) || denied.SourceID != "" {
		t.Fatalf("granted read after source reference change = %+v, %v; want content-free conflict", denied, err)
	}
	if _, err := NewFamilySharingStoreFromSnapshot(store.SnapshotState(), clock); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Fatalf("restore after unreviewed source-reference change = %v; want invalid snapshot", err)
	}
}

func TestFamilySharingReadGrantedItemDeniesWrongRecipientItemAndCompartment(t *testing.T) {
	tests := []struct {
		name                string
		adultID             string
		readRecipientItem   bool
		redirectToRecipient bool
	}{
		{name: "wrong recipient", adultID: "adult-synth-c"},
		{name: "different recipient item", adultID: "adult-synth-b", readRecipientItem: true},
		{name: "grant and invitation redirected to recipient compartment", adultID: "adult-synth-b", redirectToRecipient: true},
	}

	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store, original, invitation, grant := newAcceptedFamilySharingReadFixture(t)
			itemID := original.ID
			if test.readRecipientItem {
				other, err := store.CreateItem("adult-synth-b", "SYNTHETIC_RECIPIENT_TITLE", "SYNTHETIC_RECIPIENT_BODY", true)
				if err != nil {
					t.Fatalf("FamilySharingStore.CreateItem(adult-synth-b) error = %v, want nil", err)
				}
				itemID = other.ID
			}
			if test.redirectToRecipient {
				recipient, err := store.Overview("adult-synth-b")
				if err != nil {
					t.Fatalf("FamilySharingStore.Overview(adult-synth-b) error = %v, want nil", err)
				}
				store.mu.Lock()
				grant.CompartmentID = recipient.CompartmentID
				invitation.CompartmentID = recipient.CompartmentID
				store.grants[grant.ID] = grant
				store.invitations[invitation.ID] = invitation
				store.mu.Unlock()
			}
			got, err := store.ReadGrantedItem(test.adultID, grant.ID, itemID)
			if !errors.Is(err, ErrFamilySharingAccessDenied) || got.ID != "" || got.Body != "" {
				t.Errorf("FamilySharingStore.ReadGrantedItem(%q, %q, %q) = %#v, %v; want access denied without item content", test.adultID, grant.ID, itemID, got, err)
			}
		})
	}
}

func TestFamilySharingReadItemDeniesBeforeForeignContentLookup(t *testing.T) {
	store := NewFamilySharingStore()
	adultA, err := store.Overview("adult-synth-a")
	if err != nil {
		t.Fatalf("Overview(adult-synth-a) error = %v, want nil", err)
	}
	adultB, err := store.Overview("adult-synth-b")
	if err != nil {
		t.Fatalf("Overview(adult-synth-b) error = %v, want nil", err)
	}
	itemA, err := store.CreateItem("adult-synth-a", "SYNTHETIC_PRIVATE_A", "SYNTHETIC_PRIVATE_BODY_A", true)
	if err != nil {
		t.Fatalf("CreateItem(adult-synth-a) error = %v, want nil", err)
	}
	itemB, err := store.CreateItem("adult-synth-b", "SYNTHETIC_PRIVATE_B", "SYNTHETIC_PRIVATE_BODY_B", true)
	if err != nil {
		t.Fatalf("CreateItem(adult-synth-b) error = %v, want nil", err)
	}

	for _, attempt := range []struct {
		adultID       string
		compartmentID string
		itemID        string
	}{
		{adultID: "adult-synth-b", compartmentID: adultA.CompartmentID, itemID: itemA.ID},
		{adultID: "adult-synth-b", compartmentID: adultA.CompartmentID, itemID: "fitem-synthetic-missing"},
		{adultID: "adult-synth-a", compartmentID: adultB.CompartmentID, itemID: itemB.ID},
		{adultID: "adult-synth-a", compartmentID: adultB.CompartmentID, itemID: "fitem-synthetic-missing"},
	} {
		item, err := store.ReadItem(attempt.adultID, attempt.compartmentID, attempt.itemID)
		if !errors.Is(err, ErrFamilySharingAccessDenied) || item.ID != "" || item.Body != "" {
			t.Errorf("ReadItem(%q, foreign compartment, %q) = %#v, %v; want access denied without content or an item-existence distinction", attempt.adultID, attempt.itemID, item, err)
		}
	}
	if _, err := store.ReadItem("adult-synth-a", adultA.CompartmentID, "fitem-synthetic-missing"); !errors.Is(err, ErrFamilySharingNotFound) {
		t.Errorf("ReadItem(owner, absent own item) error = %v, want not found", err)
	}
}

func TestFamilySharingExpiryStopsFutureReadsAndAcceptance(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Overview("adult-synth-b"); err != nil {
		t.Fatal(err)
	}
	item, err := store.CreateItem("adult-synth-a", "SYNTHETIC_EXPIRY_TITLE", "SYNTHETIC_EXPIRY_BODY", true)
	if err != nil {
		t.Fatal(err)
	}
	invitation, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Short synthetic review", FamilySharingMinInviteSeconds, true)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := store.AcceptInvitation("adult-synth-b", invitation.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Duration(FamilySharingMinInviteSeconds) * time.Second)
	if _, err := store.ReadGrantedItem("adult-synth-b", grant.ID, item.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("FamilySharingStore.ReadGrantedItem(after expiry) error = %v, want access denied", err)
	}
	if _, err := store.RevokeGrant("adult-synth-a", grant.ID, true); !errors.Is(err, ErrFamilySharingExpired) {
		t.Errorf("FamilySharingStore.RevokeGrant(after expiry) error = %v, want expired", err)
	}
	if _, err := store.AcceptInvitation("adult-synth-b", invitation.ID, true); !errors.Is(err, ErrFamilySharingExpired) {
		t.Errorf("FamilySharingStore.AcceptInvitation(after expiry) error = %v, want expired", err)
	}
	adultB, err := store.Overview("adult-synth-b")
	if err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-b after expiry) error = %v, want nil", err)
	}
	if len(adultB.IncomingGrants) != 1 || adultB.IncomingGrants[0].State != "expired" {
		t.Errorf("FamilySharingStore.Overview(adult-synth-b).IncomingGrants = %#v, want one expired grant", adultB.IncomingGrants)
	}
}

func TestFamilySharingDeclineIsRecipientOnlyIdempotentAndTerminal(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-a) error = %v, want nil", err)
	}
	if _, err := store.Overview("adult-synth-b"); err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-b) error = %v, want nil", err)
	}
	item, err := store.CreateItem("adult-synth-a", "SYNTHETIC_DECLINE_TITLE", "SYNTHETIC_DECLINE_BODY", true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateItem() error = %v, want nil", err)
	}
	invitation, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review one synthetic item", 3600, true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateInvitation() error = %v, want nil", err)
	}
	if _, err := store.DeclineInvitation("adult-synth-b", invitation.ID, false); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("FamilySharingStore.DeclineInvitation(unconfirmed) error = %v, want invalid request", err)
	}
	if _, err := store.DeclineInvitation("adult-synth-a", invitation.ID, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("FamilySharingStore.DeclineInvitation(sharer) error = %v, want access denied", err)
	}
	before := store.SnapshotState().Revision
	declined, err := store.DeclineInvitation("adult-synth-b", invitation.ID, true)
	if err != nil || declined.State != FamilySharingInvitationStateDeclined || declined.GrantID != "" {
		t.Fatalf("FamilySharingStore.DeclineInvitation(recipient) = %#v, %v, want declined invitation without grant", declined, err)
	}
	after := store.SnapshotState().Revision
	if after != before+1 {
		t.Fatalf("FamilySharingStore.SnapshotState().Revision after decline = %d, want %d", after, before+1)
	}
	replayed, err := store.DeclineInvitation("adult-synth-b", invitation.ID, true)
	if err != nil || replayed.ID != declined.ID || replayed.State != FamilySharingInvitationStateDeclined || replayed.GrantID != "" || store.SnapshotState().Revision != after {
		t.Fatalf("FamilySharingStore.DeclineInvitation(replay) = %#v, %v, revision %d; want same declined receipt with unchanged revision %d", replayed, err, store.SnapshotState().Revision, after)
	}
	if _, err := store.AcceptInvitation("adult-synth-b", invitation.ID, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("FamilySharingStore.AcceptInvitation(after decline) error = %v, want conflict", err)
	}
	now = now.Add(2 * time.Hour)
	if _, err := store.AcceptInvitation("adult-synth-b", invitation.ID, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("FamilySharingStore.AcceptInvitation(expired declined invite) error = %v, want conflict without changing terminal decision", err)
	}
	snapshot := store.SnapshotState()
	if snapshot.Version != FamilySharingStateVersion {
		t.Fatalf("FamilySharingStore.SnapshotState().Version = %d, want %d after decline state was added", snapshot.Version, FamilySharingStateVersion)
	}
	restored, err := NewFamilySharingStoreFromSnapshot(snapshot, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewFamilySharingStoreFromSnapshot(declined state) error = %v, want nil", err)
	}
	for _, adultID := range []string{"adult-synth-a", "adult-synth-b"} {
		overview, err := restored.Overview(adultID)
		if err != nil {
			t.Fatalf("FamilySharingStore.Overview(%s after restore) error = %v, want nil", adultID, err)
		}
		var invitations []FamilySharingInvitation
		if adultID == "adult-synth-a" {
			invitations = overview.OutgoingInvites
		} else {
			invitations = overview.IncomingInvites
		}
		if len(invitations) != 1 || invitations[0].State != FamilySharingInvitationStateDeclined || invitations[0].GrantID != "" || len(overview.IncomingGrants) != 0 || len(overview.OutgoingGrants) != 0 {
			t.Errorf("FamilySharingStore.Overview(%s after restore) = %#v, want declined invitation metadata and no grant", adultID, overview)
		}
	}
	if _, err := restored.ReadItem("adult-synth-b", item.CompartmentID, item.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("FamilySharingStore.ReadItem(after decline) error = %v, want denied", err)
	}
}

func TestFamilySharingStoreUpgradesLegacySnapshotVersion(t *testing.T) {
	store := NewFamilySharingStore()
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-a) error = %v, want nil", err)
	}
	if _, err := store.Overview("adult-synth-b"); err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-b) error = %v, want nil", err)
	}
	item, err := store.CreateItem("adult-synth-a", "SYNTHETIC_LEGACY_TITLE", "Synthetic legacy body", true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateItem() error = %v, want nil", err)
	}
	invitation, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review one synthetic item", 3600, true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateInvitation() error = %v, want nil", err)
	}
	snapshot := store.SnapshotState()
	snapshot.Version = familySharingLegacyStateVersion
	restored, err := NewFamilySharingStoreFromSnapshot(snapshot, nil)
	if err != nil {
		t.Fatalf("NewFamilySharingStoreFromSnapshot(version 1) error = %v, want compatible legacy read", err)
	}
	if got := restored.SnapshotState().Version; got != FamilySharingStateVersion {
		t.Errorf("SnapshotState().Version after legacy restore = %d, want %d", got, FamilySharingStateVersion)
	}
	restoredOverview, err := restored.Overview("adult-synth-b")
	if err != nil || len(restoredOverview.IncomingInvites) != 1 || restoredOverview.IncomingInvites[0].ID != invitation.ID ||
		restoredOverview.IncomingInvites[0].State != "pending" || len(restoredOverview.IncomingGrants) != 0 {
		t.Errorf("Overview(adult-synth-b after legacy restore) = %#v, %v; want the exact pending v1 invitation and no grant", restoredOverview, err)
	}
	restoredItem, err := restored.ReadItem("adult-synth-a", item.CompartmentID, item.ID)
	if err != nil || restoredItem.Body != item.Body || restoredItem.ContentSHA256 != item.ContentSHA256 {
		t.Errorf("ReadItem(after legacy restore) = %#v, %v; want exact v1 item content and digest", restoredItem, err)
	}
}

func TestFamilySharingStoreUpgradesVersionTwoDeclinedSnapshot(t *testing.T) {
	store := NewFamilySharingStore()
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-a) error = %v, want nil", err)
	}
	if _, err := store.Overview("adult-synth-b"); err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-b) error = %v, want nil", err)
	}
	item, err := store.CreateItem("adult-synth-a", "SYNTHETIC_V2_TITLE", "Synthetic v2 item", true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateItem() error = %v, want nil", err)
	}
	invitation, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review one synthetic item", 3600, true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateInvitation() error = %v, want nil", err)
	}
	if _, err := store.DeclineInvitation("adult-synth-b", invitation.ID, true); err != nil {
		t.Fatalf("FamilySharingStore.DeclineInvitation() error = %v, want nil", err)
	}
	snapshot := store.SnapshotState()
	snapshot.Version = familySharingPreviousStateVersion
	restored, err := NewFamilySharingStoreFromSnapshot(snapshot, nil)
	if err != nil {
		t.Fatalf("NewFamilySharingStoreFromSnapshot(version 2 declined state) error = %v, want compatible upgrade", err)
	}
	if got := restored.SnapshotState().Version; got != FamilySharingStateVersion {
		t.Errorf("SnapshotState().Version after version 2 restore = %d, want %d", got, FamilySharingStateVersion)
	}
	overview, err := restored.Overview("adult-synth-b")
	if err != nil || len(overview.IncomingInvites) != 1 || overview.IncomingInvites[0].State != FamilySharingInvitationStateDeclined || len(overview.IncomingGrants) != 0 {
		t.Errorf("Overview(adult-synth-b after version 2 restore) = %#v, %v; want declined invitation and no grant", overview, err)
	}
}

func TestFamilySharingSharerCanCancelPendingInvitationOnce(t *testing.T) {
	store := NewFamilySharingStore()
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-a) error = %v, want nil", err)
	}
	if _, err := store.Overview("adult-synth-b"); err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-b) error = %v, want nil", err)
	}
	item, err := store.CreateItem("adult-synth-a", "SYNTHETIC_CANCEL_TITLE", "Synthetic cancellation item", true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateItem() error = %v, want nil", err)
	}
	invitation, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review one synthetic item", 3600, true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateInvitation() error = %v, want nil", err)
	}
	if _, err := store.CancelInvitation("adult-synth-a", invitation.ID, false); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("FamilySharingStore.CancelInvitation(unconfirmed) error = %v, want invalid request", err)
	}
	if _, err := store.CancelInvitation("adult-synth-b", invitation.ID, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("FamilySharingStore.CancelInvitation(recipient) error = %v, want access denied", err)
	}
	before := store.SnapshotState().Revision
	cancelled, err := store.CancelInvitation("adult-synth-a", invitation.ID, true)
	if err != nil || cancelled.State != FamilySharingInvitationStateCancelled || cancelled.GrantID != "" {
		t.Fatalf("FamilySharingStore.CancelInvitation(sharer) = %#v, %v, want cancelled invitation without grant", cancelled, err)
	}
	after := store.SnapshotState().Revision
	if after != before+1 {
		t.Fatalf("SnapshotState().Revision after cancellation = %d, want %d", after, before+1)
	}
	replayed, err := store.CancelInvitation("adult-synth-a", invitation.ID, true)
	if err != nil || replayed.ID != cancelled.ID || replayed.State != FamilySharingInvitationStateCancelled || replayed.GrantID != "" || store.SnapshotState().Revision != after {
		t.Fatalf("FamilySharingStore.CancelInvitation(replay) = %#v, %v, revision %d; want same cancelled receipt and unchanged revision %d", replayed, err, store.SnapshotState().Revision, after)
	}
	if _, err := store.AcceptInvitation("adult-synth-b", invitation.ID, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("FamilySharingStore.AcceptInvitation(after cancellation) error = %v, want conflict", err)
	}
	if _, err := store.ReadItem("adult-synth-b", item.CompartmentID, item.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("FamilySharingStore.ReadItem(after cancellation) error = %v, want denied", err)
	}
	snapshot := store.SnapshotState()
	restored, err := NewFamilySharingStoreFromSnapshot(snapshot, nil)
	if err != nil {
		t.Fatalf("NewFamilySharingStoreFromSnapshot(cancelled invitation) error = %v, want nil", err)
	}
	for _, adultID := range []string{"adult-synth-a", "adult-synth-b"} {
		overview, err := restored.Overview(adultID)
		if err != nil {
			t.Fatalf("FamilySharingStore.Overview(%s after cancellation restore) error = %v, want nil", adultID, err)
		}
		var invitations []FamilySharingInvitation
		if adultID == "adult-synth-a" {
			invitations = overview.OutgoingInvites
		} else {
			invitations = overview.IncomingInvites
		}
		if len(invitations) != 1 || invitations[0].State != FamilySharingInvitationStateCancelled || invitations[0].GrantID != "" ||
			len(overview.IncomingGrants) != 0 || len(overview.OutgoingGrants) != 0 {
			t.Errorf("FamilySharingStore.Overview(%s after cancellation restore) = %#v, want cancelled invitation and no grant", adultID, overview)
		}
	}
	versionThree := snapshot
	versionThree.Version = familySharingCancellationStateVersion
	restoredVersionThree, err := NewFamilySharingStoreFromSnapshot(versionThree, nil)
	if err != nil || restoredVersionThree.SnapshotState().Version != FamilySharingStateVersion {
		t.Fatalf("NewFamilySharingStoreFromSnapshot(version 3 cancelled invitation) = %v; want compatible upgrade to version %d", err, FamilySharingStateVersion)
	}
}

func TestFamilySharingRecipientCanSurrenderExactGrantOnce(t *testing.T) {
	now := time.Date(2026, time.November, 4, 20, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	for _, adultID := range []string{"adult-synth-a", "adult-synth-b"} {
		if _, err := store.Overview(adultID); err != nil {
			t.Fatalf("FamilySharingStore.Overview(%s) error = %v, want nil", adultID, err)
		}
	}
	item, err := store.CreateItem("adult-synth-a", "SYNTHETIC_SURRENDER_TITLE", "Synthetic item that recipient may stop reading", true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateItem() error = %v, want nil", err)
	}
	invitation, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review this synthetic item", 3600, true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateInvitation() error = %v, want nil", err)
	}
	grant, err := store.AcceptInvitation("adult-synth-b", invitation.ID, true)
	if err != nil {
		t.Fatalf("FamilySharingStore.AcceptInvitation() error = %v, want nil", err)
	}
	if _, err := store.ReadGrantedItem("adult-synth-b", grant.ID, item.ID); err != nil {
		t.Fatalf("FamilySharingStore.ReadGrantedItem(before surrender) error = %v, want allowed", err)
	}
	if _, err := store.SurrenderGrant("adult-synth-a", grant.ID, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("FamilySharingStore.SurrenderGrant(sharer) error = %v, want access denied", err)
	}
	if _, err := store.SurrenderGrant("adult-synth-b", grant.ID, false); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("FamilySharingStore.SurrenderGrant(unconfirmed) error = %v, want invalid request", err)
	}
	before := store.SnapshotState().Revision
	surrendered, err := store.SurrenderGrant("adult-synth-b", grant.ID, true)
	if err != nil || surrendered.State != FamilySharingGrantStateSurrendered || surrendered.SurrenderedAt == nil || surrendered.RevokedAt != nil {
		t.Fatalf("FamilySharingStore.SurrenderGrant(recipient) = %#v, %v; want distinct surrendered state and timestamp", surrendered, err)
	}
	after := store.SnapshotState().Revision
	if after != before+1 {
		t.Fatalf("SnapshotState().Revision after surrender = %d, want %d", after, before+1)
	}
	replay, err := store.SurrenderGrant("adult-synth-b", grant.ID, true)
	if err != nil || replay.State != FamilySharingGrantStateSurrendered || replay.SurrenderedAt == nil || !replay.SurrenderedAt.Equal(*surrendered.SurrenderedAt) ||
		store.SnapshotState().Revision != after {
		t.Fatalf("FamilySharingStore.SurrenderGrant(replay) = %#v, %v; revision %d; want same receipt and unchanged revision %d", replay, err, store.SnapshotState().Revision, after)
	}
	if _, err := store.ReadGrantedItem("adult-synth-b", grant.ID, item.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("FamilySharingStore.ReadGrantedItem(after surrender) error = %v, want access denied", err)
	}
	if _, err := store.RevokeGrant("adult-synth-a", grant.ID, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("FamilySharingStore.RevokeGrant(after recipient surrender) error = %v, want conflict", err)
	}

	snapshot := store.SnapshotState()
	restored, err := NewFamilySharingStoreFromSnapshot(snapshot, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewFamilySharingStoreFromSnapshot(surrendered grant) error = %v, want nil", err)
	}
	for _, adultID := range []string{"adult-synth-a", "adult-synth-b"} {
		overview, err := restored.Overview(adultID)
		if err != nil {
			t.Fatalf("FamilySharingStore.Overview(%s after restore) error = %v, want nil", adultID, err)
		}
		grants := overview.OutgoingGrants
		if adultID == "adult-synth-b" {
			grants = overview.IncomingGrants
		}
		if len(grants) != 1 || grants[0].ID != grant.ID || grants[0].State != FamilySharingGrantStateSurrendered ||
			grants[0].SurrenderedAt == nil || grants[0].RevokedAt != nil {
			t.Errorf("Overview(%s after restore) grants = %#v, want persisted recipient surrender receipt", adultID, grants)
		}
	}
	if _, err := restored.ReadGrantedItem("adult-synth-b", grant.ID, item.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("ReadGrantedItem(after surrender restore) error = %v, want access denied", err)
	}

	legacy := snapshot
	legacy.Version = familySharingCancellationStateVersion
	if _, err := NewFamilySharingStoreFromSnapshot(legacy, func() time.Time { return now }); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("NewFamilySharingStoreFromSnapshot(version 3 surrendered grant) error = %v, want invalid state-version pairing", err)
	}
	tampered := snapshot
	tampered.Grants = append([]FamilySharingGrant(nil), snapshot.Grants...)
	tampered.Grants[0].SurrenderedAt = nil
	if _, err := NewFamilySharingStoreFromSnapshot(tampered, func() time.Time { return now }); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("NewFamilySharingStoreFromSnapshot(surrender missing timestamp) error = %v, want invalid", err)
	}
}

func TestFamilySharingExpiredGrantCannotBeSurrendered(t *testing.T) {
	now := time.Date(2026, time.November, 4, 21, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Overview("adult-synth-b"); err != nil {
		t.Fatal(err)
	}
	item, err := store.CreateItem("adult-synth-a", "SYNTHETIC_EXPIRED_SURRENDER", "Synthetic expiring share", true)
	if err != nil {
		t.Fatal(err)
	}
	invitation, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Short synthetic review", FamilySharingMinInviteSeconds, true)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := store.AcceptInvitation("adult-synth-b", invitation.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Duration(FamilySharingMinInviteSeconds) * time.Second)
	before := store.SnapshotState().Revision
	if _, err := store.SurrenderGrant("adult-synth-b", grant.ID, true); !errors.Is(err, ErrFamilySharingExpired) {
		t.Fatalf("FamilySharingStore.SurrenderGrant(after expiry) error = %v, want expired", err)
	}
	if store.SnapshotState().Revision != before {
		t.Errorf("SnapshotState().Revision after expired surrender = %d, want unchanged %d", store.SnapshotState().Revision, before)
	}
}

func TestFamilySharingItemEditInvalidatesPendingInvitationAndSurvivesRestore(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	store := NewFamilySharingStoreWithClock(clock)
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Overview("adult-synth-b"); err != nil {
		t.Fatal(err)
	}
	item, err := store.CreateItem("adult-synth-a", "SYNTHETIC_ORIGINAL_TITLE", "Original synthetic content", true)
	if err != nil {
		t.Fatal(err)
	}
	invitation, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review the exact synthetic item", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	device, err := store.RegisterDevice("adult-synth-a", "Synthetic family workstation", true)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := store.SyncDeviceItem("adult-synth-a", device.ID, "fsyncop_00000000000000000000000000000001", item.ID, item.Version,
		"SYNTHETIC_REVISED_TITLE", "Revised synthetic content", true)
	if err != nil {
		t.Fatalf("SyncDeviceItem(edit invited item) error = %v", err)
	}
	if updated.Item.Version != item.Version+1 || updated.Item.ContentSHA256 == item.ContentSHA256 {
		t.Fatalf("SyncDeviceItem(edit invited item) = %#v; want the next version with a new digest", updated.Item)
	}
	if _, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Stale original scope", 3600, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("CreateInvitation(old version and digest after amendment) error = %v, want conflict", err)
	}
	if _, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, updated.Item.Version, item.ContentSHA256, "Stale digest scope", 3600, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("CreateInvitation(current version with old digest after amendment) error = %v, want conflict", err)
	}
	if _, err := store.AcceptInvitation("adult-synth-b", invitation.ID, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Fatalf("AcceptInvitation(after item edit) error = %v, want conflict with no grant", err)
	}
	overview, err := store.Overview("adult-synth-b")
	if err != nil || len(overview.IncomingInvites) != 1 || overview.IncomingInvites[0].ID != invitation.ID || overview.IncomingInvites[0].State != "stale" ||
		overview.IncomingInvites[0].ItemVersion != item.Version || overview.IncomingInvites[0].ItemContentSHA256 != item.ContentSHA256 ||
		len(overview.IncomingGrants) != 0 {
		t.Fatalf("Overview(recipient after item edit) = %#v, error %v; want stale invitation carrying its original exact version/digest and no grant", overview, err)
	}

	snapshot := store.SnapshotState()
	reopened, err := NewFamilySharingStoreFromSnapshot(snapshot, clock)
	if err != nil {
		t.Fatalf("NewFamilySharingStoreFromSnapshot(stale invitation) error = %v", err)
	}
	reopenedOverview, err := reopened.Overview("adult-synth-b")
	if err != nil || len(reopenedOverview.IncomingInvites) != 1 || reopenedOverview.IncomingInvites[0].State != "stale" || len(reopenedOverview.IncomingGrants) != 0 {
		t.Fatalf("Overview after restore = %#v, error %v; want persisted stale invitation without grant", reopenedOverview, err)
	}
	if _, err := reopened.ReadItem("adult-synth-b", item.CompartmentID, item.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("ReadItem(direct cross-compartment after stale invite) error = %v, want denied", err)
	}

	invalidPending := snapshot
	invalidPending.Invitations = append([]FamilySharingInvitation(nil), snapshot.Invitations...)
	invalidPending.Invitations[0].State = "pending"
	if _, err := NewFamilySharingStoreFromSnapshot(invalidPending, clock); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("restore mismatched item version/digest as pending invitation error = %v, want fail closed", err)
	}
}

func TestFamilySharingItemVersionChangeInvalidatesInviteEvenWhenDigestIsUnchanged(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	store := NewFamilySharingStoreWithClock(clock)
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Overview("adult-synth-b"); err != nil {
		t.Fatal(err)
	}
	item, err := store.CreateItem("adult-synth-a", "SYNTHETIC_STABLE_TITLE", "Stable synthetic content", true)
	if err != nil {
		t.Fatal(err)
	}
	invitation, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review exact version", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	device, err := store.RegisterDevice("adult-synth-a", "Synthetic version-check device", true)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := store.SyncDeviceItem("adult-synth-a", device.ID, "fsyncop_00000000000000000000000000000002", item.ID, item.Version,
		item.Title, item.Body, true)
	if err != nil {
		t.Fatalf("SyncDeviceItem(same content, next version) error = %v", err)
	}
	if updated.Item.Version != item.Version+1 || updated.Item.ContentSHA256 != item.ContentSHA256 {
		t.Fatalf("same-content update = %#v; want next version and unchanged digest %q", updated.Item, item.ContentSHA256)
	}
	if _, err := store.AcceptInvitation("adult-synth-b", invitation.ID, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Fatalf("AcceptInvitation(after version-only change) error = %v, want conflict", err)
	}
	overview, err := store.Overview("adult-synth-b")
	if err != nil || len(overview.IncomingInvites) != 1 || overview.IncomingInvites[0].State != "stale" ||
		overview.IncomingInvites[0].ItemVersion != item.Version || overview.IncomingInvites[0].ItemContentSHA256 != item.ContentSHA256 || len(overview.IncomingGrants) != 0 {
		t.Fatalf("Overview after same-content version change = %#v, %v; want stale original version/digest and no grant", overview, err)
	}

	reopened, err := NewFamilySharingStoreFromSnapshot(store.SnapshotState(), clock)
	if err != nil {
		t.Fatalf("NewFamilySharingStoreFromSnapshot(version-only stale invite) error = %v", err)
	}
	reopenedOverview, err := reopened.Overview("adult-synth-b")
	if err != nil || len(reopenedOverview.IncomingInvites) != 1 || reopenedOverview.IncomingInvites[0].State != "stale" || len(reopenedOverview.IncomingGrants) != 0 {
		t.Fatalf("reopened recipient overview = %#v, %v; want stale invitation with no grant", reopenedOverview, err)
	}
}

func TestFamilySharingLegacyInvitationWithoutVersionFailsClosed(t *testing.T) {
	store := NewFamilySharingStore()
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Overview("adult-synth-b"); err != nil {
		t.Fatal(err)
	}
	item, err := store.CreateItem("adult-synth-a", "SYNTHETIC_LEGACY_INVITE_TITLE", "Legacy synthetic invitation", true)
	if err != nil {
		t.Fatal(err)
	}
	invitation, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Legacy exact item review", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := store.SnapshotState()
	snapshot.Invitations[0].ItemVersion = 0 // Legacy serialized invitation had no captured version.
	reopened, err := NewFamilySharingStoreFromSnapshot(snapshot, nil)
	if err != nil {
		t.Fatalf("restore legacy invitation without version error = %v, want readable-but-unreviewable state", err)
	}
	readback, err := reopened.Overview("adult-synth-b")
	if err != nil || len(readback.IncomingInvites) != 1 || readback.IncomingInvites[0].ID != invitation.ID ||
		readback.IncomingInvites[0].State != "stale" || readback.IncomingInvites[0].ItemVersion != 0 || len(readback.IncomingGrants) != 0 {
		t.Fatalf("legacy invitation readback = %#v, %v; want stale versionless invite and no grant", readback, err)
	}
	if _, err := reopened.AcceptInvitation("adult-synth-b", invitation.ID, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("AcceptInvitation(versionless legacy invite) error = %v, want conflict", err)
	}
}

func TestFamilySharingRejectsUnconfirmedOrNonSyntheticIdentifiers(t *testing.T) {
	store := NewFamilySharingStore()
	if _, err := store.Overview("adult-real-person@example.invalid"); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("FamilySharingStore.Overview(real-looking identity) error = %v, want invalid synthetic identity", err)
	}
	if _, err := store.CreateItem("adult-synth-a", "Synthetic title", "Synthetic body", false); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("FamilySharingStore.CreateItem(unconfirmed synthetic fixture) error = %v, want invalid request", err)
	}
	if _, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", "fitem-missing", 1, "0000000000000000000000000000000000000000000000000000000000000000", "Review", 30, true); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("FamilySharingStore.CreateInvitation(out-of-range expiry) error = %v, want invalid request", err)
	}
}

func TestFamilySharingStoreStartsEmptyForASeparateProcessSession(t *testing.T) {
	first := NewFamilySharingStore()
	initial, err := first.Overview("adult-synth-a")
	if err != nil {
		t.Fatalf("FamilySharingStore.Overview(first process) error = %v, want nil", err)
	}
	item, err := first.CreateItem("adult-synth-a", "SYNTHETIC_SESSION_TITLE", "SYNTHETIC_SESSION_BODY", true)
	if err != nil {
		t.Fatalf("FamilySharingStore.CreateItem(first process) error = %v, want nil", err)
	}

	restarted := NewFamilySharingStore()
	recovered, err := restarted.Overview("adult-synth-a")
	if err != nil {
		t.Fatalf("FamilySharingStore.Overview(separate process) error = %v, want nil", err)
	}
	if len(recovered.Items) != 0 || recovered.CompartmentID == initial.CompartmentID || item.ID == "" ||
		recovered.Retention != FamilySharingRetentionSessionOnly || recovered.Recovery != FamilySharingRecoverySessionOnly {
		t.Fatalf("FamilySharingStore.Overview(separate process) = %#v after item %q; want a new empty compartment with no restart recovery", recovered, item.ID)
	}
}

func TestFamilySharingStateSnapshotRoundTripsExactGrantAndRejectsTampering(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	first := NewFamilySharingStoreWithClock(func() time.Time { return now })
	adultA, err := first.Overview("adult-synth-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Overview("adult-synth-b"); err != nil {
		t.Fatal(err)
	}
	item, err := first.CreateItem("adult-synth-a", "SYNTHETIC_REOPEN_TITLE", "SYNTHETIC_REOPEN_BODY", true)
	if err != nil {
		t.Fatal(err)
	}
	invitation, err := first.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "One synthetic item", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := first.AcceptInvitation("adult-synth-b", invitation.ID, true)
	if err != nil {
		t.Fatal(err)
	}

	reopened, err := NewFamilySharingStoreFromSnapshot(first.SnapshotState(), func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewFamilySharingStoreFromSnapshot() error = %v", err)
	}
	adultB, err := reopened.Overview("adult-synth-b")
	if err != nil || adultB.CompartmentID == adultA.CompartmentID || len(adultB.IncomingGrants) != 1 || adultB.IncomingGrants[0].ID != grant.ID ||
		len(adultB.IncomingInvites) != 1 || adultB.IncomingInvites[0].ItemVersion != item.Version || adultB.IncomingInvites[0].ItemContentSHA256 != item.ContentSHA256 {
		t.Fatalf("reopened adult B overview = %#v, error %v; want separate compartment and exact recovered grant", adultB, err)
	}
	if _, err := reopened.ReadItem("adult-synth-b", item.CompartmentID, item.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("reopened direct cross-compartment read error = %v, want access denied", err)
	}
	readback, err := reopened.ReadGrantedItem("adult-synth-b", grant.ID, item.ID)
	if err != nil || readback.Body != item.Body || readback.ContentSHA256 != item.ContentSHA256 {
		t.Fatalf("reopened exact grant read = %#v, error %v; want recovered authorized item", readback, err)
	}

	tampered := first.SnapshotState()
	foundItem := false
	for compartmentIndex := range tampered.Compartments {
		for itemIndex := range tampered.Compartments[compartmentIndex].Items {
			if tampered.Compartments[compartmentIndex].Items[itemIndex].ID == item.ID {
				tampered.Compartments[compartmentIndex].Items[itemIndex].Body = "CHANGED_WITHOUT_DIGEST_UPDATE"
				foundItem = true
			}
		}
	}
	if !foundItem {
		t.Fatal("snapshot omitted the created synthetic item")
	}
	if _, err := NewFamilySharingStoreFromSnapshot(tampered, func() time.Time { return now }); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("restore with changed item body and stale digest error = %v, want invalid state", err)
	}
	staleRevision := first.SnapshotState()
	staleRevision.Revision = 0
	if _, err := NewFamilySharingStoreFromSnapshot(staleRevision, func() time.Time { return now }); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("restore with revision below its recorded transitions error = %v, want invalid state", err)
	}
}

func TestFamilySharingStoreMigratesLegacyItemsIntoSyntheticDeviceSyncBaseEvents(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	legacySource := NewFamilySharingStoreWithClock(clock)
	item, err := legacySource.CreateItem("adult-synth-legacy", "SYNTHETIC_LEGACY_ITEM", "Synthetic legacy item body", true)
	if err != nil {
		t.Fatalf("CreateItem(legacy source) error = %v, want nil", err)
	}
	legacy := legacySource.SnapshotState()
	legacy.DeviceSyncVersion = 0
	legacy.Devices = nil
	legacy.DeviceEvents = nil
	legacy.DeviceOperations = nil
	legacy.DeviceCursors = nil
	legacy.Compartments[0].Items[0].Version = 0
	legacy.Compartments[0].Items[0].UpdatedAt = time.Time{}
	migrated, err := NewFamilySharingStoreFromSnapshot(legacy, clock)
	if err != nil {
		t.Fatalf("NewFamilySharingStoreFromSnapshot(legacy) error = %v, want nil", err)
	}
	registered, err := migrated.RegisterDevice("adult-synth-legacy", "Synthetic legacy workstation", true)
	if err != nil {
		t.Fatalf("RegisterDevice(after migration) error = %v, want nil", err)
	}
	batch, err := migrated.ReadDeviceChanges("adult-synth-legacy", registered.ID)
	if err != nil || batch.NextCursor != 1 || len(batch.Events) != 1 || batch.Events[0].Item.ID != item.ID || batch.Events[0].Item.Version != 1 {
		t.Fatalf("ReadDeviceChanges(after legacy migration) = %#v, error %v; want synthetic version-1 baseline event", batch, err)
	}
	badLegacy := legacy
	badLegacy.Compartments = append([]FamilySharingCompartmentRecord(nil), legacy.Compartments...)
	badLegacy.Compartments[0].Items = append([]FamilySharingItem(nil), legacy.Compartments[0].Items...)
	badLegacy.Compartments[0].Items[0].Version = 2
	if _, err := NewFamilySharingStoreFromSnapshot(badLegacy, clock); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("NewFamilySharingStoreFromSnapshot(legacy item with unsupported version) error = %v; want fail-closed invalid snapshot", err)
	}
}
