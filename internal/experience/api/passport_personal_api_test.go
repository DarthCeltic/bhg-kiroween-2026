package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

// fakePassportPersonalStore exercises the HTTP integration contract only. It
// does not qualify the SQLCipher, service identity, or Windows process boundary.
type fakePassportPersonalStore struct {
	status            privatepersonal.Status
	snapshot          privatepersonal.Snapshot
	createCalls       int
	createErr         error
	readbackErr       error
	lastCreateInput   agentcontext.ContinuityInput
	lastExpectedID    string
	lastExpectedRev   uint64
	lastForgetItemID  string
	lastForgetSource  string
	forgetSourceCalls int
	forgetSourceErr   error
	onForgetSource    func(string)
	createJournal     map[string]fakePassportCreateJournalEntry
}

type fakePassportCreateJournalEntry struct {
	requestSHA string
	item       agentcontext.ContinuityItem
	revision   uint64
}

func (f *fakePassportPersonalStore) Status(context.Context) (privatepersonal.Status, error) {
	return f.status, nil
}

func (f *fakePassportPersonalStore) Snapshot(context.Context) (privatepersonal.Snapshot, error) {
	if f.readbackErr != nil {
		return privatepersonal.Snapshot{}, f.readbackErr
	}
	return clonePassportSnapshot(f.snapshot), nil
}

func (f *fakePassportPersonalStore) CreateBound(_ context.Context, expectedStoreID string, expectedRevision uint64, input agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error) {
	f.createCalls++
	f.lastCreateInput = input
	f.lastExpectedID = expectedStoreID
	f.lastExpectedRev = expectedRevision
	if f.createErr != nil {
		return agentcontext.ContinuityItem{}, f.snapshot.Revision, f.createErr
	}
	if expectedStoreID != f.snapshot.StoreID {
		return agentcontext.ContinuityItem{}, f.snapshot.Revision, privatepersonal.ErrStoreMismatch
	}
	if expectedRevision != f.snapshot.Revision {
		return agentcontext.ContinuityItem{}, f.snapshot.Revision, agentcontext.ErrContinuityStale
	}
	core := agentcontext.NewContinuityStore()
	item, err := core.Create(input)
	if err != nil {
		return agentcontext.ContinuityItem{}, f.snapshot.Revision, err
	}
	f.snapshot.Revision++
	f.snapshot.Items = append([]agentcontext.ContinuityItem{item}, f.snapshot.Items...)
	return clonePassportItem(item), f.snapshot.Revision, nil
}

func (f *fakePassportPersonalStore) CreateGmailContextOnce(ctx context.Context, expectedStoreID string, expectedRevision uint64, key, requestSHA string, input agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, bool, error) {
	if item, revision, found, err := f.ReplayGmailContextCreate(ctx, expectedStoreID, key, requestSHA); err != nil || found {
		return item, revision, found, err
	}
	item, revision, err := f.CreateBound(ctx, expectedStoreID, expectedRevision, input)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, false, err
	}
	if f.createJournal == nil {
		f.createJournal = make(map[string]fakePassportCreateJournalEntry)
	}
	f.createJournal[key] = fakePassportCreateJournalEntry{requestSHA: requestSHA, item: clonePassportItem(item), revision: revision}
	return item, revision, false, nil
}

func (f *fakePassportPersonalStore) ReplayGmailContextCreate(_ context.Context, expectedStoreID, key, requestSHA string) (agentcontext.ContinuityItem, uint64, bool, error) {
	if expectedStoreID != f.snapshot.StoreID {
		return agentcontext.ContinuityItem{}, f.snapshot.Revision, false, privatepersonal.ErrStoreMismatch
	}
	saved, ok := f.createJournal[key]
	if !ok {
		return agentcontext.ContinuityItem{}, f.snapshot.Revision, false, nil
	}
	if saved.requestSHA != requestSHA {
		return agentcontext.ContinuityItem{}, f.snapshot.Revision, false, privatepersonal.ErrGmailPassportKeyConflict
	}
	for _, current := range f.snapshot.Items {
		if current.ID == saved.item.ID && samePassportVersion(current, saved.item) {
			return clonePassportItem(saved.item), saved.revision, true, nil
		}
	}
	return agentcontext.ContinuityItem{}, f.snapshot.Revision, false, privatepersonal.ErrGmailPassportReplayStale
}

func (f *fakePassportPersonalStore) Revise(_ context.Context, expectedStoreID string, expectedRevision uint64, itemID string, input agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	if expectedStoreID != f.snapshot.StoreID {
		return agentcontext.ContinuityItem{}, f.snapshot.Revision, privatepersonal.ErrStoreMismatch
	}
	if expectedRevision != f.snapshot.Revision {
		return agentcontext.ContinuityItem{}, f.snapshot.Revision, agentcontext.ErrContinuityStale
	}
	for index := range f.snapshot.Items {
		item := &f.snapshot.Items[index]
		if item.ID != itemID {
			continue
		}
		if len(item.Versions) == 0 {
			return agentcontext.ContinuityItem{}, f.snapshot.Revision, agentcontext.ErrContinuityInvalid
		}
		previous := item.Versions[len(item.Versions)-1]
		provenance := previous.Provenance
		if provenance != nil {
			copy := *provenance
			copy.ReviewState = "owner_corrected"
			provenance = &copy
		}
		item.Versions = append(item.Versions, agentcontext.ContinuityVersion{
			Number: len(item.Versions) + 1, Title: strings.TrimSpace(input.Title), Body: strings.TrimSpace(input.Body),
			Topic: previous.Topic, ValidFrom: previous.ValidFrom, ValidUntil: previous.ValidUntil,
			SavedAt: time.Now().UTC(), Provenance: provenance,
		})
		f.snapshot.Revision++
		return clonePassportItem(*item), f.snapshot.Revision, nil
	}
	return agentcontext.ContinuityItem{}, f.snapshot.Revision, agentcontext.ErrContinuityNotFound
}

func (f *fakePassportPersonalStore) Forget(_ context.Context, expectedStoreID string, expectedRevision uint64, itemID string, expectedVersion int) (privatepersonal.ForgetResult, error) {
	f.lastForgetItemID = itemID
	if expectedStoreID != f.snapshot.StoreID {
		return privatepersonal.ForgetResult{}, privatepersonal.ErrStoreMismatch
	}
	if expectedRevision != f.snapshot.Revision {
		return privatepersonal.ForgetResult{}, agentcontext.ErrContinuityStale
	}
	for index, item := range f.snapshot.Items {
		if item.ID != itemID {
			continue
		}
		if len(item.Versions) == 0 || item.Versions[len(item.Versions)-1].Number != expectedVersion {
			return privatepersonal.ForgetResult{}, agentcontext.ErrContinuityStale
		}
		f.snapshot.Items = append(f.snapshot.Items[:index], f.snapshot.Items[index+1:]...)
		f.snapshot.Revision++
		return privatepersonal.ForgetResult{ItemID: itemID, Removed: true, AbsentFromStore: true, Revision: f.snapshot.Revision, Erasure: agentcontext.ContinuityForgetErasure}, nil
	}
	return privatepersonal.ForgetResult{}, agentcontext.ErrContinuityNotFound
}

func (f *fakePassportPersonalStore) ForgetCapturedGmailSource(_ context.Context, expectedStoreID string, expectedRevision uint64, ownerID, accountFingerprint, sourceRef string) (privatepersonal.GmailSourceForgetResult, error) {
	f.forgetSourceCalls++
	f.lastForgetSource = sourceRef
	if f.forgetSourceErr != nil {
		return privatepersonal.GmailSourceForgetResult{}, f.forgetSourceErr
	}
	if expectedStoreID != f.snapshot.StoreID {
		return privatepersonal.GmailSourceForgetResult{}, privatepersonal.ErrStoreMismatch
	}
	if expectedRevision != f.snapshot.Revision {
		return privatepersonal.GmailSourceForgetResult{}, agentcontext.ErrContinuityStale
	}
	if ownerID == "" || accountFingerprint == "" || sourceRef == "" {
		return privatepersonal.GmailSourceForgetResult{}, agentcontext.ErrContinuityInvalid
	}
	itemsRemoved, versionsRemoved := 0, 0
	kept := make([]agentcontext.ContinuityItem, 0, len(f.snapshot.Items))
	for _, item := range f.snapshot.Items {
		matched := 0
		for _, version := range item.Versions {
			if version.Provenance != nil && version.Provenance.SourceKind == "gmail" && version.Provenance.SourceRef == sourceRef {
				matched++
			}
		}
		if matched == 0 {
			kept = append(kept, item)
			continue
		}
		if matched != len(item.Versions) {
			return privatepersonal.GmailSourceForgetResult{}, &privatepersonal.GmailSourceForgetConflictError{ContinuityItemID: item.ID}
		}
		itemsRemoved++
		versionsRemoved += matched
	}
	f.snapshot.Items = kept
	f.snapshot.Revision++
	if f.onForgetSource != nil {
		f.onForgetSource(sourceRef)
	}
	return privatepersonal.GmailSourceForgetResult{
		SourceRef: sourceRef, SourceRemoved: true, SourceAbsentFromActiveStore: true,
		ContinuityVersionsRemoved: versionsRemoved, ContinuityItemsRemoved: itemsRemoved,
		Revision: f.snapshot.Revision, Scope: "active_store_only", ProviderMessageDeleted: false,
		BackupClaim: "not_managed_or_verified", ErasureClaim: "not_securely_erased",
	}, nil
}

func newPassportAPITestHandler(t *testing.T, service *fakeGmailService, store *fakePassportPersonalStore, owner gmail.OwnerSession) http.Handler {
	t.Helper()
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := newGmailAPITestHandler(t, true, service, sessions)
	if store != nil {
		if err := ConfigurePassportAPI(handler, store, owner.OwnerID); err != nil {
			t.Fatalf("ConfigurePassportAPI() error = %v, want nil", err)
		}
	}
	return handler
}

func TestPassportStatusExplainsUnavailableProtectedStore(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	handler := newPassportAPITestHandler(t, &fakeGmailService{accountErr: gmail.ErrNotConnected}, nil, owner)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/passport/data/status", ""))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"state":"unavailable"`) ||
		!strings.Contains(response.Body.String(), `"context_available":false`) || !strings.Contains(response.Body.String(), "did not save personal context") {
		t.Fatalf("GET Passport status = %d %s, want an explicit unavailable state", response.Code, response.Body.String())
	}
}

func TestPassportGmailSaveFailsClosedWhenStoreUnqualified(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	service := &fakeGmailService{}
	store := &fakePassportPersonalStore{
		status:   privatepersonal.Status{State: "synthetic-only-unqualified", RealDataImportAllowed: false, Reason: "test database is not qualified"},
		snapshot: privatepersonal.Snapshot{StoreID: "pp-test-store", Revision: 1},
	}
	handler := newPassportAPITestHandler(t, service, store, owner)
	body := `{"title":"Synthetic preference","body":"Use short updates.","start_byte":0,"end_byte":5,"quote":"short","confirm_exact_passage":true}`
	request := localWriteRequest(http.MethodPost, "/api/v1/passport/context/gmail/source-1/message-1", body)
	request.Header.Set("If-Match", passportItemsETag(store.snapshot.StoreID, store.snapshot.Revision))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "not qualified") || store.createCalls != 0 || service.readSourceRef != "" {
		t.Fatalf("POST Passport Gmail context = %d %s, creates=%d reads=%q; want fail closed before source or store access", response.Code, response.Body.String(), store.createCalls, service.readSourceRef)
	}
}

func TestPassportGmailSaveBindsExactMessagePassageAndReadsBack(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	const messageBody = "We agreed to keep the on-call shift at 4 hours."
	quote := "on-call shift at 4 hours"
	start := strings.Index(messageBody, quote)
	threadDigest := strings.Repeat("a", 64)
	messageDigest := sha256.Sum256([]byte(messageBody))
	accountFingerprint := strings.Repeat("f", 64)
	service := &fakeGmailService{
		listSources: []gmail.StoredSourceSummary{{
			SourceRef: "source-1", AccountFingerprint: accountFingerprint, SHA256: threadDigest,
			RetrievedAt: time.Date(2026, 11, 3, 20, 0, 0, 0, time.UTC), ByteLength: 128, MessageCount: 1,
		}},
		readSource: gmail.CapturedThread{SourceRef: "source-1", SHA256: threadDigest, Messages: []gmail.MessageView{{
			MessageRef: "gm-msg-" + strings.Repeat("b", 64), BodyText: messageBody,
		}}},
	}
	store := &fakePassportPersonalStore{
		status:   privatepersonal.Status{State: "test-contract-only", RealDataImportAllowed: true},
		snapshot: privatepersonal.Snapshot{StoreID: "pp-test-store", Revision: 7},
	}
	handler := newPassportAPITestHandler(t, service, store, owner)
	requestBody, err := json.Marshal(gmailContextSaveRequest{
		Title: "Shift length", Body: "The on-call shift is four hours.",
		StartByte: start, EndByte: start + len(quote), Quote: quote, ConfirmExactPassage: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := localWriteRequest(http.MethodPost, "/api/v1/passport/context/gmail/source-1/gm-msg-"+strings.Repeat("b", 64), string(requestBody))
	request.Header.Set("If-Match", passportItemsETag(store.snapshot.StoreID, store.snapshot.Revision))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"readback_verified":true`) {
		t.Fatalf("POST Passport Gmail context = %d %s, want created item with readback proof", response.Code, response.Body.String())
	}
	if store.createCalls != 1 || store.lastExpectedID != "pp-test-store" || store.lastExpectedRev != 7 || service.readSourceRef != "source-1" || service.readOwner != owner || service.readFingerprint != accountFingerprint {
		t.Fatalf("save bindings: creates=%d store=%q/%d source=%q owner=%#v fingerprint=%q", store.createCalls, store.lastExpectedID, store.lastExpectedRev, service.readSourceRef, service.readOwner, service.readFingerprint)
	}
	provenance := store.lastCreateInput.Provenance
	if provenance == nil || provenance.SourceKind != "gmail" || provenance.SourceRef != "source-1" || provenance.SourceID != "source-1" ||
		provenance.MessageRef != "gm-msg-"+strings.Repeat("b", 64) || provenance.SourceSHA256 != threadDigest || provenance.MessageSHA256 != hex.EncodeToString(messageDigest[:]) ||
		provenance.StartByte != start || provenance.EndByte != start+len(quote) || provenance.QuoteSHA256 != sha256Hex([]byte(quote)) ||
		provenance.CaptureMode != "owner_selected" || provenance.ReviewState != "owner_reviewed" {
		t.Fatalf("saved context provenance = %+v, want exact owner-reviewed message/source span", provenance)
	}
}

func TestPassportGmailManualSaveReplaysOneExactItemAndRejectsChangedPayloadKey(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-synthetic", SessionID: "session-synthetic"}
	const messageBody = "Synthetic exact passage for Passport review."
	const quote = "exact passage"
	start := strings.Index(messageBody, quote)
	service := &fakeGmailService{
		listSources: []gmail.StoredSourceSummary{{
			SourceRef: "source-synthetic", AccountFingerprint: strings.Repeat("f", 64), SHA256: strings.Repeat("a", 64),
			RetrievedAt: time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC), ByteLength: 96, MessageCount: 1,
		}},
		readSource: gmail.CapturedThread{SourceRef: "source-synthetic", SHA256: strings.Repeat("a", 64),
			Messages: []gmail.MessageView{{MessageRef: "message-synthetic", BodyText: messageBody}}},
	}
	store := &fakePassportPersonalStore{
		status:   privatepersonal.Status{State: "qualified-synthetic-test-only", RealDataImportAllowed: true},
		snapshot: privatepersonal.Snapshot{StoreID: "pp-synthetic-test-store", Revision: 7},
	}
	handler := newPassportAPITestHandler(t, service, store, owner)
	base := "/api/v1/passport/context/gmail/source-synthetic/message-synthetic"
	requestBody, err := json.Marshal(gmailContextSaveRequest{
		Title: "Synthetic context", Body: "Owner-reviewed synthetic wording.",
		StartByte: start, EndByte: start + len(quote), Quote: quote, ConfirmExactPassage: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	requestSHA := gmailPassportCreateRequestSHA(store.snapshot.StoreID, owner.OwnerID, service.listSources[0].AccountFingerprint,
		"source-synthetic", service.readSource.SHA256,
		"message-synthetic", sha256Hex([]byte(messageBody)), gmailContextSaveRequest{
			Title: "Synthetic context", Body: "Owner-reviewed synthetic wording.",
			StartByte: start, EndByte: start + len(quote), Quote: quote, ConfirmExactPassage: true,
		})
	post := func(body []byte, etag, key string) *httptest.ResponseRecorder {
		t.Helper()
		request := localWriteRequest(http.MethodPost, base, string(body))
		request.Header.Set("If-Match", etag)
		if key != "" {
			request.Header.Set("Idempotency-Key", key)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	initialETag := passportItemsETag(store.snapshot.StoreID, store.snapshot.Revision)
	first := post(requestBody, initialETag, "")
	var firstResult passportContextMutationResponse
	if first.Code != http.StatusCreated || json.Unmarshal(first.Body.Bytes(), &firstResult) != nil ||
		!firstResult.ReadbackVerified || firstResult.Replayed || firstResult.Item.ID == "" || firstResult.Revision != 8 {
		t.Fatalf("first synthetic create = %d %s; want exact item at revision 8", first.Code, first.Body.String())
	}
	for _, etag := range []string{initialETag, passportItemsETag(store.snapshot.StoreID, store.snapshot.Revision)} {
		replay := post(requestBody, etag, "")
		var repeated passportContextMutationResponse
		if replay.Code != http.StatusOK || json.Unmarshal(replay.Body.Bytes(), &repeated) != nil || !repeated.Replayed ||
			!repeated.ReadbackVerified || repeated.Item.ID != firstResult.Item.ID || repeated.Revision != firstResult.Revision ||
			replay.Header().Get("ETag") != passportItemsETag(store.snapshot.StoreID, store.snapshot.Revision) {
			t.Fatalf("same-key synthetic replay = %d %s; want original exact item/revision", replay.Code, replay.Body.String())
		}
	}
	changedBody, err := json.Marshal(gmailContextSaveRequest{
		Title: "Synthetic context", Body: "Changed owner wording.",
		StartByte: start, EndByte: start + len(quote), Quote: quote, ConfirmExactPassage: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	conflict := post(changedBody, passportItemsETag(store.snapshot.StoreID, store.snapshot.Revision), requestSHA)
	if conflict.Code != http.StatusConflict || !strings.Contains(conflict.Body.String(), "different reviewed content") {
		t.Fatalf("changed-payload key reuse = %d %s; want 409 without another item", conflict.Code, conflict.Body.String())
	}
	if store.createCalls != 1 || store.snapshot.Revision != 8 || len(store.snapshot.Items) != 1 ||
		service.readSourceCalls != 4 || service.disconnectCalls != 0 || service.capturedHandle != "" || service.startOwner != (gmail.OwnerSession{}) {
		t.Fatalf("idempotent route side effects: creates=%d revision=%d items=%d source reads=%d disconnects=%d captures=%q OAuth owner=%+v; want one local create, local reads only", store.createCalls, store.snapshot.Revision, len(store.snapshot.Items), service.readSourceCalls, service.disconnectCalls, service.capturedHandle, service.startOwner)
	}
}

func TestPassportGmailSaveRetainsOwnerReviewedModelProvenance(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	const messageBody = "We agreed to keep the on-call shift at 4 hours."
	quote := "on-call shift at 4 hours"
	start := strings.Index(messageBody, quote)
	threadDigest := strings.Repeat("a", 64)
	model := learning.Model{Name: "synthetic-qwen", Digest: strings.Repeat("d", 64)}
	service := &fakeGmailService{
		listSources: []gmail.StoredSourceSummary{{SourceRef: "source-1", AccountFingerprint: strings.Repeat("f", 64), SHA256: threadDigest, RetrievedAt: time.Now().UTC(), ByteLength: 128, MessageCount: 1}},
		readSource:  gmail.CapturedThread{SourceRef: "source-1", SHA256: threadDigest, Messages: []gmail.MessageView{{MessageRef: "message-1", BodyText: messageBody}}},
	}
	store := &fakePassportPersonalStore{
		status:   privatepersonal.Status{State: "test-contract-only", RealDataImportAllowed: true},
		snapshot: privatepersonal.Snapshot{StoreID: "pp-test-store", Revision: 2},
	}
	handler := newPassportAPITestHandler(t, service, store, owner)
	api := handler.(*closeableHandler).api
	api.models = &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{model}}}
	input, err := gmailModelInput(service.readSource)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := api.grants.GrantForPurpose(gmailModelSourceID("source-1", threadDigest), digestGmailModelInput(input), model.Name, model.Digest, authority.LocalModelPurpose)
	if err != nil {
		t.Fatal(err)
	}
	requestBody, err := json.Marshal(gmailContextSaveRequest{
		Title: "Shift length", Body: "The shift is four hours.", StartByte: start, EndByte: start + len(quote), Quote: quote,
		ConfirmExactPassage: true, CaptureMode: "model_reviewed", ModelGrantID: grant.ID, ModelName: model.Name, ModelDigest: model.Digest,
		ModelProposedTitle: "Shift length", ModelProposedBody: "The on-call shift is 4 hours.",
	})
	if err != nil {
		t.Fatal(err)
	}
	keyDigest := sha256.Sum256([]byte("synthetic exact model-reviewed save"))
	key := hex.EncodeToString(keyDigest[:])
	post := func(target http.Handler, body []byte, etag, operationKey string) *httptest.ResponseRecorder {
		t.Helper()
		request := localWriteRequest(http.MethodPost, "/api/v1/passport/context/gmail/source-1/message-1", string(body))
		request.Header.Set("If-Match", etag)
		request.Header.Set("Idempotency-Key", operationKey)
		response := httptest.NewRecorder()
		target.ServeHTTP(response, request)
		return response
	}
	initialETag := passportItemsETag(store.snapshot.StoreID, store.snapshot.Revision)
	response := post(handler, requestBody, initialETag, key)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"readback_verified":true`) {
		t.Fatalf("POST model-reviewed Passport context = %d %s, want owner save with readback", response.Code, response.Body.String())
	}
	provenance := store.lastCreateInput.Provenance
	if provenance == nil || provenance.CaptureMode != "model_reviewed" || provenance.ReviewState != "owner_corrected" ||
		provenance.ModelName != model.Name || provenance.ModelDigest != model.Digest || provenance.ModelQualificationStatus != "not_qualified" ||
		provenance.SourceRef != "source-1" || provenance.MessageRef != "message-1" || provenance.QuoteSHA256 != sha256Hex([]byte(quote)) {
		t.Fatalf("saved model-assisted provenance = %+v, want exact source, correction and unqualified model identity", provenance)
	}
	if _, active := api.grants.Active(grant.ID); active {
		t.Fatal("model consent remains reusable after owner-reviewed Passport persistence")
	}
	restarted := newPassportAPITestHandler(t, service, store, owner)
	restartedAPI := restarted.(*closeableHandler).api
	restartedAPI.grants = nil
	restartedAPI.models = nil
	for _, etag := range []string{initialETag, passportItemsETag(store.snapshot.StoreID, store.snapshot.Revision)} {
		replayResponse := post(restarted, requestBody, etag, key)
		var replay passportContextMutationResponse
		if replayResponse.Code != http.StatusOK || json.Unmarshal(replayResponse.Body.Bytes(), &replay) != nil ||
			!replay.Replayed || !replay.ReadbackVerified || replay.Item.ID != store.snapshot.Items[0].ID ||
			replay.Revision != 3 || store.createCalls != 1 {
			t.Fatalf("replaying exact model-reviewed save after service restart = %d %s, creates=%d; want read-only original item/revision", replayResponse.Code, replayResponse.Body.String(), store.createCalls)
		}
	}
	store.status.RealDataImportAllowed = false
	unqualifiedReplay := post(restarted, requestBody, initialETag, key)
	if unqualifiedReplay.Code != http.StatusServiceUnavailable || store.createCalls != 1 {
		t.Fatalf("model-reviewed replay against unqualified store = %d %s, creates=%d; want no readback or write", unqualifiedReplay.Code, unqualifiedReplay.Body.String(), store.createCalls)
	}
	store.status.RealDataImportAllowed = true
	changed := gmailContextSaveRequest{
		Title: "Shift length", Body: "Changed owner wording must not reuse the key.", StartByte: start, EndByte: start + len(quote), Quote: quote,
		ConfirmExactPassage: true, CaptureMode: "model_reviewed", ModelGrantID: grant.ID, ModelName: model.Name, ModelDigest: model.Digest,
		ModelProposedTitle: "Shift length", ModelProposedBody: "The on-call shift is 4 hours.",
	}
	changedBody, err := json.Marshal(changed)
	if err != nil {
		t.Fatal(err)
	}
	conflict := post(restarted, changedBody, initialETag, key)
	if conflict.Code != http.StatusConflict || !strings.Contains(conflict.Body.String(), "different reviewed content") || store.createCalls != 1 {
		t.Fatalf("changed model owner wording under one key = %d %s, creates=%d; want conflict before any create", conflict.Code, conflict.Body.String(), store.createCalls)
	}
	newKeyDigest := sha256.Sum256([]byte("synthetic different model-reviewed key"))
	newKey := hex.EncodeToString(newKeyDigest[:])
	missingGrant := post(restarted, requestBody, passportItemsETag(store.snapshot.StoreID, store.snapshot.Revision), newKey)
	if missingGrant.Code != http.StatusServiceUnavailable || store.createCalls != 1 {
		t.Fatalf("new key after model grant consumption = %d %s, creates=%d; want no second create", missingGrant.Code, missingGrant.Body.String(), store.createCalls)
	}
	store.snapshot.Items = nil
	store.snapshot.Revision++
	stale := post(restarted, requestBody, initialETag, key)
	if stale.Code != http.StatusConflict || !strings.Contains(stale.Body.String(), "corrected or removed") || store.createCalls != 1 {
		t.Fatalf("tombstoned model-reviewed replay = %d %s, creates=%d; want stale denial without a new item", stale.Code, stale.Body.String(), store.createCalls)
	}
}

func TestPassportGmailModelReviewedRequestDigestBindsExactOwnerSourceAndProposal(t *testing.T) {
	args := []string{"pp-store", "owner-synthetic", strings.Repeat("f", 64), "source-synthetic", strings.Repeat("a", 64), "message-synthetic", strings.Repeat("b", 64)}
	request := gmailContextSaveRequest{
		Title: "Owner title", Body: "Owner wording", StartByte: 3, EndByte: 16, Quote: "exact passage", ConfirmExactPassage: true,
		CaptureMode: "model_reviewed", ModelGrantID: "grant-synthetic", ModelName: "local-synthetic",
		ModelDigest: strings.Repeat("d", 64), ModelProposedTitle: "Proposed title", ModelProposedBody: "Proposed wording",
	}
	digest := func(parts []string, value gmailContextSaveRequest) string {
		return gmailPassportCreateRequestSHA(parts[0], parts[1], parts[2], parts[3], parts[4], parts[5], parts[6], value)
	}
	baseline := digest(args, request)
	if len(baseline) != 64 {
		t.Fatalf("model request digest = %q, want SHA-256", baseline)
	}
	for index := range args {
		changed := append([]string(nil), args...)
		changed[index] += "-other"
		if digest(changed, request) == baseline {
			t.Fatalf("model request digest ignored binding field %d", index)
		}
	}
	for name, mutate := range map[string]func(*gmailContextSaveRequest){
		"owner title":      func(value *gmailContextSaveRequest) { value.Title += " changed" },
		"owner wording":    func(value *gmailContextSaveRequest) { value.Body += " changed" },
		"start byte":       func(value *gmailContextSaveRequest) { value.StartByte++ },
		"end byte":         func(value *gmailContextSaveRequest) { value.EndByte++ },
		"UTF-8 quote":      func(value *gmailContextSaveRequest) { value.Quote += " changed" },
		"capture mode":     func(value *gmailContextSaveRequest) { value.CaptureMode = "owner_selected" },
		"model grant":      func(value *gmailContextSaveRequest) { value.ModelGrantID += "-other" },
		"model name":       func(value *gmailContextSaveRequest) { value.ModelName += "-other" },
		"model digest":     func(value *gmailContextSaveRequest) { value.ModelDigest = strings.Repeat("e", 64) },
		"proposal title":   func(value *gmailContextSaveRequest) { value.ModelProposedTitle += " changed" },
		"proposal wording": func(value *gmailContextSaveRequest) { value.ModelProposedBody += " changed" },
	} {
		changed := request
		mutate(&changed)
		if digest(args, changed) == baseline {
			t.Errorf("model request digest ignored %s", name)
		}
	}
}

func TestPassportGmailModelAssistedSaveRejectsRevokedGrant(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	service := &fakeGmailService{
		listSources: []gmail.StoredSourceSummary{{SourceRef: "source-1", AccountFingerprint: strings.Repeat("f", 64), SHA256: strings.Repeat("a", 64), RetrievedAt: time.Now().UTC(), ByteLength: 64, MessageCount: 1}},
		readSource:  gmail.CapturedThread{SourceRef: "source-1", SHA256: strings.Repeat("a", 64), Messages: []gmail.MessageView{{MessageRef: "message-1", BodyText: "Synthetic reviewed passage."}}},
	}
	store := &fakePassportPersonalStore{status: privatepersonal.Status{State: "test-contract-only", RealDataImportAllowed: true}, snapshot: privatepersonal.Snapshot{StoreID: "pp-test-store", Revision: 1}}
	handler := newPassportAPITestHandler(t, service, store, owner)
	api := handler.(*closeableHandler).api
	model := learning.Model{Name: "synthetic-qwen", Digest: strings.Repeat("d", 64)}
	api.models = &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{model}}}
	input, err := gmailModelInput(service.readSource)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := api.grants.GrantForPurpose(gmailModelSourceID("source-1", service.readSource.SHA256), digestGmailModelInput(input), model.Name, model.Digest, authority.LocalModelPurpose)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.grants.Revoke(grant.ID); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(gmailContextSaveRequest{
		Title: "Synthetic", Body: "Reviewed", StartByte: 0, EndByte: 8, Quote: "Synthetic", ConfirmExactPassage: true,
		CaptureMode: "model_reviewed", ModelGrantID: grant.ID, ModelName: model.Name, ModelDigest: model.Digest,
		ModelProposedTitle: "Synthetic", ModelProposedBody: "Proposed",
	})
	request := localWriteRequest(http.MethodPost, "/api/v1/passport/context/gmail/source-1/message-1", string(body))
	request.Header.Set("If-Match", passportItemsETag(store.snapshot.StoreID, store.snapshot.Revision))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || store.createCalls != 0 {
		t.Fatalf("POST model-reviewed context with revoked grant = %d %s, creates=%d; want conflict before persistence", response.Code, response.Body.String(), store.createCalls)
	}
}

func TestPassportGmailSaveRejectsChangedQuoteBeforeWriting(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	const messageBody = "Synthetic passage for an exact quote."
	service := &fakeGmailService{
		listSources: []gmail.StoredSourceSummary{{SourceRef: "source-1", AccountFingerprint: strings.Repeat("f", 64), SHA256: strings.Repeat("a", 64), RetrievedAt: time.Now(), ByteLength: 64, MessageCount: 1}},
		readSource:  gmail.CapturedThread{SourceRef: "source-1", SHA256: strings.Repeat("a", 64), Messages: []gmail.MessageView{{MessageRef: "message-1", BodyText: messageBody}}},
	}
	store := &fakePassportPersonalStore{
		status:   privatepersonal.Status{State: "test-contract-only", RealDataImportAllowed: true},
		snapshot: privatepersonal.Snapshot{StoreID: "pp-test-store", Revision: 1},
	}
	handler := newPassportAPITestHandler(t, service, store, owner)
	body := `{"title":"Synthetic","body":"Should not persist.","start_byte":0,"end_byte":9,"quote":"tampered!","confirm_exact_passage":true}`
	request := localWriteRequest(http.MethodPost, "/api/v1/passport/context/gmail/source-1/message-1", body)
	request.Header.Set("If-Match", passportItemsETag(store.snapshot.StoreID, store.snapshot.Revision))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || store.createCalls != 0 {
		t.Fatalf("POST tampered Gmail context = %d %s, creates=%d; want conflict before any persistence", response.Code, response.Body.String(), store.createCalls)
	}
}

func TestPassportGmailSourceForgetPreviewListsExactDerivedContext(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	service, store, item := passportGmailForgetFixture(t, "source-1", false)
	handler := newPassportAPITestHandler(t, service, store, owner)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/passport/gmail-sources/source-1/forget-preview", ""))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"safe_to_forget":true`) ||
		!strings.Contains(response.Body.String(), `"item_id":"`+item.ID+`"`) ||
		!strings.Contains(response.Body.String(), `"provider_message_deleted":false`) ||
		!strings.Contains(response.Body.String(), `"erasure_claim":"not_securely_erased"`) {
		t.Fatalf("GET Gmail source forget preview = %d %s, want exact derived context and honest limits", response.Code, response.Body.String())
	}
	if store.forgetSourceCalls != 0 {
		t.Fatalf("preview performed %d deletions; want none", store.forgetSourceCalls)
	}
}

func TestPassportGmailSourceForgetConfirmsExactSetAndReadsBack(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	service, store, item := passportGmailForgetFixture(t, "source-1", false)
	store.onForgetSource = func(sourceRef string) {
		kept := service.listSources[:0]
		for _, source := range service.listSources {
			if source.SourceRef != sourceRef {
				kept = append(kept, source)
			}
		}
		service.listSources = kept
	}
	handler := newPassportAPITestHandler(t, service, store, owner)
	body, err := json.Marshal(passportGmailSourceForgetRequest{
		SourceSHA256: strings.Repeat("a", 64), ExpectedContextItemIDs: []string{item.ID}, ConfirmExactDeletion: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := localWriteRequest(http.MethodPost, "/api/v1/passport/gmail-sources/source-1/forget", string(body))
	request.Header.Set("If-Match", passportItemsETag(store.snapshot.StoreID, store.snapshot.Revision))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"readback_verified":true`) ||
		!strings.Contains(response.Body.String(), `"source_absent_from_active_store":true`) ||
		!strings.Contains(response.Body.String(), `"provider_message_deleted":false`) {
		t.Fatalf("POST Gmail source forget = %d %s, want exact active-store readback only", response.Code, response.Body.String())
	}
	if store.forgetSourceCalls != 1 || store.lastForgetSource != "source-1" || store.snapshot.Revision != 5 || len(store.snapshot.Items) != 0 || len(service.listSources) != 0 {
		t.Fatalf("source forget state calls=%d source=%q revision=%d context=%d sources=%d; want one exact deletion and verified absence", store.forgetSourceCalls, store.lastForgetSource, store.snapshot.Revision, len(store.snapshot.Items), len(service.listSources))
	}
}

func TestPassportGmailSourceForgetDoesNotVerifyUnavailableOrCappedReadback(t *testing.T) {
	for _, scenario := range []string{"failed index", "capped index"} {
		t.Run(scenario, func(t *testing.T) {
			owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
			service, store, item := passportGmailForgetFixture(t, "source-1", false)
			store.onForgetSource = func(string) {
				switch scenario {
				case "failed index":
					service.listSourcesErr = errors.New("synthetic protected source readback unavailable")
				case "capped index":
					service.listSources = make([]gmail.StoredSourceSummary, gmail.MaxSelection)
					for index := range service.listSources {
						service.listSources[index].SourceRef = fmt.Sprintf("other-source-%03d", index)
					}
				}
			}
			handler := newPassportAPITestHandler(t, service, store, owner)
			body, err := json.Marshal(passportGmailSourceForgetRequest{
				SourceSHA256: strings.Repeat("a", 64), ExpectedContextItemIDs: []string{item.ID}, ConfirmExactDeletion: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			request := localWriteRequest(http.MethodPost, "/api/v1/passport/gmail-sources/source-1/forget", string(body))
			request.Header.Set("If-Match", passportItemsETag(store.snapshot.StoreID, store.snapshot.Revision))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), `"readback_verified":true`) ||
				strings.Contains(response.Body.String(), `"source_absent_from_active_store":true`) {
				t.Fatalf("POST Gmail source forget with %s = %d %s; want uncertain 503 without verified absence", scenario, response.Code, response.Body.String())
			}
			if store.forgetSourceCalls != 1 || store.snapshot.Revision != 5 || len(store.snapshot.Items) != 0 {
				t.Fatalf("post-mutation %s calls=%d revision=%d items=%d; want one exact mutation with unverified readback", scenario, store.forgetSourceCalls, store.snapshot.Revision, len(store.snapshot.Items))
			}
		})
	}
}

func TestPassportGmailSourceForgetBlocksMixedProvenance(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	service, store, _ := passportGmailForgetFixture(t, "source-1", true)
	handler := newPassportAPITestHandler(t, service, store, owner)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/passport/gmail-sources/source-1/forget-preview", ""))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"safe_to_forget":false`) || !strings.Contains(response.Body.String(), `"blocking_context_item_ids"`) {
		t.Fatalf("GET mixed-provenance forget preview = %d %s, want explicit blocker", response.Code, response.Body.String())
	}
	body := `{"source_sha256":"` + strings.Repeat("a", 64) + `","expected_context_item_ids":["context-1"],"confirm_exact_deletion":true}`
	request := localWriteRequest(http.MethodPost, "/api/v1/passport/gmail-sources/source-1/forget", body)
	request.Header.Set("If-Match", passportItemsETag(store.snapshot.StoreID, store.snapshot.Revision))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || store.forgetSourceCalls != 0 || len(store.snapshot.Items) != 1 || len(service.listSources) != 1 {
		t.Fatalf("POST mixed-provenance forget = %d %s, calls=%d items=%d sources=%d; want block before mutation", response.Code, response.Body.String(), store.forgetSourceCalls, len(store.snapshot.Items), len(service.listSources))
	}
}

func passportGmailForgetFixture(t *testing.T, sourceRef string, mixed bool) (*fakeGmailService, *fakePassportPersonalStore, agentcontext.ContinuityItem) {
	t.Helper()
	const body = "We agreed to keep the on-call shift at 4 hours."
	quote := "on-call shift at 4 hours"
	start := strings.Index(body, quote)
	sourceDigest := strings.Repeat("a", 64)
	fingerprint := strings.Repeat("f", 64)
	messageDigest := sha256Hex([]byte(body))
	quoteDigest := sha256Hex([]byte(quote))
	provenance := &agentcontext.ContinuityProvenance{
		SourceID: sourceRef, SourceKind: "gmail", SourceRef: sourceRef, MessageRef: "message-1",
		SourceSHA256: sourceDigest, MessageSHA256: messageDigest, StartByte: start, EndByte: start + len(quote),
		QuoteSHA256: quoteDigest, CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
	}
	versions := []agentcontext.ContinuityVersion{{
		Number: 1, Title: "Shift length", Body: "The on-call shift is four hours.", SavedAt: time.Date(2026, 11, 3, 20, 0, 0, 0, time.UTC), Provenance: provenance,
	}}
	if mixed {
		versions = append(versions, agentcontext.ContinuityVersion{Number: 2, Title: "Shift length", Body: "Owner correction.", SavedAt: time.Date(2026, 11, 3, 20, 1, 0, 0, time.UTC)})
	}
	item := agentcontext.ContinuityItem{ID: "context-1", Kind: "note", Versions: versions}
	service := &fakeGmailService{
		listSources: []gmail.StoredSourceSummary{{SourceRef: sourceRef, AccountFingerprint: fingerprint, SHA256: sourceDigest, RetrievedAt: time.Date(2026, 11, 3, 20, 0, 0, 0, time.UTC), ByteLength: 128, MessageCount: 1}},
		readSource:  gmail.CapturedThread{SourceRef: sourceRef, SHA256: sourceDigest, Messages: []gmail.MessageView{{MessageRef: "message-1", BodyText: body}}},
	}
	store := &fakePassportPersonalStore{
		status:   privatepersonal.Status{State: "synthetic-contract-only", RealDataImportAllowed: true},
		snapshot: privatepersonal.Snapshot{StoreID: "pp-test-store", Revision: 4, Items: []agentcontext.ContinuityItem{item}},
	}
	return service, store, item
}

func clonePassportSnapshot(snapshot privatepersonal.Snapshot) privatepersonal.Snapshot {
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		panic(err)
	}
	var copy privatepersonal.Snapshot
	if err := json.Unmarshal(encoded, &copy); err != nil {
		panic(err)
	}
	return copy
}

func clonePassportItem(item agentcontext.ContinuityItem) agentcontext.ContinuityItem {
	return clonePassportSnapshot(privatepersonal.Snapshot{Items: []agentcontext.ContinuityItem{item}}).Items[0]
}
