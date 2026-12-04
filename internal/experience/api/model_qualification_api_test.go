package api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/modelqual"
)

type modelQualificationReadbackFixture struct {
	qualification      ownerauth.ModelQualificationReceipt
	qualificationFound bool
	qualificationErr   error
	adoption           ownerauth.ModelOracleAdoptionReceipt
	adoptionFound      bool
	adoptionErr        error
}

func (fixture *modelQualificationReadbackFixture) ReadModelQualification(_ context.Context, _, _ string) (ownerauth.ModelQualificationReceipt, bool, error) {
	return fixture.qualification, fixture.qualificationFound, fixture.qualificationErr
}

func (fixture *modelQualificationReadbackFixture) ReadModelOracleAdoption(_ context.Context) (modelOracleAdoptionReceipt, bool, error) {
	return fixture.adoption, fixture.adoptionFound, fixture.adoptionErr
}

func TestServiceModelQualificationVerifierRequiresExactCurrentDurableRecords(t *testing.T) {
	policy, err := modelqual.CurrentEvaluationPolicy()
	if err != nil {
		t.Fatalf("CurrentEvaluationPolicy() error = %v", err)
	}
	modelName, modelDigest := policy.PinnedCandidate.Name, policy.PinnedCandidate.ManifestSHA256
	baseQualification := ownerauth.ModelQualificationReceipt{
		State: "qualified", ModelName: modelName, ModelDigest: modelDigest,
		CorpusVersion: policy.Dataset.Version, CorpusSHA256: policy.Dataset.SHA256,
		OracleSHA256: policy.OracleSHA256, AcceptancePolicy: policy.AcceptancePolicy,
		EvaluationJobID: "synthetic-job", EvaluationReportSHA256: strings.Repeat("b", 64),
		Summary: ownerauth.ModelQualificationSummary{
			AssessmentPassed: true, ModelName: policy.PinnedCandidate.Name,
			ModelDigest: policy.PinnedCandidate.ManifestSHA256, ModelSizeBytes: policy.PinnedCandidate.CatalogSizeBytes,
		}, OwnerVerified: true,
		ReceiptID: "synthetic-qualification-receipt", ReceiptSHA256: strings.Repeat("c", 64),
	}
	baseAdoption := ownerauth.ModelOracleAdoptionReceipt{
		State: "adopted", CorpusVersion: policy.Dataset.Version, CorpusSHA256: policy.Dataset.SHA256,
		OracleSHA256: policy.OracleSHA256, AcceptancePolicy: policy.AcceptancePolicy,
		ReviewedCases: policy.Dataset.TotalCases, OwnerVerified: true,
		OwnerSessionSHA256: strings.Repeat("e", 64),
		ReceiptID:          "synthetic-adoption-receipt", ReceiptSHA256: strings.Repeat("d", 64),
	}
	tests := []struct {
		name               string
		qualification      ownerauth.ModelQualificationReceipt
		qualificationFound bool
		qualificationErr   error
		adoption           ownerauth.ModelOracleAdoptionReceipt
		adoptionFound      bool
		adoptionErr        error
		want               bool
		wantErr            bool
	}{
		{name: "current qualified record and adoption", qualification: baseQualification, qualificationFound: true, adoption: baseAdoption, adoptionFound: true, want: true},
		{name: "missing qualification", qualification: baseQualification, adoption: baseAdoption, adoptionFound: true, want: false},
		{name: "stale exact model digest", qualification: func() ownerauth.ModelQualificationReceipt {
			value := baseQualification
			value.ModelDigest = strings.Repeat("e", 64)
			return value
		}(), qualificationFound: true, adoption: baseAdoption, adoptionFound: true, want: false},
		{name: "changed pinned catalog size", qualification: func() ownerauth.ModelQualificationReceipt {
			value := baseQualification
			value.Summary.ModelSizeBytes++
			return value
		}(), qualificationFound: true, adoption: baseAdoption, adoptionFound: true, want: false},
		{name: "revoked qualification", qualification: func() ownerauth.ModelQualificationReceipt {
			value := baseQualification
			value.State = "revoked"
			return value
		}(), qualificationFound: true, adoption: baseAdoption, adoptionFound: true, want: false},
		{name: "changed corpus policy", qualification: func() ownerauth.ModelQualificationReceipt {
			value := baseQualification
			value.CorpusSHA256 = strings.Repeat("f", 64)
			return value
		}(), qualificationFound: true, adoption: baseAdoption, adoptionFound: true, want: false},
		{name: "revoked oracle adoption", qualification: baseQualification, qualificationFound: true, adoption: func() ownerauth.ModelOracleAdoptionReceipt {
			value := baseAdoption
			value.State = "revoked"
			return value
		}(), adoptionFound: true, want: false},
		{name: "adoption missing signed-in session binding", qualification: baseQualification, qualificationFound: true, adoption: func() ownerauth.ModelOracleAdoptionReceipt {
			value := baseAdoption
			value.OwnerSessionSHA256 = ""
			return value
		}(), adoptionFound: true, want: false},
		{name: "missing oracle adoption", qualification: baseQualification, qualificationFound: true, adoption: baseAdoption, want: false},
		{name: "qualification store unreadable", qualificationErr: errors.New("synthetic store read error"), adoption: baseAdoption, adoptionFound: true, want: false, wantErr: true},
		{name: "adoption store unreadable", qualification: baseQualification, qualificationFound: true, adoptionErr: errors.New("synthetic store read error"), want: false, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &modelQualificationReadbackFixture{
				qualification: test.qualification, qualificationFound: test.qualificationFound,
				qualificationErr: test.qualificationErr, adoption: test.adoption,
				adoptionFound: test.adoptionFound, adoptionErr: test.adoptionErr,
			}
			qualified, err := (serviceModelProposalQualificationVerifier{store: store}).VerifyQualifiedModel(context.Background(), modelName, modelDigest)
			if qualified != test.want || (err != nil) != test.wantErr {
				t.Fatalf("VerifyQualifiedModel() = (%t, %v), want (%t, error=%t)", qualified, err, test.want, test.wantErr)
			}
		})
	}
	store := &modelQualificationReadbackFixture{qualification: baseQualification, qualificationFound: true, adoption: baseAdoption, adoptionFound: true}
	qualified, err := (serviceModelProposalQualificationVerifier{store: store}).VerifyQualifiedModel(
		context.Background(), modelName, strings.Repeat("a", 64),
	)
	if err != nil || qualified {
		t.Fatalf("VerifyQualifiedModel(unpinned manifest) = (%t, %v), want false without error", qualified, err)
	}
}
