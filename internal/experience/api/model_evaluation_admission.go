package api

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/modelqual"
)

var errModelOracleAdoptionUnavailable = errors.New("verified model-oracle adoption is unavailable")
var errPinnedModelCandidateMismatch = errors.New("evaluation request does not match the pinned local model artifact")

type modelEvaluationResourceSamples = ownerauth.ModelEvaluationResourceSamples
type modelEvaluationRunPlan = ownerauth.ModelEvaluationRunPlan
type modelOracleAdoptionReceipt = ownerauth.ModelOracleAdoptionReceipt

type modelEvaluationRunStartRequest struct {
	Plan     modelEvaluationRunPlan     `json:"plan"`
	Adoption modelOracleAdoptionReceipt `json:"adoption"`
}

type modelEvaluationRunAdmission = ownerauth.ModelEvaluationRunAdmission

// modelOracleAdoptionVerifier reads and verifies the receipt from protected,
// service-owned state. Renderer fields alone never establish owner adoption.
type modelOracleAdoptionVerifier interface {
	ReadModelOracleAdoption(context.Context) (modelOracleAdoptionReceipt, bool, error)
	VerifyModelOracleAdoption(context.Context, modelEvaluationRunAdmission) error
}

type modelQualificationRecordReader interface {
	ReadModelQualification(context.Context, string, string) (ownerauth.ModelQualificationReceipt, bool, error)
	ReadModelOracleAdoption(context.Context) (modelOracleAdoptionReceipt, bool, error)
}

type serviceModelProposalQualificationVerifier struct {
	store modelQualificationRecordReader
}

func (verifier serviceModelProposalQualificationVerifier) VerifyQualifiedModel(ctx context.Context, modelName, modelDigest string) (bool, error) {
	if ctx == nil || verifier.store == nil || !validPreflightModelName(modelName) || !validPreflightDigest(modelDigest) {
		return false, errModelOracleAdoptionUnavailable
	}
	policy, err := modelqual.CurrentEvaluationPolicy()
	if err != nil {
		return false, err
	}
	if !modelqual.IsPinnedCandidate(policy.PinnedCandidate.Name, policy.PinnedCandidate.ManifestSHA256, policy.PinnedCandidate.CatalogSizeBytes) ||
		modelName != policy.PinnedCandidate.Name || modelDigest != policy.PinnedCandidate.ManifestSHA256 {
		return false, nil
	}
	qualification, found, err := verifier.store.ReadModelQualification(ctx, modelName, modelDigest)
	if err != nil || !found || qualification.State != "qualified" || !qualification.OwnerVerified ||
		qualification.ModelName != modelName || qualification.ModelDigest != modelDigest ||
		qualification.Summary.ModelName != policy.PinnedCandidate.Name || qualification.Summary.ModelDigest != policy.PinnedCandidate.ManifestSHA256 ||
		qualification.Summary.ModelSizeBytes != policy.PinnedCandidate.CatalogSizeBytes ||
		qualification.CorpusVersion != policy.Dataset.Version || qualification.CorpusSHA256 != policy.Dataset.SHA256 ||
		qualification.OracleSHA256 != policy.OracleSHA256 || qualification.AcceptancePolicy != policy.AcceptancePolicy ||
		!qualification.Summary.AssessmentPassed || !validModelOracleReceiptID(qualification.ReceiptID) ||
		!validPreflightDigest(qualification.ReceiptSHA256) {
		return false, err
	}
	adoption, adopted, err := verifier.store.ReadModelOracleAdoption(ctx)
	if err != nil || !adopted || adoption.State != "adopted" || !adoption.OwnerVerified ||
		adoption.CorpusVersion != policy.Dataset.Version || adoption.CorpusSHA256 != policy.Dataset.SHA256 || adoption.OracleSHA256 != policy.OracleSHA256 ||
		adoption.AcceptancePolicy != policy.AcceptancePolicy || adoption.ReviewedCases != policy.Dataset.TotalCases ||
		!validModelOracleReceiptID(adoption.ReceiptID) || !validPreflightDigest(adoption.OwnerSessionSHA256) ||
		!validPreflightDigest(adoption.ReceiptSHA256) {
		return false, err
	}
	return true, nil
}

func (request modelEvaluationRunStartRequest) evaluationRequest(policy modelqual.EvaluationPolicy) (modelqual.EvaluationRequest, error) {
	plan := request.Plan
	if !modelqual.IsPinnedCandidate(policy.PinnedCandidate.Name, policy.PinnedCandidate.ManifestSHA256, policy.PinnedCandidate.CatalogSizeBytes) ||
		plan.ModelName != policy.PinnedCandidate.Name || plan.ModelDigest != policy.PinnedCandidate.ManifestSHA256 {
		return modelqual.EvaluationRequest{}, errPinnedModelCandidateMismatch
	}
	if !validPreflightModelName(plan.ModelName) || !validPreflightDigest(plan.ModelDigest) ||
		plan.CorpusVersion != policy.Dataset.Version || plan.CorpusSHA256 != policy.Dataset.SHA256 ||
		plan.OracleSHA256 != policy.OracleSHA256 || plan.AcceptancePolicy != policy.AcceptancePolicy ||
		plan.FullSuiteRepetitions != policy.FullSuiteRepetitionsRequired ||
		plan.ColdWarmPairs != policy.ColdWarmPairsRequired ||
		!plan.ResourceSamples.GPU || !plan.ResourceSamples.SystemRAM || !plan.ResourceSamples.RuntimeProcessMemory {
		return modelqual.EvaluationRequest{}, errModelOracleAdoptionUnavailable
	}

	adoption := request.Adoption
	if adoption.State != "adopted" || adoption.CorpusVersion != plan.CorpusVersion || adoption.CorpusSHA256 != plan.CorpusSHA256 ||
		adoption.OracleSHA256 != plan.OracleSHA256 || adoption.ReviewedCases != policy.Dataset.TotalCases ||
		adoption.AcceptancePolicy != plan.AcceptancePolicy ||
		!adoption.OwnerVerified || !validPreflightDigest(adoption.OwnerSessionSHA256) ||
		!validPreflightDigest(adoption.ReceiptSHA256) ||
		!validModelOracleReceiptID(adoption.ReceiptID) {
		return modelqual.EvaluationRequest{}, errModelOracleAdoptionUnavailable
	}

	return modelqual.EvaluationRequest{
		ModelName:                plan.ModelName,
		ModelDigest:              plan.ModelDigest,
		ExpectedCatalogSizeBytes: policy.PinnedCandidate.CatalogSizeBytes,
		Iterations:               plan.FullSuiteRepetitions,
		ColdCycles:               plan.ColdWarmPairs,
		SampleResources:          true,
	}, nil
}

func validModelOracleReceiptID(value string) bool {
	if value == "" || len(value) > 128 || !utf8.ValidString(value) || strings.TrimSpace(value) != value {
		return false
	}
	for _, char := range value {
		if char < 0x21 || char > 0x7e {
			return false
		}
	}
	return true
}
