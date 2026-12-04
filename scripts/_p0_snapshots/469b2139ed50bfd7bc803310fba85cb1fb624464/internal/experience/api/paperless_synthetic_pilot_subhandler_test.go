package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors"
)

type paperlessCheckpointTestRepository struct {
	mu         sync.Mutex
	checkpoint connectors.ReferenceWakeCheckpoint
}

func newPaperlessCheckpointTestRepository() *paperlessCheckpointTestRepository {
	return &paperlessCheckpointTestRepository{checkpoint: connectors.ReferenceWakeCheckpoint{
		SchemaVersion: connectors.ReferenceWakeCheckpointSchemaVersion,
		StoreID:       "synthetic-paperless-test-store",
		ConnectorID:   connectors.PaperlessSyntheticID,
		EventSource:   connectors.PaperlessSyntheticSource,
	}}
}

func (repository *paperlessCheckpointTestRepository) Snapshot(ctx context.Context) (connectors.ReferenceWakeCheckpoint, error) {
	if ctx == nil {
		return connectors.ReferenceWakeCheckpoint{}, connectors.ErrReferenceWakeRepositoryUnavailable
	}
	if err := ctx.Err(); err != nil {
		return connectors.ReferenceWakeCheckpoint{}, err
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	return clonePaperlessTestCheckpoint(repository.checkpoint), nil
}

func (repository *paperlessCheckpointTestRepository) Commit(ctx context.Context, storeID string, revision uint64, next connectors.ReferenceWakeCheckpoint) (connectors.ReferenceWakeCheckpoint, error) {
	if ctx == nil {
		return connectors.ReferenceWakeCheckpoint{}, connectors.ErrReferenceWakeRepositoryUnavailable
	}
	if err := ctx.Err(); err != nil {
		return connectors.ReferenceWakeCheckpoint{}, err
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	if storeID != repository.checkpoint.StoreID || revision != repository.checkpoint.Revision || next.StoreID != storeID || next.Revision != revision {
		return connectors.ReferenceWakeCheckpoint{}, connectors.ErrReferenceWakeRepositoryConflict
	}
	next.Revision++
	if err := connectors.ValidatePaperlessReferenceWakeCheckpoint(next); err != nil {
		return connectors.ReferenceWakeCheckpoint{}, err
	}
	repository.checkpoint = clonePaperlessTestCheckpoint(next)
	return clonePaperlessTestCheckpoint(repository.checkpoint), nil
}

func (*paperlessCheckpointTestRepository) ReferenceWakePersistenceMode() string {
	return connectors.ReferenceWakePersistenceCandidate
}

func clonePaperlessTestCheckpoint(checkpoint connectors.ReferenceWakeCheckpoint) connectors.ReferenceWakeCheckpoint {
	checkpoint.CursorHistory = append([]string(nil), checkpoint.CursorHistory...)
	checkpoint.Seen = append([]connectors.ReferenceWakeCheckpointEntry(nil), checkpoint.Seen...)
	checkpoint.Pending = append([]connectors.ReferenceWakePendingReference(nil), checkpoint.Pending...)
	return checkpoint
}

func TestPaperlessSyntheticCheckpointDoesNotRewakeWhenAPIHandlerIsRecreated(t *testing.T) {
	repository := newPaperlessCheckpointTestRepository()
	for process := 1; process <= 2; process++ {
		wrapped := newTestHandler().(*closeableHandler)
		mux := http.NewServeMux()
		registerAPIRoutes(mux, wrapped.api)
		if err := ConfigurePaperlessReferenceWakeRepository(wrapped, repository); err != nil {
			wrapped.Close()
			t.Fatalf("ConfigurePaperlessReferenceWakeRepository(process %d) = %v", process, err)
		}
		post := func(path, body string) *httptest.ResponseRecorder {
			t.Helper()
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, localWriteRequest(http.MethodPost, path, body))
			return recorder
		}
		if connected := post(paperlessSyntheticPilotBasePath+"/connect", `{"synthetic_only_confirmed":true}`); connected.Code != http.StatusOK {
			wrapped.Close()
			t.Fatalf("connect synthetic fixture in process %d = %d %s", process, connected.Code, connected.Body.String())
		}
		subscribed := httptest.NewRecorder()
		mux.ServeHTTP(subscribed, localWriteRequest(http.MethodPut, "/api/v1/agents/commitments-reviewer/subscriptions", `{"subscriptions":["source.snapshot_comparison.changed"]}`))
		if subscribed.Code != http.StatusOK {
			wrapped.Close()
			t.Fatalf("subscribe in process %d = %d %s", process, subscribed.Code, subscribed.Body.String())
		}
		recorder := post(paperlessSyntheticPilotBasePath+"/sync-changes", `{}`)
		if recorder.Code != http.StatusOK {
			wrapped.Close()
			t.Fatalf("sync synthetic changes in process %d = %d %s", process, recorder.Code, recorder.Body.String())
		}
		var receipt connectors.PaperlessChangeSyncReceipt
		if err := json.Unmarshal(recorder.Body.Bytes(), &receipt); err != nil {
			wrapped.Close()
			t.Fatalf("decode synthetic change receipt in process %d: %v", process, err)
		}
		if receipt.CheckpointPersistence != connectors.ReferenceWakePersistenceCandidate || !receipt.Connector.SessionOnly || receipt.Connector.CredentialsLoaded {
			wrapped.Close()
			t.Fatalf("process %d checkpoint/connector boundary = %+v", process, receipt)
		}
		if process == 1 && (receipt.Accepted != 1 || len(receipt.Events) != 1 || receipt.Events[0].WakeCount != 1) {
			wrapped.Close()
			t.Fatalf("first synthetic sync receipt = %+v; want one event and one scoped wake", receipt)
		}
		if process == 2 && (receipt.Accepted != 0 || len(receipt.Events) != 0 || !receipt.Connector.CursorAvailable) {
			wrapped.Close()
			t.Fatalf("restarted synthetic sync receipt = %+v; want persisted cursor and no duplicate wake", receipt)
		}
		if strings.Contains(recorder.Body.String(), "Café technicians") || strings.Contains(recorder.Body.String(), "paperless-synthetic-cafe-policy") {
			wrapped.Close()
			t.Fatalf("synthetic wake receipt exposed document content: %s", recorder.Body.String())
		}
		if process == 1 {
			if err := ConfigurePaperlessReferenceWakeRepository(wrapped, repository); err == nil {
				wrapped.Close()
				t.Fatal("repository reconfiguration after serving unexpectedly succeeded")
			}
		}
		wrapped.Close()
	}
}

func TestPaperlessSyntheticPilotRoutesRemainOwnerVerified(t *testing.T) {
	handler := newUnqualifiedTestHandler().(*closeableHandler).api
	mux := http.NewServeMux()
	handler.registerPaperlessSyntheticPilotRoutes(mux)
	for _, test := range []struct {
		method string
		path   string
		body   string
	}{
		{method: http.MethodGet, path: paperlessSyntheticPilotBasePath},
		{method: http.MethodPost, path: paperlessSyntheticPilotBasePath + "/connect", body: `{"synthetic_only_confirmed":true}`},
		{method: http.MethodPost, path: paperlessSyntheticPilotBasePath + "/sync-changes", body: `{}`},
		{method: http.MethodGet, path: paperlessSyntheticPilotBasePath + "/documents"},
		{method: http.MethodGet, path: paperlessSyntheticPilotBasePath + "/documents/paperless-synthetic-cafe-policy/versions/v1"},
		{method: http.MethodPost, path: paperlessSyntheticPilotBasePath + "/imports", body: `{}`},
		{method: http.MethodPost, path: paperlessSyntheticPilotBasePath + "/disconnect", body: `{}`},
	} {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, localWriteRequest(test.method, test.path, test.body))
			if recorder.Code != http.StatusConflict {
				t.Errorf("%s without a qualified owner boundary status = %d, want %d: %s", test.method, recorder.Code, http.StatusConflict, recorder.Body.String())
			}
			if !strings.Contains(recorder.Body.String(), "same-user process isolation") {
				t.Errorf("%s denial = %q, want the existing owner-boundary recovery message", test.method, recorder.Body.String())
			}
		})
	}
}

func TestPaperlessSyntheticPilotIsMountedOnStandardRoutes(t *testing.T) {
	handler := newTestHandler().(*closeableHandler).api
	mux := http.NewServeMux()
	registerAPIRoutes(mux, handler)
	get := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, localWriteRequest(http.MethodGet, path, ""))
		return recorder
	}
	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, localWriteRequest(http.MethodPost, path, body))
		return recorder
	}

	initial := get(paperlessSyntheticPilotBasePath)
	if initial.Code != http.StatusOK || !strings.Contains(initial.Body.String(), `"state":"disconnected"`) {
		t.Fatalf("standard API Paperless status = %d %s, want disconnected fixture", initial.Code, initial.Body.String())
	}
	connected := post(paperlessSyntheticPilotBasePath+"/connect", `{"synthetic_only_confirmed":true}`)
	if connected.Code != http.StatusOK || !strings.Contains(connected.Body.String(), `"connected_synthetic"`) {
		t.Fatalf("standard API Paperless connect = %d %s, want synthetic connection", connected.Code, connected.Body.String())
	}
	documents := get(paperlessSyntheticPilotBasePath + "/documents")
	if documents.Code != http.StatusOK || !strings.Contains(documents.Body.String(), "paperless-synthetic-cafe-policy") {
		t.Fatalf("standard API Paperless documents = %d %s, want fixed synthetic documents", documents.Code, documents.Body.String())
	}
	preview := get(paperlessSyntheticPilotBasePath + "/documents/paperless-synthetic-cafe-policy/versions/v1")
	if preview.Code != http.StatusOK || !strings.Contains(preview.Body.String(), `"trust":"untrusted_synthetic_document"`) {
		t.Fatalf("standard API Paperless preview = %d %s, want untrusted synthetic source", preview.Code, preview.Body.String())
	}
	var selected connectors.PaperlessSelectionPreview
	if err := json.Unmarshal(preview.Body.Bytes(), &selected); err != nil {
		t.Fatalf("decode standard API Paperless preview: %v", err)
	}
	request := connectors.PaperlessImportRequest{
		DocumentID: selected.DocumentID, VersionID: selected.VersionID, ExpectedSourceSHA256: selected.SourceSHA256,
		PassageStartByte: selected.PassageStartByte, PassageEndByte: selected.PassageEndByte,
		PassageQuote: selected.PassageQuote, ConfirmSyntheticOnly: true,
	}
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("encode standard API Paperless import: %v", err)
	}
	imported := post(paperlessSyntheticPilotBasePath+"/imports", string(body))
	if imported.Code != http.StatusOK || !strings.Contains(imported.Body.String(), `"synthetic_only":true`) {
		t.Fatalf("standard API Paperless import = %d %s, want synthetic-only copy", imported.Code, imported.Body.String())
	}
	disconnected := post(paperlessSyntheticPilotBasePath+"/disconnect", `{}`)
	if disconnected.Code != http.StatusOK || !strings.Contains(disconnected.Body.String(), "retains imported synthetic document copies") {
		t.Fatalf("standard API Paperless disconnect = %d %s, want retained-copy disclosure", disconnected.Code, disconnected.Body.String())
	}
}

func TestPaperlessSyntheticChangeSyncRequiresSubscriptionAndReturnsOnlyWakeReceipt(t *testing.T) {
	handler := newTestHandler().(*closeableHandler).api
	mux := http.NewServeMux()
	registerAPIRoutes(mux, handler)
	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, localWriteRequest(http.MethodPost, path, body))
		return recorder
	}

	connected := post(paperlessSyntheticPilotBasePath+"/connect", `{"synthetic_only_confirmed":true}`)
	if connected.Code != http.StatusOK {
		t.Fatalf("connect synthetic fixture = %d %s", connected.Code, connected.Body.String())
	}
	unknownFields := post(paperlessSyntheticPilotBasePath+"/sync-changes", `{"document_id":"caller-selected"}`)
	if unknownFields.Code != http.StatusBadRequest {
		t.Fatalf("sync with caller-selected document = %d %s, want client fields rejected", unknownFields.Code, unknownFields.Body.String())
	}
	unsubscribed := post(paperlessSyntheticPilotBasePath+"/sync-changes", `{}`)
	if unsubscribed.Code != http.StatusConflict || !strings.Contains(unsubscribed.Body.String(), "no document change event was created") {
		t.Fatalf("sync without explicit subscriber = %d %s, want no-read conflict", unsubscribed.Code, unsubscribed.Body.String())
	}

	updated := httptest.NewRecorder()
	mux.ServeHTTP(updated, localWriteRequest(http.MethodPut, "/api/v1/agents/commitments-reviewer/subscriptions", `{"subscriptions":["source.snapshot_comparison.changed"]}`))
	if updated.Code != http.StatusOK {
		t.Fatalf("subscribe to source-change events = %d %s", updated.Code, updated.Body.String())
	}
	first := post(paperlessSyntheticPilotBasePath+"/sync-changes", `{}`)
	if first.Code != http.StatusOK {
		t.Fatalf("sync subscribed synthetic change = %d %s", first.Code, first.Body.String())
	}
	var receipt connectors.PaperlessChangeSyncReceipt
	if err := json.Unmarshal(first.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode synthetic change receipt: %v", err)
	}
	if receipt.Mode != "metadata_only_source_change" || receipt.Accepted != 1 || receipt.Duplicates != 0 || len(receipt.Events) != 1 ||
		receipt.Events[0].WakeCount != 1 || receipt.Events[0].Duplicate || !receipt.Connector.SessionOnly || receipt.Connector.CredentialsLoaded {
		t.Fatalf("unexpected metadata-only change receipt: %+v", receipt)
	}
	if strings.Contains(first.Body.String(), "Café technicians") || strings.Contains(first.Body.String(), "Synthetic Café rate policy") || strings.Contains(first.Body.String(), "paperless-synthetic-cafe-policy") {
		t.Fatalf("change receipt leaked synthetic document details: %s", first.Body.String())
	}
	second := post(paperlessSyntheticPilotBasePath+"/sync-changes", `{}`)
	if second.Code != http.StatusOK || strings.Contains(second.Body.String(), "Café technicians") {
		t.Fatalf("repeat synthetic change sync = %d %s", second.Code, second.Body.String())
	}
	var repeat connectors.PaperlessChangeSyncReceipt
	if err := json.Unmarshal(second.Body.Bytes(), &repeat); err != nil {
		t.Fatalf("decode repeated synthetic change receipt: %v", err)
	}
	if repeat.Accepted != 0 || len(repeat.Events) != 0 || !repeat.Connector.CursorAvailable {
		t.Fatalf("repeat sync should retain its cursor without creating another wake: %+v", repeat)
	}
}

func TestPaperlessSyntheticPilotAPIReviewsImportsChangesAndRetainsCopiesOnDisconnect(t *testing.T) {
	handler := newTestHandler().(*closeableHandler).api
	mux := http.NewServeMux()
	handler.registerPaperlessSyntheticPilotRoutes(mux)
	get := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, localWriteRequest(http.MethodGet, path, ""))
		return recorder
	}
	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, localWriteRequest(http.MethodPost, path, body))
		return recorder
	}
	const statusPath = paperlessSyntheticPilotBasePath
	const connectPath = paperlessSyntheticPilotBasePath + "/connect"
	const disconnectPath = paperlessSyntheticPilotBasePath + "/disconnect"
	const importPath = paperlessSyntheticPilotBasePath + "/imports"

	initial := get(statusPath)
	if initial.Code != http.StatusOK {
		t.Fatalf("GET Paperless fixture status = %d, want %d: %s", initial.Code, http.StatusOK, initial.Body.String())
	}
	var initialSnapshot connectors.PaperlessPilotSnapshot
	if err := json.Unmarshal(initial.Body.Bytes(), &initialSnapshot); err != nil {
		t.Fatalf("decode initial Paperless fixture status: %v", err)
	}
	if initialSnapshot.Connector.State != connectors.StateDisconnected || initialSnapshot.ProviderContacted || initialSnapshot.ProviderWritesEnabled ||
		initialSnapshot.CopyRetention != connectors.PaperlessCopyRetention || !strings.Contains(initialSnapshot.CopyDisclosure, "retains imported synthetic document copies") {
		t.Fatalf("initial Paperless fixture status = %+v, want disconnected, synthetic-only, and explicit retained-copy disclosure", initialSnapshot)
	}

	unconfirmed := post(connectPath, `{"synthetic_only_confirmed":false}`)
	if unconfirmed.Code != http.StatusBadRequest || !strings.Contains(unconfirmed.Body.String(), "confirm the synthetic Paperless fixture") {
		t.Fatalf("POST Paperless connect without consent = %d %s, want explicit synthetic-only refusal", unconfirmed.Code, unconfirmed.Body.String())
	}
	connected := post(connectPath, `{"synthetic_only_confirmed":true}`)
	if connected.Code != http.StatusOK || !strings.Contains(connected.Body.String(), `"connected_synthetic"`) || strings.Contains(connected.Body.String(), `"credentials_loaded":true`) {
		t.Fatalf("POST Paperless connect with consent = %d %s, want connected synthetic session without credentials", connected.Code, connected.Body.String())
	}

	documentsResponse := get(paperlessSyntheticPilotBasePath + "/documents")
	if documentsResponse.Code != http.StatusOK {
		t.Fatalf("GET Paperless documents = %d, want %d: %s", documentsResponse.Code, http.StatusOK, documentsResponse.Body.String())
	}
	var documentList struct {
		Documents []connectors.PaperlessDocumentSummary `json:"documents"`
	}
	if err := json.Unmarshal(documentsResponse.Body.Bytes(), &documentList); err != nil {
		t.Fatalf("decode Paperless document list: %v", err)
	}
	if len(documentList.Documents) != 2 || len(documentList.Documents[0].Versions) == 0 {
		t.Fatalf("Paperless document list = %+v, want fixed synthetic documents with versions", documentList)
	}

	previewPath := paperlessSyntheticPilotBasePath + "/documents/paperless-synthetic-cafe-policy/versions/v1"
	previewResponse := get(previewPath)
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("GET Paperless V1 preview = %d, want %d: %s", previewResponse.Code, http.StatusOK, previewResponse.Body.String())
	}
	var preview connectors.PaperlessSelectionPreview
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode Paperless V1 preview: %v", err)
	}
	if preview.SourceSHA256 == "" || preview.ByteLength != len([]byte(preview.SourceText)) || preview.Trust != "untrusted_synthetic_document" ||
		string([]byte(preview.SourceText)[preview.PassageStartByte:preview.PassageEndByte]) != preview.PassageQuote {
		t.Fatalf("Paperless V1 preview = %+v, want exact UTF-8-bound source and passage", preview)
	}
	importRequest := connectors.PaperlessImportRequest{
		DocumentID: preview.DocumentID, VersionID: preview.VersionID, ExpectedSourceSHA256: preview.SourceSHA256,
		PassageStartByte: preview.PassageStartByte, PassageEndByte: preview.PassageEndByte,
		PassageQuote: preview.PassageQuote, ConfirmSyntheticOnly: true,
	}
	encodedImport, err := json.Marshal(importRequest)
	if err != nil {
		t.Fatalf("encode Paperless V1 import request: %v", err)
	}
	v1Import := post(importPath, string(encodedImport))
	if v1Import.Code != http.StatusOK || strings.Contains(v1Import.Body.String(), `"fixture_only":false`) {
		t.Fatalf("POST Paperless V1 import = %d %s, want synthetic fixture import and fixture-only approval", v1Import.Code, v1Import.Body.String())
	}

	v1Replay := post(importPath, string(encodedImport))
	if v1Replay.Code != http.StatusOK || !strings.Contains(v1Replay.Body.String(), `"duplicate":true`) {
		t.Fatalf("POST Paperless V1 replay = %d %s, want idempotent duplicate receipt", v1Replay.Code, v1Replay.Body.String())
	}

	v2PreviewResponse := get(paperlessSyntheticPilotBasePath + "/documents/paperless-synthetic-cafe-policy/versions/v2")
	if v2PreviewResponse.Code != http.StatusOK {
		t.Fatalf("GET Paperless V2 preview = %d, want %d: %s", v2PreviewResponse.Code, http.StatusOK, v2PreviewResponse.Body.String())
	}
	var v2Preview connectors.PaperlessSelectionPreview
	if err := json.Unmarshal(v2PreviewResponse.Body.Bytes(), &v2Preview); err != nil {
		t.Fatalf("decode Paperless V2 preview: %v", err)
	}
	v2Request := connectors.PaperlessImportRequest{
		DocumentID: v2Preview.DocumentID, VersionID: v2Preview.VersionID, ExpectedSourceSHA256: v2Preview.SourceSHA256,
		PassageStartByte: v2Preview.PassageStartByte, PassageEndByte: v2Preview.PassageEndByte,
		PassageQuote: v2Preview.PassageQuote, ConfirmSyntheticOnly: true,
	}
	encodedV2, err := json.Marshal(v2Request)
	if err != nil {
		t.Fatalf("encode Paperless V2 import request: %v", err)
	}
	v2Import := post(importPath, string(encodedV2))
	if v2Import.Code != http.StatusOK {
		t.Fatalf("POST Paperless V2 import = %d, want %d: %s", v2Import.Code, http.StatusOK, v2Import.Body.String())
	}
	var v2Receipt connectors.PaperlessImportReceipt
	if err := json.Unmarshal(v2Import.Body.Bytes(), &v2Receipt); err != nil {
		t.Fatalf("decode Paperless V2 import receipt: %v", err)
	}
	dependentID := "synthetic-paperless-approval-paperless-synthetic-cafe-policy-v1"
	if len(v2Receipt.InvalidatedApprovalIDs) != 1 || v2Receipt.InvalidatedApprovalIDs[0] != dependentID || len(v2Receipt.Snapshot.ImportedCopies) != 2 {
		t.Fatalf("Paperless V2 import receipt = %+v, want only its V1 dependent approval invalidated and both versions retained", v2Receipt)
	}
	if len(v2Receipt.Snapshot.ApprovalPreviews) != 1 || v2Receipt.Snapshot.ApprovalPreviews[0].Status != "stale" || !v2Receipt.Snapshot.ApprovalPreviews[0].FixtureOnly {
		t.Fatalf("Paperless V2 approvals = %+v, want one stale synthetic fixture-only approval", v2Receipt.Snapshot.ApprovalPreviews)
	}

	disconnected := post(disconnectPath, `{}`)
	if disconnected.Code != http.StatusOK {
		t.Fatalf("POST Paperless disconnect = %d, want %d: %s", disconnected.Code, http.StatusOK, disconnected.Body.String())
	}
	var disconnectedSnapshot connectors.PaperlessPilotSnapshot
	if err := json.Unmarshal(disconnected.Body.Bytes(), &disconnectedSnapshot); err != nil {
		t.Fatalf("decode disconnected Paperless fixture status: %v", err)
	}
	if disconnectedSnapshot.Connector.State != connectors.StateDisconnected || len(disconnectedSnapshot.ImportedCopies) != 2 ||
		!strings.Contains(disconnectedSnapshot.CopyDisclosure, "does not delete the Paperless-side fixture") || disconnectedSnapshot.ProviderContacted || disconnectedSnapshot.ProviderWritesEnabled {
		t.Fatalf("Paperless disconnect result = %+v, want disconnected with both synthetic copies retained and clear no-delete disclosure", disconnectedSnapshot)
	}
	blockedPreview := get(previewPath)
	if blockedPreview.Code != http.StatusConflict || !strings.Contains(blockedPreview.Body.String(), "connect the synthetic Paperless fixture") {
		t.Fatalf("GET Paperless preview after disconnect = %d %s, want disconnected refusal", blockedPreview.Code, blockedPreview.Body.String())
	}
}

func TestPaperlessSyntheticPilotAPIRejectsStaleOrUnreviewedImportWithoutCopy(t *testing.T) {
	handler := newTestHandler().(*closeableHandler).api
	mux := http.NewServeMux()
	handler.registerPaperlessSyntheticPilotRoutes(mux)
	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, localWriteRequest(http.MethodPost, path, body))
		return recorder
	}
	if got := post(paperlessSyntheticPilotBasePath+"/connect", `{"synthetic_only_confirmed":true}`); got.Code != http.StatusOK {
		t.Fatalf("connect fixture = %d %s, want %d", got.Code, got.Body.String(), http.StatusOK)
	}
	previewRecorder := httptest.NewRecorder()
	previewPath := paperlessSyntheticPilotBasePath + "/documents/paperless-synthetic-cafe-policy/versions/v1"
	mux.ServeHTTP(previewRecorder, localWriteRequest(http.MethodGet, previewPath, ""))
	if previewRecorder.Code != http.StatusOK {
		t.Fatalf("GET Paperless V1 preview = %d %s, want %d", previewRecorder.Code, previewRecorder.Body.String(), http.StatusOK)
	}
	var preview connectors.PaperlessSelectionPreview
	if err := json.Unmarshal(previewRecorder.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode Paperless V1 preview: %v", err)
	}
	validRequest := connectors.PaperlessImportRequest{
		DocumentID: preview.DocumentID, VersionID: preview.VersionID, ExpectedSourceSHA256: preview.SourceSHA256,
		PassageStartByte: preview.PassageStartByte, PassageEndByte: preview.PassageEndByte,
		PassageQuote: preview.PassageQuote, ConfirmSyntheticOnly: true,
	}
	wrongDigest := validRequest
	wrongDigest.ExpectedSourceSHA256 = strings.Repeat("a", 64)
	wrongDigestBody, err := json.Marshal(wrongDigest)
	if err != nil {
		t.Fatalf("encode Paperless stale digest request: %v", err)
	}
	unconfirmed := validRequest
	unconfirmed.ConfirmSyntheticOnly = false
	unconfirmedBody, err := json.Marshal(unconfirmed)
	if err != nil {
		t.Fatalf("encode Paperless unconfirmed request: %v", err)
	}
	validBody, err := json.Marshal(validRequest)
	if err != nil {
		t.Fatalf("encode Paperless exact selection request: %v", err)
	}
	for _, test := range []struct {
		name string
		body string
		want int
	}{
		{name: "wrong source digest", body: string(wrongDigestBody), want: http.StatusConflict},
		{name: "missing synthetic confirmation", body: string(unconfirmedBody), want: http.StatusBadRequest},
		{name: "unexpected real-account field", body: strings.TrimSuffix(string(validBody), "}") + `,"account":"real"}`, want: http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := post(paperlessSyntheticPilotBasePath+"/imports", test.body)
			if recorder.Code != test.want {
				t.Errorf("POST invalid Paperless import status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
	status := httptest.NewRecorder()
	mux.ServeHTTP(status, localWriteRequest(http.MethodGet, paperlessSyntheticPilotBasePath, ""))
	var snapshot connectors.PaperlessPilotSnapshot
	if err := json.Unmarshal(status.Body.Bytes(), &snapshot); err != nil {
		t.Fatalf("decode Paperless fixture status after refused imports: %v", err)
	}
	if len(snapshot.ImportedCopies) != 0 || len(snapshot.ApprovalPreviews) != 0 {
		t.Fatalf("Paperless fixture state after refused imports = %+v, want no copy or approval mutation", snapshot)
	}
}

func TestPaperlessSyntheticPilotUnavailableInitializationFailsClosed(t *testing.T) {
	handler := newTestHandler().(*closeableHandler).api
	handler.wakes = nil
	mux := http.NewServeMux()
	handler.registerPaperlessSyntheticPilotRoutes(mux)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, localWriteRequest(http.MethodGet, paperlessSyntheticPilotBasePath, ""))
	if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(recorder.Body.String(), "synthetic Paperless fixture is unavailable") {
		t.Fatalf("GET Paperless fixture with missing coordinator = %d %s, want fail-closed unavailable response", recorder.Code, recorder.Body.String())
	}
}
