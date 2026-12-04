package connectors

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"sync"
	"time"
	"unicode/utf8"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const (
	PaperlessSyntheticID     = "paperless-ngx-synthetic"
	PaperlessSyntheticSource = "synthetic.paperless.document"
	PaperlessCopyRetention   = "process_session_only"
	PaperlessCopyDisclosure  = "Disconnect blocks future fixture reads but retains imported synthetic document copies in this BHG process session. It does not delete the Paperless-side fixture or make a secure-erasure claim."
)

var (
	ErrPaperlessSyntheticConfirmation   = errors.New("explicit synthetic-only confirmation is required")
	ErrPaperlessSelectionMismatch       = errors.New("Paperless document selection no longer matches the exact source version")
	ErrPaperlessVersionNotFound         = errors.New("Paperless synthetic document version was not found")
	ErrPaperlessPreviousVersionRequired = errors.New("Paperless synthetic V1 must be imported before its V2 change")
	ErrPaperlessImportConflict          = errors.New("Paperless synthetic version was already imported with different review data")
	ErrPaperlessInvalidSelection        = errors.New("Paperless synthetic document selection is invalid")
)

// PaperlessDocumentVersionSummary is metadata for one fixed synthetic fixture
// version. It never contains document text.
type PaperlessDocumentVersionSummary struct {
	VersionID    string `json:"version_id"`
	Title        string `json:"title"`
	SourceSHA256 string `json:"source_sha256"`
	ByteLength   int    `json:"byte_length"`
	Changed      bool   `json:"changed"`
}

// PaperlessDocumentSummary identifies one synthetic document and its fixed
// versions without exposing their contents.
type PaperlessDocumentSummary struct {
	DocumentID string                            `json:"document_id"`
	Title      string                            `json:"title"`
	Versions   []PaperlessDocumentVersionSummary `json:"versions"`
}

// PaperlessSelectionPreview contains one exact source version and selected
// passage from the in-process synthetic provider.
type PaperlessSelectionPreview struct {
	DocumentID       string `json:"document_id"`
	VersionID        string `json:"version_id"`
	Title            string `json:"title"`
	SourceSHA256     string `json:"source_sha256"`
	ByteLength       int    `json:"byte_length"`
	SourceText       string `json:"source_text"`
	PassageStartByte int    `json:"passage_start_byte"`
	PassageEndByte   int    `json:"passage_end_byte"`
	PassageQuote     string `json:"passage_quote"`
	Trust            string `json:"trust"`
}

// PaperlessImportRequest binds one import to the selected version digest and
// exact UTF-8 passage shown by PreviewSelection.
type PaperlessImportRequest struct {
	DocumentID           string `json:"document_id"`
	VersionID            string `json:"version_id"`
	ExpectedSourceSHA256 string `json:"expected_source_sha256"`
	PassageStartByte     int    `json:"passage_start_byte"`
	PassageEndByte       int    `json:"passage_end_byte"`
	PassageQuote         string `json:"passage_quote"`
	ConfirmSyntheticOnly bool   `json:"confirm_synthetic_only"`
}

// PaperlessImportedCopy records one in-memory synthetic source copy. Source
// bytes remain private to the pilot; the response exposes only digest and the
// exact reviewed passage.
type PaperlessImportedCopy struct {
	DocumentID       string    `json:"document_id"`
	VersionID        string    `json:"version_id"`
	Title            string    `json:"title"`
	SourceSHA256     string    `json:"source_sha256"`
	ByteLength       int       `json:"byte_length"`
	PassageStartByte int       `json:"passage_start_byte"`
	PassageEndByte   int       `json:"passage_end_byte"`
	PassageQuote     string    `json:"passage_quote"`
	ImportedAt       time.Time `json:"imported_at"`
	Retention        string    `json:"retention"`
	SyntheticOnly    bool      `json:"synthetic_only"`
	Duplicate        bool      `json:"duplicate"`
	content          []byte
}

// PaperlessApprovalPreview is a synthetic dependency fixture used to rehearse
// version-scoped invalidation. It is not a product or provider authorization.
type PaperlessApprovalPreview struct {
	ApprovalID           string `json:"approval_id"`
	DocumentID           string `json:"document_id"`
	VersionID            string `json:"version_id"`
	SourceSHA256         string `json:"source_sha256"`
	Status               string `json:"status"`
	InvalidatedByVersion string `json:"invalidated_by_version,omitempty"`
	FixtureOnly          bool   `json:"fixture_only"`
}

// PaperlessPilotSnapshot reports the in-process fake connector and the exact
// synthetic copies and dependent approval fixtures it retains.
type PaperlessPilotSnapshot struct {
	Connector             Snapshot                   `json:"connector"`
	CheckpointPersistence string                     `json:"checkpoint_persistence"`
	Documents             []PaperlessDocumentSummary `json:"documents"`
	ImportedCopies        []PaperlessImportedCopy    `json:"imported_copies"`
	ApprovalPreviews      []PaperlessApprovalPreview `json:"approval_previews"`
	CopyRetention         string                     `json:"copy_retention"`
	CopyDisclosure        string                     `json:"copy_disclosure"`
	ProviderContacted     bool                       `json:"provider_contacted"`
	ProviderWritesEnabled bool                       `json:"provider_writes_enabled"`
}

// PaperlessImportReceipt reports one exact version import and only the
// synthetic approval fixtures invalidated by that document's changed digest.
type PaperlessImportReceipt struct {
	Snapshot               PaperlessPilotSnapshot `json:"snapshot"`
	Copy                   PaperlessImportedCopy  `json:"copy"`
	InvalidatedApprovalIDs []string               `json:"invalidated_approval_ids"`
	Duplicate              bool                   `json:"duplicate"`
}

type paperlessVersion struct {
	summary      PaperlessDocumentVersionSummary
	content      []byte
	passageStart int
	passageEnd   int
}

type paperlessDocument struct {
	ID       string
	Title    string
	Versions []paperlessVersion
}

type syntheticPaperlessProvider struct {
	mu         sync.Mutex
	connected  bool
	permission PermissionState
	documents  map[string]paperlessDocument
}

// PaperlessPilot composes the existing generic connector lifecycle with one
// fixed, in-process Paperless-shaped fixture. It has no network or credential
// implementation and keeps imported copies only for the process session.
type PaperlessPilot struct {
	mu         sync.Mutex
	provider   *syntheticPaperlessProvider
	manager    *Manager
	changeWake *PaperlessChangeWakeConsumer
	copies     map[string]PaperlessImportedCopy
	approvals  map[string]PaperlessApprovalPreview
}

// NewSyntheticPaperlessPilot creates the fake provider and its session-only
// document review state. No Paperless service is contacted.
func NewSyntheticPaperlessPilot(wakes *agentcontext.WakeCoordinator) (*PaperlessPilot, error) {
	return NewSyntheticPaperlessPilotWithReferenceWakeRepository(wakes, newPaperlessReferenceWakeMemoryRepository())
}

// NewSyntheticPaperlessPilotWithReferenceWakeRepository creates the fixed fake
// provider and binds its digest-only change cursor to the supplied repository.
// Imported source copies and connection permission remain process-session-only.
func NewSyntheticPaperlessPilotWithReferenceWakeRepository(wakes *agentcontext.WakeCoordinator, repository ReferenceWakeStateRepository) (*PaperlessPilot, error) {
	if wakes == nil || repository == nil {
		return nil, ErrInvalidConnector
	}
	provider := newSyntheticPaperlessProvider()
	manager, err := NewManager(provider, wakes)
	if err != nil {
		return nil, err
	}
	changeWake, err := newPaperlessChangeWakeConsumer(provider, wakes, repository)
	if err != nil {
		return nil, err
	}
	return &PaperlessPilot{
		provider:   provider,
		manager:    manager,
		changeWake: changeWake,
		copies:     make(map[string]PaperlessImportedCopy),
		approvals:  make(map[string]PaperlessApprovalPreview),
	}, nil
}

// Snapshot returns metadata only for the fixed documents and retained copies.
func (p *PaperlessPilot) Snapshot() PaperlessPilotSnapshot {
	if p == nil || p.manager == nil || p.provider == nil {
		return PaperlessPilotSnapshot{Documents: []PaperlessDocumentSummary{}, ImportedCopies: []PaperlessImportedCopy{}, ApprovalPreviews: []PaperlessApprovalPreview{}, CopyRetention: PaperlessCopyRetention, CopyDisclosure: PaperlessCopyDisclosure}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.snapshotLocked()
}

// Connect requires an explicit synthetic-only confirmation before activating
// the fixture connector.
func (p *PaperlessPilot) Connect(ctx context.Context, confirmSyntheticOnly bool) (PaperlessPilotSnapshot, error) {
	if p == nil || p.manager == nil {
		return PaperlessPilotSnapshot{}, ErrInvalidConnector
	}
	if ctx == nil {
		return PaperlessPilotSnapshot{}, ErrInvalidConnector
	}
	if !confirmSyntheticOnly {
		return p.Snapshot(), ErrPaperlessSyntheticConfirmation
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := p.manager.Connect(ctx); err != nil {
		return p.snapshotLocked(), err
	}
	return p.snapshotLocked(), nil
}

// Disconnect stops future fixture reads but deliberately retains every
// imported synthetic source copy and its approval history.
func (p *PaperlessPilot) Disconnect(ctx context.Context) (PaperlessPilotSnapshot, error) {
	if p == nil || p.manager == nil {
		return PaperlessPilotSnapshot{}, ErrInvalidConnector
	}
	if ctx == nil {
		return PaperlessPilotSnapshot{}, ErrInvalidConnector
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := p.manager.Disconnect(ctx); err != nil {
		return p.snapshotLocked(), err
	}
	if p.changeWake != nil {
		if err := p.changeWake.cancelQueuedSourceChangeWakes(nil); err != nil {
			return p.snapshotLocked(), err
		}
	}
	return p.snapshotLocked(), nil
}

// ListDocuments returns bounded version metadata after a live permission
// recheck against the fake provider.
func (p *PaperlessPilot) ListDocuments(ctx context.Context) ([]PaperlessDocumentSummary, error) {
	if p == nil || p.provider == nil {
		return nil, ErrInvalidConnector
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.checkReadPermission(ctx); err != nil {
		return nil, err
	}
	return p.provider.documentSummaries(), nil
}

// PreviewSelection returns the exact bytes and default passage for one
// synthetic document version after a permission recheck.
func (p *PaperlessPilot) PreviewSelection(ctx context.Context, documentID, versionID string) (PaperlessSelectionPreview, error) {
	if p == nil || p.provider == nil {
		return PaperlessSelectionPreview{}, ErrInvalidConnector
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.checkReadPermission(ctx); err != nil {
		return PaperlessSelectionPreview{}, err
	}
	version, document, ok := p.provider.findVersion(documentID, versionID)
	if !ok {
		return PaperlessSelectionPreview{}, ErrPaperlessVersionNotFound
	}
	return PaperlessSelectionPreview{
		DocumentID: document.ID, VersionID: version.summary.VersionID, Title: document.Title,
		SourceSHA256: version.summary.SourceSHA256, ByteLength: version.summary.ByteLength,
		SourceText: string(bytes.Clone(version.content)), PassageStartByte: version.passageStart,
		PassageEndByte: version.passageEnd, PassageQuote: string(version.content[version.passageStart:version.passageEnd]),
		Trust: "untrusted_synthetic_document",
	}, nil
}

// ImportSelection stores one exact synthetic version and passage. A changed
// version invalidates only current fixture approvals bound to the same
// document's previous digest; other document dependencies remain current.
func (p *PaperlessPilot) ImportSelection(ctx context.Context, request PaperlessImportRequest) (PaperlessImportReceipt, error) {
	if p == nil || p.manager == nil || p.provider == nil {
		return PaperlessImportReceipt{}, ErrInvalidConnector
	}
	if !request.ConfirmSyntheticOnly {
		return PaperlessImportReceipt{}, ErrPaperlessSyntheticConfirmation
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.checkReadPermission(ctx); err != nil {
		return PaperlessImportReceipt{}, err
	}
	version, document, ok := p.provider.findVersion(request.DocumentID, request.VersionID)
	if !ok {
		return PaperlessImportReceipt{}, ErrPaperlessVersionNotFound
	}
	if !validPaperlessSelection(version.content, request) {
		return PaperlessImportReceipt{}, ErrPaperlessInvalidSelection
	}
	if request.ExpectedSourceSHA256 != version.summary.SourceSHA256 {
		return PaperlessImportReceipt{}, ErrPaperlessSelectionMismatch
	}
	key := paperlessCopyKey(document.ID, version.summary.VersionID)
	if version.summary.VersionID == "v2" {
		if _, importedV1 := p.copies[paperlessCopyKey(document.ID, "v1")]; !importedV1 {
			return PaperlessImportReceipt{}, ErrPaperlessPreviousVersionRequired
		}
	}
	if existing, exists := p.copies[key]; exists {
		if existing.SourceSHA256 != version.summary.SourceSHA256 || existing.PassageStartByte != request.PassageStartByte ||
			existing.PassageEndByte != request.PassageEndByte || existing.PassageQuote != request.PassageQuote {
			return PaperlessImportReceipt{}, ErrPaperlessImportConflict
		}
		existing.Duplicate = true
		return PaperlessImportReceipt{
			Snapshot: p.snapshotLocked(), Copy: existing, InvalidatedApprovalIDs: []string{}, Duplicate: true,
		}, nil
	}
	copy := PaperlessImportedCopy{
		DocumentID: document.ID, VersionID: version.summary.VersionID, Title: document.Title,
		SourceSHA256: version.summary.SourceSHA256, ByteLength: version.summary.ByteLength,
		PassageStartByte: request.PassageStartByte, PassageEndByte: request.PassageEndByte,
		PassageQuote: request.PassageQuote, ImportedAt: time.Now().UTC(), Retention: PaperlessCopyRetention,
		SyntheticOnly: true, content: bytes.Clone(version.content),
	}
	p.copies[key] = copy
	if version.summary.VersionID == "v1" {
		approvalID := paperlessApprovalID(document.ID, version.summary.VersionID)
		if _, exists := p.approvals[approvalID]; !exists {
			p.approvals[approvalID] = PaperlessApprovalPreview{
				ApprovalID: approvalID, DocumentID: document.ID, VersionID: version.summary.VersionID,
				SourceSHA256: version.summary.SourceSHA256, Status: "current", FixtureOnly: true,
			}
		}
	}
	invalidated := make([]string, 0)
	for id, approval := range p.approvals {
		if approval.DocumentID != document.ID || approval.Status != "current" || approval.SourceSHA256 == version.summary.SourceSHA256 {
			continue
		}
		approval.Status = "stale"
		approval.InvalidatedByVersion = version.summary.VersionID
		p.approvals[id] = approval
		invalidated = append(invalidated, id)
	}
	sort.Strings(invalidated)
	return PaperlessImportReceipt{
		Snapshot: p.snapshotLocked(), Copy: copy, InvalidatedApprovalIDs: invalidated,
	}, nil
}

func (p *PaperlessPilot) checkReadPermission(ctx context.Context) error {
	if ctx == nil || p == nil || p.manager == nil || p.provider == nil {
		return ErrInvalidConnector
	}
	if p.manager.Snapshot().State != StateConnected {
		return ErrNotConnected
	}
	permission, err := p.provider.CheckPermission(ctx)
	if err != nil {
		return err
	}
	if permission != PermissionGranted {
		return permissionError(permission)
	}
	return nil
}

func (p *PaperlessPilot) snapshotLocked() PaperlessPilotSnapshot {
	copies := make([]PaperlessImportedCopy, 0, len(p.copies))
	for _, copy := range p.copies {
		copy.content = nil
		copy.Duplicate = false
		copies = append(copies, copy)
	}
	sort.Slice(copies, func(i, j int) bool {
		if copies[i].DocumentID == copies[j].DocumentID {
			return copies[i].VersionID < copies[j].VersionID
		}
		return copies[i].DocumentID < copies[j].DocumentID
	})
	approvals := make([]PaperlessApprovalPreview, 0, len(p.approvals))
	for _, approval := range p.approvals {
		approvals = append(approvals, approval)
	}
	sort.Slice(approvals, func(i, j int) bool { return approvals[i].ApprovalID < approvals[j].ApprovalID })
	connector := p.manager.Snapshot()
	if p.changeWake != nil {
		wakeSnapshot := p.changeWake.snapshot(context.Background())
		connector.Permission = wakeSnapshot.Permission
		connector.State = wakeSnapshot.State
		connector.CursorAvailable = wakeSnapshot.CursorAvailable
		connector.AcceptedEventCount = wakeSnapshot.AcceptedEventCount
		connector.DuplicateEventCount = wakeSnapshot.DuplicateEventCount
		connector.CredentialsLoaded = false
		connector.SessionOnly = true
	}
	return PaperlessPilotSnapshot{
		Connector: connector, CheckpointPersistence: p.changeWake.persistenceMode(), Documents: p.provider.documentSummaries(),
		ImportedCopies: copies, ApprovalPreviews: approvals, CopyRetention: PaperlessCopyRetention,
		CopyDisclosure: PaperlessCopyDisclosure, ProviderContacted: false, ProviderWritesEnabled: false,
	}
}

func validPaperlessSelection(source []byte, request PaperlessImportRequest) bool {
	if len(source) == 0 || request.PassageQuote == "" || len(request.PassageQuote) > 4096 ||
		request.PassageStartByte < 0 || request.PassageEndByte <= request.PassageStartByte || request.PassageEndByte > len(source) {
		return false
	}
	return utf8.Valid(source[:request.PassageStartByte]) && utf8.Valid(source[:request.PassageEndByte]) &&
		bytes.Equal(source[request.PassageStartByte:request.PassageEndByte], []byte(request.PassageQuote))
}

func paperlessCopyKey(documentID, versionID string) string {
	return documentID + "\x00" + versionID
}

func paperlessApprovalID(documentID, versionID string) string {
	return "synthetic-paperless-approval-" + documentID + "-" + versionID
}

func newSyntheticPaperlessProvider() *syntheticPaperlessProvider {
	provider := &syntheticPaperlessProvider{
		permission: PermissionNotConnected,
		documents: map[string]paperlessDocument{
			"paperless-synthetic-cafe-policy": {
				ID: "paperless-synthetic-cafe-policy", Title: "Synthetic Café rate policy",
				Versions: []paperlessVersion{
					newPaperlessVersion("v1", "Original synthetic rate policy", "[SYNTHETIC] Café technicians receive $17 per hour under the current policy.\nThis Paperless fixture is not a real document.\n", "[SYNTHETIC] Café technicians receive $17 per hour under the current policy."),
					newPaperlessVersion("v2", "Changed synthetic rate policy", "[SYNTHETIC] Café technicians receive $19 per hour under the revised policy.\nThis Paperless fixture is not a real document.\n", "[SYNTHETIC] Café technicians receive $19 per hour under the revised policy."),
				},
			},
			"paperless-synthetic-mileage-policy": {
				ID: "paperless-synthetic-mileage-policy", Title: "Synthetic mileage policy",
				Versions: []paperlessVersion{
					newPaperlessVersion("v1", "Unrelated synthetic mileage policy", "[SYNTHETIC] Mileage reimbursement is $0.67 per mile.\nThis Paperless fixture is not a real document.\n", "[SYNTHETIC] Mileage reimbursement is $0.67 per mile."),
				},
			},
		},
	}
	for _, document := range provider.documents {
		markPaperlessVersionChanges(document.Versions)
	}
	return provider
}

func newPaperlessDocument(documentID, title string, versions ...paperlessVersion) paperlessDocument {
	markPaperlessVersionChanges(versions)
	return paperlessDocument{ID: documentID, Title: title, Versions: versions}
}

func markPaperlessVersionChanges(versions []paperlessVersion) {
	for index := range versions {
		versions[index].summary.Changed = index > 0 &&
			versions[index].summary.SourceSHA256 != versions[index-1].summary.SourceSHA256
	}
}

func newPaperlessVersion(versionID, title, sourceText, passage string) paperlessVersion {
	content := []byte(sourceText)
	start := bytes.Index(content, []byte(passage))
	if start < 0 {
		panic("synthetic Paperless passage must occur in its source")
	}
	end := start + len([]byte(passage))
	digest := sha256.Sum256(content)
	return paperlessVersion{
		summary: PaperlessDocumentVersionSummary{
			VersionID: versionID, Title: title, SourceSHA256: hex.EncodeToString(digest[:]), ByteLength: len(content),
		},
		content: content, passageStart: start, passageEnd: end,
	}
}

func (provider *syntheticPaperlessProvider) ID() string { return PaperlessSyntheticID }
func (provider *syntheticPaperlessProvider) DisplayName() string {
	return "Synthetic Paperless-ngx fixture"
}
func (provider *syntheticPaperlessProvider) EventSource() string { return PaperlessSyntheticSource }

func (provider *syntheticPaperlessProvider) Connect(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	provider.connected = true
	provider.permission = PermissionGranted
	return nil
}

func (provider *syntheticPaperlessProvider) Disconnect(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	provider.connected = false
	provider.permission = PermissionNotConnected
	return nil
}

func (provider *syntheticPaperlessProvider) CheckPermission(ctx context.Context) (PermissionState, error) {
	if err := ctx.Err(); err != nil {
		return PermissionUnknown, err
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if !provider.connected {
		return PermissionNotConnected, nil
	}
	return provider.permission, nil
}

func (provider *syntheticPaperlessProvider) Fetch(ctx context.Context, cursor string) (Page, error) {
	if err := ctx.Err(); err != nil {
		return Page{}, err
	}
	provider.mu.Lock()
	connected := provider.connected
	permission := provider.permission
	provider.mu.Unlock()
	if !connected {
		return Page{}, ErrNotConnected
	}
	if permission != PermissionGranted {
		return Page{}, permissionError(permission)
	}
	return Page{Messages: []Message{}, NextCursor: cursor}, nil
}

func (provider *syntheticPaperlessProvider) documentSummaries() []PaperlessDocumentSummary {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	documents := make([]PaperlessDocumentSummary, 0, len(provider.documents))
	for _, document := range provider.documents {
		versions := make([]PaperlessDocumentVersionSummary, len(document.Versions))
		for index, version := range document.Versions {
			versions[index] = version.summary
		}
		documents = append(documents, PaperlessDocumentSummary{DocumentID: document.ID, Title: document.Title, Versions: versions})
	}
	sort.Slice(documents, func(i, j int) bool { return documents[i].DocumentID < documents[j].DocumentID })
	return documents
}

func (provider *syntheticPaperlessProvider) findVersion(documentID, versionID string) (paperlessVersion, paperlessDocument, bool) {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	document, exists := provider.documents[documentID]
	if !exists {
		return paperlessVersion{}, paperlessDocument{}, false
	}
	for _, version := range document.Versions {
		if version.summary.VersionID == versionID {
			version.content = bytes.Clone(version.content)
			return version, document, true
		}
	}
	return paperlessVersion{}, paperlessDocument{}, false
}

func (provider *syntheticPaperlessProvider) setPermissionForTest(state PermissionState) {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	provider.permission = state
}
