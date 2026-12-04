package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/modelqual"
)

type modelOracleAdoptionRecordWriter interface {
	RecordModelOracleAdoption(context.Context, string, ownerauth.ModelOracleAdoptionInput, authority.OwnerAction, authority.VerifiedOwnerAction) (ownerauth.ModelOracleAdoptionReceipt, error)
}

type modelQualificationRecordWriter interface {
	ReadModelQualification(context.Context, string, string) (ownerauth.ModelQualificationReceipt, bool, error)
	RecordModelQualification(context.Context, ownerauth.ModelQualificationInput, authority.OwnerAction, authority.VerifiedOwnerAction) (ownerauth.ModelQualificationReceipt, error)
}

type modelOracleAdoptionDecisionRequest struct {
	Decision           string `json:"decision"`
	ReviewedCases      int    `json:"reviewed_cases"`
	ConfirmExactReview bool   `json:"confirm_exact_review"`
}

type modelOracleAdoptionCompleteRequest struct {
	CeremonyID         string          `json:"ceremony_id"`
	Assertion          json.RawMessage `json:"assertion"`
	Decision           string          `json:"decision"`
	ReviewedCases      int             `json:"reviewed_cases"`
	ConfirmExactReview bool            `json:"confirm_exact_review"`
}

type modelOracleAdoptionCancelRequest struct {
	CeremonyID         string `json:"ceremony_id"`
	Decision           string `json:"decision"`
	ReviewedCases      int    `json:"reviewed_cases"`
	ConfirmExactReview bool   `json:"confirm_exact_review"`
}

type modelQualificationOptionsRequest struct {
	ConfirmExactEvidence bool `json:"confirm_exact_evidence"`
}

type modelQualificationCompleteRequest struct {
	CeremonyID           string          `json:"ceremony_id"`
	Assertion            json.RawMessage `json:"assertion"`
	ConfirmExactEvidence bool            `json:"confirm_exact_evidence"`
}

type modelQualificationCancelRequest struct {
	CeremonyID           string `json:"ceremony_id"`
	ConfirmExactEvidence bool   `json:"confirm_exact_evidence"`
}

type modelQualificationReadinessResponse struct {
	QualificationStatus        string                               `json:"qualification_status"`
	ServiceQualificationStatus string                               `json:"service_qualification_status"`
	EligibleForOwnerReview     bool                                 `json:"eligible_for_owner_review"`
	JobID                      string                               `json:"job_id"`
	EvaluationReportSHA256     string                               `json:"evaluation_report_sha256,omitempty"`
	ModelName                  string                               `json:"model_name"`
	ModelDigest                string                               `json:"model_digest"`
	CorpusVersion              string                               `json:"corpus_version"`
	CorpusSHA256               string                               `json:"corpus_sha256"`
	OracleSHA256               string                               `json:"oracle_sha256"`
	AcceptancePolicy           string                               `json:"acceptance_policy"`
	AssessmentPassed           bool                                 `json:"assessment_passed"`
	Blockers                   []string                             `json:"blockers"`
	Receipt                    *ownerauth.ModelQualificationReceipt `json:"receipt,omitempty"`
	ReceiptMatchesCurrentJob   bool                                 `json:"receipt_matches_current_job"`
}

// readModelQualificationReadiness evaluates only the exact in-memory job and
// frozen policy. It never begins an owner ceremony; the options route repeats
// every check before creating a fresh challenge.
func (h *Handler) readModelQualificationReadiness(w http.ResponseWriter, r *http.Request) {
	if h.evaluations == nil {
		writeError(w, http.StatusServiceUnavailable, "the local model evaluation runner is unavailable")
		return
	}
	job, err := h.evaluations.Get(r.PathValue("jobID"))
	if err != nil {
		if errors.Is(err, modelqual.ErrEvaluationNotFound) {
			writeError(w, http.StatusNotFound, "the exact model evaluation is unavailable in this core session")
		} else {
			writeError(w, http.StatusInternalServerError, "model evaluation status could not be read")
		}
		return
	}
	policy, err := modelqual.CurrentEvaluationPolicy()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the fixed synthetic evaluation policy could not be loaded")
		return
	}
	assessment := modelqual.AssessQualification(job, policy)
	blockers := append([]string{}, assessment.Blockers...)
	adoptionOK := h.requireCurrentAdoptedOracle(r.Context(), policy, job) == nil
	if !adoptionOK {
		blockers = append(blockers, "current_corpus_oracle_adoption_unavailable")
	}
	response := modelQualificationReadinessResponse{
		QualificationStatus: "NOT_QUALIFIED", ServiceQualificationStatus: "NOT_QUALIFIED", JobID: job.ID,
		ModelName: job.Model.Name, ModelDigest: job.Model.Digest,
		CorpusVersion: policy.Dataset.Version, CorpusSHA256: policy.Dataset.SHA256,
		OracleSHA256: policy.OracleSHA256, AcceptancePolicy: policy.AcceptancePolicy,
		AssessmentPassed: assessment.Passed, Blockers: blockers,
	}
	if job.Evaluation != nil {
		reportBytes, marshalErr := json.Marshal(job.Evaluation)
		if marshalErr != nil {
			writeError(w, http.StatusInternalServerError, "the completed model evaluation digest could not be computed")
			return
		}
		reportDigest := sha256.Sum256(reportBytes)
		response.EvaluationReportSHA256 = hex.EncodeToString(reportDigest[:])
	}
	reader, ok := h.ownerVerification.(modelQualificationRecordWriter)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "service-owned exact-model qualification storage is unavailable")
		return
	}
	receipt, found, err := reader.ReadModelQualification(r.Context(), job.Model.Name, job.Model.Digest)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "service-owned exact-model qualification state could not be read")
		return
	}
	currentReceiptValid := false
	if found {
		response.Receipt = &receipt
		currentReceiptValid = adoptionOK && modelQualificationReceiptCurrent(receipt, job, policy)
		if receipt.State == "qualified" && !currentReceiptValid {
			response.Blockers = append(response.Blockers, "service_qualification_receipt_does_not_match_current_policy")
		}
		response.ReceiptMatchesCurrentJob = currentReceiptValid &&
			receipt.EvaluationJobID == job.ID && receipt.EvaluationReportSHA256 != "" &&
			receipt.EvaluationReportSHA256 == response.EvaluationReportSHA256
	}
	if currentReceiptValid {
		response.ServiceQualificationStatus = "qualified"
		if assessment.Passed && response.ReceiptMatchesCurrentJob {
			response.QualificationStatus = "qualified"
		}
		response.Blockers = append(response.Blockers, "model_already_qualified_for_current_policy")
	} else if found && receipt.State == "qualified" {
		// An unreadable or mismatched newer record must never expose the older
		// candidate as eligible for another owner challenge.
		writeJSON(w, http.StatusOK, response)
		return
	}
	response.EligibleForOwnerReview = assessment.Passed && adoptionOK && !currentReceiptValid &&
		!(found && receipt.State == "qualified")
	writeJSON(w, http.StatusOK, response)
}

func modelQualificationReceiptCurrent(receipt ownerauth.ModelQualificationReceipt, job modelqual.EvaluationJob, policy modelqual.EvaluationPolicy) bool {
	return receipt.State == "qualified" && receipt.OwnerVerified &&
		receipt.ModelName == policy.PinnedCandidate.Name && receipt.ModelDigest == policy.PinnedCandidate.ManifestSHA256 &&
		receipt.CorpusVersion == policy.Dataset.Version && receipt.CorpusSHA256 == policy.Dataset.SHA256 &&
		receipt.OracleSHA256 == policy.OracleSHA256 && receipt.AcceptancePolicy == policy.AcceptancePolicy &&
		receipt.Summary.AssessmentPassed && receipt.Summary.ModelName == receipt.ModelName &&
		receipt.Summary.ModelDigest == receipt.ModelDigest && validModelOracleReceiptID(receipt.ReceiptID) &&
		validPreflightDigest(receipt.ReceiptSHA256) && validPreflightDigest(receipt.EvaluationReportSHA256) &&
		job.Model.Name == policy.PinnedCandidate.Name && job.Model.Digest == policy.PinnedCandidate.ManifestSHA256
}

func (h *Handler) beginModelOracleAdoption(w http.ResponseWriter, r *http.Request) {
	var request modelOracleAdoptionDecisionRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	_, policy, action, payload, evidenceBytes, _, ok := h.modelOracleAdoptionAction(w, r, request)
	if !ok {
		return
	}
	store, ok := h.ownerVerification.(modelOracleAdoptionVerifier)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "service-owned model-oracle adoption storage is unavailable")
		return
	}
	current, found, err := store.ReadModelOracleAdoption(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "service-owned model-oracle adoption state could not be read")
		return
	}
	if request.Decision == "revoked" && (!found || current.State != "adopted" ||
		current.CorpusSHA256 != policy.Dataset.SHA256 || current.OracleSHA256 != policy.OracleSHA256) {
		writeError(w, http.StatusConflict, "there is no current adopted oracle for this exact corpus to revoke")
		return
	}
	if request.Decision == "adopted" && found && current.State == "adopted" &&
		current.CorpusSHA256 == policy.Dataset.SHA256 && current.OracleSHA256 == policy.OracleSHA256 {
		writeError(w, http.StatusConflict, "this exact oracle packet is already adopted")
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "service-owned owner-verification ceremony is unavailable")
		return
	}
	options, err := ceremony.BeginOwnerAction(r.Context(), action)
	if err != nil || options.Action != action {
		writeError(w, http.StatusConflict, "a fresh owner-verification challenge for this exact model-oracle decision could not be prepared")
		return
	}
	options.Payload = append(json.RawMessage(nil), payload...)
	options.Evidence = append(json.RawMessage(nil), evidenceBytes...)
	writeJSON(w, http.StatusCreated, options)
}

func (h *Handler) completeModelOracleAdoption(w http.ResponseWriter, r *http.Request) {
	var request modelOracleAdoptionCompleteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.CeremonyID == "" || !validJSONCredential(request.Assertion) {
		writeError(w, http.StatusBadRequest, "a current service-issued challenge and WebAuthn assertion are required")
		return
	}
	decision := modelOracleAdoptionDecisionRequest{Decision: request.Decision, ReviewedCases: request.ReviewedCases, ConfirmExactReview: request.ConfirmExactReview}
	input, _, action, _, _, ownerSessionID, ok := h.modelOracleAdoptionAction(w, r, decision)
	if !ok {
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "service-owned owner-verification ceremony is unavailable")
		return
	}
	writer, ok := h.ownerVerification.(modelOracleAdoptionRecordWriter)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "service-owned model-oracle adoption writer is unavailable")
		return
	}
	var receipt ownerauth.ModelOracleAdoptionReceipt
	_, err := ceremony.CompleteOwnerActionWithCommit(r.Context(), request.CeremonyID, action, request.Assertion, func(proof authority.VerifiedOwnerAction) error {
		var writeErr error
		receipt, writeErr = writer.RecordModelOracleAdoption(r.Context(), ownerSessionID, input, action, proof)
		return writeErr
	})
	if err != nil {
		writeError(w, http.StatusConflict, "the exact model-oracle owner decision could not be durably recorded")
		return
	}
	writeJSON(w, http.StatusCreated, receipt)
}

func (h *Handler) cancelModelOracleAdoption(w http.ResponseWriter, r *http.Request) {
	var request modelOracleAdoptionCancelRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.CeremonyID == "" {
		writeError(w, http.StatusBadRequest, "a service-issued model-oracle challenge is required")
		return
	}
	decision := modelOracleAdoptionDecisionRequest{Decision: request.Decision, ReviewedCases: request.ReviewedCases, ConfirmExactReview: request.ConfirmExactReview}
	_, _, action, _, _, _, ok := h.modelOracleAdoptionAction(w, r, decision)
	if !ok {
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "service-owned owner-verification ceremony is unavailable")
		return
	}
	if err := ceremony.CancelOwnerAction(r.Context(), request.CeremonyID, action); err != nil {
		writeError(w, http.StatusConflict, "the exact model-oracle owner challenge could not be canceled")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) modelOracleAdoptionAction(w http.ResponseWriter, r *http.Request, request modelOracleAdoptionDecisionRequest) (ownerauth.ModelOracleAdoptionInput, modelqual.EvaluationPolicy, authority.OwnerAction, []byte, []byte, string, bool) {
	ownerSessionID, sessionErr := h.currentOwnerSessionID(r.Context(), r)
	if sessionErr != nil {
		writeError(w, http.StatusUnauthorized, "a current signed-in owner session is required for the corpus/oracle decision")
		return ownerauth.ModelOracleAdoptionInput{}, modelqual.EvaluationPolicy{}, authority.OwnerAction{}, nil, nil, "", false
	}
	policy, err := modelqual.CurrentEvaluationPolicy()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the fixed synthetic evaluation policy could not be loaded")
		return ownerauth.ModelOracleAdoptionInput{}, modelqual.EvaluationPolicy{}, authority.OwnerAction{}, nil, nil, "", false
	}
	input := ownerauth.ModelOracleAdoptionInput{
		Decision: request.Decision, CorpusVersion: policy.Dataset.Version, CorpusSHA256: policy.Dataset.SHA256,
		OracleSHA256: policy.OracleSHA256, AcceptancePolicy: policy.AcceptancePolicy,
		ReviewedCases: request.ReviewedCases, ConfirmExactReview: request.ConfirmExactReview,
		OwnerSessionSHA256: ownerauth.ModelOracleAdoptionOwnerSessionSHA256(ownerSessionID),
	}
	action, payload, evidenceBytes, err := ownerauth.ModelOracleAdoptionOwnerAction(input)
	if err != nil {
		writeError(w, http.StatusBadRequest, "confirm review of every case in the exact current synthetic corpus and oracle packet")
		return ownerauth.ModelOracleAdoptionInput{}, modelqual.EvaluationPolicy{}, authority.OwnerAction{}, nil, nil, "", false
	}
	if input.ReviewedCases != policy.Dataset.TotalCases {
		writeError(w, http.StatusConflict, "the full current synthetic corpus must be reviewed before recording this decision")
		return ownerauth.ModelOracleAdoptionInput{}, modelqual.EvaluationPolicy{}, authority.OwnerAction{}, nil, nil, "", false
	}
	return input, policy, action, payload, evidenceBytes, ownerSessionID, true
}

func (h *Handler) beginModelQualification(w http.ResponseWriter, r *http.Request) {
	var request modelQualificationOptionsRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmExactEvidence {
		writeError(w, http.StatusBadRequest, "confirm review of the exact completed model evaluation evidence")
		return
	}
	_, _, _, action, payload, evidenceBytes, ok := h.modelQualificationAction(w, r, "qualified")
	if !ok {
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "service-owned owner-verification ceremony is unavailable")
		return
	}
	options, err := ceremony.BeginOwnerAction(r.Context(), action)
	if err != nil || options.Action != action {
		writeError(w, http.StatusConflict, "a fresh owner-verification challenge for this exact model evaluation could not be prepared")
		return
	}
	options.Payload = append(json.RawMessage(nil), payload...)
	options.Evidence = append(json.RawMessage(nil), evidenceBytes...)
	writeJSON(w, http.StatusCreated, options)
}

func (h *Handler) completeModelQualification(w http.ResponseWriter, r *http.Request) {
	var request modelQualificationCompleteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.CeremonyID == "" || !validJSONCredential(request.Assertion) || !request.ConfirmExactEvidence {
		writeError(w, http.StatusBadRequest, "a current service-issued challenge, WebAuthn assertion, and exact-evidence confirmation are required")
		return
	}
	_, _, input, action, _, _, ok := h.modelQualificationAction(w, r, "qualified")
	if !ok {
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "service-owned owner-verification ceremony is unavailable")
		return
	}
	writer, ok := h.ownerVerification.(modelQualificationRecordWriter)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "service-owned exact-model qualification writer is unavailable")
		return
	}
	var receipt ownerauth.ModelQualificationReceipt
	_, err := ceremony.CompleteOwnerActionWithCommit(r.Context(), request.CeremonyID, action, request.Assertion, func(proof authority.VerifiedOwnerAction) error {
		var writeErr error
		receipt, writeErr = writer.RecordModelQualification(r.Context(), input, action, proof)
		return writeErr
	})
	if err != nil {
		writeError(w, http.StatusConflict, "the exact model-qualification decision could not be durably recorded")
		return
	}
	writeJSON(w, http.StatusCreated, receipt)
}

func (h *Handler) cancelModelQualification(w http.ResponseWriter, r *http.Request) {
	var request modelQualificationCancelRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.CeremonyID == "" || !request.ConfirmExactEvidence {
		writeError(w, http.StatusBadRequest, "a current service-issued qualification challenge and exact-evidence confirmation are required")
		return
	}
	_, _, _, action, _, _, ok := h.modelQualificationAction(w, r, "qualified")
	if !ok {
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "service-owned owner-verification ceremony is unavailable")
		return
	}
	if err := ceremony.CancelOwnerAction(r.Context(), request.CeremonyID, action); err != nil {
		writeError(w, http.StatusConflict, "the exact model-qualification challenge could not be canceled")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) modelQualificationAction(w http.ResponseWriter, r *http.Request, decision string) (modelqual.EvaluationJob, modelqual.EvaluationPolicy, ownerauth.ModelQualificationInput, authority.OwnerAction, []byte, []byte, bool) {
	if h.evaluations == nil {
		writeError(w, http.StatusServiceUnavailable, "the local model evaluation runner is unavailable")
		return modelqual.EvaluationJob{}, modelqual.EvaluationPolicy{}, ownerauth.ModelQualificationInput{}, authority.OwnerAction{}, nil, nil, false
	}
	job, err := h.evaluations.Get(r.PathValue("jobID"))
	if err != nil {
		if errors.Is(err, modelqual.ErrEvaluationNotFound) {
			writeError(w, http.StatusNotFound, "completed model evaluation is unavailable in this core session")
		} else {
			writeError(w, http.StatusInternalServerError, "model evaluation status could not be read")
		}
		return modelqual.EvaluationJob{}, modelqual.EvaluationPolicy{}, ownerauth.ModelQualificationInput{}, authority.OwnerAction{}, nil, nil, false
	}
	policy, err := modelqual.CurrentEvaluationPolicy()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the fixed synthetic evaluation policy could not be loaded")
		return modelqual.EvaluationJob{}, modelqual.EvaluationPolicy{}, ownerauth.ModelQualificationInput{}, authority.OwnerAction{}, nil, nil, false
	}
	if err := h.requireCurrentAdoptedOracle(r.Context(), policy, job); err != nil {
		writeError(w, http.StatusConflict, "the exact current corpus and oracle must have a durable owner adoption before model qualification")
		return modelqual.EvaluationJob{}, modelqual.EvaluationPolicy{}, ownerauth.ModelQualificationInput{}, authority.OwnerAction{}, nil, nil, false
	}
	assessment := modelqual.AssessQualification(job, policy)
	if !assessment.Passed {
		writeJSON(w, http.StatusConflict, struct {
			Error    string   `json:"error"`
			Blockers []string `json:"blockers"`
		}{Error: "the completed synthetic evaluation does not meet the frozen qualification policy", Blockers: assessment.Blockers})
		return modelqual.EvaluationJob{}, modelqual.EvaluationPolicy{}, ownerauth.ModelQualificationInput{}, authority.OwnerAction{}, nil, nil, false
	}
	if decision != "qualified" {
		writeError(w, http.StatusBadRequest, "unsupported model qualification decision")
		return modelqual.EvaluationJob{}, modelqual.EvaluationPolicy{}, ownerauth.ModelQualificationInput{}, authority.OwnerAction{}, nil, nil, false
	}
	reportBytes, err := json.Marshal(job.Evaluation)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the completed model evaluation digest could not be computed")
		return modelqual.EvaluationJob{}, modelqual.EvaluationPolicy{}, ownerauth.ModelQualificationInput{}, authority.OwnerAction{}, nil, nil, false
	}
	reportDigest := sha256.Sum256(reportBytes)
	input := ownerauth.ModelQualificationInput{
		Decision: decision, ModelName: job.Model.Name, ModelDigest: job.Model.Digest,
		CorpusVersion: policy.Dataset.Version, CorpusSHA256: policy.Dataset.SHA256,
		OracleSHA256: policy.OracleSHA256, AcceptancePolicy: policy.AcceptancePolicy,
		EvaluationJobID: job.ID, EvaluationReportSHA256: hex.EncodeToString(reportDigest[:]),
		Summary: modelQualificationSummary(assessment), ConfirmExactEvidence: true,
	}
	action, payload, evidenceBytes, err := ownerauth.ModelQualificationOwnerAction(input)
	if err != nil {
		writeError(w, http.StatusConflict, "the exact model qualification action could not be canonicalized")
		return modelqual.EvaluationJob{}, modelqual.EvaluationPolicy{}, ownerauth.ModelQualificationInput{}, authority.OwnerAction{}, nil, nil, false
	}
	return job, policy, input, action, payload, evidenceBytes, true
}

func (h *Handler) requireCurrentAdoptedOracle(ctx context.Context, policy modelqual.EvaluationPolicy, job modelqual.EvaluationJob) error {
	if h.modelOracleAdoptionVerifier == nil || job.Model.Name == "" || job.Model.Digest == "" {
		return errModelOracleAdoptionUnavailable
	}
	adoption, found, err := h.modelOracleAdoptionVerifier.ReadModelOracleAdoption(ctx)
	if err != nil || !found {
		return errModelOracleAdoptionUnavailable
	}
	plan := modelEvaluationRunPlan{
		ModelName: job.Model.Name, ModelDigest: job.Model.Digest,
		CorpusVersion: policy.Dataset.Version, CorpusSHA256: policy.Dataset.SHA256,
		OracleSHA256: policy.OracleSHA256, AcceptancePolicy: policy.AcceptancePolicy,
		FullSuiteRepetitions: policy.FullSuiteRepetitionsRequired, ColdWarmPairs: policy.ColdWarmPairsRequired,
		ResourceSamples: modelEvaluationResourceSamples{GPU: true, SystemRAM: true, RuntimeProcessMemory: true},
	}
	return h.modelOracleAdoptionVerifier.VerifyModelOracleAdoption(ctx, modelEvaluationRunAdmission{Plan: plan, Adoption: adoption})
}

func modelQualificationSummary(assessment modelqual.QualificationAssessment) ownerauth.ModelQualificationSummary {
	return ownerauth.ModelQualificationSummary{
		Cases: assessment.Cases, EvaluationSamples: assessment.EvaluationSamples,
		ExpectedFacts: assessment.ExpectedFacts, MatchedFacts: assessment.MatchedFacts,
		UnexpectedCandidates: assessment.UnexpectedCandidates, InvalidSourceProofs: assessment.InvalidSourceProofs,
		TrustedOutputs: assessment.TrustedOutputs, RejectedCandidates: assessment.RejectedCandidates,
		ValueMarkerMismatches: assessment.ValueMarkerMismatches, RuntimeErrors: assessment.RuntimeErrors,
		RepetitionConsistency: assessment.RepetitionConsistency, ColdStartSamples: assessment.ColdStartSamples,
		MaximumColdStartMilliseconds: assessment.MaximumColdStartMilliseconds,
		WarmSuiteSamples:             assessment.WarmSuiteSamples, WarmSuiteP95Milliseconds: assessment.WarmSuiteP95Milliseconds,
		ResourceSamples: assessment.ResourceSamples, GPUProbeAvailable: assessment.GPUProbeAvailable,
		WindowsMemoryProbeAvailable: assessment.WindowsMemoryProbeAvailable, GPUName: assessment.GPUName,
		GPUMemoryTotalMiB: assessment.GPUMemoryTotalMiB, GPUMemoryUsedSampledPeakMiB: assessment.GPUMemoryUsedSampledPeakMiB,
		SystemRAMTotalBytes:                   assessment.SystemRAMTotalBytes,
		OllamaWorkingSetSampledPeakBytes:      assessment.OllamaWorkingSetSampledPeakBytes,
		ModelRunnerWorkingSetSampledPeakBytes: assessment.ModelRunnerWorkingSetSampledPeakBytes,
		RuntimeMemoryProbeScope:               assessment.RuntimeMemoryProbeScope,
		ModelSizeBytes:                        assessment.ModelSizeBytes, ModelName: assessment.ModelName, ModelDigest: assessment.ModelDigest,
		Runtime: assessment.Runtime, RuntimeVersion: assessment.RuntimeVersion, HostOS: assessment.HostOS,
		HostArchitecture: assessment.HostArchitecture, HostCPUs: assessment.HostCPUs,
		BuildGoVersion: assessment.BuildGoVersion, BuildSourceRevision: assessment.BuildSourceRevision,
		BuildBinarySHA256: assessment.BuildBinarySHA256, AssessmentPassed: assessment.Passed,
	}
}
