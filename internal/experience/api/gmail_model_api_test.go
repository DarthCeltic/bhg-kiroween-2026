package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestGmailModelReviewRequiresExactGrantAndReturnsUntrustedProposals(t *testing.T) {
	service, thread := gmailModelTestService()
	models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{{Name: "qwen-local", Digest: strings.Repeat("a", 64)}}}}
	models.proposal = learning.ProposalBatch{Candidates: []learning.Proposal{{
		Predicate: "renewal_period", Value: "monthly", Quote: "Terms renew monthly.",
		StartByte: strings.Index(string(gmailModelTestInput(thread)), "Terms renew monthly."),
		EndByte:   strings.Index(string(gmailModelTestInput(thread)), "Terms renew monthly.") + len("Terms renew monthly."),
		Status:    "accepted", SourceID: "model-chosen-source", SourceSHA256: strings.Repeat("b", 64),
	}}, ModelName: "model-chosen-name"}
	handler := newGmailModelTestHandler(t, service, models)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/model-proposals", `{"source_ref":"gmail-source-1","grant_id":"missing"}`))
	if response.Code != http.StatusForbidden || models.proposeCalls != 0 {
		t.Fatalf("proposal without exact grant = %d, model calls %d; want 403/0", response.Code, models.proposeCalls)
	}

	preview := previewGmailModel(t, handler, learning.Model{Name: "qwen-local", Digest: strings.Repeat("a", 64)})
	grantBody, _ := json.Marshal(gmailModelGrantRequestFromPreview(preview))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/sources/gmail-source-1/model-grants", string(grantBody)))
	if response.Code != http.StatusCreated {
		t.Fatalf("Gmail model grant = %d %s, want 201", response.Code, response.Body.String())
	}
	var granted gmailModelGrantResponse
	if err := json.Unmarshal(response.Body.Bytes(), &granted); err != nil {
		t.Fatal(err)
	}
	expectedInput := gmailModelTestInput(thread)
	expectedDigest := digestGmailModelInput(expectedInput)
	if granted.Grant.SourceSHA256 != expectedDigest || granted.ModelInputSHA256 != expectedDigest || granted.GmailSourceSHA256 != thread.SHA256 || granted.Destination != gmailModelDestinationLabel || granted.DestinationURL != learning.OllamaBaseURL || granted.Grant.Destination != learning.OllamaBaseURL || granted.Grant.Purpose != authority.LocalModelPurpose || granted.ModelQualificationStatus != "not_qualified" || !granted.ReviewOnly {
		t.Fatalf("Gmail model grant binding/destination = %+v, want exact projection/source/model and local destination", granted)
	}
	if strings.Contains(response.Body.String(), string(expectedInput)) || strings.Contains(response.Body.String(), thread.Messages[0].BodyText) {
		t.Fatalf("grant response disclosed mailbox body before inference: %s", response.Body.String())
	}

	requestBody, _ := json.Marshal(gmailProposalRequest{GrantID: granted.Grant.ID, SourceRef: "gmail-source-1"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/model-proposals", string(requestBody)))
	if response.Code != http.StatusOK || models.proposeCalls != 1 || models.lastSource != string(expectedInput) {
		t.Fatalf("Gmail model inference = %d, calls %d, exact input match %t, body=%s", response.Code, models.proposeCalls, models.lastSource == string(expectedInput), response.Body.String())
	}
	var reviewed gmailProposalResponse
	if err := json.Unmarshal(response.Body.Bytes(), &reviewed); err != nil {
		t.Fatal(err)
	}
	if reviewed.Accepted || reviewed.Persisted || reviewed.ModelInputSHA256 != expectedDigest || reviewed.ModelInput != string(expectedInput) || len(reviewed.Batch.Candidates) != 1 || reviewed.ModelQualificationStatus != "not_qualified" || !reviewed.ReviewOnly {
		t.Fatalf("Gmail model response claims authority or loses exact input binding: %+v", reviewed)
	}
	candidate := reviewed.Batch.Candidates[0]
	if candidate.Status != "untrusted_proposal" || candidate.SourceID != granted.Grant.SourceID || candidate.SourceSHA256 != expectedDigest || candidate.ModelDigest != granted.Grant.ModelDigest || candidate.ValueCheckStatus == "" {
		t.Fatalf("Gmail candidate authority/provenance = %+v, want bound untrusted proposal", candidate)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/model-proposals", string(requestBody)))
	if response.Code != http.StatusConflict || models.proposeCalls != 1 {
		t.Fatalf("replay consumed Gmail model grant = %d, calls %d, body=%s; want conflict and no second inference", response.Code, models.proposeCalls, response.Body.String())
	}
	if got := handler.(*closeableHandler).api.evidence.Overview().Sources; len(got) != 0 {
		t.Fatalf("Gmail content entered synthetic Evidence store: %#v", got)
	}
}

func TestGmailModelPreviewDisclosesExactInputAndRecipientBeforeGrant(t *testing.T) {
	service, thread := gmailModelTestService()
	model := learning.Model{Name: "qwen-local", Digest: strings.Repeat("a", 64)}
	models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{model}}}
	handler := newGmailModelTestHandler(t, service, models)
	body, _ := json.Marshal(gmailModelGrantRequest{ModelName: model.Name, ModelDigest: model.Digest})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/sources/gmail-source-1/model-preview", string(body)))
	if response.Code != http.StatusOK {
		t.Fatalf("Gmail model preview = %d %s, want 200", response.Code, response.Body.String())
	}
	var preview gmailModelPreviewResponse
	if err := json.Unmarshal(response.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	wantInput := string(gmailModelTestInput(thread))
	if preview.SourceRef != "gmail-source-1" || preview.GmailSourceSHA256 != thread.SHA256 || preview.ModelName != model.Name || preview.ModelDigest != model.Digest || preview.ModelInput != wantInput || preview.ModelInputSHA256 != digestGmailModelInput([]byte(wantInput)) || preview.ModelInputBytes != len(wantInput) {
		t.Fatalf("Gmail model preview binding/input = %+v, want exact source, model, transcript and digest", preview)
	}
	if preview.Destination != gmailModelDestinationLabel || preview.DestinationURL != learning.OllamaBaseURL || preview.Purpose != authority.LocalModelPurpose || preview.ModelQualificationStatus != "not_qualified" || !preview.ReviewOnly {
		t.Fatalf("Gmail model preview disclosure = %+v, want local recipient, exact purpose and unqualified review-only status", preview)
	}
	if models.scanCalls != 1 || models.proposeCalls != 0 {
		t.Fatalf("preview model calls = scan %d / inference %d; want metadata scan only", models.scanCalls, models.proposeCalls)
	}
	if grants := handler.(*closeableHandler).api.grants.Overview(); len(grants) != 0 {
		t.Fatalf("preview created a model grant before owner consent: %+v", grants)
	}
}

func TestGmailModelGrantRejectsSourceModelAndDestinationDriftFromPreview(t *testing.T) {
	tests := []struct {
		name          string
		mutate        func(*fakeGmailService, *fakeLocalModels)
		wantScanCalls int
	}{
		{name: "source transcript", wantScanCalls: 1, mutate: func(service *fakeGmailService, _ *fakeLocalModels) {
			changed := service.readSource
			changed.SHA256 = strings.Repeat("c", 64)
			changed.Messages = append([]gmail.MessageView(nil), changed.Messages...)
			changed.Messages[0].BodyText = "[SYNTHETIC] Changed transcript after preview."
			service.readSource = changed
			service.listSources[0].SHA256 = changed.SHA256
		}},
		{name: "model digest", wantScanCalls: 2, mutate: func(_ *fakeGmailService, models *fakeLocalModels) {
			models.catalog.Models[0].Digest = strings.Repeat("d", 64)
		}},
		{name: "local destination", wantScanCalls: 1, mutate: func(_ *fakeGmailService, models *fakeLocalModels) {
			models.destination = "http://127.0.0.1:11435"
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			service, _ := gmailModelTestService()
			models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{{Name: "qwen-local", Digest: strings.Repeat("a", 64)}}}}
			handler := newGmailModelTestHandler(t, service, models)
			preview := previewGmailModel(t, handler, models.catalog.Models[0])
			testCase.mutate(service, models)
			body, _ := json.Marshal(gmailModelGrantRequestFromPreview(preview))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/sources/gmail-source-1/model-grants", string(body)))
			if response.Code != http.StatusConflict || models.proposeCalls != 0 || models.scanCalls != testCase.wantScanCalls || len(handler.(*closeableHandler).api.grants.Overview()) != 0 {
				t.Fatalf("grant after %s preview drift = %d, scans %d, calls %d, grants %d, body=%s; want conflict, %d scans, no grant/no inference", testCase.name, response.Code, models.scanCalls, models.proposeCalls, len(handler.(*closeableHandler).api.grants.Overview()), response.Body.String(), testCase.wantScanCalls)
			}
		})
	}
}

func TestGmailModelGrantRequiresExactPreviewBindings(t *testing.T) {
	service, _ := gmailModelTestService()
	models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{{Name: "qwen-local", Digest: strings.Repeat("a", 64)}}}}
	handler := newGmailModelTestHandler(t, service, models)
	body, _ := json.Marshal(gmailModelGrantRequest{ModelName: "qwen-local", ModelDigest: models.catalog.Models[0].Digest})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/sources/gmail-source-1/model-grants", string(body)))
	if response.Code != http.StatusBadRequest || models.scanCalls != 0 || models.proposeCalls != 0 || len(handler.(*closeableHandler).api.grants.Overview()) != 0 {
		t.Fatalf("grant without exact source/transcript/destination preview = %d, scans %d, inference %d, grants %d, body=%s; want 400 and no runtime request/grant", response.Code, models.scanCalls, models.proposeCalls, len(handler.(*closeableHandler).api.grants.Overview()), response.Body.String())
	}
}

func TestGmailModelProposalRejectsExpiredRevokedAndDestinationChangedGrantsBeforeInference(t *testing.T) {
	tests := []struct {
		name          string
		mutate        func(*testing.T, *closeableHandler, *fakeLocalModels, authority.LocalModelGrant)
		wantStatus    int
		wantScanCalls int
	}{
		{name: "revoked during catalog scan", wantStatus: http.StatusForbidden, wantScanCalls: 3, mutate: func(t *testing.T, handler *closeableHandler, models *fakeLocalModels, grant authority.LocalModelGrant) {
			models.onScan = func() {
				if _, err := handler.api.grants.Revoke(grant.ID); err != nil {
					t.Errorf("revoke synthetic grant during model scan: %v", err)
				}
			}
		}},
		{name: "destination changed", wantStatus: http.StatusConflict, wantScanCalls: 2, mutate: func(_ *testing.T, _ *closeableHandler, models *fakeLocalModels, _ authority.LocalModelGrant) {
			models.destination = "http://127.0.0.1:11435"
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			service, _ := gmailModelTestService()
			models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{{Name: "qwen-local", Digest: strings.Repeat("a", 64)}}}}
			handler := newGmailModelTestHandler(t, service, models).(*closeableHandler)
			grant := createGmailModelGrant(t, handler, models.catalog.Models[0])
			testCase.mutate(t, handler, models, grant)
			response := httptest.NewRecorder()
			body, _ := json.Marshal(gmailProposalRequest{GrantID: grant.ID, SourceRef: "gmail-source-1"})
			handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/model-proposals", string(body)))
			if response.Code != testCase.wantStatus || models.scanCalls != testCase.wantScanCalls || models.proposeCalls != 0 {
				t.Fatalf("proposal with %s grant = %d, scans %d, calls %d, body=%s; want %d, %d scans, no inference", testCase.name, response.Code, models.scanCalls, models.proposeCalls, response.Body.String(), testCase.wantStatus, testCase.wantScanCalls)
			}
		})
	}

	t.Run("expired before request", func(t *testing.T) {
		service, _ := gmailModelTestService()
		models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{{Name: "qwen-local", Digest: strings.Repeat("a", 64)}}}}
		handler := newGmailModelTestHandler(t, service, models).(*closeableHandler)
		storeNow := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
		handler.api.grants = authority.NewLocalModelGrantStoreWithClock(func() time.Time { return storeNow })
		grant := createGmailModelGrant(t, handler, models.catalog.Models[0])
		storeNow = grant.ExpiresAt
		response := httptest.NewRecorder()
		body, _ := json.Marshal(gmailProposalRequest{GrantID: grant.ID, SourceRef: "gmail-source-1"})
		handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/model-proposals", string(body)))
		if response.Code != http.StatusGone || models.scanCalls != 2 || models.proposeCalls != 0 {
			t.Fatalf("proposal with expired grant = %d, scans %d, calls %d, body=%s; want 410, 2 scans, no inference", response.Code, models.scanCalls, models.proposeCalls, response.Body.String())
		}
	})
	t.Run("expires during model catalog scan", func(t *testing.T) {
		service, _ := gmailModelTestService()
		models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{{Name: "qwen-local", Digest: strings.Repeat("a", 64)}}}}
		handler := newGmailModelTestHandler(t, service, models).(*closeableHandler)
		storeNow := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
		handler.api.grants = authority.NewLocalModelGrantStoreWithClock(func() time.Time { return storeNow })
		grant := createGmailModelGrant(t, handler, models.catalog.Models[0])
		models.onScan = func() { storeNow = grant.ExpiresAt }
		response := httptest.NewRecorder()
		body, _ := json.Marshal(gmailProposalRequest{GrantID: grant.ID, SourceRef: "gmail-source-1"})
		handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/model-proposals", string(body)))
		if response.Code != http.StatusGone || models.scanCalls != 3 || models.proposeCalls != 0 {
			t.Fatalf("proposal after consent expiry during scan = %d, scans %d, calls %d, body=%s; want 410, 3 scans, no inference", response.Code, models.scanCalls, models.proposeCalls, response.Body.String())
		}
	})
}

func TestGmailModelProposalDiscardsLateResultAfterExactBindingChanges(t *testing.T) {
	tests := []struct {
		name       string
		wantStatus int
		mutate     func(*testing.T, *fakeGmailService, *fakeLocalModels, *closeableHandler, authority.LocalModelGrant)
	}{
		{name: "revoked during inference", wantStatus: http.StatusForbidden, mutate: func(t *testing.T, _ *fakeGmailService, models *fakeLocalModels, handler *closeableHandler, grant authority.LocalModelGrant) {
			models.onPropose = func(_ context.Context, _ learning.ProposalInput) (learning.ProposalBatch, error) {
				if _, err := handler.api.grants.Revoke(grant.ID); err != nil {
					t.Fatalf("revoke exact synthetic grant during inference: %v", err)
				}
				return learning.ProposalBatch{Candidates: []learning.Proposal{{Predicate: "renewal_period", Value: "monthly", Quote: "Terms renew monthly."}}}, nil
			}
		}},
		{name: "source changed during inference", wantStatus: http.StatusConflict, mutate: func(_ *testing.T, service *fakeGmailService, models *fakeLocalModels, _ *closeableHandler, _ authority.LocalModelGrant) {
			models.onPropose = func(_ context.Context, _ learning.ProposalInput) (learning.ProposalBatch, error) {
				changed := service.readSource
				changed.SHA256 = strings.Repeat("c", 64)
				changed.Messages = append([]gmail.MessageView(nil), changed.Messages...)
				changed.Messages[0].BodyText = "[SYNTHETIC] Replaced source after model dispatch."
				service.readSource = changed
				service.listSources[0].SHA256 = changed.SHA256
				return learning.ProposalBatch{Candidates: []learning.Proposal{{Predicate: "renewal_period", Value: "monthly", Quote: "Terms renew monthly."}}}, nil
			}
		}},
		{name: "model digest changed during inference", wantStatus: http.StatusConflict, mutate: func(_ *testing.T, _ *fakeGmailService, models *fakeLocalModels, _ *closeableHandler, _ authority.LocalModelGrant) {
			models.onPropose = func(_ context.Context, _ learning.ProposalInput) (learning.ProposalBatch, error) {
				models.catalog.Models[0].Digest = strings.Repeat("d", 64)
				return learning.ProposalBatch{Candidates: []learning.Proposal{{Predicate: "renewal_period", Value: "monthly", Quote: "Terms renew monthly."}}}, nil
			}
		}},
		{name: "destination changed during inference", wantStatus: http.StatusConflict, mutate: func(_ *testing.T, _ *fakeGmailService, models *fakeLocalModels, _ *closeableHandler, _ authority.LocalModelGrant) {
			models.onPropose = func(_ context.Context, _ learning.ProposalInput) (learning.ProposalBatch, error) {
				models.destination = "http://127.0.0.1:11435"
				return learning.ProposalBatch{Candidates: []learning.Proposal{{Predicate: "renewal_period", Value: "monthly", Quote: "Terms renew monthly."}}}, nil
			}
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			service, _ := gmailModelTestService()
			models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{{Name: "qwen-local", Digest: strings.Repeat("a", 64)}}}}
			handler := newGmailModelTestHandler(t, service, models).(*closeableHandler)
			grant := createGmailModelGrant(t, handler, models.catalog.Models[0])
			testCase.mutate(t, service, models, handler, grant)

			response := httptest.NewRecorder()
			body, _ := json.Marshal(gmailProposalRequest{GrantID: grant.ID, SourceRef: "gmail-source-1"})
			handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/model-proposals", string(body)))
			if response.Code != testCase.wantStatus || models.proposeCalls != 1 {
				t.Fatalf("late Gmail proposal after %s = %d, calls %d, body=%s; want %d and one synthetic call", testCase.name, response.Code, models.proposeCalls, response.Body.String(), testCase.wantStatus)
			}
			if strings.Contains(response.Body.String(), "renewal_period") || strings.Contains(response.Body.String(), "Terms renew monthly.") {
				t.Fatalf("late Gmail proposal after %s returned candidate/source text: %s", testCase.name, response.Body.String())
			}
			if testCase.name == "revoked during inference" {
				latest, _ := handler.api.grants.Active(grant.ID)
				if latest.Status != "revoked" || latest.RevokedAt == nil {
					t.Fatalf("post-inference revoked grant = %+v; want revoked", latest)
				}
			}
		})
	}
}

func TestGmailModelProposalRechecksGrantAfterPostInferenceModelScan(t *testing.T) {
	service, _ := gmailModelTestService()
	models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{{Name: "qwen-local", Digest: strings.Repeat("a", 64)}}}}
	handler := newGmailModelTestHandler(t, service, models).(*closeableHandler)
	grant := createGmailModelGrant(t, handler, models.catalog.Models[0])
	models.onPropose = func(_ context.Context, _ learning.ProposalInput) (learning.ProposalBatch, error) {
		return learning.ProposalBatch{Candidates: []learning.Proposal{{Predicate: "renewal_period", Value: "monthly", Quote: "Terms renew monthly."}}}, nil
	}
	models.onScan = func() {
		if models.scanCalls == 4 {
			if _, err := handler.api.grants.Revoke(grant.ID); err != nil {
				t.Errorf("revoke exact synthetic grant during post-inference model scan: %v", err)
			}
		}
	}

	response := httptest.NewRecorder()
	body, _ := json.Marshal(gmailProposalRequest{GrantID: grant.ID, SourceRef: "gmail-source-1"})
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/model-proposals", string(body)))
	if response.Code != http.StatusForbidden || models.proposeCalls != 1 || models.scanCalls != 4 {
		t.Fatalf("post-inference scan revocation = %d, calls %d, scans %d, body=%s; want 403 after one fake proposal and four metadata scans", response.Code, models.proposeCalls, models.scanCalls, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "renewal_period") || strings.Contains(response.Body.String(), "Terms renew monthly.") {
		t.Fatalf("revoked Gmail proposal response exposed candidate/source text: %s", response.Body.String())
	}
}

func TestGmailModelProposalDiscardsResultWhenGrantExpiresDuringInference(t *testing.T) {
	service, _ := gmailModelTestService()
	models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{{Name: "qwen-local", Digest: strings.Repeat("a", 64)}}}}
	handler := newGmailModelTestHandler(t, service, models).(*closeableHandler)
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	handler.api.grants = authority.NewLocalModelGrantStoreWithClock(func() time.Time { return now })
	grant := createGmailModelGrant(t, handler, models.catalog.Models[0])
	models.onPropose = func(_ context.Context, _ learning.ProposalInput) (learning.ProposalBatch, error) {
		now = grant.ExpiresAt
		return learning.ProposalBatch{Candidates: []learning.Proposal{{Predicate: "renewal_period", Value: "monthly", Quote: "Terms renew monthly."}}}, nil
	}

	response := httptest.NewRecorder()
	body, _ := json.Marshal(gmailProposalRequest{GrantID: grant.ID, SourceRef: "gmail-source-1"})
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/model-proposals", string(body)))
	if response.Code != http.StatusForbidden || models.proposeCalls != 1 {
		t.Fatalf("post-inference expired grant = %d, calls %d, body=%s; want 403 after one fake proposal", response.Code, models.proposeCalls, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "renewal_period") || strings.Contains(response.Body.String(), "Terms renew monthly.") {
		t.Fatalf("expired Gmail proposal returned candidate/source text: %s", response.Body.String())
	}
}

func TestGmailModelGrantAndProposalFailClosedOnSourceOrModelDrift(t *testing.T) {
	service, thread := gmailModelTestService()
	models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{{Name: "qwen-local", Digest: strings.Repeat("a", 64)}}}}
	handler := newGmailModelTestHandler(t, service, models)
	grant := createGmailModelGrant(t, handler, models.catalog.Models[0])

	changedThread := thread
	changedThread.SHA256 = strings.Repeat("c", 64)
	changedThread.Messages = append([]gmail.MessageView(nil), thread.Messages...)
	changedThread.Messages[0].BodyText = "Terms renew yearly."
	service.readSource = changedThread
	service.listSources[0].SHA256 = changedThread.SHA256
	response := httptest.NewRecorder()
	body, _ := json.Marshal(gmailProposalRequest{GrantID: grant.ID, SourceRef: "gmail-source-1"})
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/model-proposals", string(body)))
	if response.Code != http.StatusConflict || models.proposeCalls != 0 {
		t.Fatalf("proposal after Gmail source drift = %d, calls %d, body=%s; want conflict/no inference", response.Code, models.proposeCalls, response.Body.String())
	}

	service, thread = gmailModelTestService()
	models = &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{{Name: "qwen-local", Digest: strings.Repeat("a", 64)}}}}
	handler = newGmailModelTestHandler(t, service, models)
	grant = createGmailModelGrant(t, handler, models.catalog.Models[0])
	models.catalog.Models[0].Digest = strings.Repeat("d", 64)
	response = httptest.NewRecorder()
	body, _ = json.Marshal(gmailProposalRequest{GrantID: grant.ID, SourceRef: "gmail-source-1"})
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/model-proposals", string(body)))
	if response.Code != http.StatusConflict || models.proposeCalls != 0 {
		t.Fatalf("proposal after model digest drift = %d, calls %d, body=%s; want conflict/no inference", response.Code, models.proposeCalls, response.Body.String())
	}
}

func TestGmailModelGrantRejectsOversizedInputBeforeScanningModels(t *testing.T) {
	service, thread := gmailModelTestService()
	thread.Messages[0].BodyText = strings.Repeat("x", learning.MaxLocalAnalysisBytes)
	service.readSource = thread
	models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{{Name: "qwen-local", Digest: strings.Repeat("a", 64)}}}}
	handler := newGmailModelTestHandler(t, service, models)
	response := httptest.NewRecorder()
	body, _ := json.Marshal(gmailModelGrantRequest{
		ModelName: "qwen-local", ModelDigest: models.catalog.Models[0].Digest,
		GmailSourceSHA256: strings.Repeat("b", 64), ModelInputSHA256: strings.Repeat("c", 64),
		DestinationURL: learning.OllamaBaseURL,
	})
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/sources/gmail-source-1/model-grants", string(body)))
	if response.Code != http.StatusRequestEntityTooLarge || models.scanCalls != 0 {
		t.Fatalf("oversized Gmail grant = %d, scans %d, body=%s; want 413 and no model catalog/inference", response.Code, models.scanCalls, response.Body.String())
	}
}

func gmailModelTestService() (*fakeGmailService, gmail.CapturedThread) {
	thread := gmail.CapturedThread{
		SourceRef: "gmail-source-1", SHA256: strings.Repeat("b", 64), RetrievedAt: time.Date(2026, 11, 3, 20, 0, 0, 0, time.UTC),
		Messages: []gmail.MessageView{{
			From: "sender@example.invalid", Subject: "Synthetic service terms", Date: time.Date(2026, 11, 3, 19, 0, 0, 0, time.UTC),
			BodyText: "The agreement is active. Terms renew monthly.",
		}},
	}
	service := &fakeGmailService{
		listSources: []gmail.StoredSourceSummary{{SourceRef: thread.SourceRef, AccountFingerprint: strings.Repeat("f", 64), SHA256: thread.SHA256, RetrievedAt: thread.RetrievedAt, ByteLength: 300, MessageCount: len(thread.Messages)}},
		readSource:  thread,
	}
	return service, thread
}

func gmailModelTestInput(thread gmail.CapturedThread) []byte {
	input, _ := gmailModelInput(thread)
	return input
}

func newGmailModelTestHandler(t *testing.T, service *fakeGmailService, models *fakeLocalModels) http.Handler {
	t.Helper()
	handler := newGmailAPITestHandler(t, true, service, &fakeGmailOwnerSessionResolver{owner: gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}})
	handler.(*closeableHandler).api.models = models
	return handler
}

func createGmailModelGrant(t *testing.T, handler http.Handler, model learning.Model) authority.LocalModelGrant {
	t.Helper()
	preview := previewGmailModel(t, handler, model)
	grant, _ := sendGmailModelGrant(t, handler, preview)
	return grant.Grant
}

func previewGmailModel(t *testing.T, handler http.Handler, model learning.Model) gmailModelPreviewResponse {
	t.Helper()
	body, _ := json.Marshal(gmailModelGrantRequest{ModelName: model.Name, ModelDigest: model.Digest})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/sources/gmail-source-1/model-preview", string(body)))
	if response.Code != http.StatusOK {
		t.Fatalf("create Gmail model preview = %d %s", response.Code, response.Body.String())
	}
	var preview gmailModelPreviewResponse
	if err := json.Unmarshal(response.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	return preview
}

func sendGmailModelGrant(t *testing.T, handler http.Handler, preview gmailModelPreviewResponse) (gmailModelGrantResponse, *httptest.ResponseRecorder) {
	t.Helper()
	body, _ := json.Marshal(gmailModelGrantRequestFromPreview(preview))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/sources/"+preview.SourceRef+"/model-grants", string(body)))
	if response.Code != http.StatusCreated {
		t.Fatalf("create Gmail model grant = %d %s", response.Code, response.Body.String())
	}
	var grantResponse gmailModelGrantResponse
	if err := json.Unmarshal(response.Body.Bytes(), &grantResponse); err != nil {
		t.Fatal(err)
	}
	return grantResponse, response
}

func gmailModelGrantRequestFromPreview(preview gmailModelPreviewResponse) gmailModelGrantRequest {
	return gmailModelGrantRequest{
		ModelName: preview.ModelName, ModelDigest: preview.ModelDigest,
		GmailSourceSHA256: preview.GmailSourceSHA256, ModelInputSHA256: preview.ModelInputSHA256,
		DestinationURL: preview.DestinationURL,
	}
}
