package ownerauth

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

func TestManagerRegistrationRequiresUserVerificationAndConsumesFailedCeremony(t *testing.T) {
	manager := openTestManager(t)
	ctx := context.Background()

	first, err := manager.BeginRegistration(ctx)
	if err != nil {
		t.Fatalf("Manager.BeginRegistration() error = %v, want nil", err)
	}
	if first.Options.Response.AuthenticatorSelection.UserVerification != protocol.VerificationRequired {
		t.Fatalf("Manager.BeginRegistration() user verification = %q, want required", first.Options.Response.AuthenticatorSelection.UserVerification)
	}
	reused, err := manager.BeginRegistration(ctx)
	if err != nil || reused.CeremonyID != first.CeremonyID {
		t.Fatalf("Manager.BeginRegistration() during pending ceremony = (%q, %v), want same live ceremony %q", reused.CeremonyID, err, first.CeremonyID)
	}
	if _, err := manager.FinishRegistration(ctx, first.CeremonyID, []byte(`{}`)); err == nil {
		t.Fatal("Manager.FinishRegistration(malformed response) error = nil, want rejection")
	}
	if _, err := manager.FinishRegistration(ctx, first.CeremonyID, []byte(`{}`)); err == nil {
		t.Fatal("Manager.FinishRegistration(replayed ceremony) error = nil, want rejection")
	}
	status, err := manager.Status(ctx)
	if err != nil || status.Enrolled {
		t.Fatalf("Manager.Status() after rejected enrollment = (%+v, %v), want un-enrolled", status, err)
	}
}

func TestManagerCredentialStoreSurvivesReopenAndActionOptionsRequireUV(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owner-auth.db")
	manager, err := Open(path, "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	credential := &webauthn.Credential{ID: []byte("synthetic-credential-id"), PublicKey: []byte("synthetic-public-key")}
	if err := manager.insertFirstCredential(context.Background(), credential, manager.userID); err != nil {
		t.Fatalf("Manager.insertFirstCredential(synthetic test key) error = %v, want nil", err)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("Manager.Close() error = %v, want nil", err)
	}
	manager, err = Open(path, "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("Open(%q) after credential reopen: %v", path, err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	status, err := manager.Status(context.Background())
	if err != nil || !status.Enrolled {
		t.Fatalf("Manager.Status() after reopen = (%+v, %v), want enrolled", status, err)
	}
	if _, err := manager.BeginRegistration(context.Background()); err != ErrEnrollmentClosed {
		t.Fatalf("Manager.BeginRegistration() after enrollment error = %v, want %v", err, ErrEnrollmentClosed)
	}
	action := testOwnerAction()
	options, err := manager.BeginOwnerAction(context.Background(), action)
	if err != nil {
		t.Fatalf("Manager.BeginOwnerAction(%+v) error = %v, want nil", action, err)
	}
	if options.Options.Response.UserVerification != protocol.VerificationRequired {
		t.Fatalf("Manager.BeginOwnerAction() user verification = %q, want required", options.Options.Response.UserVerification)
	}
	manager.mu.Lock()
	session := manager.actionSessions[options.CeremonyID].session
	manager.mu.Unlock()
	if session == nil || session.Challenge != options.Options.Response.Challenge.String() {
		t.Fatalf("Manager.BeginOwnerAction() stored challenge = %v, public challenge = %q; want same server session binding", session, options.Options.Response.Challenge.String())
	}
	protected, err := manager.BeginProtectedSyntheticAction(context.Background())
	if err != nil {
		t.Fatalf("Manager.BeginProtectedSyntheticAction() error = %v, want nil", err)
	}
	if protected.Action.ActionID != protectedSyntheticActionID || protected.Action.Operation != protectedSyntheticOperation ||
		protected.Action.AccountIdentity != protectedSyntheticAccount || protected.Options.Response.UserVerification != protocol.VerificationRequired ||
		string(protected.Payload) != protectedSyntheticPayload || string(protected.Evidence) != protectedSyntheticEvidence {
		t.Fatalf("Manager.BeginProtectedSyntheticAction() = %+v, want fixed action, payload, evidence and required UV", protected)
	}
	changed := action
	changed.PayloadSHA256 = strings.Repeat("b", 64)
	if _, err := manager.VerifyOwnerAction(context.Background(), options.CeremonyID, changed, []byte(`{}`)); err == nil {
		t.Fatal("Manager.VerifyOwnerAction(changed payload) error = nil, want exact-action rejection")
	}
	if _, err := manager.VerifyOwnerAction(context.Background(), options.CeremonyID, action, []byte(`{}`)); err == nil {
		t.Fatal("Manager.VerifyOwnerAction(replayed failed challenge) error = nil, want rejection")
	}
}

func TestProtectedSyntheticActionRequiresExactVerifiedProofAndSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owner-auth.db")
	manager, err := Open(path, "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	ctx := context.Background()
	if _, err := manager.recordProtectedSyntheticAction(ctx, protectedSyntheticOwnerAction(), authority.VerifiedOwnerAction{}); err == nil {
		t.Fatal("recordProtectedSyntheticAction(zero proof) error = nil, want rejection")
	}
	action := protectedSyntheticOwnerAction()
	challenge, err := manager.challengeStore.Issue(action, maxCeremonyLifetime)
	if err != nil {
		t.Fatalf("OwnerChallengeStore.Issue() error = %v, want nil", err)
	}
	proof, err := manager.challengeStore.VerifyAndConsume(ctx, challenge.ID, action, []byte("synthetic assertion fixture"), syntheticAssertionVerifier{})
	if err != nil {
		t.Fatalf("OwnerChallengeStore.VerifyAndConsume(synthetic component verifier) error = %v, want nil", err)
	}
	record, err := manager.recordProtectedSyntheticAction(ctx, action, proof)
	if err != nil {
		t.Fatalf("Manager.recordProtectedSyntheticAction(valid component proof) error = %v, want nil", err)
	}
	if string(record.Payload) != protectedSyntheticPayload || string(record.Evidence) != protectedSyntheticEvidence || record.Verification.ChallengeID != challenge.ID {
		t.Fatalf("protected synthetic record = %+v, want fixed synthetic data and challenge evidence", record)
	}
	if _, err := manager.recordProtectedSyntheticAction(ctx, action, proof); err != ErrSyntheticActionAlreadyCompleted {
		t.Fatalf("second protected synthetic action error = %v, want %v", err, ErrSyntheticActionAlreadyCompleted)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("Manager.Close() error = %v, want nil", err)
	}
	manager, err = Open(path, "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("Open(%q) after action recovery: %v", path, err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	recovered, found, err := manager.ProtectedSyntheticAction(ctx)
	if err != nil || !found {
		t.Fatalf("Manager.ProtectedSyntheticAction() after reopen = (%+v, %t, %v), want persisted record", recovered, found, err)
	}
	if recovered.Action != action || recovered.Verification.ChallengeID != challenge.ID {
		t.Fatalf("recovered protected action = %+v, want action/challenge preserved", recovered)
	}
	if _, err := manager.db.Exec("UPDATE protected_synthetic_action SET payload_json='{}' WHERE singleton=1"); err == nil {
		t.Fatal("UPDATE protected synthetic action succeeded, want append-only denial")
	}
	if _, err := manager.db.Exec("DELETE FROM protected_synthetic_action WHERE singleton=1"); err == nil {
		t.Fatal("DELETE protected synthetic action succeeded, want append-only denial")
	}
}

func TestProtectedSyntheticActionRejectsChangedActionAndClosedManager(t *testing.T) {
	manager := openTestManager(t)
	action := protectedSyntheticOwnerAction()
	changed := action
	changed.PayloadSHA256 = strings.Repeat("f", 64)
	challenge, err := manager.challengeStore.Issue(action, maxCeremonyLifetime)
	if err != nil {
		t.Fatalf("OwnerChallengeStore.Issue() error = %v, want nil", err)
	}
	if _, err := manager.challengeStore.VerifyAndConsume(context.Background(), challenge.ID, changed, []byte("synthetic"), syntheticAssertionVerifier{}); err == nil {
		t.Fatal("OwnerChallengeStore.VerifyAndConsume(changed action) error = nil, want rejection")
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("Manager.Close() error = %v, want nil", err)
	}
	if _, err := manager.BeginProtectedSyntheticAction(context.Background()); err == nil {
		t.Fatal("Manager.BeginProtectedSyntheticAction() after Close error = nil, want unavailable")
	}
}

func TestCancelProtectedSyntheticActionConsumesChallengeWithoutCredentialOrActionMutation(t *testing.T) {
	manager := openTestManager(t)
	ctx := context.Background()
	credential := &webauthn.Credential{ID: []byte("synthetic-cancel-credential"), PublicKey: []byte("synthetic-cancel-public-key")}
	if err := manager.insertFirstCredential(ctx, credential, manager.userID); err != nil {
		t.Fatalf("insert synthetic test credential: %v", err)
	}
	var credentialBefore []byte
	if err := manager.db.QueryRow("SELECT credential_json FROM owner_webauthn_credentials WHERE credential_id=?", credential.ID).Scan(&credentialBefore); err != nil {
		t.Fatalf("read test credential before cancellation: %v", err)
	}

	options, err := manager.BeginProtectedSyntheticAction(ctx)
	if err != nil {
		t.Fatalf("BeginProtectedSyntheticAction() error = %v, want live challenge", err)
	}
	if err := manager.CancelProtectedSyntheticAction(ctx, options.CeremonyID); err != nil {
		t.Fatalf("CancelProtectedSyntheticAction() error = %v, want cancellation", err)
	}
	if err := manager.CancelProtectedSyntheticAction(ctx, options.CeremonyID); err != nil {
		t.Fatalf("CancelProtectedSyntheticAction(repeat) error = %v, want idempotent success", err)
	}
	if _, err := manager.VerifyOwnerAction(ctx, options.CeremonyID, protectedSyntheticOwnerAction(), []byte("synthetic assertion")); !errors.Is(err, ErrOwnerActionRejected) {
		t.Fatalf("VerifyOwnerAction(after cancel) error = %v, want consumed-challenge rejection", err)
	}
	status, err := manager.Status(ctx)
	if err != nil || !status.Enrolled {
		t.Fatalf("Status() after cancellation = (%+v, %v), want credential unchanged and enrolled", status, err)
	}
	if record, found, err := manager.ProtectedSyntheticAction(ctx); err != nil || found {
		t.Fatalf("ProtectedSyntheticAction() after cancellation = (%+v, %t, %v), want no action record", record, found, err)
	}
	var credentialAfter []byte
	if err := manager.db.QueryRow("SELECT credential_json FROM owner_webauthn_credentials WHERE credential_id=?", credential.ID).Scan(&credentialAfter); err != nil {
		t.Fatalf("read test credential after cancellation: %v", err)
	}
	if string(credentialAfter) != string(credentialBefore) {
		t.Fatal("credential record changed during synthetic-action cancellation")
	}
}

func TestCancelProtectedSyntheticActionIsIdempotentAfterConsumption(t *testing.T) {
	manager := openTestManager(t)
	ctx := context.Background()
	credential := &webauthn.Credential{ID: []byte("synthetic-cancel-recent-credential"), PublicKey: []byte("synthetic-cancel-recent-public-key")}
	if err := manager.insertFirstCredential(ctx, credential, manager.userID); err != nil {
		t.Fatalf("insert synthetic test credential: %v", err)
	}

	consumed, err := manager.BeginProtectedSyntheticAction(ctx)
	if err != nil {
		t.Fatalf("BeginProtectedSyntheticAction(consumed case) error = %v", err)
	}
	if _, err := manager.challengeStore.VerifyAndConsume(ctx, consumed.CeremonyID, protectedSyntheticOwnerAction(), []byte("synthetic assertion"), syntheticAssertionVerifier{}); err != nil {
		t.Fatalf("VerifyAndConsume(test-only challenge consumption) error = %v", err)
	}
	if err := manager.CancelProtectedSyntheticAction(ctx, consumed.CeremonyID); err != nil {
		t.Fatalf("CancelProtectedSyntheticAction(after consumption) error = %v, want idempotent success", err)
	}
	if err := manager.CancelProtectedSyntheticAction(ctx, "unknown-ceremony"); !errors.Is(err, ErrOwnerActionRejected) {
		t.Fatalf("CancelProtectedSyntheticAction(unknown) error = %v, want rejection", err)
	}
}

func TestCredentialRecoveryRequiresCurrentCredentialAndPreservesStateOnRejection(t *testing.T) {
	manager := openTestManager(t)
	ctx := context.Background()
	if _, err := manager.BeginCredentialRecovery(ctx); !errors.Is(err, ErrCredentialNotEnrolled) {
		t.Fatalf("BeginCredentialRecovery(without credential) error = %v, want fail-closed rejection", err)
	}
	credential := &webauthn.Credential{ID: []byte("synthetic-recovery-credential"), PublicKey: []byte("synthetic-recovery-public-key")}
	if err := manager.insertFirstCredential(ctx, credential, manager.userID); err != nil {
		t.Fatalf("insert synthetic test credential: %v", err)
	}
	options, err := manager.BeginCredentialRecovery(ctx)
	if err != nil {
		t.Fatalf("BeginCredentialRecovery() error = %v", err)
	}
	if options.Action.ActionID != ownerCredentialRecoveryID || options.Action.Operation != ownerCredentialRecoveryOp ||
		options.CredentialCount != 1 || len(options.CredentialFingerprints) != 1 ||
		options.CredentialFingerprints[0] != credentialFingerprints([]webauthn.Credential{*credential})[0] ||
		options.Options.Response.UserVerification != protocol.VerificationRequired {
		t.Fatalf("BeginCredentialRecovery() = %+v, want one exact fingerprint and UV-required action", options)
	}
	if _, err := manager.CompleteCredentialRecovery(ctx, options.CeremonyID, []byte(`{}`)); !errors.Is(err, ErrOwnerActionRejected) {
		t.Fatalf("CompleteCredentialRecovery(invalid assertion) error = %v, want rejection", err)
	}
	status, err := manager.Status(ctx)
	if err != nil || !status.Enrolled {
		t.Fatalf("Status() after rejected recovery = (%+v, %v), want credential retained", status, err)
	}
	var count int
	if err := manager.db.QueryRow("SELECT count(*) FROM owner_webauthn_credentials").Scan(&count); err != nil || count != 1 {
		t.Fatalf("credential count after rejected recovery = (%d, %v), want 1", count, err)
	}
	if _, found, err := manager.ProtectedSyntheticAction(ctx); err != nil || found {
		t.Fatalf("ProtectedSyntheticAction() after rejected recovery = found %t, error %v; want no mutation", found, err)
	}
}

func TestCredentialRecoveryRevokesExactCredentialSetAndPreservesActionRecord(t *testing.T) {
	manager := openTestManager(t)
	ctx := context.Background()
	action := protectedSyntheticOwnerAction()
	challenge, err := manager.challengeStore.Issue(action, time.Minute)
	if err != nil {
		t.Fatalf("Issue(existing action proof) error = %v", err)
	}
	proof, err := manager.challengeStore.VerifyAndConsume(ctx, challenge.ID, action, []byte("synthetic assertion"), syntheticAssertionVerifier{})
	if err != nil {
		t.Fatalf("VerifyAndConsume(existing action proof) error = %v", err)
	}
	actionBefore, err := manager.recordProtectedSyntheticAction(ctx, action, proof)
	if err != nil {
		t.Fatalf("record initial protected synthetic action: %v", err)
	}

	credential := &webauthn.Credential{ID: []byte("synthetic-recovery-success-credential"), PublicKey: []byte("synthetic-recovery-success-public-key")}
	if err := manager.insertFirstCredential(ctx, credential, manager.userID); err != nil {
		t.Fatalf("insert synthetic test credential: %v", err)
	}
	staleAction, err := manager.BeginOwnerAction(ctx, testOwnerAction())
	if err != nil {
		t.Fatalf("BeginOwnerAction(stale challenge) error = %v", err)
	}
	recovery, err := manager.BeginCredentialRecovery(ctx)
	if err != nil {
		t.Fatalf("BeginCredentialRecovery() error = %v", err)
	}
	recoveryProof, err := manager.challengeStore.VerifyAndConsume(ctx, recovery.CeremonyID, recovery.Action, []byte("synthetic recovery assertion"), syntheticAssertionVerifier{})
	if err != nil {
		t.Fatalf("VerifyAndConsume(test-only recovery proof) error = %v", err)
	}
	result, err := manager.revokeCredentialSetWithProof(ctx, recovery.CeremonyID, recovery.Action, recoveryProof)
	if err != nil {
		t.Fatalf("revokeCredentialSetWithProof(test-only verified proof) error = %v", err)
	}
	if result.RevokedCredentialCount != 1 || !result.ReEnrollmentAvailable {
		t.Fatalf("credential recovery result = %+v, want one revocation and re-enrollment", result)
	}
	if result.RecoveryID == "" || result.RecordedAt.IsZero() {
		t.Fatalf("credential recovery result = %+v, want durable recovery receipt identity and time", result)
	}
	status, err := manager.Status(ctx)
	if err != nil || status.Enrolled {
		t.Fatalf("Status() after recovery = (%+v, %v), want no enrolled credential", status, err)
	}
	var count int
	if err := manager.db.QueryRow("SELECT count(*) FROM owner_webauthn_credentials").Scan(&count); err != nil || count != 0 {
		t.Fatalf("credential count after recovery = (%d, %v), want 0", count, err)
	}
	var recoveryEvents int
	if err := manager.db.QueryRow("SELECT count(*) FROM owner_credential_recovery_events WHERE recovery_id=?", result.RecoveryID).Scan(&recoveryEvents); err != nil || recoveryEvents != 1 {
		t.Fatalf("recovery event count = (%d, %v), want one durable event", recoveryEvents, err)
	}
	if _, err := manager.db.Exec("UPDATE owner_credential_recovery_events SET revoked_credential_count=0 WHERE recovery_id=?", result.RecoveryID); err == nil {
		t.Fatal("updating credential recovery event succeeded, want append-only denial")
	}
	if _, err := manager.db.Exec("DELETE FROM owner_credential_recovery_events WHERE recovery_id=?", result.RecoveryID); err == nil {
		t.Fatal("deleting credential recovery event succeeded, want append-only denial")
	}
	registration, err := manager.BeginRegistration(ctx)
	if err != nil || registration.Options == nil || registration.Options.Response.AuthenticatorSelection.UserVerification != protocol.VerificationRequired {
		t.Fatalf("BeginRegistration() after recovery = (%+v, %v), want UV-required re-enrollment", registration, err)
	}
	if _, err := manager.VerifyOwnerAction(ctx, staleAction.CeremonyID, testOwnerAction(), []byte("stale assertion")); !errors.Is(err, ErrOwnerActionRejected) {
		t.Fatalf("VerifyOwnerAction(previous challenge after recovery) error = %v, want revoked challenge rejection", err)
	}
	actionAfter, found, err := manager.ProtectedSyntheticAction(ctx)
	if err != nil || !found || actionAfter.Action != actionBefore.Action || string(actionAfter.Payload) != string(actionBefore.Payload) ||
		string(actionAfter.Evidence) != string(actionBefore.Evidence) || actionAfter.Verification != actionBefore.Verification ||
		!actionAfter.RecordedAt.Equal(actionBefore.RecordedAt) {
		t.Fatalf("protected action after credential recovery = (%+v, %t, %v), want exact original append-only record", actionAfter, found, err)
	}
}

func TestCancelCredentialRecoveryConsumesOnlyExactCeremonyAndPreservesState(t *testing.T) {
	manager := openTestManager(t)
	ctx := context.Background()
	credential := &webauthn.Credential{ID: []byte("synthetic-recovery-cancel-credential"), PublicKey: []byte("synthetic-recovery-cancel-public-key")}
	if err := manager.insertFirstCredential(ctx, credential, manager.userID); err != nil {
		t.Fatalf("insert synthetic test credential: %v", err)
	}
	options, err := manager.BeginCredentialRecovery(ctx)
	if err != nil {
		t.Fatalf("BeginCredentialRecovery() error = %v", err)
	}
	if err := manager.CancelCredentialRecovery(ctx, options.CeremonyID); err != nil {
		t.Fatalf("CancelCredentialRecovery() error = %v, want cancellation", err)
	}
	if err := manager.CancelCredentialRecovery(ctx, options.CeremonyID); err != nil {
		t.Fatalf("CancelCredentialRecovery(repeat) error = %v, want idempotent success", err)
	}
	if _, err := manager.CompleteCredentialRecovery(ctx, options.CeremonyID, []byte("synthetic assertion")); !errors.Is(err, ErrOwnerActionRejected) {
		t.Fatalf("CompleteCredentialRecovery(after cancel) error = %v, want consumed-challenge rejection", err)
	}
	status, err := manager.Status(ctx)
	if err != nil || !status.Enrolled {
		t.Fatalf("Status() after cancellation = (%+v, %v), want credential preserved", status, err)
	}
	var credentialCount, recoveryEventCount int
	if err := manager.db.QueryRow("SELECT count(*) FROM owner_webauthn_credentials").Scan(&credentialCount); err != nil || credentialCount != 1 {
		t.Fatalf("credential count after cancellation = (%d, %v), want 1", credentialCount, err)
	}
	if err := manager.db.QueryRow("SELECT count(*) FROM owner_credential_recovery_events").Scan(&recoveryEventCount); err != nil || recoveryEventCount != 0 {
		t.Fatalf("recovery event count after cancellation = (%d, %v), want 0", recoveryEventCount, err)
	}
	if _, found, err := manager.ProtectedSyntheticAction(ctx); err != nil || found {
		t.Fatalf("ProtectedSyntheticAction() after recovery cancellation = found %t, error %v; want no mutation", found, err)
	}
}

func openTestManager(t *testing.T) *Manager {
	t.Helper()
	manager, err := Open(filepath.Join(t.TempDir(), "owner-auth.db"), "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("Open(test owner store): %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Close(); err != nil {
			t.Errorf("Manager.Close() error = %v, want nil", err)
		}
	})
	return manager
}

func testOwnerAction() authority.OwnerAction {
	return authority.OwnerAction{
		ActionID: "synthetic:test-action", Operation: "synthetic.workflow.record",
		AccountIdentity: "bhg-local:synthetic-ledger",
		PayloadSHA256:   strings.Repeat("a", 64), EvidenceSHA256: strings.Repeat("c", 64),
		PolicyID: "bhg.synthetic-test", PolicyVersion: 1,
	}
}

type syntheticAssertionVerifier struct{}

func (syntheticAssertionVerifier) VerifyOwnerAssertion(_ context.Context, _ string, _ []byte) ([]byte, error) {
	return []byte("synthetic-component-credential"), nil
}
