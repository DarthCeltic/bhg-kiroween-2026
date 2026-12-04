package ownerauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

func TestSyntheticPassportSaveBindsFixedFixtureAndUVRequiredAction(t *testing.T) {
	manager := openTestManager(t)
	ctx := context.Background()
	insertSyntheticPassportCredential(t, manager)

	options, err := manager.BeginSyntheticPassportSave(ctx)
	if err != nil {
		t.Fatalf("BeginSyntheticPassportSave() error = %v, want nil", err)
	}
	if options.Options == nil || options.Options.Response.UserVerification != protocol.VerificationRequired {
		t.Fatalf("BeginSyntheticPassportSave() user verification = %v, want required", options.Options)
	}
	if options.Action.ActionID != "bhg.synthetic.passport.save.v1" ||
		options.Action.Operation != "passport.save_synthetic_item" ||
		options.Action.AccountIdentity != "bhg-local:synthetic-passport" ||
		options.Action.PolicyID != "bhg.owner_verified_synthetic_passport.v1" || options.Action.PolicyVersion != 1 {
		t.Fatalf("BeginSyntheticPassportSave() action = %+v, want fixed synthetic Passport action", options.Action)
	}
	wantActionSHA, err := options.Action.DigestSHA256()
	if err != nil || options.ActionSHA256 != wantActionSHA || options.CeremonyID == "" || options.Item.ItemID != "passport.synthetic.payment-term.v1" ||
		options.Item.Title != "Payment term from synthetic agreement" || options.Item.Text != "Payment is due within 30 calendar days after the invoice date." ||
		options.Item.SourceRef != "bhg://fixtures/synthetic-agreement/payment-terms-v1" ||
		options.Item.Citation.SectionLabel != "2.1 Payment Terms" ||
		options.Item.VerifiedAt != "" || options.Item.SavedAt != "" {
		t.Fatalf("BeginSyntheticPassportSave() item/options = %+v, want exact fixed fixture without post-verification times", options)
	}
	encodedOptions, err := json.Marshal(options)
	if err != nil {
		t.Fatalf("json.Marshal(SyntheticPassportSaveOptions) error = %v", err)
	}
	var optionFields map[string]json.RawMessage
	if err := json.Unmarshal(encodedOptions, &optionFields); err != nil {
		t.Fatalf("decode save options fields: %v", err)
	}
	for _, field := range []string{"ceremony_id", "action", "action_sha256", "options", "item", "expires_at"} {
		if _, ok := optionFields[field]; !ok {
			t.Fatalf("save options JSON missing %q: %s", field, encodedOptions)
		}
	}
	var itemFields map[string]json.RawMessage
	if err := json.Unmarshal(optionFields["item"], &itemFields); err != nil {
		t.Fatalf("decode fixed item fields: %v", err)
	}
	for _, field := range []string{"item_id", "title", "text", "source_ref", "source_sha256", "citation", "verified_at", "saved_at"} {
		if _, ok := itemFields[field]; !ok {
			t.Fatalf("fixed item JSON missing %q: %s", field, optionFields["item"])
		}
	}
	var citationFields map[string]json.RawMessage
	if err := json.Unmarshal(itemFields["citation"], &citationFields); err != nil {
		t.Fatalf("decode fixed citation fields: %v", err)
	}
	for _, field := range []string{"section_label", "start_byte", "end_byte", "quote", "quote_sha256"} {
		if _, ok := citationFields[field]; !ok {
			t.Fatalf("fixed citation JSON missing %q: %s", field, itemFields["citation"])
		}
	}
	source := []byte("BHG SYNTHETIC AGREEMENT\n2.1 Payment Terms: Payment is due within 30 calendar days after the invoice date.\n")
	quote := []byte("Payment is due within 30 calendar days after the invoice date.")
	sourceDigest := sha256.Sum256(source)
	quoteDigest := sha256.Sum256(quote)
	wantStart := len([]byte("BHG SYNTHETIC AGREEMENT\n2.1 Payment Terms: "))
	if options.Item.SourceSHA256 != hex.EncodeToString(sourceDigest[:]) ||
		options.Item.Citation.QuoteSHA256 != hex.EncodeToString(quoteDigest[:]) ||
		options.Item.Citation.StartByte != wantStart || options.Item.Citation.EndByte != wantStart+len(quote) ||
		string(source[options.Item.Citation.StartByte:options.Item.Citation.EndByte]) != options.Item.Citation.Quote {
		t.Fatalf("fixed Passport provenance = %+v, want exact source digest, quote digest, and half-open byte span", options.Item)
	}
	if _, err := manager.BeginSyntheticPassportSave(ctx); !errors.Is(err, ErrSyntheticPassportSavePending) {
		t.Fatalf("second BeginSyntheticPassportSave() error = %v, want pending-ceremony refusal", err)
	}
	if _, found, err := manager.SyntheticPassportItem(ctx); err != nil || found {
		t.Fatalf("SyntheticPassportItem() before completion = (found %t, err %v), want absent", found, err)
	}
}

func TestSyntheticPassportSavePersistsFixedItemAndSurvivesManagerReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owner-auth.db")
	manager, err := Open(path, "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	ctx := context.Background()
	insertSyntheticPassportCredential(t, manager)
	options, err := manager.BeginSyntheticPassportSave(ctx)
	if err != nil {
		t.Fatalf("BeginSyntheticPassportSave() error = %v", err)
	}
	proof, err := manager.challengeStore.VerifyAndConsume(ctx, options.CeremonyID, options.Action,
		[]byte("synthetic UV assertion fixture"), syntheticAssertionVerifier{})
	if err != nil {
		t.Fatalf("OwnerChallengeStore.VerifyAndConsume(synthetic test verifier) error = %v", err)
	}
	saved, err := manager.recordSyntheticPassportItem(ctx, options.CeremonyID, proof)
	if err != nil {
		t.Fatalf("recordSyntheticPassportItem(verified fixed action) error = %v", err)
	}
	if saved.VerifiedAt == "" || saved.SavedAt == "" || saved.ItemID != options.Item.ItemID ||
		saved.Text != options.Item.Text || saved.SourceSHA256 != options.Item.SourceSHA256 ||
		saved.Citation != options.Item.Citation {
		t.Fatalf("saved item = %+v, want exact reviewed item with verification/save times", saved)
	}
	if _, err := manager.recordSyntheticPassportItem(ctx, options.CeremonyID, proof); !errors.Is(err, ErrSyntheticPassportAlreadySaved) {
		t.Fatalf("duplicate recordSyntheticPassportItem() error = %v, want duplicate refusal", err)
	}
	recovered, found, err := manager.SyntheticPassportItem(ctx)
	if err != nil || !found || recovered != saved {
		t.Fatalf("SyntheticPassportItem() before reopen = (%+v, %t, %v), want exact saved item", recovered, found, err)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("Manager.Close() error = %v", err)
	}
	manager, err = Open(path, "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("Open(%q) after item save: %v", path, err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	recovered, found, err = manager.SyntheticPassportItem(ctx)
	if err != nil || !found || recovered != saved {
		t.Fatalf("SyntheticPassportItem() after reopen = (%+v, %t, %v), want exact saved item", recovered, found, err)
	}
	if _, err := manager.BeginSyntheticPassportSave(ctx); !errors.Is(err, ErrSyntheticPassportAlreadySaved) {
		t.Fatalf("BeginSyntheticPassportSave() after reopen error = %v, want already-saved refusal", err)
	}
	if _, err := manager.db.Exec("UPDATE protected_synthetic_passport_item SET item_json='{}' WHERE singleton=1"); err == nil {
		t.Fatal("UPDATE synthetic Passport item succeeded, want append-only denial")
	}
	if _, err := manager.db.Exec("DELETE FROM protected_synthetic_passport_item WHERE singleton=1"); err == nil {
		t.Fatal("DELETE synthetic Passport item succeeded, want append-only denial")
	}
}

func TestSyntheticPassportSaveRejectsMismatchedCanceledAndReplayedCeremonies(t *testing.T) {
	manager := openTestManager(t)
	ctx := context.Background()
	insertSyntheticPassportCredential(t, manager)
	options, err := manager.BeginSyntheticPassportSave(ctx)
	if err != nil {
		t.Fatalf("BeginSyntheticPassportSave() error = %v", err)
	}
	if _, err := manager.CompleteSyntheticPassportSave(ctx, options.CeremonyID+"x", []byte("synthetic assertion")); !errors.Is(err, ErrOwnerActionRejected) {
		t.Fatalf("CompleteSyntheticPassportSave(mismatched ceremony) error = %v, want rejection", err)
	}
	if err := manager.CancelSyntheticPassportSave(ctx, options.CeremonyID); err != nil {
		t.Fatalf("CancelSyntheticPassportSave() error = %v", err)
	}
	if _, err := manager.CompleteSyntheticPassportSave(ctx, options.CeremonyID, []byte("synthetic assertion")); !errors.Is(err, ErrOwnerActionRejected) {
		t.Fatalf("CompleteSyntheticPassportSave(after cancel) error = %v, want rejection", err)
	}
	if err := manager.CancelSyntheticPassportSave(ctx, options.CeremonyID); !errors.Is(err, ErrOwnerActionRejected) {
		t.Fatalf("CancelSyntheticPassportSave(replay) error = %v, want stale ceremony rejection", err)
	}
	if _, found, err := manager.SyntheticPassportItem(ctx); err != nil || found {
		t.Fatalf("SyntheticPassportItem() after canceled/mismatched ceremony = (found %t, err %v), want absent", found, err)
	}
	staleOptions, err := manager.BeginSyntheticPassportSave(ctx)
	if err != nil {
		t.Fatalf("BeginSyntheticPassportSave() after cancellation error = %v", err)
	}
	manager.mu.Lock()
	pending := manager.actionSessions[staleOptions.CeremonyID]
	pending.expires = time.Now().Add(-time.Second)
	manager.actionSessions[staleOptions.CeremonyID] = pending
	manager.mu.Unlock()
	if _, err := manager.CompleteSyntheticPassportSave(ctx, staleOptions.CeremonyID, []byte("synthetic assertion")); !errors.Is(err, ErrOwnerActionRejected) {
		t.Fatalf("CompleteSyntheticPassportSave(stale ceremony) error = %v, want rejection", err)
	}

	otherAction := testOwnerAction()
	challenge, err := manager.challengeStore.Issue(otherAction, time.Minute)
	if err != nil {
		t.Fatalf("OwnerChallengeStore.Issue(other action) error = %v", err)
	}
	wrongProof, err := manager.challengeStore.VerifyAndConsume(ctx, challenge.ID, otherAction,
		[]byte("synthetic assertion"), syntheticAssertionVerifier{})
	if err != nil {
		t.Fatalf("OwnerChallengeStore.VerifyAndConsume(other action) error = %v", err)
	}
	if _, err := manager.recordSyntheticPassportItem(ctx, challenge.ID, wrongProof); !errors.Is(err, ErrOwnerActionRejected) {
		t.Fatalf("recordSyntheticPassportItem(mismatched action proof) error = %v, want rejection", err)
	}
}

func TestSyntheticPassportSaveRejectsFailedOwnerAssertionWithoutPersistence(t *testing.T) {
	manager := openTestManager(t)
	ctx := context.Background()
	insertSyntheticPassportCredential(t, manager)
	options, err := manager.BeginSyntheticPassportSave(ctx)
	if err != nil {
		t.Fatalf("BeginSyntheticPassportSave() error = %v", err)
	}
	if _, err := manager.CompleteSyntheticPassportSave(ctx, options.CeremonyID, []byte(`{}`)); !errors.Is(err, ErrOwnerActionRejected) {
		t.Fatalf("CompleteSyntheticPassportSave(malformed assertion) error = %v, want rejection", err)
	}
	if _, err := manager.CompleteSyntheticPassportSave(ctx, options.CeremonyID, []byte(`{}`)); !errors.Is(err, ErrOwnerActionRejected) {
		t.Fatalf("CompleteSyntheticPassportSave(replayed failed assertion) error = %v, want rejection", err)
	}
	if _, found, err := manager.SyntheticPassportItem(ctx); err != nil || found {
		t.Fatalf("SyntheticPassportItem() after failed assertion = (found %t, err %v), want absent", found, err)
	}
}

func TestSyntheticPassportItemRejectsCorruptedRowAndClosedManager(t *testing.T) {
	manager := openTestManager(t)
	ctx := context.Background()
	insertSyntheticPassportCredential(t, manager)
	options, err := manager.BeginSyntheticPassportSave(ctx)
	if err != nil {
		t.Fatalf("BeginSyntheticPassportSave() error = %v", err)
	}
	proof, err := manager.challengeStore.VerifyAndConsume(ctx, options.CeremonyID, options.Action,
		[]byte("synthetic UV assertion fixture"), syntheticAssertionVerifier{})
	if err != nil {
		t.Fatalf("OwnerChallengeStore.VerifyAndConsume(synthetic test verifier) error = %v", err)
	}
	if _, err := manager.recordSyntheticPassportItem(ctx, options.CeremonyID, proof); err != nil {
		t.Fatalf("recordSyntheticPassportItem() error = %v", err)
	}
	if _, err := manager.db.Exec("DROP TRIGGER protected_synthetic_passport_item_no_update"); err != nil {
		t.Fatalf("drop append-only trigger for corruption test: %v", err)
	}
	if _, err := manager.db.Exec("UPDATE protected_synthetic_passport_item SET item_json='{}' WHERE singleton=1"); err != nil {
		t.Fatalf("corrupt synthetic item fixture row: %v", err)
	}
	if _, found, err := manager.SyntheticPassportItem(ctx); found || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("SyntheticPassportItem(corrupt row) = (found %t, err %v), want unavailable and no item", found, err)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("Manager.Close() error = %v", err)
	}
	if _, _, err := manager.SyntheticPassportItem(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("SyntheticPassportItem(closed manager) error = %v, want unavailable", err)
	}
}

func insertSyntheticPassportCredential(t *testing.T, manager *Manager) {
	t.Helper()
	credential := &webauthn.Credential{ID: []byte("synthetic-passport-owner-credential"), PublicKey: []byte("synthetic-passport-owner-public-key")}
	if err := manager.insertFirstCredential(context.Background(), credential, manager.userID); err != nil {
		t.Fatalf("insert synthetic owner credential: %v", err)
	}
}
