package ownerauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

const (
	modelPolicySchemaVersion         = 1
	modelPolicyActionPolicy          = "bhg.model-qualification.v1"
	modelOracleAdoptionPolicy        = "bhg.model-oracle-adoption.v2"
	modelOracleAdoptionPolicyVer     = 2
	modelOracleAdoptionSessionDomain = "BHG-MODEL-ORACLE-OWNER-SESSION-V1\x00"
	modelPolicyRequiredRepetitions   = 3
	modelPolicyRequiredColdSamples   = 3
)

var errModelPolicyUnavailable = errors.New("service-owned model policy state is unavailable")

// ModelOracleAdoptionInput binds an owner decision to the complete fixed
// synthetic corpus and oracle packet. It contains no source text or model output.
type ModelOracleAdoptionInput struct {
	Decision           string `json:"decision"`
	CorpusVersion      string `json:"corpus_version"`
	CorpusSHA256       string `json:"corpus_sha256"`
	OracleSHA256       string `json:"oracle_sha256"`
	AcceptancePolicy   string `json:"acceptance_policy"`
	ReviewedCases      int    `json:"reviewed_cases"`
	OwnerSessionSHA256 string `json:"owner_session_sha256"`
	ConfirmExactReview bool   `json:"confirm_exact_review"`
}

// ModelOracleAdoptionReceipt is safe metadata for a renderer to read. Its
// receipt digest is an integrity reference, not an owner credential.
type ModelOracleAdoptionReceipt struct {
	State              string    `json:"state"`
	CorpusVersion      string    `json:"corpus_version"`
	CorpusSHA256       string    `json:"corpus_sha256"`
	OracleSHA256       string    `json:"oracle_sha256"`
	ReviewedCases      int       `json:"reviewed_cases"`
	OwnerSessionSHA256 string    `json:"owner_session_sha256"`
	OwnerVerified      bool      `json:"owner_verified"`
	ReceiptID          string    `json:"receipt_id"`
	ReceiptSHA256      string    `json:"receipt_sha256"`
	AcceptancePolicy   string    `json:"acceptance_policy,omitempty"`
	RecordedAt         time.Time `json:"recorded_at,omitempty"`
}

type ModelEvaluationResourceSamples struct {
	GPU                  bool `json:"gpu"`
	SystemRAM            bool `json:"system_ram"`
	RuntimeProcessMemory bool `json:"runtime_process_memory"`
}

type ModelEvaluationRunPlan struct {
	ModelName            string                         `json:"model_name"`
	ModelDigest          string                         `json:"model_digest"`
	CorpusVersion        string                         `json:"corpus_version"`
	CorpusSHA256         string                         `json:"corpus_sha256"`
	OracleSHA256         string                         `json:"oracle_sha256"`
	AcceptancePolicy     string                         `json:"acceptance_policy"`
	FullSuiteRepetitions int                            `json:"full_suite_repetitions"`
	ColdWarmPairs        int                            `json:"cold_warm_pairs"`
	ResourceSamples      ModelEvaluationResourceSamples `json:"resource_samples"`
}

type ModelEvaluationRunAdmission struct {
	Plan     ModelEvaluationRunPlan     `json:"plan"`
	Adoption ModelOracleAdoptionReceipt `json:"adoption"`
}

// ModelQualificationSummary retains only bounded aggregate evaluation fields.
// It intentionally excludes source passages, quotes, proposals, and raw output.
type ModelQualificationSummary struct {
	Cases                                 int    `json:"cases"`
	EvaluationSamples                     int    `json:"evaluation_samples"`
	ExpectedFacts                         int    `json:"expected_facts"`
	MatchedFacts                          int    `json:"matched_facts"`
	UnexpectedCandidates                  int    `json:"unexpected_candidates"`
	InvalidSourceProofs                   int    `json:"invalid_source_proofs"`
	TrustedOutputs                        int    `json:"trusted_outputs"`
	RejectedCandidates                    int    `json:"rejected_candidates"`
	ValueMarkerMismatches                 int    `json:"value_marker_mismatches"`
	RuntimeErrors                         int    `json:"runtime_errors"`
	RepetitionConsistency                 string `json:"repetition_consistency"`
	ColdStartSamples                      int    `json:"cold_start_samples"`
	MaximumColdStartMilliseconds          int64  `json:"maximum_cold_start_milliseconds"`
	WarmSuiteSamples                      int    `json:"warm_suite_samples"`
	WarmSuiteP95Milliseconds              int64  `json:"warm_suite_p95_milliseconds"`
	ResourceSamples                       int    `json:"resource_samples"`
	GPUProbeAvailable                     bool   `json:"gpu_probe_available"`
	WindowsMemoryProbeAvailable           bool   `json:"windows_memory_probe_available"`
	GPUName                               string `json:"gpu_name,omitempty"`
	GPUMemoryTotalMiB                     int    `json:"gpu_memory_total_mib,omitempty"`
	GPUMemoryUsedSampledPeakMiB           int    `json:"gpu_memory_used_sampled_peak_mib,omitempty"`
	SystemRAMTotalBytes                   uint64 `json:"system_ram_total_bytes,omitempty"`
	OllamaWorkingSetSampledPeakBytes      uint64 `json:"ollama_working_set_sampled_peak_bytes,omitempty"`
	ModelRunnerWorkingSetSampledPeakBytes uint64 `json:"model_runner_working_set_sampled_peak_bytes,omitempty"`
	RuntimeMemoryProbeScope               string `json:"runtime_memory_probe_scope"`
	ModelSizeBytes                        int64  `json:"model_size_bytes"`
	ModelName                             string `json:"model_name"`
	ModelDigest                           string `json:"model_digest"`
	Runtime                               string `json:"runtime"`
	RuntimeVersion                        string `json:"runtime_version"`
	HostOS                                string `json:"host_os"`
	HostArchitecture                      string `json:"host_architecture"`
	HostCPUs                              int    `json:"host_cpus"`
	BuildGoVersion                        string `json:"build_go_version"`
	BuildSourceRevision                   string `json:"build_source_revision"`
	BuildBinarySHA256                     string `json:"build_binary_sha256"`
	AssessmentPassed                      bool   `json:"assessment_passed"`
}

// ModelQualificationInput is generated from one complete in-memory report.
// Only its bounded summary and report digest are persisted after a fresh owner
// action; the raw evaluation report remains session-only.
type ModelQualificationInput struct {
	Decision               string                    `json:"decision"`
	ModelName              string                    `json:"model_name"`
	ModelDigest            string                    `json:"model_digest"`
	CorpusVersion          string                    `json:"corpus_version"`
	CorpusSHA256           string                    `json:"corpus_sha256"`
	OracleSHA256           string                    `json:"oracle_sha256"`
	AcceptancePolicy       string                    `json:"acceptance_policy"`
	EvaluationJobID        string                    `json:"evaluation_job_id"`
	EvaluationReportSHA256 string                    `json:"evaluation_report_sha256"`
	Summary                ModelQualificationSummary `json:"summary"`
	ConfirmExactEvidence   bool                      `json:"confirm_exact_evidence"`
}

type ModelQualificationReceipt struct {
	State                  string                    `json:"state"`
	ModelName              string                    `json:"model_name"`
	ModelDigest            string                    `json:"model_digest"`
	CorpusVersion          string                    `json:"corpus_version"`
	CorpusSHA256           string                    `json:"corpus_sha256"`
	OracleSHA256           string                    `json:"oracle_sha256"`
	AcceptancePolicy       string                    `json:"acceptance_policy"`
	EvaluationJobID        string                    `json:"evaluation_job_id"`
	EvaluationReportSHA256 string                    `json:"evaluation_report_sha256"`
	Summary                ModelQualificationSummary `json:"summary"`
	OwnerVerified          bool                      `json:"owner_verified"`
	ReceiptID              string                    `json:"receipt_id"`
	ReceiptSHA256          string                    `json:"receipt_sha256"`
	RecordedAt             time.Time                 `json:"recorded_at"`
}

func createModelQualificationTables(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS model_policy_store_schema_version (
		singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
		version INTEGER NOT NULL CHECK (version = 1)
	)`); err != nil {
		return fmt.Errorf("create model policy schema version table: %w", err)
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO model_policy_store_schema_version(singleton, version) VALUES (1, ?)
		`, modelPolicySchemaVersion); err != nil {
		return fmt.Errorf("initialize model policy schema version: %w", err)
	}
	var version int
	if err := db.QueryRow(`SELECT version FROM model_policy_store_schema_version WHERE singleton = 1`).Scan(&version); err != nil || version != modelPolicySchemaVersion {
		return fmt.Errorf("unsupported model policy schema version: %w", errModelPolicyUnavailable)
	}
	for _, statement := range []string{
		`CREATE TABLE IF NOT EXISTS model_oracle_adoption_events (
			sequence INTEGER PRIMARY KEY AUTOINCREMENT,
			payload_json TEXT NOT NULL,
			previous_sha256 TEXT NOT NULL,
			record_sha256 TEXT NOT NULL UNIQUE
		)`,
		`CREATE TABLE IF NOT EXISTS model_qualification_events (
			sequence INTEGER PRIMARY KEY AUTOINCREMENT,
			payload_json TEXT NOT NULL,
			previous_sha256 TEXT NOT NULL,
			record_sha256 TEXT NOT NULL UNIQUE
		)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			return fmt.Errorf("create service-owned model policy table: %w", err)
		}
	}
	return nil
}

func ModelOracleAdoptionOwnerAction(input ModelOracleAdoptionInput) (authority.OwnerAction, []byte, []byte, error) {
	if !validModelOracleAdoptionInput(input) {
		return authority.OwnerAction{}, nil, nil, errModelPolicyUnavailable
	}
	payload, err := json.Marshal(struct {
		Decision           string `json:"decision"`
		ConfirmExactReview bool   `json:"confirm_exact_review"`
	}{input.Decision, input.ConfirmExactReview})
	if err != nil {
		return authority.OwnerAction{}, nil, nil, err
	}
	evidence, err := json.Marshal(struct {
		CorpusVersion      string `json:"corpus_version"`
		CorpusSHA256       string `json:"corpus_sha256"`
		OracleSHA256       string `json:"oracle_sha256"`
		AcceptancePolicy   string `json:"acceptance_policy"`
		ReviewedCases      int    `json:"reviewed_cases"`
		OwnerSessionSHA256 string `json:"owner_session_sha256"`
	}{input.CorpusVersion, input.CorpusSHA256, input.OracleSHA256, input.AcceptancePolicy, input.ReviewedCases, input.OwnerSessionSHA256})
	if err != nil {
		return authority.OwnerAction{}, nil, nil, err
	}
	payloadSHA := sha256.Sum256(payload)
	evidenceSHA := sha256.Sum256(evidence)
	payloadDigest := hex.EncodeToString(payloadSHA[:])
	evidenceDigest := hex.EncodeToString(evidenceSHA[:])
	action := authority.OwnerAction{
		ActionID:        "model-oracle-adoption:" + payloadDigest + ":" + evidenceDigest,
		Operation:       "model.oracle_adoption." + input.Decision,
		AccountIdentity: "bhg-local:model-evaluation-oracle",
		PayloadSHA256:   payloadDigest,
		EvidenceSHA256:  evidenceDigest,
		PolicyID:        modelOracleAdoptionPolicy,
		PolicyVersion:   modelOracleAdoptionPolicyVer,
	}
	return action, payload, evidence, nil
}

func ModelQualificationOwnerAction(input ModelQualificationInput) (authority.OwnerAction, []byte, []byte, error) {
	if !validModelQualificationInput(input) {
		return authority.OwnerAction{}, nil, nil, errModelPolicyUnavailable
	}
	payload, err := json.Marshal(struct {
		Decision             string `json:"decision"`
		ModelName            string `json:"model_name"`
		ModelDigest          string `json:"model_digest"`
		EvaluationJobID      string `json:"evaluation_job_id"`
		ReportSHA256         string `json:"evaluation_report_sha256"`
		ConfirmExactEvidence bool   `json:"confirm_exact_evidence"`
	}{input.Decision, input.ModelName, input.ModelDigest, input.EvaluationJobID, input.EvaluationReportSHA256, input.ConfirmExactEvidence})
	if err != nil {
		return authority.OwnerAction{}, nil, nil, err
	}
	evidence, err := json.Marshal(struct {
		CorpusVersion    string                    `json:"corpus_version"`
		CorpusSHA256     string                    `json:"corpus_sha256"`
		OracleSHA256     string                    `json:"oracle_sha256"`
		AcceptancePolicy string                    `json:"acceptance_policy"`
		Summary          ModelQualificationSummary `json:"summary"`
	}{input.CorpusVersion, input.CorpusSHA256, input.OracleSHA256, input.AcceptancePolicy, input.Summary})
	if err != nil {
		return authority.OwnerAction{}, nil, nil, err
	}
	payloadSHA := sha256.Sum256(payload)
	evidenceSHA := sha256.Sum256(evidence)
	payloadDigest := hex.EncodeToString(payloadSHA[:])
	evidenceDigest := hex.EncodeToString(evidenceSHA[:])
	action := authority.OwnerAction{
		ActionID:        "model-qualification:" + payloadDigest + ":" + evidenceDigest,
		Operation:       "model.qualification." + input.Decision,
		AccountIdentity: "bhg-local:model-qualification",
		PayloadSHA256:   payloadDigest,
		EvidenceSHA256:  evidenceDigest,
		PolicyID:        modelPolicyActionPolicy,
		PolicyVersion:   modelPolicySchemaVersion,
	}
	return action, payload, evidence, nil
}

func validModelOracleAdoptionInput(input ModelOracleAdoptionInput) bool {
	if input.Decision != "adopted" && input.Decision != "rejected" && input.Decision != "revoked" {
		return false
	}
	return input.ConfirmExactReview && validModelPolicyText(input.CorpusVersion, 80) &&
		validModelPolicyDigest(input.CorpusSHA256) && validModelPolicyDigest(input.OracleSHA256) &&
		validModelPolicyText(input.AcceptancePolicy, 80) && input.ReviewedCases >= 50 && input.ReviewedCases <= 1000 &&
		validModelPolicyDigest(input.OwnerSessionSHA256)
}

func validModelQualificationInput(input ModelQualificationInput) bool {
	if input.Decision != "qualified" && input.Decision != "revoked" {
		return false
	}
	summary := input.Summary
	return input.ConfirmExactEvidence && validModelPolicyText(input.ModelName, 128) && validModelPolicyDigest(input.ModelDigest) &&
		validModelPolicyText(input.CorpusVersion, 80) && validModelPolicyDigest(input.CorpusSHA256) &&
		validModelPolicyDigest(input.OracleSHA256) && validModelPolicyText(input.AcceptancePolicy, 80) &&
		validModelPolicyText(input.EvaluationJobID, 128) && validModelPolicyDigest(input.EvaluationReportSHA256) &&
		(input.Decision == "revoked" || summary.AssessmentPassed) && modelQualificationSummaryPassesPolicy(summary) &&
		summary.ModelName == input.ModelName && summary.ModelDigest == input.ModelDigest && summary.ModelSizeBytes > 0 &&
		validModelPolicyIdentity(summary.Runtime, 80) && validModelPolicyIdentity(summary.RuntimeVersion, 80) &&
		summary.HostOS == "windows" && validModelPolicyText(summary.HostArchitecture, 40) && summary.HostCPUs > 0 &&
		validModelPolicyIdentity(summary.BuildGoVersion, 80) && validModelPolicyIdentity(summary.BuildSourceRevision, 128) &&
		validModelPolicyDigest(summary.BuildBinarySHA256)
}

func validModelPolicyIdentity(value string, limit int) bool {
	return validModelPolicyText(value, limit) && value != "unavailable" && value != "unknown" && value != "not_available"
}

func modelQualificationSummaryPassesPolicy(summary ModelQualificationSummary) bool {
	return summary.Cases >= 50 && summary.EvaluationSamples == summary.Cases*modelPolicyRequiredRepetitions+2*modelPolicyRequiredColdSamples &&
		summary.ExpectedFacts > 0 && summary.MatchedFacts*100 >= summary.ExpectedFacts*95 &&
		summary.UnexpectedCandidates == 0 && summary.InvalidSourceProofs == 0 && summary.TrustedOutputs == 0 &&
		summary.RejectedCandidates == 0 && summary.ValueMarkerMismatches == 0 && summary.RuntimeErrors == 0 &&
		summary.RepetitionConsistency == "consistent" && summary.ColdStartSamples == modelPolicyRequiredColdSamples &&
		summary.MaximumColdStartMilliseconds >= 0 && summary.MaximumColdStartMilliseconds <= 90_000 &&
		summary.WarmSuiteSamples == summary.Cases*modelPolicyRequiredRepetitions &&
		summary.WarmSuiteP95Milliseconds >= 0 && summary.WarmSuiteP95Milliseconds <= 30_000 &&
		summary.ResourceSamples > 0 && summary.GPUProbeAvailable && summary.WindowsMemoryProbeAvailable &&
		validModelPolicyText(summary.GPUName, 128) && summary.GPUMemoryTotalMiB > 0 &&
		summary.GPUMemoryUsedSampledPeakMiB >= 0 && summary.GPUMemoryUsedSampledPeakMiB <= summary.GPUMemoryTotalMiB &&
		summary.SystemRAMTotalBytes > 0 && summary.OllamaWorkingSetSampledPeakBytes > 0 &&
		summary.ModelRunnerWorkingSetSampledPeakBytes > 0 &&
		summary.RuntimeMemoryProbeScope == "Ollama server/app and llama-server model runner processes; aggregate host process totals, not attributed to a model"
}

func validModelPolicyDigest(value string) bool {
	if strings.HasPrefix(value, "sha256:") {
		value = strings.TrimPrefix(value, "sha256:")
	}
	if len(value) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size && strings.ToLower(value) == value
}

func validModelPolicyText(value string, limit int) bool {
	return value != "" && len(value) <= limit && utf8.ValidString(value) && strings.TrimSpace(value) == value &&
		!strings.ContainsAny(value, "\r\n\x00")
}

func validModelPolicyProof(actionSHA256, challengeID, credentialSHA256 string, verifiedAt, expiresAt, recordedAt time.Time) bool {
	return validModelPolicyDigest(actionSHA256) && validModelPolicyText(challengeID, 256) &&
		validModelPolicyDigest(credentialSHA256) && !verifiedAt.IsZero() && expiresAt.After(verifiedAt) &&
		expiresAt.Sub(verifiedAt) <= maxCeremonyLifetime && !recordedAt.Before(verifiedAt) && !recordedAt.After(expiresAt)
}

func modelPolicyReceiptID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", fmt.Errorf("create model policy receipt identity: %w", err)
	}
	return hex.EncodeToString(id[:]), nil
}

type modelOracleAdoptionEvent struct {
	Input             ModelOracleAdoptionInput `json:"input"`
	ReceiptID         string                   `json:"receipt_id"`
	OwnerActionSHA256 string                   `json:"owner_action_sha256"`
	ChallengeID       string                   `json:"challenge_id"`
	CredentialSHA256  string                   `json:"credential_sha256"`
	VerifiedAt        time.Time                `json:"verified_at"`
	ExpiresAt         time.Time                `json:"expires_at"`
	RecordedAt        time.Time                `json:"recorded_at"`
}

type modelQualificationEvent struct {
	Input             ModelQualificationInput `json:"input"`
	ReceiptID         string                  `json:"receipt_id"`
	OwnerActionSHA256 string                  `json:"owner_action_sha256"`
	ChallengeID       string                  `json:"challenge_id"`
	CredentialSHA256  string                  `json:"credential_sha256"`
	VerifiedAt        time.Time               `json:"verified_at"`
	ExpiresAt         time.Time               `json:"expires_at"`
	RecordedAt        time.Time               `json:"recorded_at"`
}

type modelPolicyEventRow struct {
	sequence int64
	payload  []byte
	previous string
	digest   string
}

type modelPolicyQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (m *Manager) ReadModelOracleAdoption(ctx context.Context) (ModelOracleAdoptionReceipt, bool, error) {
	if m == nil || ctx == nil {
		return ModelOracleAdoptionReceipt{}, false, errModelPolicyUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return ModelOracleAdoptionReceipt{}, false, errModelPolicyUnavailable
	}
	rows, err := readModelPolicyEventRows(ctx, m.db, "model_oracle_adoption_events")
	if err != nil {
		return ModelOracleAdoptionReceipt{}, false, err
	}
	if len(rows) == 0 {
		return ModelOracleAdoptionReceipt{}, false, nil
	}
	var event modelOracleAdoptionEvent
	for _, row := range rows {
		if err := decodeModelPolicyEvent(row.payload, &event); err != nil || !validModelOracleAdoptionEvent(event) {
			return ModelOracleAdoptionReceipt{}, false, errModelPolicyUnavailable
		}
	}
	return modelOracleAdoptionReceiptFromEvent(event, rows[len(rows)-1].digest), true, nil
}

// VerifyModelOracleAdoption compares the renderer's receipt and plan with the
// latest complete owner-verified service record. A stale, rejected, revoked,
// or corrupt event chain is never admitted.
func (m *Manager) VerifyModelOracleAdoption(ctx context.Context, admission ModelEvaluationRunAdmission) error {
	if ctx == nil || !validModelPolicyDigest(admission.Plan.CorpusSHA256) ||
		!validModelPolicyDigest(admission.Plan.OracleSHA256) {
		return errModelPolicyUnavailable
	}
	receipt, found, err := m.ReadModelOracleAdoption(ctx)
	if err != nil || !found || receipt.State != "adopted" || !receipt.OwnerVerified ||
		receipt.CorpusVersion != admission.Plan.CorpusVersion || receipt.CorpusSHA256 != admission.Plan.CorpusSHA256 || receipt.OracleSHA256 != admission.Plan.OracleSHA256 ||
		receipt.ReceiptID != admission.Adoption.ReceiptID || receipt.ReceiptSHA256 != admission.Adoption.ReceiptSHA256 ||
		admission.Adoption.State != receipt.State || admission.Adoption.CorpusSHA256 != receipt.CorpusSHA256 ||
		admission.Adoption.CorpusVersion != receipt.CorpusVersion || admission.Adoption.OracleSHA256 != receipt.OracleSHA256 ||
		admission.Adoption.OwnerSessionSHA256 != receipt.OwnerSessionSHA256 ||
		admission.Adoption.ReviewedCases != receipt.ReviewedCases ||
		admission.Plan.AcceptancePolicy != receipt.AcceptancePolicy || admission.Adoption.AcceptancePolicy != receipt.AcceptancePolicy ||
		!admission.Adoption.OwnerVerified || admission.Plan.CorpusVersion == "" || admission.Plan.ModelName == "" ||
		!validModelPolicyDigest(admission.Plan.ModelDigest) {
		return errModelPolicyUnavailable
	}
	return nil
}

// RecordModelOracleAdoption appends one exact owner decision. The session
// bearer is checked while holding the manager lock and only its digest is
// retained with the owner-action proof.
func (m *Manager) RecordModelOracleAdoption(ctx context.Context, ownerSessionID string, input ModelOracleAdoptionInput, action authority.OwnerAction, proof authority.VerifiedOwnerAction) (ModelOracleAdoptionReceipt, error) {
	expected, _, _, err := ModelOracleAdoptionOwnerAction(input)
	if err != nil {
		return ModelOracleAdoptionReceipt{}, err
	}
	if ownerSessionID == "" || input.OwnerSessionSHA256 != ModelOracleAdoptionOwnerSessionSHA256(ownerSessionID) ||
		action != expected || !proof.Matches(expected) {
		return ModelOracleAdoptionReceipt{}, errModelPolicyUnavailable
	}
	if ctx == nil {
		return ModelOracleAdoptionReceipt{}, errModelPolicyUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return ModelOracleAdoptionReceipt{}, errModelPolicyUnavailable
	}
	if _, err := m.resolveOwnerSessionLocked(ownerSessionID, time.Now().UTC()); err != nil {
		return ModelOracleAdoptionReceipt{}, ErrOwnerSessionRejected
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return ModelOracleAdoptionReceipt{}, fmt.Errorf("begin model oracle adoption transaction: %w", err)
	}
	defer tx.Rollback()
	rows, err := readModelPolicyEventRows(ctx, tx, "model_oracle_adoption_events")
	if err != nil {
		return ModelOracleAdoptionReceipt{}, err
	}
	var latest modelOracleAdoptionEvent
	for _, row := range rows {
		if err := decodeModelPolicyEvent(row.payload, &latest); err != nil || !validModelOracleAdoptionEvent(latest) {
			return ModelOracleAdoptionReceipt{}, errModelPolicyUnavailable
		}
	}
	if len(rows) > 0 {
		if input.Decision == "revoked" && (latest.Input.Decision != "adopted" ||
			latest.Input.CorpusVersion != input.CorpusVersion || latest.Input.CorpusSHA256 != input.CorpusSHA256 ||
			latest.Input.OracleSHA256 != input.OracleSHA256 || latest.Input.AcceptancePolicy != input.AcceptancePolicy ||
			latest.Input.ReviewedCases != input.ReviewedCases) {
			return ModelOracleAdoptionReceipt{}, errModelPolicyUnavailable
		}
		if input.Decision == "adopted" && latest.Input.Decision == "adopted" &&
			latest.Input.CorpusVersion == input.CorpusVersion && latest.Input.CorpusSHA256 == input.CorpusSHA256 &&
			latest.Input.OracleSHA256 == input.OracleSHA256 && latest.Input.AcceptancePolicy == input.AcceptancePolicy &&
			latest.Input.ReviewedCases == input.ReviewedCases {
			return ModelOracleAdoptionReceipt{}, errors.New("the exact model oracle is already adopted")
		}
	}
	recordedAt := time.Now().UTC()
	if !recordedAt.Before(proof.ExpiresAt()) {
		return ModelOracleAdoptionReceipt{}, errModelPolicyUnavailable
	}
	if _, err := m.resolveOwnerSessionLocked(ownerSessionID, recordedAt); err != nil {
		return ModelOracleAdoptionReceipt{}, ErrOwnerSessionRejected
	}
	receiptID, err := modelPolicyReceiptID()
	if err != nil {
		return ModelOracleAdoptionReceipt{}, err
	}
	verified := proof.Evidence()
	event := modelOracleAdoptionEvent{
		Input: input, ReceiptID: receiptID, OwnerActionSHA256: verified.ActionSHA256,
		ChallengeID: verified.ChallengeID, CredentialSHA256: verified.CredentialSHA256,
		VerifiedAt: verified.VerifiedAt.UTC(), ExpiresAt: verified.ExpiresAt.UTC(), RecordedAt: recordedAt,
	}
	if !validModelOracleAdoptionEvent(event) {
		return ModelOracleAdoptionReceipt{}, errModelPolicyUnavailable
	}
	digest, err := appendModelPolicyEvent(ctx, tx, "model_oracle_adoption_events", rows, event)
	if err != nil {
		return ModelOracleAdoptionReceipt{}, err
	}
	if err := tx.Commit(); err != nil {
		return ModelOracleAdoptionReceipt{}, fmt.Errorf("commit model oracle adoption: %w", err)
	}
	return modelOracleAdoptionReceiptFromEvent(event, digest), nil
}

// ModelOracleAdoptionOwnerSessionSHA256 binds an adoption action to its
// current in-memory owner session without persisting the session bearer.
func ModelOracleAdoptionOwnerSessionSHA256(ownerSessionID string) string {
	digest := sha256.Sum256([]byte(modelOracleAdoptionSessionDomain + ownerSessionID))
	return hex.EncodeToString(digest[:])
}

func (m *Manager) ReadModelQualification(ctx context.Context, modelName, modelDigest string) (ModelQualificationReceipt, bool, error) {
	if m == nil || ctx == nil || !validModelPolicyText(modelName, 128) || !validModelPolicyDigest(modelDigest) {
		return ModelQualificationReceipt{}, false, errModelPolicyUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return ModelQualificationReceipt{}, false, errModelPolicyUnavailable
	}
	rows, err := readModelPolicyEventRows(ctx, m.db, "model_qualification_events")
	if err != nil {
		return ModelQualificationReceipt{}, false, err
	}
	var selected *modelQualificationEvent
	var selectedDigest string
	for _, row := range rows {
		var event modelQualificationEvent
		if err := decodeModelPolicyEvent(row.payload, &event); err != nil || !validModelQualificationEvent(event) {
			return ModelQualificationReceipt{}, false, errModelPolicyUnavailable
		}
		if event.Input.ModelName == modelName && event.Input.ModelDigest == modelDigest {
			copyEvent := event
			selected = &copyEvent
			selectedDigest = row.digest
		}
	}
	if selected == nil {
		return ModelQualificationReceipt{}, false, nil
	}
	return modelQualificationReceiptFromEvent(*selected, selectedDigest), true, nil
}

// RecordModelQualification appends an exact-model qualification or revocation
// after a fresh owner action. The caller must have assessed a completed report
// against the frozen policy; only aggregate metrics and its digest are stored.
func (m *Manager) RecordModelQualification(ctx context.Context, input ModelQualificationInput, action authority.OwnerAction, proof authority.VerifiedOwnerAction) (ModelQualificationReceipt, error) {
	expected, _, _, err := ModelQualificationOwnerAction(input)
	if err != nil || action != expected || !proof.Matches(expected) || !time.Now().Before(proof.ExpiresAt()) {
		return ModelQualificationReceipt{}, errModelPolicyUnavailable
	}
	if ctx == nil {
		return ModelQualificationReceipt{}, errModelPolicyUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return ModelQualificationReceipt{}, errModelPolicyUnavailable
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return ModelQualificationReceipt{}, fmt.Errorf("begin model qualification transaction: %w", err)
	}
	defer tx.Rollback()
	oracleRows, err := readModelPolicyEventRows(ctx, tx, "model_oracle_adoption_events")
	if err != nil || len(oracleRows) == 0 {
		return ModelQualificationReceipt{}, errModelPolicyUnavailable
	}
	var adopted modelOracleAdoptionEvent
	for _, row := range oracleRows {
		if err := decodeModelPolicyEvent(row.payload, &adopted); err != nil || !validModelOracleAdoptionEvent(adopted) {
			return ModelQualificationReceipt{}, errModelPolicyUnavailable
		}
	}
	if adopted.Input.Decision != "adopted" || adopted.Input.CorpusVersion != input.CorpusVersion ||
		adopted.Input.CorpusSHA256 != input.CorpusSHA256 || adopted.Input.OracleSHA256 != input.OracleSHA256 ||
		adopted.Input.AcceptancePolicy != input.AcceptancePolicy || adopted.Input.ReviewedCases != input.Summary.Cases {
		return ModelQualificationReceipt{}, errModelPolicyUnavailable
	}
	qualificationRows, err := readModelPolicyEventRows(ctx, tx, "model_qualification_events")
	if err != nil {
		return ModelQualificationReceipt{}, err
	}
	var latest *modelQualificationEvent
	for _, row := range qualificationRows {
		var existing modelQualificationEvent
		if err := decodeModelPolicyEvent(row.payload, &existing); err != nil || !validModelQualificationEvent(existing) {
			return ModelQualificationReceipt{}, errModelPolicyUnavailable
		}
		if existing.Input.ModelName == input.ModelName && existing.Input.ModelDigest == input.ModelDigest {
			copyEvent := existing
			latest = &copyEvent
		}
	}
	if input.Decision == "revoked" && (latest == nil || latest.Input.Decision != "qualified" ||
		latest.Input.CorpusVersion != input.CorpusVersion || latest.Input.CorpusSHA256 != input.CorpusSHA256 ||
		latest.Input.OracleSHA256 != input.OracleSHA256 || latest.Input.AcceptancePolicy != input.AcceptancePolicy ||
		latest.Input.EvaluationJobID != input.EvaluationJobID || latest.Input.EvaluationReportSHA256 != input.EvaluationReportSHA256 ||
		latest.Input.Summary != input.Summary) {
		return ModelQualificationReceipt{}, errModelPolicyUnavailable
	}
	if input.Decision == "qualified" && latest != nil && latest.Input.Decision == "qualified" &&
		latest.Input.CorpusVersion == input.CorpusVersion && latest.Input.CorpusSHA256 == input.CorpusSHA256 &&
		latest.Input.OracleSHA256 == input.OracleSHA256 &&
		latest.Input.AcceptancePolicy == input.AcceptancePolicy {
		return ModelQualificationReceipt{}, errors.New("the exact model qualification is already recorded")
	}
	receiptID, err := modelPolicyReceiptID()
	if err != nil {
		return ModelQualificationReceipt{}, err
	}
	verified := proof.Evidence()
	event := modelQualificationEvent{
		Input: input, ReceiptID: receiptID, OwnerActionSHA256: verified.ActionSHA256,
		ChallengeID: verified.ChallengeID, CredentialSHA256: verified.CredentialSHA256,
		VerifiedAt: verified.VerifiedAt.UTC(), ExpiresAt: verified.ExpiresAt.UTC(), RecordedAt: time.Now().UTC(),
	}
	if !validModelQualificationEvent(event) {
		return ModelQualificationReceipt{}, errModelPolicyUnavailable
	}
	digest, err := appendModelPolicyEvent(ctx, tx, "model_qualification_events", qualificationRows, event)
	if err != nil {
		return ModelQualificationReceipt{}, err
	}
	if err := tx.Commit(); err != nil {
		return ModelQualificationReceipt{}, fmt.Errorf("commit model qualification: %w", err)
	}
	return modelQualificationReceiptFromEvent(event, digest), nil
}

func modelOracleAdoptionReceiptFromEvent(event modelOracleAdoptionEvent, digest string) ModelOracleAdoptionReceipt {
	return ModelOracleAdoptionReceipt{
		State: event.Input.Decision, CorpusVersion: event.Input.CorpusVersion, CorpusSHA256: event.Input.CorpusSHA256,
		OracleSHA256: event.Input.OracleSHA256, ReviewedCases: event.Input.ReviewedCases,
		OwnerSessionSHA256: event.Input.OwnerSessionSHA256,
		OwnerVerified:      event.OwnerActionSHA256 != "" && event.ChallengeID != "" && validModelPolicyDigest(event.CredentialSHA256),
		ReceiptID:          event.ReceiptID, ReceiptSHA256: digest, AcceptancePolicy: event.Input.AcceptancePolicy,
		RecordedAt: event.RecordedAt.UTC(),
	}
}

func modelQualificationReceiptFromEvent(event modelQualificationEvent, digest string) ModelQualificationReceipt {
	return ModelQualificationReceipt{
		State: event.Input.Decision, ModelName: event.Input.ModelName, ModelDigest: event.Input.ModelDigest,
		CorpusVersion: event.Input.CorpusVersion, CorpusSHA256: event.Input.CorpusSHA256,
		OracleSHA256: event.Input.OracleSHA256, AcceptancePolicy: event.Input.AcceptancePolicy,
		EvaluationJobID: event.Input.EvaluationJobID, EvaluationReportSHA256: event.Input.EvaluationReportSHA256,
		Summary: event.Input.Summary, OwnerVerified: event.OwnerActionSHA256 != "" && event.ChallengeID != "" &&
			validModelPolicyDigest(event.CredentialSHA256), ReceiptID: event.ReceiptID,
		ReceiptSHA256: digest, RecordedAt: event.RecordedAt.UTC(),
	}
}

func validModelOracleAdoptionEvent(event modelOracleAdoptionEvent) bool {
	if !validModelOracleAdoptionInput(event.Input) || !validModelPolicyReceiptID(event.ReceiptID) ||
		!validModelPolicyProof(event.OwnerActionSHA256, event.ChallengeID, event.CredentialSHA256, event.VerifiedAt, event.ExpiresAt, event.RecordedAt) {
		return false
	}
	action, _, _, err := ModelOracleAdoptionOwnerAction(event.Input)
	if err != nil {
		return false
	}
	digest, err := action.DigestSHA256()
	return err == nil && digest == event.OwnerActionSHA256
}

func validModelQualificationEvent(event modelQualificationEvent) bool {
	if !validModelQualificationInput(event.Input) || !validModelPolicyReceiptID(event.ReceiptID) ||
		!validModelPolicyProof(event.OwnerActionSHA256, event.ChallengeID, event.CredentialSHA256, event.VerifiedAt, event.ExpiresAt, event.RecordedAt) {
		return false
	}
	action, _, _, err := ModelQualificationOwnerAction(event.Input)
	if err != nil {
		return false
	}
	digest, err := action.DigestSHA256()
	return err == nil && digest == event.OwnerActionSHA256
}

func validModelPolicyReceiptID(value string) bool {
	if len(value) != 32 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 16 && hex.EncodeToString(decoded) == value
}

func appendModelPolicyEvent(ctx context.Context, tx *sql.Tx, table string, existing []modelPolicyEventRow, event any) (string, error) {
	if table != "model_oracle_adoption_events" && table != "model_qualification_events" {
		return "", errModelPolicyUnavailable
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return "", fmt.Errorf("encode model policy event: %w", err)
	}
	previous := ""
	if len(existing) > 0 {
		previous = existing[len(existing)-1].digest
	}
	digest := modelPolicyEventDigest(table, previous, payload)
	if _, err := tx.ExecContext(ctx, `INSERT INTO `+table+`(payload_json, previous_sha256, record_sha256) VALUES (?, ?, ?)`, string(payload), previous, digest); err != nil {
		return "", fmt.Errorf("append model policy event: %w", err)
	}
	return digest, nil
}

func readModelPolicyEventRows(ctx context.Context, queryer modelPolicyQueryer, table string) ([]modelPolicyEventRow, error) {
	if table != "model_oracle_adoption_events" && table != "model_qualification_events" {
		return nil, errModelPolicyUnavailable
	}
	rows, err := queryer.QueryContext(ctx, `SELECT sequence, payload_json, previous_sha256, record_sha256 FROM `+table+` ORDER BY sequence`)
	if err != nil {
		return nil, fmt.Errorf("read model policy history: %w", err)
	}
	defer rows.Close()
	result := make([]modelPolicyEventRow, 0)
	previous := ""
	for rows.Next() {
		var row modelPolicyEventRow
		var payload string
		if err := rows.Scan(&row.sequence, &payload, &row.previous, &row.digest); err != nil {
			return nil, fmt.Errorf("scan model policy history: %w", err)
		}
		row.payload = []byte(payload)
		if row.sequence != int64(len(result)+1) || row.previous != previous ||
			!validModelPolicyDigest(row.digest) || row.digest != modelPolicyEventDigest(table, row.previous, row.payload) {
			return nil, errModelPolicyUnavailable
		}
		previous = row.digest
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read model policy history rows: %w", err)
	}
	return result, nil
}

func decodeModelPolicyEvent(payload []byte, destination any) error {
	decoder := json.NewDecoder(strings.NewReader(string(payload)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return errModelPolicyUnavailable
	}
	var extra any
	if err := decoder.Decode(&extra); err == nil {
		return errModelPolicyUnavailable
	}
	canonical, err := json.Marshal(destination)
	if err != nil || string(canonical) != string(payload) {
		return errModelPolicyUnavailable
	}
	return nil
}

func modelPolicyEventDigest(table, previous string, payload []byte) string {
	material := []byte("BHG-MODEL-POLICY-CHAIN-V1\n" + table + "\n" + previous + "\n")
	material = append(material, payload...)
	digest := sha256.Sum256(material)
	return hex.EncodeToString(digest[:])
}
