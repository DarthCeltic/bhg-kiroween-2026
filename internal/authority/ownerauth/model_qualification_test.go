package ownerauth

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

func TestModelOracleAdoptionIsExactOwnerBoundDurableAndAppendOnly(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "owner-auth.db")
	manager, err := Open(path, "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	authenticator := seedVirtualOwnerAuthenticator(t, manager)
	ownerSession := completeModelPolicyTestOwnerSession(t, manager, authenticator, 1)
	input := modelOracleAdoptionTestInput("adopted")
	input.OwnerSessionSHA256 = ModelOracleAdoptionOwnerSessionSHA256(ownerSession.SessionID())
	action, _, _, err := ModelOracleAdoptionOwnerAction(input)
	if err != nil {
		t.Fatalf("ModelOracleAdoptionOwnerAction() error = %v", err)
	}
	proof := modelPolicyTestProof(t, manager, action)
	receipt, err := manager.RecordModelOracleAdoption(ctx, ownerSession.SessionID(), input, action, proof)
	if err != nil {
		t.Fatalf("RecordModelOracleAdoption() error = %v", err)
	}
	if receipt.State != "adopted" || !receipt.OwnerVerified || receipt.CorpusVersion != input.CorpusVersion ||
		receipt.CorpusSHA256 != input.CorpusSHA256 || receipt.OracleSHA256 != input.OracleSHA256 ||
		receipt.AcceptancePolicy != input.AcceptancePolicy || receipt.ReviewedCases != input.ReviewedCases ||
		receipt.OwnerSessionSHA256 != input.OwnerSessionSHA256 ||
		receipt.ReceiptID == "" || !validModelPolicyDigest(receipt.ReceiptSHA256) {
		t.Fatalf("adoption receipt = %+v; want exact durable owner receipt", receipt)
	}
	if _, err := manager.RecordModelOracleAdoption(ctx, ownerSession.SessionID(), input, action, proof); err == nil {
		t.Fatal("replayed exact adoption proof was accepted; want current duplicate decision rejected")
	}
	plan := ModelEvaluationRunPlan{
		ModelName: "qwen3.5:9b-q4_K_M", ModelDigest: strings.Repeat("c", 64),
		CorpusVersion: input.CorpusVersion, CorpusSHA256: input.CorpusSHA256, OracleSHA256: input.OracleSHA256,
		AcceptancePolicy: input.AcceptancePolicy,
	}
	if err := manager.VerifyModelOracleAdoption(ctx, ModelEvaluationRunAdmission{Plan: plan, Adoption: receipt}); err != nil {
		t.Fatalf("VerifyModelOracleAdoption(exact record) error = %v", err)
	}
	stale := receipt
	stale.ReceiptSHA256 = strings.Repeat("d", 64)
	if err := manager.VerifyModelOracleAdoption(ctx, ModelEvaluationRunAdmission{Plan: plan, Adoption: stale}); err == nil {
		t.Fatal("renderer-supplied stale receipt digest was admitted")
	}
	stale = receipt
	stale.CorpusVersion = "changed-corpus-version"
	if err := manager.VerifyModelOracleAdoption(ctx, ModelEvaluationRunAdmission{Plan: plan, Adoption: stale}); err == nil {
		t.Fatal("renderer-supplied changed corpus version was admitted")
	}
	if _, err := manager.db.ExecContext(ctx, "UPDATE model_oracle_adoption_events SET payload_json='{}' WHERE sequence=1"); err == nil {
		t.Fatal("UPDATE model oracle adoption event succeeded; want append-only denial")
	}
	if _, err := manager.db.ExecContext(ctx, "DELETE FROM model_oracle_adoption_events WHERE sequence=1"); err == nil {
		t.Fatal("DELETE model oracle adoption event succeeded; want append-only denial")
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	manager, err = Open(path, "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("Open(%q) after adoption reopen: %v", path, err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	reopened, found, err := manager.ReadModelOracleAdoption(ctx)
	if err != nil || !found || reopened != receipt {
		t.Fatalf("ReadModelOracleAdoption() after reopen = (%+v, %t, %v); want exact durable receipt", reopened, found, err)
	}
	revocationSession := completeModelPolicyTestOwnerSession(t, manager, authenticator, 2)
	revocationInput := modelOracleAdoptionTestInput("revoked")
	revocationInput.OwnerSessionSHA256 = ModelOracleAdoptionOwnerSessionSHA256(revocationSession.SessionID())
	revocationAction, _, _, err := ModelOracleAdoptionOwnerAction(revocationInput)
	if err != nil {
		t.Fatalf("ModelOracleAdoptionOwnerAction(revoke) error = %v", err)
	}
	revocationProof := modelPolicyTestProof(t, manager, revocationAction)
	revoked, err := manager.RecordModelOracleAdoption(ctx, revocationSession.SessionID(), revocationInput, revocationAction, revocationProof)
	if err != nil || revoked.State != "revoked" {
		t.Fatalf("RecordModelOracleAdoption(revoke) = (%+v, %v); want durable revoked state", revoked, err)
	}
	if err := manager.VerifyModelOracleAdoption(ctx, ModelEvaluationRunAdmission{Plan: plan, Adoption: revoked}); err == nil {
		t.Fatal("revoked oracle adoption still admitted a model evaluation")
	}
}

func TestModelOracleAdoptionRequiresCurrentSessionBoundIntoOwnerAction(t *testing.T) {
	ctx := context.Background()
	manager := openTestManager(t)
	defer func() { _ = manager.Close() }()
	authenticator := seedVirtualOwnerAuthenticator(t, manager)
	ownerSession := completeModelPolicyTestOwnerSession(t, manager, authenticator, 1)
	input := modelOracleAdoptionTestInput("adopted")
	input.OwnerSessionSHA256 = ModelOracleAdoptionOwnerSessionSHA256(ownerSession.SessionID())
	action, _, _, err := ModelOracleAdoptionOwnerAction(input)
	if err != nil {
		t.Fatalf("ModelOracleAdoptionOwnerAction() error = %v", err)
	}
	proof := modelPolicyTestProof(t, manager, action)

	otherSession := completeModelPolicyTestOwnerSession(t, manager, authenticator, 2)
	if _, err := manager.RecordModelOracleAdoption(ctx, otherSession.SessionID(), input, action, proof); err == nil {
		t.Fatal("owner action bound to another session was accepted")
	}
	if err := manager.RevokeOwnerSession(ctx, ownerSession.OwnerID(), ownerSession.SessionID()); err != nil {
		t.Fatalf("RevokeOwnerSession(exact owner session): %v", err)
	}
	if _, err := manager.RecordModelOracleAdoption(ctx, ownerSession.SessionID(), input, action, proof); err == nil {
		t.Fatal("adoption from a revoked owner session was accepted")
	}
	var count int
	if err := manager.db.QueryRowContext(ctx, "SELECT count(*) FROM model_oracle_adoption_events").Scan(&count); err != nil || count != 0 {
		t.Fatalf("adoption rows after mismatched/revoked sessions = %d, error = %v; want no durable record", count, err)
	}
}

func TestModelQualificationIsBoundToCurrentAdoptedOracleAndOwnerAction(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "owner-auth.db")
	manager, err := Open(path, "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	defer func() { _ = manager.Close() }()
	authenticator := seedVirtualOwnerAuthenticator(t, manager)
	ownerSession := completeModelPolicyTestOwnerSession(t, manager, authenticator, 1)
	adoptionInput := modelOracleAdoptionTestInput("adopted")
	adoptionInput.OwnerSessionSHA256 = ModelOracleAdoptionOwnerSessionSHA256(ownerSession.SessionID())
	adoptionAction, _, _, err := ModelOracleAdoptionOwnerAction(adoptionInput)
	if err != nil {
		t.Fatalf("ModelOracleAdoptionOwnerAction() error = %v", err)
	}
	if _, err := manager.RecordModelOracleAdoption(ctx, ownerSession.SessionID(), adoptionInput, adoptionAction, modelPolicyTestProof(t, manager, adoptionAction)); err != nil {
		t.Fatalf("RecordModelOracleAdoption() error = %v", err)
	}
	input := ModelQualificationInput{
		Decision: "qualified", ModelName: "qwen3.5:9b-q4_K_M", ModelDigest: strings.Repeat("c", 64),
		CorpusVersion: adoptionInput.CorpusVersion, CorpusSHA256: adoptionInput.CorpusSHA256,
		OracleSHA256: adoptionInput.OracleSHA256, AcceptancePolicy: adoptionInput.AcceptancePolicy,
		EvaluationJobID: "synthetic-job-1", EvaluationReportSHA256: strings.Repeat("e", 64),
		Summary: ModelQualificationSummary{
			Cases: 52, EvaluationSamples: 162, ExpectedFacts: 100, MatchedFacts: 100, RepetitionConsistency: "consistent",
			ColdStartSamples: 3, MaximumColdStartMilliseconds: 1000, WarmSuiteSamples: 156, WarmSuiteP95Milliseconds: 500,
			ResourceSamples: 5, GPUProbeAvailable: true, WindowsMemoryProbeAvailable: true,
			GPUName: "Synthetic GPU", GPUMemoryTotalMiB: 8192, GPUMemoryUsedSampledPeakMiB: 4096, SystemRAMTotalBytes: 32 << 30,
			OllamaWorkingSetSampledPeakBytes: 2 << 30, ModelRunnerWorkingSetSampledPeakBytes: 4 << 30,
			RuntimeMemoryProbeScope: "Ollama server/app and llama-server model runner processes; aggregate host process totals, not attributed to a model",
			ModelName:               "qwen3.5:9b-q4_K_M", ModelDigest: strings.Repeat("c", 64), ModelSizeBytes: 5_629_109_120,
			Runtime: "ollama-local", RuntimeVersion: "0.40.13", HostOS: "windows", HostArchitecture: "amd64", HostCPUs: 8,
			BuildGoVersion: "go1.test", BuildSourceRevision: strings.Repeat("b", 40), BuildBinarySHA256: strings.Repeat("d", 64),
			AssessmentPassed: true,
		},
		ConfirmExactEvidence: true,
	}
	action, _, _, err := ModelQualificationOwnerAction(input)
	if err != nil {
		t.Fatalf("ModelQualificationOwnerAction() error = %v", err)
	}
	qualified, err := manager.RecordModelQualification(ctx, input, action, modelPolicyTestProof(t, manager, action))
	if err != nil || qualified.State != "qualified" || !qualified.OwnerVerified || qualified.ModelName != input.ModelName ||
		qualified.ModelDigest != input.ModelDigest || qualified.EvaluationReportSHA256 != input.EvaluationReportSHA256 ||
		!qualified.Summary.AssessmentPassed {
		t.Fatalf("RecordModelQualification() = (%+v, %v); want exact owner-qualified record", qualified, err)
	}
	readback, found, err := manager.ReadModelQualification(ctx, input.ModelName, input.ModelDigest)
	if err != nil || !found || readback != qualified {
		t.Fatalf("ReadModelQualification() = (%+v, %t, %v); want exact record", readback, found, err)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	manager, err = Open(path, "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("Open(%q) after qualification: %v", path, err)
	}
	reopened, found, err := manager.ReadModelQualification(ctx, input.ModelName, input.ModelDigest)
	if err != nil || !found || reopened != qualified {
		t.Fatalf("ReadModelQualification() after reopen = (%+v, %t, %v); want exact durable record", reopened, found, err)
	}
	if _, found, err := manager.ReadModelQualification(ctx, input.ModelName, strings.Repeat("f", 64)); err != nil || found {
		t.Fatalf("ReadModelQualification(changed digest) = (%t, %v); want absent exact identity", found, err)
	}
	revocationInput := input
	revocationInput.Decision = "revoked"
	revocationAction, _, _, err := ModelQualificationOwnerAction(revocationInput)
	if err != nil {
		t.Fatalf("ModelQualificationOwnerAction(revoke) error = %v", err)
	}
	revoked, err := manager.RecordModelQualification(ctx, revocationInput, revocationAction, modelPolicyTestProof(t, manager, revocationAction))
	if err != nil || revoked.State != "revoked" {
		t.Fatalf("RecordModelQualification(revoke) = (%+v, %v); want exact durable revoked status", revoked, err)
	}
	current, found, err := manager.ReadModelQualification(ctx, input.ModelName, input.ModelDigest)
	if err != nil || !found || current.State != "revoked" {
		t.Fatalf("ReadModelQualification() after revoke = (%+v, %t, %v); want revoked fail-closed state", current, found, err)
	}
	var payload string
	if err := manager.db.QueryRowContext(ctx, "SELECT payload_json FROM model_qualification_events WHERE sequence=1").Scan(&payload); err != nil {
		t.Fatalf("read qualification event payload: %v", err)
	}
	for _, forbidden := range []string{`"source_text":`, `"quote":`, `"proposal":`, `"raw_output":`, "synthetic agreement body"} {
		if strings.Contains(payload, forbidden) {
			t.Errorf("durable qualification payload contains source/output field %q: %s", forbidden, payload)
		}
	}
	if _, err := manager.db.ExecContext(ctx, "UPDATE model_qualification_events SET payload_json='{}' WHERE sequence=1"); err == nil {
		t.Fatal("UPDATE model qualification event succeeded; want append-only denial")
	}
	if _, err := manager.db.ExecContext(ctx, "DELETE FROM model_qualification_events WHERE sequence=1"); err == nil {
		t.Fatal("DELETE model qualification event succeeded; want append-only denial")
	}
}

func TestModelQualificationCannotBeRecordedBeforeExactOracleAdoption(t *testing.T) {
	ctx := context.Background()
	manager := openTestManager(t)
	defer func() { _ = manager.Close() }()
	adoptionInput := modelOracleAdoptionTestInput("adopted")
	input := ModelQualificationInput{
		Decision: "qualified", ModelName: "qwen3.5:9b-q4_K_M", ModelDigest: strings.Repeat("c", 64),
		CorpusVersion: adoptionInput.CorpusVersion, CorpusSHA256: adoptionInput.CorpusSHA256,
		OracleSHA256: adoptionInput.OracleSHA256, AcceptancePolicy: adoptionInput.AcceptancePolicy,
		EvaluationJobID: "synthetic-job", EvaluationReportSHA256: strings.Repeat("e", 64), ConfirmExactEvidence: true,
		Summary: ModelQualificationSummary{
			Cases: 52, EvaluationSamples: 162, ExpectedFacts: 100, MatchedFacts: 100, RepetitionConsistency: "consistent",
			ColdStartSamples: 3, MaximumColdStartMilliseconds: 1000, WarmSuiteSamples: 156, WarmSuiteP95Milliseconds: 500,
			ResourceSamples: 5, GPUProbeAvailable: true, WindowsMemoryProbeAvailable: true,
			GPUName: "Synthetic GPU", GPUMemoryTotalMiB: 8192, GPUMemoryUsedSampledPeakMiB: 4096, SystemRAMTotalBytes: 32 << 30,
			OllamaWorkingSetSampledPeakBytes: 2 << 30, ModelRunnerWorkingSetSampledPeakBytes: 4 << 30,
			RuntimeMemoryProbeScope: "Ollama server/app and llama-server model runner processes; aggregate host process totals, not attributed to a model",
			ModelName:               "qwen3.5:9b-q4_K_M", ModelDigest: strings.Repeat("c", 64), ModelSizeBytes: 5_629_109_120,
			Runtime: "ollama-local", RuntimeVersion: "0.40.13", HostOS: "windows", HostArchitecture: "amd64", HostCPUs: 8,
			BuildGoVersion: "go1.test", BuildSourceRevision: strings.Repeat("b", 40), BuildBinarySHA256: strings.Repeat("d", 64),
			AssessmentPassed: true,
		},
	}
	action, _, _, err := ModelQualificationOwnerAction(input)
	if err != nil {
		t.Fatalf("ModelQualificationOwnerAction() error = %v", err)
	}
	if _, err := manager.RecordModelQualification(ctx, input, action, modelPolicyTestProof(t, manager, action)); err == nil {
		t.Fatal("model qualification was recorded without exact current oracle adoption")
	}
	var count int
	if err := manager.db.QueryRowContext(ctx, "SELECT count(*) FROM model_qualification_events").Scan(&count); err != nil || count != 0 {
		t.Fatalf("qualification rows after rejected pre-adoption write = %d, error = %v; want no durable record", count, err)
	}
}

func TestModelPolicyHistoryRejectsForgedAppend(t *testing.T) {
	ctx := context.Background()
	manager := openTestManager(t)
	authenticator := seedVirtualOwnerAuthenticator(t, manager)
	ownerSession := completeModelPolicyTestOwnerSession(t, manager, authenticator, 1)
	input := modelOracleAdoptionTestInput("adopted")
	input.OwnerSessionSHA256 = ModelOracleAdoptionOwnerSessionSHA256(ownerSession.SessionID())
	action, _, _, err := ModelOracleAdoptionOwnerAction(input)
	if err != nil {
		t.Fatalf("ModelOracleAdoptionOwnerAction() error = %v", err)
	}
	if _, err := manager.RecordModelOracleAdoption(ctx, ownerSession.SessionID(), input, action, modelPolicyTestProof(t, manager, action)); err != nil {
		t.Fatalf("RecordModelOracleAdoption() error = %v", err)
	}
	if _, err := manager.db.ExecContext(ctx, `INSERT INTO model_oracle_adoption_events(payload_json, previous_sha256, record_sha256) VALUES ('{}', '', ?)`, strings.Repeat("f", 64)); err != nil {
		t.Fatalf("insert synthetic corrupted event: %v", err)
	}
	if _, _, err := manager.ReadModelOracleAdoption(ctx); err == nil {
		t.Fatal("ReadModelOracleAdoption() accepted a forged appended row; want fail-closed chain verification")
	}
}

func TestModelPolicyEventsBindReceiptToTheExactOwnerAction(t *testing.T) {
	verifiedAt := time.Now().UTC()
	common := struct {
		ChallengeID      string
		CredentialSHA256 string
		VerifiedAt       time.Time
		ExpiresAt        time.Time
		RecordedAt       time.Time
	}{
		ChallengeID: "synthetic-challenge", CredentialSHA256: strings.Repeat("f", 64),
		VerifiedAt: verifiedAt, ExpiresAt: verifiedAt.Add(maxCeremonyLifetime), RecordedAt: verifiedAt.Add(time.Second),
	}
	adoption := modelOracleAdoptionTestInput("adopted")
	action, _, _, err := ModelOracleAdoptionOwnerAction(adoption)
	if err != nil {
		t.Fatalf("ModelOracleAdoptionOwnerAction() error = %v", err)
	}
	actionSHA, err := action.DigestSHA256()
	if err != nil {
		t.Fatalf("ModelOracleAdoptionOwnerAction().DigestSHA256() error = %v", err)
	}
	event := modelOracleAdoptionEvent{
		Input: adoption, ReceiptID: strings.Repeat("1", 32), OwnerActionSHA256: actionSHA,
		ChallengeID: common.ChallengeID, CredentialSHA256: common.CredentialSHA256,
		VerifiedAt: common.VerifiedAt, ExpiresAt: common.ExpiresAt, RecordedAt: common.RecordedAt,
	}
	if !validModelOracleAdoptionEvent(event) {
		t.Fatal("valid exact-owner adoption event rejected")
	}
	missingSessionBinding := event
	missingSessionBinding.Input.OwnerSessionSHA256 = ""
	if validModelOracleAdoptionEvent(missingSessionBinding) {
		t.Fatal("adoption event without a signed-in owner-session binding accepted")
	}
	changedAdoption := event
	changedAdoption.Input.OracleSHA256 = strings.Repeat("9", 64)
	if validModelOracleAdoptionEvent(changedAdoption) {
		t.Fatal("adoption event with payload not bound to its owner action accepted")
	}

	qualification := ModelQualificationInput{
		Decision: "qualified", ModelName: "qwen3.5:9b-q4_K_M", ModelDigest: strings.Repeat("c", 64),
		CorpusVersion: adoption.CorpusVersion, CorpusSHA256: adoption.CorpusSHA256,
		OracleSHA256: adoption.OracleSHA256, AcceptancePolicy: adoption.AcceptancePolicy,
		EvaluationJobID: "synthetic-job", EvaluationReportSHA256: strings.Repeat("e", 64), ConfirmExactEvidence: true,
		Summary: ModelQualificationSummary{
			Cases: 52, EvaluationSamples: 162, ExpectedFacts: 100, MatchedFacts: 100, RepetitionConsistency: "consistent",
			ColdStartSamples: 3, MaximumColdStartMilliseconds: 1000, WarmSuiteSamples: 156, WarmSuiteP95Milliseconds: 500,
			ResourceSamples: 5, GPUProbeAvailable: true, WindowsMemoryProbeAvailable: true,
			GPUName: "Synthetic GPU", GPUMemoryTotalMiB: 8192, GPUMemoryUsedSampledPeakMiB: 4096, SystemRAMTotalBytes: 32 << 30,
			OllamaWorkingSetSampledPeakBytes: 7 << 30, ModelRunnerWorkingSetSampledPeakBytes: 5 << 30,
			RuntimeMemoryProbeScope: "Ollama server/app and llama-server model runner processes; aggregate host process totals, not attributed to a model",
			ModelName:               "qwen3.5:9b-q4_K_M", ModelDigest: strings.Repeat("c", 64), ModelSizeBytes: 5_629_109_120,
			Runtime: "ollama-local", RuntimeVersion: "0.40.13", HostOS: "windows", HostArchitecture: "amd64", HostCPUs: 8,
			BuildGoVersion: "go1.test", BuildSourceRevision: strings.Repeat("b", 40), BuildBinarySHA256: strings.Repeat("d", 64),
			AssessmentPassed: true,
		},
	}
	qualificationAction, _, _, err := ModelQualificationOwnerAction(qualification)
	if err != nil {
		t.Fatalf("ModelQualificationOwnerAction() error = %v", err)
	}
	qualificationActionSHA, err := qualificationAction.DigestSHA256()
	if err != nil {
		t.Fatalf("ModelQualificationOwnerAction().DigestSHA256() error = %v", err)
	}
	qualificationEvent := modelQualificationEvent{
		Input: qualification, ReceiptID: strings.Repeat("2", 32), OwnerActionSHA256: qualificationActionSHA,
		ChallengeID: common.ChallengeID, CredentialSHA256: common.CredentialSHA256,
		VerifiedAt: common.VerifiedAt, ExpiresAt: common.ExpiresAt, RecordedAt: common.RecordedAt,
	}
	if !validModelQualificationEvent(qualificationEvent) {
		t.Fatal("valid exact-owner qualification event rejected")
	}
	changedQualification := qualificationEvent
	changedQualification.Input.ModelDigest = strings.Repeat("9", 64)
	if validModelQualificationEvent(changedQualification) {
		t.Fatal("qualification event with model digest not bound to its owner action accepted")
	}
}

func modelOracleAdoptionTestInput(decision string) ModelOracleAdoptionInput {
	return ModelOracleAdoptionInput{
		Decision: decision, CorpusVersion: "synthetic-contract-proposals-v3-candidate",
		CorpusSHA256: strings.Repeat("a", 64), OracleSHA256: strings.Repeat("b", 64),
		AcceptancePolicy: "bhg.local-model-acceptance.v1", ReviewedCases: 52, ConfirmExactReview: true,
		OwnerSessionSHA256: strings.Repeat("c", 64),
	}
}

func completeModelPolicyTestOwnerSession(t *testing.T, manager *Manager, authenticator virtualOwnerAuthenticator, counter uint32) OwnerSession {
	t.Helper()
	options, err := manager.BeginOwnerSession(context.Background())
	if err != nil {
		t.Fatalf("BeginOwnerSession(): %v", err)
	}
	assertion := authenticator.assertion(t, manager, options.Action, options.Options.Response.Challenge.String(), counter)
	session, err := manager.CompleteOwnerSession(context.Background(), options.CeremonyID, assertion)
	if err != nil {
		t.Fatalf("CompleteOwnerSession(real virtual-authenticator assertion): %v", err)
	}
	return session
}

func modelPolicyTestProof(t *testing.T, manager *Manager, action authority.OwnerAction) authority.VerifiedOwnerAction {
	t.Helper()
	challenge, err := manager.challengeStore.Issue(action, maxCeremonyLifetime)
	if err != nil {
		t.Fatalf("OwnerChallengeStore.Issue() error = %v", err)
	}
	proof, err := manager.challengeStore.VerifyAndConsume(context.Background(), challenge.ID, action, []byte("synthetic owner action assertion"), syntheticAssertionVerifier{})
	if err != nil {
		t.Fatalf("OwnerChallengeStore.VerifyAndConsume() error = %v", err)
	}
	return proof
}
