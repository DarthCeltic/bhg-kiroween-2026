package agents

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestSyntheticConnectorSourceReadNeedsOneExactSessionGrant(t *testing.T) {
	t.Parallel()

	fixture := newSyntheticSourceReadFixture(t)
	if contains(fixture.session.ContextScope, ScopeEventMetadata) || contains(fixture.session.ToolScope, ToolEventMetadataRead) {
		t.Fatalf("source-read fixture scope = context %v tools %v, want dedicated source-content scope without event-metadata read", fixture.session.ContextScope, fixture.session.ToolScope)
	}
	grant := fixture.grant(t, fixture.reference)
	if grant.State != SourceReadGrantActive || grant.EventID != fixture.reference.EventID || grant.PayloadSHA256 != fixture.reference.PayloadSHA256 {
		t.Fatalf("source grant = %+v, want active exact event and digest", grant)
	}
	encodedGrant, err := json.Marshal(grant)
	if err != nil {
		t.Fatalf("json.Marshal(source grant) error = %v, want nil", err)
	}
	if strings.Contains(string(encodedGrant), fixture.bodyMarker) || strings.Contains(string(encodedGrant), "Synthetic agreement message") {
		t.Fatalf("source grant exposed event content: %s", encodedGrant)
	}

	read := fixture.read(t, grant.ID)
	bodyDigest := sha256.Sum256([]byte(fixture.body))
	if read.Status != "source_read" || read.EventID != fixture.reference.EventID || read.PayloadSHA256 != fixture.reference.PayloadSHA256 || read.ContentBytes != len(fixture.body) || read.ContentSHA256 != hex.EncodeToString(bodyDigest[:]) {
		t.Fatalf("source read receipt = %+v, want a redacted receipt from the exact synthetic content", read)
	}
	session, err := fixture.runtime.Get(fixture.session.ID)
	if err != nil {
		t.Fatalf("Runtime.Get() after source review error = %v, want nil", err)
	}
	if session.SourceRead == nil || session.SourceRead.GrantID != grant.ID || session.SourceRead.ContentSHA256 != read.ContentSHA256 {
		t.Fatalf("runtime session source receipt = %+v, want retained redacted source receipt", session.SourceRead)
	}
	encodedSession, err := json.Marshal(session)
	if err != nil {
		t.Fatalf("json.Marshal(runtime session) error = %v, want nil", err)
	}
	if strings.Contains(string(encodedSession), fixture.bodyMarker) || strings.Contains(string(encodedSession), fixture.body) || strings.Contains(string(encodedSession), "Synthetic agreement message") {
		t.Fatalf("runtime session retained source content: %s", encodedSession)
	}
	snapshot, err := json.Marshal(fixture.wakes.RuntimeSnapshot())
	if err != nil {
		t.Fatalf("json.Marshal(runtime wake snapshot) error = %v, want nil", err)
	}
	if strings.Contains(string(snapshot), "body") || strings.Contains(string(snapshot), fixture.bodyMarker) || strings.Contains(string(snapshot), fixture.body) {
		t.Fatalf("runtime wake snapshot exposed source content: %s", snapshot)
	}
	if _, err := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, fixture.resolve); !errors.Is(err, ErrSourceReadReplay) {
		t.Fatalf("Runtime.ReadGrantedSource(replay) error = %v, want ErrSourceReadReplay", err)
	}
}

func TestSourceReadRequiresDedicatedContentContextToolAndExactConfirmation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		contextScope []string
		toolScope    []string
		confirm      bool
		wantErr      error
	}{
		{
			name:         "metadata permission does not permit source content",
			contextScope: []string{ScopeWakeReference, ScopeEventMetadata},
			toolScope:    []string{ToolWakeStatusRead, ToolEventMetadataRead},
			confirm:      true,
			wantErr:      ErrSourceReadDenied,
		},
		{
			name:         "source content context without source read tool",
			contextScope: []string{ScopeWakeReference, ScopeSourceContent},
			toolScope:    []string{ToolWakeStatusRead},
			confirm:      true,
			wantErr:      ErrSourceReadDenied,
		},
		{
			name:         "exact source confirmation is required",
			contextScope: []string{ScopeWakeReference, ScopeSourceContent},
			toolScope:    []string{ToolWakeStatusRead, ToolSourceContentRead},
			confirm:      false,
			wantErr:      ErrInvalidRequest,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			fixture := newSyntheticSourceReadFixtureWithScope(t, testCase.contextScope, testCase.toolScope)
			validationCalls := 0
			_, err := fixture.runtime.GrantSourceRead(context.Background(), fixture.session.ID, fixture.session.Grant.ID, fixture.reference, testCase.confirm, func(ctx context.Context, reference SourceReference) error {
				validationCalls++
				return fixture.validate(ctx, reference)
			})
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("Runtime.GrantSourceRead(%s) error = %v, want %v", testCase.name, err, testCase.wantErr)
			}
			if validationCalls != 0 {
				t.Fatalf("source validation called %d times without required scope/confirmation, want 0", validationCalls)
			}
		})
	}
}

func TestRuntimeRejectsSourceReadToolWithoutSourceContentContext(t *testing.T) {
	t.Parallel()
	runtime, wakeID := newTestRuntime(t, SyntheticAdapter{})
	request := testQueueRequest(wakeID)
	request.ContextScope = []string{ScopeWakeReference}
	request.ToolScope = []string{ToolWakeStatusRead, ToolSourceContentRead}
	if _, err := runtime.Queue(request); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("Runtime.Queue(source read tool without source context) error = %v, want ErrInvalidRequest", err)
	}
}

func TestSyntheticConnectorSourceReadDenials(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		run  func(*testing.T, *syntheticSourceReadFixture)
	}{
		{
			name: "wrong source",
			run: func(t *testing.T, fixture *syntheticSourceReadFixture) {
				reference := fixture.reference
				reference.Source = "different.source"
				if _, err := fixture.runtime.GrantSourceRead(context.Background(), fixture.session.ID, fixture.session.Grant.ID, reference, true, fixture.validate); !errors.Is(err, ErrSourceReadMismatch) {
					t.Fatalf("Runtime.GrantSourceRead(wrong source) error = %v, want ErrSourceReadMismatch", err)
				}
			},
		},
		{
			name: "wrong account",
			run: func(t *testing.T, fixture *syntheticSourceReadFixture) {
				reference := fixture.reference
				reference.AccountID = "another-account"
				if _, err := fixture.runtime.GrantSourceRead(context.Background(), fixture.session.ID, fixture.session.Grant.ID, reference, true, fixture.validate); !errors.Is(err, ErrSourceReadUnavailable) {
					t.Fatalf("Runtime.GrantSourceRead(wrong account) error = %v, want ErrSourceReadUnavailable", err)
				}
			},
		},
		{
			name: "expired grant",
			run: func(t *testing.T, fixture *syntheticSourceReadFixture) {
				now := time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC)
				fixture.runtime.sourceReadNow = func() time.Time { return now }
				grant := fixture.grant(t, fixture.reference)
				now = grant.ExpiresAt
				if _, err := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, fixture.resolve); !errors.Is(err, ErrSourceReadExpired) {
					t.Fatalf("Runtime.ReadGrantedSource(expired) error = %v, want ErrSourceReadExpired", err)
				}
			},
		},
		{
			name: "revoked source grant",
			run: func(t *testing.T, fixture *syntheticSourceReadFixture) {
				grant := fixture.grant(t, fixture.reference)
				if _, err := fixture.runtime.RevokeSourceRead(fixture.session.ID, fixture.session.Grant.ID, grant.ID); err != nil {
					t.Fatalf("Runtime.RevokeSourceRead() error = %v, want nil", err)
				}
				if _, err := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, fixture.resolve); !errors.Is(err, ErrSourceReadRevoked) {
					t.Fatalf("Runtime.ReadGrantedSource(revoked) error = %v, want ErrSourceReadRevoked", err)
				}
			},
		},
		{
			name: "session pause invalidates source grant",
			run: func(t *testing.T, fixture *syntheticSourceReadFixture) {
				grant := fixture.grant(t, fixture.reference)
				if _, err := fixture.runtime.Pause(fixture.session.ID, fixture.session.Grant.ID); err != nil {
					t.Fatalf("Runtime.Pause() error = %v, want nil", err)
				}
				if _, err := fixture.runtime.Resume(fixture.session.ID, fixture.session.Grant.ID); err != nil {
					t.Fatalf("Runtime.Resume() error = %v, want nil", err)
				}
				if _, err := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, fixture.resolve); !errors.Is(err, ErrSourceReadRevoked) {
					t.Fatalf("Runtime.ReadGrantedSource(after pause/resume) error = %v, want ErrSourceReadRevoked", err)
				}
			},
		},
		{
			name: "disconnected connector",
			run: func(t *testing.T, fixture *syntheticSourceReadFixture) {
				grant := fixture.grant(t, fixture.reference)
				if _, err := fixture.connector.Disconnect(context.Background()); err != nil {
					t.Fatalf("Manager.Disconnect() error = %v, want nil", err)
				}
				if _, err := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, fixture.resolve); !errors.Is(err, ErrSourceReadUnavailable) {
					t.Fatalf("Runtime.ReadGrantedSource(disconnected connector) error = %v, want ErrSourceReadUnavailable", err)
				}
			},
		},
		{
			name: "parent session grant revoked",
			run: func(t *testing.T, fixture *syntheticSourceReadFixture) {
				grant := fixture.grant(t, fixture.reference)
				if _, err := fixture.runtime.Revoke(fixture.session.ID, fixture.session.Grant.ID); err != nil {
					t.Fatalf("Runtime.Revoke() error = %v, want nil", err)
				}
				if _, err := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, fixture.resolve); !errors.Is(err, ErrSourceReadRevoked) {
					t.Fatalf("Runtime.ReadGrantedSource(parent revoked) error = %v, want ErrSourceReadRevoked", err)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			test.run(t, newSyntheticSourceReadFixture(t))
		})
	}
}

func TestRevokingInFlightSourceReadDiscardsAgentResult(t *testing.T) {
	t.Parallel()
	fixture := newSyntheticSourceReadFixture(t)
	grant := fixture.grant(t, fixture.reference)
	entered := make(chan struct{})
	release := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		_, err := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, func(ctx context.Context, reference SourceReference) (SourceDocument, error) {
			close(entered)
			<-release
			return fixture.resolve(ctx, reference)
		})
		result <- err
	}()
	<-entered
	if _, err := fixture.runtime.RevokeSourceRead(fixture.session.ID, fixture.session.Grant.ID, grant.ID); err != nil {
		t.Fatalf("Runtime.RevokeSourceRead(in-flight) error = %v, want nil", err)
	}
	close(release)
	if err := <-result; !errors.Is(err, ErrSourceReadRevoked) {
		t.Fatalf("in-flight Runtime.ReadGrantedSource() error = %v, want ErrSourceReadRevoked", err)
	}
	session, err := fixture.runtime.Get(fixture.session.ID)
	if err != nil {
		t.Fatalf("Runtime.Get() after revoked in-flight read error = %v, want nil", err)
	}
	if session.SourceRead != nil {
		t.Fatalf("Runtime session retained a result after in-flight source grant revocation: %+v", session.SourceRead)
	}
}

func TestCancellingInFlightSourceReadDiscardsAgentResult(t *testing.T) {
	t.Parallel()
	fixture := newSyntheticSourceReadFixture(t)
	grant := fixture.grant(t, fixture.reference)
	entered := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		_, err := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, func(ctx context.Context, _ SourceReference) (SourceDocument, error) {
			close(entered)
			<-ctx.Done()
			return SourceDocument{}, ctx.Err()
		})
		result <- err
	}()
	<-entered
	cancelled, err := fixture.runtime.Cancel(fixture.session.ID)
	if err != nil || cancelled.State != StateCancelled || cancelled.Grant.State != GrantRevoked {
		t.Fatalf("Runtime.Cancel(in-flight source read) = state %q, grant %q, error %v; want cancelled/revoked and nil", cancelled.State, cancelled.Grant.State, err)
	}
	if err := <-result; !errors.Is(err, ErrSourceReadRevoked) {
		t.Fatalf("in-flight Runtime.ReadGrantedSource() after cancellation error = %v, want ErrSourceReadRevoked", err)
	}
	session, err := fixture.runtime.Get(fixture.session.ID)
	if err != nil || session.SourceRead != nil {
		t.Fatalf("Runtime.Get() after source cancellation = receipt %+v, error %v; want no retained result", session.SourceRead, err)
	}
}

func TestGmailSourceReadConsumesOnlyTheGrantedMessagePassage(t *testing.T) {
	t.Parallel()
	fixture := newGmailSourceReadFixture(t, []string{ScopeWakeReference, ScopeSourceContent}, []string{ToolWakeStatusRead, ToolSourceContentRead})
	grant, err := fixture.runtime.GrantSourceRead(context.Background(), fixture.session.ID, fixture.session.Grant.ID, fixture.reference, true, func(_ context.Context, got SourceReference) error {
		if got != fixture.reference {
			return ErrSourceReadMismatch
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Runtime.GrantSourceRead(exact Gmail passage) error = %v, want nil", err)
	}
	if grant.SourceRef != fixture.reference.SourceRef || grant.SourceSHA256 != fixture.reference.SourceSHA256 ||
		grant.MessageRef != fixture.reference.MessageRef || grant.StartByte != fixture.reference.StartByte ||
		grant.EndByte != fixture.reference.EndByte || grant.PassageSHA256 != fixture.reference.PassageSHA256 {
		t.Fatalf("Gmail source grant = %+v, want exact source/message/range/digest binding", grant)
	}
	encodedGrant, err := json.Marshal(grant)
	if err != nil {
		t.Fatalf("json.Marshal(Gmail source grant) error = %v, want nil", err)
	}
	if strings.Contains(string(encodedGrant), fixture.accountBinding) || strings.Contains(string(encodedGrant), fixture.ownerBinding) || strings.Contains(string(encodedGrant), fixture.passage) {
		t.Fatalf("Gmail source grant JSON exposed internal account/session binding or passage content: %s", encodedGrant)
	}
	resolverCalls := 0
	receipt, err := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, func(_ context.Context, reference SourceReference) (SourceDocument, error) {
		resolverCalls++
		return fixture.document(reference, fixture.passage), nil
	})
	if err != nil || resolverCalls != 1 {
		t.Fatalf("Runtime.ReadGrantedSource(exact Gmail passage) = (%+v, %v), resolver calls %d; want one redacted success", receipt, err, resolverCalls)
	}
	passageDigest := sha256.Sum256([]byte(fixture.passage))
	if receipt.Status != "source_read" || receipt.SourceRef != fixture.reference.SourceRef || receipt.SourceSHA256 != fixture.reference.SourceSHA256 ||
		receipt.MessageRef != fixture.reference.MessageRef || receipt.StartByte != fixture.reference.StartByte || receipt.EndByte != fixture.reference.EndByte ||
		receipt.PassageSHA256 != hex.EncodeToString(passageDigest[:]) || receipt.ContentSHA256 != hex.EncodeToString(passageDigest[:]) || receipt.ContentBytes != len(fixture.passage) {
		t.Fatalf("Gmail source receipt = %+v, want redacted receipt for the exact UTF-8 passage", receipt)
	}
	encodedReceipt, err := json.Marshal(receipt)
	if err != nil || strings.Contains(string(encodedReceipt), fixture.passage) || strings.Contains(string(encodedReceipt), "café") {
		t.Fatalf("json.Marshal(Gmail source receipt) = %s, error %v; want no passage content", encodedReceipt, err)
	}
	if _, err := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, func(context.Context, SourceReference) (SourceDocument, error) {
		t.Fatal("replayed Gmail source grant reached the resolver")
		return SourceDocument{}, nil
	}); !errors.Is(err, ErrSourceReadReplay) {
		t.Fatalf("Runtime.ReadGrantedSource(Gmail replay) error = %v, want ErrSourceReadReplay", err)
	}
}

func TestGmailSourceReadExpiryRevocationAndMetadataOnlyWakeNeverResolveContent(t *testing.T) {
	t.Parallel()
	fixture := newGmailSourceReadFixture(t, []string{ScopeWakeReference, ScopeSourceContent}, []string{ToolWakeStatusRead, ToolSourceContentRead})
	now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	fixture.runtime.sourceReadNow = func() time.Time { return now }
	grantGmail := func() SourceReadGrant {
		grant, err := fixture.runtime.GrantSourceRead(context.Background(), fixture.session.ID, fixture.session.Grant.ID, fixture.reference, true, func(context.Context, SourceReference) error { return nil })
		if err != nil {
			t.Fatalf("Runtime.GrantSourceRead(Gmail exact) error = %v, want nil", err)
		}
		return grant
	}
	resolverCalls := 0
	grant := grantGmail()
	now = now.Add(SourceReadGrantTTL + time.Second)
	if _, err := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, func(context.Context, SourceReference) (SourceDocument, error) {
		resolverCalls++
		return SourceDocument{}, nil
	}); !errors.Is(err, ErrSourceReadExpired) || resolverCalls != 0 {
		t.Fatalf("Runtime.ReadGrantedSource(expired Gmail grant) error = %v, resolver calls %d; want expiry and no source read", err, resolverCalls)
	}
	now = now.Add(time.Second)
	grant = grantGmail()
	if _, err := fixture.runtime.RevokeSourceRead(fixture.session.ID, fixture.session.Grant.ID, grant.ID); err != nil {
		t.Fatalf("Runtime.RevokeSourceRead(Gmail grant) error = %v, want nil", err)
	}
	if _, err := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, func(context.Context, SourceReference) (SourceDocument, error) {
		resolverCalls++
		return SourceDocument{}, nil
	}); !errors.Is(err, ErrSourceReadRevoked) || resolverCalls != 0 {
		t.Fatalf("Runtime.ReadGrantedSource(revoked Gmail grant) error = %v, resolver calls %d; want revocation and no source read", err, resolverCalls)
	}

	metadataOnly := newGmailSourceReadFixture(t, []string{ScopeWakeReference, ScopeEventMetadata}, []string{ToolWakeStatusRead, ToolEventMetadataRead})
	validatorCalls := 0
	if _, err := metadataOnly.runtime.GrantSourceRead(context.Background(), metadataOnly.session.ID, metadataOnly.session.Grant.ID, metadataOnly.reference, true, func(context.Context, SourceReference) error {
		validatorCalls++
		return nil
	}); !errors.Is(err, ErrSourceReadDenied) || validatorCalls != 0 {
		t.Fatalf("Runtime.GrantSourceRead(metadata-only Gmail wake) error = %v, validator calls %d; want denied before source validation", err, validatorCalls)
	}
}

func TestGmailSourceReadRejectsSourceDocumentWithDifferentPassageDigest(t *testing.T) {
	t.Parallel()
	fixture := newGmailSourceReadFixture(t, []string{ScopeWakeReference, ScopeSourceContent}, []string{ToolWakeStatusRead, ToolSourceContentRead})
	grant, err := fixture.runtime.GrantSourceRead(context.Background(), fixture.session.ID, fixture.session.Grant.ID, fixture.reference, true, func(context.Context, SourceReference) error { return nil })
	if err != nil {
		t.Fatalf("Runtime.GrantSourceRead(Gmail passage) error = %v, want nil", err)
	}
	if _, err := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, func(_ context.Context, reference SourceReference) (SourceDocument, error) {
		return fixture.document(reference, "different synthetic passage"), nil
	}); !errors.Is(err, ErrSourceReadMismatch) {
		t.Fatalf("Runtime.ReadGrantedSource(changed Gmail passage) error = %v, want ErrSourceReadMismatch", err)
	}
	session, err := fixture.runtime.Get(fixture.session.ID)
	if err != nil || session.SourceRead != nil {
		t.Fatalf("Runtime.Get(after changed Gmail passage) = receipt %+v, error %v; want no retained receipt", session.SourceRead, err)
	}
}

type gmailSourceReadFixture struct {
	runtime        *Runtime
	session        Session
	reference      SourceReference
	accountBinding string
	ownerBinding   string
	passage        string
}

func newGmailSourceReadFixture(t *testing.T, contextScope, toolScope []string) *gmailSourceReadFixture {
	t.Helper()
	wakes := agentcontext.NewWakeCoordinator()
	sourceRef := "gm-src-synthetic-reference-001"
	sourceDigest := strings.Repeat("a", 64)
	queued, err := wakes.ReceiveSourceReference(agentcontext.SourceReferenceInput{SourceRef: sourceRef, SourceSHA256: sourceDigest})
	if err != nil || len(queued.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.ReceiveSourceReference(synthetic Gmail) = (%+v, %v); want a metadata-only wake", queued, err)
	}
	runtime := NewRuntime(wakes, SyntheticAdapter{})
	queuedWake := queued.WakeRequests[0]
	session, err := runtime.Queue(QueueRequest{WakeID: queuedWake.ID, ContextScope: contextScope, ToolScope: toolScope, ConfirmExactScope: true})
	if err != nil {
		t.Fatalf("Runtime.Queue(Gmail source reference) error = %v, want nil", err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(Gmail source reference) error = %v, want nil", err)
	}
	passage := "café"
	passageDigest := sha256.Sum256([]byte(passage))
	accountBinding := strings.Repeat("c", 64)
	ownerBinding := strings.Repeat("d", 64)
	return &gmailSourceReadFixture{
		runtime: runtime, session: session, accountBinding: accountBinding, ownerBinding: ownerBinding, passage: passage,
		reference: SourceReference{
			ConnectorID: GmailSourceConnectorID, AccountID: GmailOwnerAccountID, Source: GmailSourceReferenceSource,
			EventID: queued.Event.ID, PayloadSHA256: queued.Event.PayloadHash, SourceRef: sourceRef, SourceSHA256: sourceDigest,
			MessageRef: "gmail-message-opaque-001", StartByte: 12, EndByte: 17, PassageSHA256: hex.EncodeToString(passageDigest[:]),
			AccountBindingSHA256: accountBinding, OwnerSessionBinding: ownerBinding,
		},
	}
}

func (fixture *gmailSourceReadFixture) document(reference SourceReference, passage string) SourceDocument {
	return SourceDocument{
		ConnectorID: reference.ConnectorID, AccountID: reference.AccountID, Source: reference.Source,
		EventID: reference.EventID, PayloadSHA256: reference.PayloadSHA256, SourceRef: reference.SourceRef,
		SourceSHA256: reference.SourceSHA256, MessageRef: reference.MessageRef, StartByte: reference.StartByte,
		EndByte: reference.EndByte, PassageSHA256: reference.PassageSHA256,
		AccountBindingSHA256: reference.AccountBindingSHA256, OwnerSessionBinding: reference.OwnerSessionBinding,
		Kind: "gmail.message.passage", Subject: "Selected Gmail message passage", Body: passage,
		Trust: "untrusted_event_content",
	}
}

type syntheticSourceReadFixture struct {
	connector  *connectors.Manager
	runtime    *Runtime
	wakes      *agentcontext.WakeCoordinator
	session    Session
	reference  SourceReference
	body       string
	bodyMarker string
}

func newSyntheticSourceReadFixture(t *testing.T) *syntheticSourceReadFixture {
	return newSyntheticSourceReadFixtureWithScope(t,
		[]string{ScopeWakeReference, ScopeSourceContent},
		[]string{ToolWakeStatusRead, ToolSourceContentRead},
	)
}

func newSyntheticSourceReadFixtureWithScope(t *testing.T, contextScope, toolScope []string) *syntheticSourceReadFixture {
	t.Helper()
	wakes := agentcontext.NewWakeCoordinator()
	connector, err := connectors.NewSyntheticMailboxManager(wakes)
	if err != nil {
		t.Fatalf("connectors.NewSyntheticMailboxManager() error = %v, want nil", err)
	}
	if _, err := connector.Connect(context.Background()); err != nil {
		t.Fatalf("Manager.Connect() error = %v, want nil", err)
	}
	syncReceipt, err := connector.Sync(context.Background())
	if err != nil || len(syncReceipt.Events) != 1 {
		t.Fatalf("Manager.Sync() = (%+v, %v), want one accepted event and nil error", syncReceipt, err)
	}
	wakeOverview := wakes.Overview()
	if len(wakeOverview.WakeRequests) == 0 {
		t.Fatal("WakeCoordinator.Overview() has no wake requests, want a subscribed synthetic agent")
	}
	wake := wakeOverview.WakeRequests[0]
	runtime := NewRuntime(wakes, SyntheticAdapter{})
	session, err := runtime.Queue(QueueRequest{
		WakeID:            wake.ID,
		ContextScope:      contextScope,
		ToolScope:         toolScope,
		ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("Runtime.Queue(exact event metadata scope) error = %v, want nil", err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start() error = %v, want nil", err)
	}
	event, err := wakes.EventByID(syncReceipt.Events[0].EventID)
	if err != nil {
		t.Fatalf("WakeCoordinator.EventByID() error = %v, want nil", err)
	}
	return &syntheticSourceReadFixture{
		connector: connector,
		runtime:   runtime,
		wakes:     wakes,
		session:   session,
		reference: SourceReference{
			ConnectorID:   connectors.SyntheticMailboxID,
			AccountID:     connectors.SyntheticAccountID,
			Source:        connectors.SyntheticEventSource,
			EventID:       event.ID,
			PayloadSHA256: event.PayloadHash,
		},
		body:       event.Body,
		bodyMarker: "[SYNTHETIC FIXTURE]",
	}
}

func (fixture *syntheticSourceReadFixture) validate(ctx context.Context, reference SourceReference) error {
	return fixture.connector.ValidateSourceReference(ctx, connectors.SourceReference{
		ConnectorID: reference.ConnectorID, AccountID: reference.AccountID,
		Source: reference.Source, EventID: reference.EventID,
		PayloadSHA256: reference.PayloadSHA256,
	})
}

func (fixture *syntheticSourceReadFixture) resolve(ctx context.Context, reference SourceReference) (SourceDocument, error) {
	content, err := fixture.connector.ResolveSource(ctx, connectors.SourceReference{
		ConnectorID: reference.ConnectorID, AccountID: reference.AccountID,
		Source: reference.Source, EventID: reference.EventID,
		PayloadSHA256: reference.PayloadSHA256,
	})
	if err != nil {
		return SourceDocument{}, err
	}
	return SourceDocument{
		ConnectorID: content.ConnectorID, AccountID: content.AccountID,
		Source: content.Source, EventID: content.EventID,
		PayloadSHA256: content.PayloadSHA256, Kind: content.Kind,
		Subject: content.Subject, Body: content.Body,
		OccurredAt: content.OccurredAt, Trust: content.Trust,
	}, nil
}

func (fixture *syntheticSourceReadFixture) grant(t *testing.T, reference SourceReference) SourceReadGrant {
	t.Helper()
	grant, err := fixture.runtime.GrantSourceRead(context.Background(), fixture.session.ID, fixture.session.Grant.ID, reference, true, fixture.validate)
	if err != nil {
		t.Fatalf("Runtime.GrantSourceRead(exact) error = %v, want nil", err)
	}
	return grant
}

func (fixture *syntheticSourceReadFixture) read(t *testing.T, grantID string) SourceReadReceipt {
	t.Helper()
	receipt, err := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grantID, fixture.resolve)
	if err != nil {
		t.Fatalf("Runtime.ReadGrantedSource(exact) error = %v, want nil", err)
	}
	return receipt
}
