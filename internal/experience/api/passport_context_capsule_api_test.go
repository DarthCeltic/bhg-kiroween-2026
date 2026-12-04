package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

type trackedPassportCapsuleStore struct {
	*fakePassportPersonalStore
	statusCalls   int
	snapshotCalls int
	statusErr     error
}

func (s *trackedPassportCapsuleStore) Status(context.Context) (privatepersonal.Status, error) {
	s.statusCalls++
	return s.fakePassportPersonalStore.status, s.statusErr
}

func (s *trackedPassportCapsuleStore) Snapshot(ctx context.Context) (privatepersonal.Snapshot, error) {
	s.snapshotCalls++
	return s.fakePassportPersonalStore.Snapshot(ctx)
}

func passportCapsuleSnapshot() privatepersonal.Snapshot {
	return privatepersonal.Snapshot{
		StoreID:  "pp-11111111111111111111111111111111",
		Revision: 9,
		Items: []agentcontext.ContinuityItem{
			{
				ID: "ctx-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Kind: "note",
				Versions: []agentcontext.ContinuityVersion{{
					Number: 1, Title: "Synthetic first preference", Body: "Synthetic first context only.", Topic: "synthetic",
					SavedAt: time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC),
					Provenance: &agentcontext.ContinuityProvenance{
						SourceID: "source-synthetic-first", SourceKind: "gmail", SourceRef: "gsrc_synthetic_first",
						MessageRef: "gmsg_synthetic_first", SourceSHA256: strings.Repeat("a", 64), MessageSHA256: strings.Repeat("b", 64),
						StartByte: 0, EndByte: len("Synthetic"), QuoteSHA256: strings.Repeat("c", 64),
						CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
					},
				}},
			},
			{
				ID: "ctx-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Kind: "plan",
				Versions: []agentcontext.ContinuityVersion{{
					Number: 1, Title: "Synthetic second plan", Body: "Synthetic second context only.", Topic: "synthetic",
					SavedAt: time.Date(2026, time.November, 4, 12, 1, 0, 0, time.UTC),
				}},
			},
		},
	}
}

func newTrackedPassportCapsuleHandler(t *testing.T, owner gmail.OwnerSession, status privatepersonal.Status) (http.Handler, *trackedPassportCapsuleStore) {
	t.Helper()
	base := &fakePassportPersonalStore{status: status, snapshot: passportCapsuleSnapshot()}
	tracked := &trackedPassportCapsuleStore{fakePassportPersonalStore: base}
	handler := newPassportAPITestHandler(t, &fakeGmailService{}, base, owner)
	handler.(*closeableHandler).api.passportStore = tracked
	return handler, tracked
}

func TestPassportContextImportPreviewIsOwnerScopedUntrustedAndReadOnly(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	current := privatepersonal.Snapshot{StoreID: "pp-11111111111111111111111111111111", Revision: 4}
	store := &fakePassportPersonalStore{
		status:   privatepersonal.Status{State: "synthetic-contract-only", RealDataImportAllowed: true},
		snapshot: current,
	}
	handler := newPassportAPITestHandler(t, &fakeGmailService{}, store, owner)
	encoded, err := privatepersonal.EncodePassportContextExport(privatepersonal.Snapshot{
		StoreID:  "pp-22222222222222222222222222222222",
		Revision: 8,
		Items: []agentcontext.ContinuityItem{{
			ID: "ctx-33333333333333333333333333333333", Kind: "note",
			Versions: []agentcontext.ContinuityVersion{{
				Number: 1, Title: "Synthetic portable context", Body: "A synthetic item to inspect only.",
				SavedAt: time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC),
			}},
		}},
	})
	if err != nil {
		t.Fatalf("EncodePassportContextExport(synthetic): %v", err)
	}
	request := localWriteRequest(http.MethodPost, "/api/v1/passport/context/import-preview", string(encoded))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("POST context import preview = %d %s, want 200", response.Code, response.Body.String())
	}
	var preview passportContextImportPreviewResponse
	if err := json.Unmarshal(response.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode context import preview: %v", err)
	}
	if !preview.ReviewOnly || preview.Persisted || preview.AuthorityCreated || preview.ProviderActionable ||
		preview.Packet.Trust != privatepersonal.PassportContextExportTrust ||
		preview.Packet.Purpose != privatepersonal.PassportContextExportPurpose || preview.Packet.Authority != "none" ||
		preview.Packet.ContentSHA256 == "" || len(preview.Packet.Snapshot.Items) != 1 ||
		preview.Packet.Snapshot.Items[0].Versions[0].Body != "A synthetic item to inspect only." {
		t.Fatalf("context import preview = %+v, want validated, untrusted, review-only packet", preview)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
	}
	if store.createCalls != 0 || store.snapshot.StoreID != current.StoreID || store.snapshot.Revision != current.Revision || len(store.snapshot.Items) != 0 {
		t.Fatalf("packet inspection changed Passport state: create calls=%d snapshot=%+v", store.createCalls, store.snapshot)
	}
}

func TestPassportSyntheticCapsuleProducerRoundTripsThroughImportPreview(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	store := &fakePassportPersonalStore{
		status:   privatepersonal.Status{State: "not-qualified", Locked: true, RealDataImportAllowed: false},
		snapshot: privatepersonal.Snapshot{StoreID: "pp-11111111111111111111111111111111", Revision: 3},
	}
	handler := newPassportAPITestHandler(t, &fakeGmailService{}, store, owner)
	producer := httptestRequest(t, handler, localWriteRequest(http.MethodGet, "/api/v1/passport/context/items?format=synthetic-capsule", ""))
	if producer.Code != http.StatusOK {
		t.Fatalf("GET synthetic capsule producer = %d %s; want fixed sample packet", producer.Code, producer.Body.String())
	}
	if producer.Header().Get("Content-Type") != "application/json; charset=utf-8" ||
		producer.Header().Get("Content-Disposition") != `attachment; filename="bhg-synthetic-passport-context-v2.json"` ||
		producer.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("synthetic capsule response headers = %#v; want no-store downloadable JSON", producer.Header())
	}
	if store.createCalls != 0 || store.snapshot.Revision != 3 || len(store.snapshot.Items) != 0 {
		t.Fatalf("synthetic capsule producer touched the protected Passport store: creates=%d snapshot=%+v", store.createCalls, store.snapshot)
	}

	unauthorized := newPassportAPITestHandler(t, &fakeGmailService{}, store, owner).(*closeableHandler)
	unauthorized.api.gmailSessions = &fakeGmailOwnerSessionResolver{}
	denied := httptestRequest(t, unauthorized, localWriteRequest(http.MethodGet, "/api/v1/passport/context/items?format=synthetic-capsule", ""))
	if denied.Code != http.StatusUnauthorized || strings.Contains(denied.Body.String(), "synthetic portable context sample") {
		t.Fatalf("unauthorized synthetic capsule producer = %d %s; want owner denial before packet bytes", denied.Code, denied.Body.String())
	}

	consumerRequest := localWriteRequest(http.MethodPost, "/api/v1/passport/context/import-preview", producer.Body.String())
	consumer := httptest.NewRecorder()
	handler.ServeHTTP(consumer, consumerRequest)
	if consumer.Code != http.StatusOK {
		t.Fatalf("POST producer packet to import preview = %d %s; want complete synthetic round trip", consumer.Code, consumer.Body.String())
	}
	var preview passportContextImportPreviewResponse
	if err := json.Unmarshal(consumer.Body.Bytes(), &preview); err != nil {
		t.Fatalf("json.Unmarshal(round-trip inspection) = %v, want validated untrusted packet", err)
	}
	if !preview.ReviewOnly || preview.Persisted || preview.AuthorityCreated || preview.ProviderActionable ||
		preview.Packet.ContentSHA256 == "" || len(preview.Packet.Snapshot.Items) != 1 {
		t.Fatalf("synthetic capsule consumer result = %+v; want one-item, untrusted, review-only inspection", preview)
	}
	version := preview.Packet.Snapshot.Items[0].Versions[0]
	if version.Title != "Synthetic portable context sample" || version.Provenance == nil ||
		version.Provenance.SourceID != "src-passport-capsule-synthetic-001" || version.Provenance.CaptureMode != "owner_selected" ||
		version.Provenance.ReviewState != "owner_reviewed" {
		t.Fatalf("round-trip item provenance = %+v; want exact synthetic source and review labels", version.Provenance)
	}
	if preview.Packet.Trust != privatepersonal.PassportContextExportTrust || preview.Packet.Authority != "none" ||
		!preview.Packet.PermissionMetadata.FreshOwnerAuthorizationRequiredOnImport {
		t.Fatalf("round-trip permission boundary = trust %q, authority %q, metadata %+v; want untrusted, grant-free packet requiring fresh owner authorization", preview.Packet.Trust, preview.Packet.Authority, preview.Packet.PermissionMetadata)
	}
	if store.createCalls != 0 || store.snapshot.Revision != 3 || len(store.snapshot.Items) != 0 {
		t.Fatalf("producer/consumer round trip adopted packet data: creates=%d snapshot=%+v", store.createCalls, store.snapshot)
	}
}

func TestPassportSelectedCapsuleExportsOnlyOwnerSelectedItemsAtExactSnapshot(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	status := privatepersonal.Status{State: "synthetic-contract-only", RealDataImportAllowed: true}
	handler, store := newTrackedPassportCapsuleHandler(t, owner, status)
	query := "/api/v1/passport/context/items?format=selected-capsule&store_id=" + store.snapshot.StoreID +
		"&revision=" + strconv.FormatUint(store.snapshot.Revision, 10) +
		"&item_id=ctx-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb&item_id=ctx-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	response := httptestRequest(t, handler, localWriteRequest(http.MethodGet, query, ""))
	if response.Code != http.StatusOK {
		t.Fatalf("GET selected Passport capsule = %d %s, want 200", response.Code, response.Body.String())
	}
	if response.Header().Get("Content-Type") != "application/json; charset=utf-8" ||
		response.Header().Get("Content-Disposition") != `attachment; filename="bhg-passport-context-v2-rev-9.json"` ||
		response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("selected capsule headers = %#v, want no-store plaintext JSON attachment", response.Header())
	}
	packet, err := privatepersonal.DecodePassportContextExport(response.Body.Bytes())
	if err != nil {
		t.Fatalf("DecodePassportContextExport(selected synthetic snapshot): %v", err)
	}
	if packet.Snapshot.StoreID != store.snapshot.StoreID || packet.Snapshot.Revision != store.snapshot.Revision || len(packet.Snapshot.Items) != 2 ||
		packet.Snapshot.Items[0].ID != "ctx-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" ||
		packet.Snapshot.Items[1].ID != "ctx-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" ||
		packet.Snapshot.Items[1].Versions[0].Provenance == nil ||
		packet.Snapshot.Items[1].Versions[0].Provenance.ReviewState != "owner_reviewed" ||
		!strings.Contains(strings.Join(packet.ExcludedFields, ","), "adult_compartment_binding") ||
		packet.PermissionMetadata.ProviderAccountPermissionStateIncluded || packet.PermissionMetadata.CredentialSecretsIncluded ||
		packet.PermissionMetadata.DeviceCredentialsIncluded || packet.PermissionMetadata.ProviderTokensIncluded ||
		packet.PermissionMetadata.ActiveAuthorityGrantsIncluded || !packet.PermissionMetadata.FreshOwnerAuthorizationRequiredOnImport {
		t.Fatalf("selected capsule packet = %+v, want exact selected versions/provenance and fixed authority exclusions", packet)
	}
	body := response.Body.String()
	for _, forbiddenField := range []string{`"provider_account_permission_state":`, `"credential_secrets":`, `"device_credentials":`, `"provider_tokens":`, `"active_authority_grants":`} {
		if strings.Contains(body, forbiddenField) {
			t.Errorf("selected capsule contains forbidden metadata field %s", forbiddenField)
		}
	}
	if strings.Contains(body, "synthetic-provider-token-canary") || strings.Contains(body, "synthetic-device-credential-canary") ||
		strings.Contains(body, "synthetic-authority-grant-canary") {
		t.Fatal("selected capsule unexpectedly contains credential or active-grant canary")
	}
	consumer := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/passport/context/import-preview", body))
	if consumer.Code != http.StatusOK {
		t.Fatalf("POST selected capsule to import preview = %d %s, want a read-only untrusted preview", consumer.Code, consumer.Body.String())
	}
	var preview passportContextImportPreviewResponse
	if err := json.Unmarshal(consumer.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode selected capsule preview: %v", err)
	}
	if !preview.ReviewOnly || preview.Persisted || preview.AuthorityCreated || preview.ProviderActionable ||
		len(preview.Packet.Snapshot.Items) != 2 || preview.Packet.Trust != privatepersonal.PassportContextExportTrust || preview.Packet.Authority != "none" {
		t.Fatalf("selected capsule import preview = %+v, want two selected items, untrusted and read-only", preview)
	}
	if store.statusCalls != 1 || store.snapshotCalls != 1 || store.createCalls != 0 || store.snapshot.Revision != 9 {
		t.Fatalf("selected capsule calls = status %d snapshot %d creates %d revision %d; want one read-only status/snapshot and no mutation",
			store.statusCalls, store.snapshotCalls, store.createCalls, store.snapshot.Revision)
	}
}

func TestPassportSelectedCapsuleFailsClosedForOwnerAndUnqualifiedStore(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	query := "/api/v1/passport/context/items?format=selected-capsule&store_id=pp-11111111111111111111111111111111&revision=9&item_id=ctx-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	missing := newPassportAPITestHandler(t, &fakeGmailService{}, nil, owner)
	missingResponse := httptestRequest(t, missing, localWriteRequest(http.MethodGet, query, ""))
	if missingResponse.Code != http.StatusServiceUnavailable || strings.Contains(missingResponse.Body.String(), "Synthetic first context only.") {
		t.Fatalf("selected export without a configured protected store = %d %s; want fail-closed 503", missingResponse.Code, missingResponse.Body.String())
	}

	handler, store := newTrackedPassportCapsuleHandler(t, owner, privatepersonal.Status{State: "not-qualified", RealDataImportAllowed: false})
	response := httptestRequest(t, handler, localWriteRequest(http.MethodGet, query, ""))
	if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), "Synthetic first context only.") ||
		store.statusCalls != 1 || store.snapshotCalls != 0 {
		t.Fatalf("unqualified selected export = %d %s calls status=%d snapshot=%d; want 503 before snapshot bytes",
			response.Code, response.Body.String(), store.statusCalls, store.snapshotCalls)
	}
	statusErrorHandler, statusErrorStore := newTrackedPassportCapsuleHandler(t, owner, privatepersonal.Status{State: "synthetic-contract-only", RealDataImportAllowed: true})
	statusErrorStore.statusErr = errors.New("synthetic qualification status unavailable")
	statusError := httptestRequest(t, statusErrorHandler, localWriteRequest(http.MethodGet, query, ""))
	if statusError.Code != http.StatusServiceUnavailable || statusErrorStore.snapshotCalls != 0 || strings.Contains(statusError.Body.String(), "Synthetic first context only.") {
		t.Fatalf("selected export with unavailable qualification status = %d %s snapshot calls=%d; want fail-closed before snapshot bytes",
			statusError.Code, statusError.Body.String(), statusErrorStore.snapshotCalls)
	}

	ownerHandler, ownerStore := newTrackedPassportCapsuleHandler(t, owner, privatepersonal.Status{State: "synthetic-contract-only", RealDataImportAllowed: true})
	ownerHandler.(*closeableHandler).api.gmailSessions = &fakeGmailOwnerSessionResolver{}
	denied := httptestRequest(t, ownerHandler, localWriteRequest(http.MethodGet, query, ""))
	if denied.Code != http.StatusUnauthorized || strings.Contains(denied.Body.String(), "Synthetic first context only.") ||
		ownerStore.statusCalls != 0 || ownerStore.snapshotCalls != 0 {
		t.Fatalf("unauthorized selected export = %d %s calls status=%d snapshot=%d; want owner denial before store access",
			denied.Code, denied.Body.String(), ownerStore.statusCalls, ownerStore.snapshotCalls)
	}
}

func TestPassportSelectedCapsuleRejectsStaleEmptyUnknownDuplicateAndOversizedSelection(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	base := "/api/v1/passport/context/items?format=selected-capsule&store_id=pp-11111111111111111111111111111111&revision=9"
	cases := []struct {
		name  string
		query string
		want  int
	}{
		{name: "empty", query: base, want: http.StatusBadRequest},
		{name: "empty item id", query: base + "&item_id=", want: http.StatusBadRequest},
		{name: "unknown", query: base + "&item_id=ctx-cccccccccccccccccccccccccccccccc", want: http.StatusBadRequest},
		{name: "duplicate", query: base + "&item_id=ctx-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa&item_id=ctx-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", want: http.StatusBadRequest},
		{name: "noncanonical revision", query: strings.Replace(base, "revision=9", "revision=09", 1) + "&item_id=ctx-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", want: http.StatusBadRequest},
		{name: "extra query field", query: base + "&item_id=ctx-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa&unexpected=x", want: http.StatusBadRequest},
		{name: "stale revision", query: strings.Replace(base, "revision=9", "revision=8", 1) + "&item_id=ctx-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", want: http.StatusConflict},
		{name: "stale store", query: strings.Replace(base, "pp-11111111111111111111111111111111", "pp-22222222222222222222222222222222", 1) + "&item_id=ctx-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", want: http.StatusConflict},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			handler, store := newTrackedPassportCapsuleHandler(t, owner, privatepersonal.Status{State: "synthetic-contract-only", RealDataImportAllowed: true})
			response := httptestRequest(t, handler, localWriteRequest(http.MethodGet, testCase.query, ""))
			if response.Code != testCase.want || strings.Contains(response.Body.String(), "Synthetic first context only.") {
				t.Fatalf("selected capsule rejection = %d %s; want %d and no item content", response.Code, response.Body.String(), testCase.want)
			}
			if store.createCalls != 0 || store.snapshot.Revision != 9 {
				t.Fatalf("rejected selection changed protected Passport: creates=%d revision=%d", store.createCalls, store.snapshot.Revision)
			}
		})
	}

	oversizedIDs := make([]string, maxPassportContextCapsuleSelection+1)
	for index := range oversizedIDs {
		oversizedIDs[index] = "ctx-" + strings.Repeat(strconv.FormatInt(int64(index%16), 16), 32)
	}
	oversizedURL := base + "&item_id=" + strings.Join(oversizedIDs, "&item_id=")
	handler, store := newTrackedPassportCapsuleHandler(t, owner, privatepersonal.Status{State: "synthetic-contract-only", RealDataImportAllowed: true})
	response := httptestRequest(t, handler, localWriteRequest(http.MethodGet, oversizedURL, ""))
	if response.Code != http.StatusRequestEntityTooLarge || store.snapshotCalls != 0 || strings.Contains(response.Body.String(), "Synthetic first context only.") {
		t.Fatalf("oversized selection = %d %s snapshot calls=%d; want 413 before snapshot bytes", response.Code, response.Body.String(), store.snapshotCalls)
	}
}

func TestPassportContextImportPreviewRequiresOwnerAndRejectsMalformedOrOversizedPackets(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	store := &fakePassportPersonalStore{
		status:   privatepersonal.Status{State: "synthetic-contract-only", RealDataImportAllowed: true},
		snapshot: privatepersonal.Snapshot{StoreID: "pp-11111111111111111111111111111111", Revision: 1},
	}
	handler := newPassportAPITestHandler(t, &fakeGmailService{}, store, owner)
	api := handler.(*closeableHandler).api
	api.gmailSessions = &fakeGmailOwnerSessionResolver{}

	request := localWriteRequest(http.MethodPost, "/api/v1/passport/context/import-preview", "{}")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized || strings.Contains(response.Body.String(), "snapshot") {
		t.Fatalf("unauthorized packet inspection = %d %s, want denial before packet contents are returned", response.Code, response.Body.String())
	}

	api.gmailSessions = &fakeGmailOwnerSessionResolver{owner: owner}
	request = localWriteRequest(http.MethodPost, "/api/v1/passport/context/import-preview", "{")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "nothing was imported") {
		t.Fatalf("malformed packet inspection = %d %s, want a read-only rejection", response.Code, response.Body.String())
	}

	oversized := strings.Repeat("x", privatepersonal.MaxPassportContextExportBytes+1)
	request = localWriteRequest(http.MethodPost, "/api/v1/passport/context/import-preview", oversized)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusRequestEntityTooLarge || !strings.Contains(response.Body.String(), "nothing was imported") {
		t.Fatalf("oversized packet inspection = %d %s, want bounded rejection", response.Code, response.Body.String())
	}
	if store.createCalls != 0 || len(store.snapshot.Items) != 0 {
		t.Fatalf("failed packet inspection changed Passport state: creates=%d snapshot=%+v", store.createCalls, store.snapshot)
	}
}

func TestPassportContextImportPreviewRejectsTamperedOrCompartmentClaimWithoutChangingPassport(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}
	valid, err := privatepersonal.SyntheticPassportContextExport()
	if err != nil {
		t.Fatalf("SyntheticPassportContextExport(): %v", err)
	}

	compartmentClaim := func(t *testing.T) []byte {
		t.Helper()
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal(valid, &envelope); err != nil {
			t.Fatalf("json.Unmarshal(synthetic capsule): %v", err)
		}
		envelope["adult_compartment_binding"] = json.RawMessage(`"adult-other-synthetic"`)
		encoded, err := json.Marshal(envelope)
		if err != nil {
			t.Fatalf("json.Marshal(capsule with unsupported compartment claim): %v", err)
		}
		return encoded
	}
	tampered := bytes.Replace(valid,
		[]byte("A sample context capsule demonstrates format and provenance only."),
		[]byte("A changed context capsule demonstrates format and provenance only."), 1)
	if bytes.Equal(tampered, valid) {
		t.Fatal("test setup did not find the fixed synthetic passage to tamper")
	}

	for _, testCase := range []struct {
		name  string
		bytes func(*testing.T) []byte
	}{
		{name: "content changed without digest update", bytes: func(*testing.T) []byte { return tampered }},
		{name: "unsupported compartment identity claim", bytes: compartmentClaim},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			handler, store := newTrackedPassportCapsuleHandler(t, owner, privatepersonal.Status{
				State: "not-qualified", Locked: true, RealDataImportAllowed: false,
			})
			before, err := json.Marshal(store.snapshot)
			if err != nil {
				t.Fatalf("json.Marshal(Passport before preview): %v", err)
			}

			request := localWriteRequest(http.MethodPost, "/api/v1/passport/context/import-preview", string(testCase.bytes(t)))
			response := httptestRequest(t, handler, request)
			if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "nothing was imported") {
				t.Fatalf("invalid capsule preview = %d %s, want rejection before import", response.Code, response.Body.String())
			}
			if strings.Contains(response.Body.String(), "A sample context capsule") || strings.Contains(response.Body.String(), "adult-other-synthetic") {
				t.Fatalf("invalid capsule response exposed packet content or compartment claim: %s", response.Body.String())
			}
			if strings.Contains(strings.ToLower(response.Body.String()), "securely erased") || strings.Contains(strings.ToLower(response.Body.String()), "erasure complete") {
				t.Fatalf("invalid capsule response claimed physical erasure: %s", response.Body.String())
			}

			after, err := json.Marshal(store.snapshot)
			if err != nil {
				t.Fatalf("json.Marshal(Passport after preview): %v", err)
			}
			if !bytes.Equal(after, before) || store.statusCalls != 0 || store.snapshotCalls != 0 || store.createCalls != 0 {
				t.Fatalf("rejected capsule changed/read target Passport: before=%s after=%s status=%d snapshots=%d creates=%d",
					before, after, store.statusCalls, store.snapshotCalls, store.createCalls)
			}
		})
	}
}
