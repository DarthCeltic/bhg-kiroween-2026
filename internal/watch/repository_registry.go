package watch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	// RegistryCheckpointVersion identifies the synthetic Watch checkpoint schema.
	RegistryCheckpointVersion = 1
	// RegistryRepositoryLimit bounds distinct registry entries.
	RegistryRepositoryLimit = 64
	// RegistryChangeLimit bounds retained source-change classifications per Watch.
	RegistryChangeLimit = 32
	// RegistryPathLimit bounds F20 source-lineage paths retained by Watch.
	RegistryPathLimit = 64
	// RegistryAssertionLimit bounds F20 assertion references retained by Watch.
	RegistryAssertionLimit = 5000
	// RegistryOperationLimit bounds F20 operation references retained by Watch.
	RegistryOperationLimit = 100
	// RegistryRetentionLabel marks data as synthetic repository evidence only.
	RegistryRetentionLabel = "synthetic_repository_test_only_unqualified"
)

var (
	// ErrRegistryUnavailable indicates that the injected repository cannot be read.
	ErrRegistryUnavailable = errors.New("Watch registry repository is unavailable")
	// ErrMalformedCheckpoint indicates that retained Watch state violates its schema or bindings.
	ErrMalformedCheckpoint = errors.New("Watch registry checkpoint is malformed")
	// ErrImpactReferencesNeeded indicates a changed digest lacks its exact F20 impact snapshot.
	ErrImpactReferencesNeeded = errors.New("changed Watch source requires the exact F20 impact references")
	// ErrInvalidImpactReferences indicates F20 references do not bind the classified source pair.
	ErrInvalidImpactReferences = errors.New("Watch impact references do not match the classified source pair")
)

// RegistryCheckpoint is a versioned, synthetic-only repository projection.
// It is not a product persistence format and does not qualify F13 storage.
type RegistryCheckpoint struct {
	SchemaVersion int               `json:"schema_version"`
	Revision      uint64            `json:"revision"`
	Watches       []RepositoryWatch `json:"watches"`
}

// RegistryRepository is an injected persistence boundary. A production
// implementation must provide atomic compare-and-swap and pass F13 before it
// can be used for real Watch data. This package ships no product adapter.
type RegistryRepository interface {
	Load(context.Context) (RegistryCheckpoint, error)
	CompareAndSwap(context.Context, uint64, RegistryCheckpoint) error
}

// RepositorySourceVersion keeps only source identity, digest, and times. It
// deliberately omits filenames, URLs, bytes, and excerpts.
type RepositorySourceVersion struct {
	VersionID  string    `json:"version_id"`
	Number     int       `json:"number"`
	SourceID   string    `json:"source_id"`
	SHA256     string    `json:"sha256"`
	ByteLength int       `json:"byte_length"`
	ImportedAt time.Time `json:"imported_at"`
	RecordedAt time.Time `json:"recorded_at"`
}

// ImpactAssertionReference is the redacted assertion/source binding from one
// exact F20 impact read.
type ImpactAssertionReference struct {
	AssertionID         string   `json:"assertion_id"`
	Version             int      `json:"version"`
	SourceID            string   `json:"source_id"`
	SourceSHA256        string   `json:"source_sha256"`
	Path                []string `json:"path"`
	QuoteStatus         string   `json:"quote_status"`
	PotentiallyAffected bool     `json:"potentially_affected"`
}

// ImpactOperationEvidenceReference binds one operation's evidence to an
// exact assertion and source version.
type ImpactOperationEvidenceReference struct {
	AssertionID         string `json:"assertion_id"`
	Version             int    `json:"version"`
	CurrentVersion      int    `json:"current_version"`
	CurrentVersionMatch bool   `json:"current_version_match"`
	CurrentSourceMatch  bool   `json:"current_source_match"`
	SourceID            string `json:"source_id"`
	SourceSHA256        string `json:"source_sha256"`
}

// ImpactOperationReference is the minimum redacted operation state returned
// by the F20 impact matrix. It contains no payload, recipient, or authority.
type ImpactOperationReference struct {
	OperationID         string                             `json:"operation_id"`
	AuthorizationStatus string                             `json:"authorization_status"`
	ExecutionStatus     string                             `json:"execution_status"`
	Evidence            []ImpactOperationEvidenceReference `json:"evidence"`
}

// SourceImpactReferences records the bounded references used by one F20
// impact read. Incomplete snapshots stay explicitly incomplete after reopen.
type SourceImpactReferences struct {
	BaselineSourceID   string                     `json:"baseline_source_id"`
	BaselineSHA256     string                     `json:"baseline_sha256"`
	ComparisonSourceID string                     `json:"comparison_source_id"`
	ComparisonSHA256   string                     `json:"comparison_sha256"`
	LineagePath        []string                   `json:"lineage_path"`
	Complete           bool                       `json:"complete"`
	Assertions         []ImpactAssertionReference `json:"assertions"`
	Operations         []ImpactOperationReference `json:"operations"`
}

// ClassifiedSourceChange ties one digest classification to the exact
// reference-only F20 snapshot used for its affected-operation preview.
type ClassifiedSourceChange struct {
	Sequence         int                     `json:"sequence"`
	Classification   string                  `json:"classification"`
	Baseline         RepositorySourceVersion `json:"baseline"`
	Comparison       RepositorySourceVersion `json:"comparison"`
	ImpactReferences *SourceImpactReferences `json:"impact_references,omitempty"`
	RecordedAt       time.Time               `json:"recorded_at"`
}

// RepositoryWatch is the reopenable F19 registry record. The explicit
// retention label prevents a synthetic repository from being mistaken for
// qualified durable product storage.
type RepositoryWatch struct {
	ID                 string                    `json:"id"`
	Label              string                    `json:"label"`
	State              string                    `json:"state"`
	Revision           uint64                    `json:"revision"`
	CurrentVersion     int                       `json:"current_version"`
	LastClassification string                    `json:"last_classification"`
	Versions           []RepositorySourceVersion `json:"versions"`
	Changes            []ClassifiedSourceChange  `json:"changes"`
	CreatedAt          time.Time                 `json:"created_at"`
	UpdatedAt          time.Time                 `json:"updated_at"`
	Retention          string                    `json:"retention"`
}

// RepositoryRegistry consumes explicitly selected source snapshots and
// retains their reference-only F20 impact reads through the repository port.
// It does not fetch sources, classify semantics, queue agents, or qualify F13.
type RepositoryRegistry struct {
	mu         sync.Mutex
	repository RegistryRepository
	now        func() time.Time
}

func OpenRepositoryRegistry(ctx context.Context, repository RegistryRepository) (*RepositoryRegistry, error) {
	if repository == nil {
		return nil, ErrRegistryUnavailable
	}
	registry := &RepositoryRegistry{repository: repository, now: func() time.Time { return time.Now().UTC() }}
	if _, err := registry.load(ctx); err != nil {
		return nil, err
	}
	return registry, nil
}

func (r *RepositoryRegistry) List(ctx context.Context) ([]RepositoryWatch, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	checkpoint, err := r.load(ctx)
	if err != nil {
		return nil, err
	}
	watches := make([]RepositoryWatch, len(checkpoint.Watches))
	for i := range checkpoint.Watches {
		watches[i] = cloneRepositoryWatch(checkpoint.Watches[i])
	}
	return watches, nil
}

func (r *RepositoryRegistry) Get(ctx context.Context, watchID string) (RepositoryWatch, error) {
	if r == nil || !validOpaqueReference(watchID, 160) {
		return RepositoryWatch{}, ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	checkpoint, err := r.load(ctx)
	if err != nil {
		return RepositoryWatch{}, err
	}
	for _, entry := range checkpoint.Watches {
		if entry.ID == watchID {
			return cloneRepositoryWatch(entry), nil
		}
	}
	return RepositoryWatch{}, ErrNotFound
}

func (r *RepositoryRegistry) Register(ctx context.Context, label string, snapshot SnapshotRef) (RepositoryWatch, bool, error) {
	if r == nil || !validLabel(label) || !validSnapshot(snapshot) {
		return RepositoryWatch{}, false, ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	checkpoint, err := r.load(ctx)
	if err != nil {
		return RepositoryWatch{}, false, err
	}
	label = strings.TrimSpace(label)
	for _, entry := range checkpoint.Watches {
		if entry.Label == label {
			if entry.Versions[0].SourceID != snapshot.SourceID || entry.Versions[0].SHA256 != snapshot.SHA256 {
				return RepositoryWatch{}, false, ErrSourceConflict
			}
			return cloneRepositoryWatch(entry), false, nil
		}
	}
	if len(checkpoint.Watches) >= RegistryRepositoryLimit {
		return RepositoryWatch{}, false, ErrRegistryFull
	}
	watchID, err := randomID("watch")
	if err != nil {
		return RepositoryWatch{}, false, fmt.Errorf("create repository Watch ID: %w", err)
	}
	versionID, err := randomID("version")
	if err != nil {
		return RepositoryWatch{}, false, fmt.Errorf("create repository Watch version ID: %w", err)
	}
	now := r.now().UTC()
	entry := RepositoryWatch{
		ID: watchID, Label: label, State: StateActive, Revision: 1,
		CurrentVersion: 1, LastClassification: ClassificationBaseline,
		Versions: []RepositorySourceVersion{repositorySourceVersion(versionID, 1, snapshot, now)},
		Changes:  []ClassifiedSourceChange{}, CreatedAt: now, UpdatedAt: now,
		Retention: RegistryRetentionLabel,
	}
	checkpoint.Watches = append(checkpoint.Watches, entry)
	if err := r.save(ctx, checkpoint); err != nil {
		return RepositoryWatch{}, false, err
	}
	return cloneRepositoryWatch(entry), true, nil
}

// ClassifySource appends a selected digest and the exact F20 impact references
// in one repository compare-and-swap. A changed digest without a matching
// impact snapshot is rejected instead of recorded as a complete Watch result.
func (r *RepositoryRegistry) ClassifySource(
	ctx context.Context,
	watchID string,
	expectedRevision uint64,
	snapshot SnapshotRef,
	impact *SourceImpactReferences,
) (RepositoryWatch, bool, error) {
	if !validSnapshot(snapshot) {
		return RepositoryWatch{}, false, ErrInvalidRequest
	}
	return r.ClassifySourceWithLoader(ctx, watchID, expectedRevision, snapshot.SourceID, snapshot.SHA256, func() (SnapshotRef, error) {
		return snapshot, nil
	}, impact)
}

// ClassifySourceWithLoader validates Watch state and the expected revision
// before it invokes a bounded local source reader. The loader runs under the
// registry lock and must be local, read-only, bounded, and non-reentrant. The
// method commits only when the loaded source ID/digest equal the requested identity.
func (r *RepositoryRegistry) ClassifySourceWithLoader(
	ctx context.Context,
	watchID string,
	expectedRevision uint64,
	sourceID, expectedSHA256 string,
	load func() (SnapshotRef, error),
	impact *SourceImpactReferences,
) (RepositoryWatch, bool, error) {
	return r.classifySource(ctx, watchID, expectedRevision, sourceID, expectedSHA256, load, impact, nil, true)
}

// ClassifySourceWithImpactReader validates the active Watch and exact revision
// before reading the selected source and, only when its digest changed, before
// reading the corresponding F20 impact references. Both callbacks execute
// under the registry lock, so a concurrent pause or revocation cannot trigger
// either read after it wins the state transition. The impact reader must be
// local, read-only, bounded, and non-reentrant.
func (r *RepositoryRegistry) ClassifySourceWithImpactReader(
	ctx context.Context,
	watchID string,
	expectedRevision uint64,
	sourceID, expectedSHA256 string,
	load func() (SnapshotRef, error),
	readImpact func(SnapshotRef, SnapshotRef) (SourceImpactReferences, error),
) (RepositoryWatch, bool, error) {
	if readImpact == nil {
		return RepositoryWatch{}, false, ErrInvalidRequest
	}
	return r.classifySource(ctx, watchID, expectedRevision, sourceID, expectedSHA256, load, nil, readImpact, false)
}

func (r *RepositoryRegistry) classifySource(
	ctx context.Context,
	watchID string,
	expectedRevision uint64,
	sourceID, expectedSHA256 string,
	load func() (SnapshotRef, error),
	impact *SourceImpactReferences,
	readImpact func(SnapshotRef, SnapshotRef) (SourceImpactReferences, error),
	rejectImpactOnUnchanged bool,
) (RepositoryWatch, bool, error) {
	if r == nil || !validOpaqueReference(watchID, 160) || expectedRevision == 0 ||
		!validSourceIdentity(sourceID, expectedSHA256) || load == nil {
		return RepositoryWatch{}, false, ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	checkpoint, err := r.load(ctx)
	if err != nil {
		return RepositoryWatch{}, false, err
	}
	index := -1
	for i := range checkpoint.Watches {
		if checkpoint.Watches[i].ID == watchID {
			index = i
			break
		}
	}
	if index < 0 {
		return RepositoryWatch{}, false, ErrNotFound
	}
	entry := checkpoint.Watches[index]
	for _, prior := range entry.Versions {
		if prior.SourceID == sourceID {
			if prior.SHA256 != expectedSHA256 {
				return RepositoryWatch{}, false, ErrSourceConflict
			}
			return cloneRepositoryWatch(entry), false, nil
		}
	}
	if entry.Revision != expectedRevision {
		return RepositoryWatch{}, false, ErrRevisionConflict
	}
	if entry.State != StateActive {
		return RepositoryWatch{}, false, ErrStateConflict
	}
	if len(entry.Versions) >= MaxSourceVersions || len(entry.Changes) >= RegistryChangeLimit {
		return RepositoryWatch{}, false, ErrVersionFull
	}
	snapshot, err := load()
	if err != nil {
		return RepositoryWatch{}, false, err
	}
	if !validSnapshot(snapshot) {
		return RepositoryWatch{}, false, ErrInvalidRequest
	}
	if snapshot.SourceID != sourceID || snapshot.SHA256 != expectedSHA256 {
		return RepositoryWatch{}, false, ErrSnapshotMismatch
	}
	previous := entry.Versions[len(entry.Versions)-1]
	classification := ClassificationChanged
	if previous.SHA256 == snapshot.SHA256 {
		classification = ClassificationUnchanged
		if rejectImpactOnUnchanged && impact != nil {
			return RepositoryWatch{}, false, ErrInvalidImpactReferences
		}
	} else {
		if readImpact != nil {
			loadedImpact, impactErr := readImpact(snapshotRefFromRepositoryVersion(previous), snapshot)
			if impactErr != nil {
				return RepositoryWatch{}, false, impactErr
			}
			impact = &loadedImpact
		}
		if impact == nil {
			return RepositoryWatch{}, false, ErrImpactReferencesNeeded
		}
		if !validSourceImpactReferences(*impact, previous, snapshot) {
			return RepositoryWatch{}, false, ErrInvalidImpactReferences
		}
	}
	now := r.now().UTC()
	versionID, err := randomID("version")
	if err != nil {
		return RepositoryWatch{}, false, fmt.Errorf("create repository Watch version ID: %w", err)
	}
	current := repositorySourceVersion(versionID, entry.CurrentVersion+1, snapshot, now)
	change := ClassifiedSourceChange{
		Sequence: len(entry.Changes) + 2, Classification: classification,
		Baseline: previous, Comparison: current, RecordedAt: now,
	}
	if impact != nil {
		copied := cloneSourceImpactReferences(*impact)
		change.ImpactReferences = &copied
	}
	entry.Versions = append(entry.Versions, current)
	entry.Changes = append(entry.Changes, change)
	entry.CurrentVersion++
	entry.Revision++
	entry.LastClassification = classification
	entry.UpdatedAt = now
	checkpoint.Watches[index] = entry
	if err := r.save(ctx, checkpoint); err != nil {
		return RepositoryWatch{}, false, err
	}
	return cloneRepositoryWatch(entry), true, nil
}

func (r *RepositoryRegistry) SetState(ctx context.Context, watchID string, expectedRevision uint64, nextState string) (RepositoryWatch, error) {
	if r == nil || !validOpaqueReference(watchID, 160) || expectedRevision == 0 ||
		(nextState != StateActive && nextState != StatePaused && nextState != StateRevoked) {
		return RepositoryWatch{}, ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	checkpoint, err := r.load(ctx)
	if err != nil {
		return RepositoryWatch{}, err
	}
	for i := range checkpoint.Watches {
		entry := checkpoint.Watches[i]
		if entry.ID != watchID {
			continue
		}
		if entry.Revision != expectedRevision {
			return RepositoryWatch{}, ErrRevisionConflict
		}
		if entry.State == StateRevoked && nextState != StateRevoked {
			return RepositoryWatch{}, ErrStateConflict
		}
		if entry.State == nextState {
			return cloneRepositoryWatch(entry), nil
		}
		entry.State = nextState
		entry.Revision++
		entry.UpdatedAt = r.now().UTC()
		checkpoint.Watches[i] = entry
		if err := r.save(ctx, checkpoint); err != nil {
			return RepositoryWatch{}, err
		}
		return cloneRepositoryWatch(entry), nil
	}
	return RepositoryWatch{}, ErrNotFound
}

func (r *RepositoryRegistry) load(ctx context.Context) (RegistryCheckpoint, error) {
	if r == nil || r.repository == nil || ctx == nil || ctx.Err() != nil {
		return RegistryCheckpoint{}, ErrRegistryUnavailable
	}
	checkpoint, err := r.repository.Load(ctx)
	if err != nil {
		return RegistryCheckpoint{}, fmt.Errorf("load Watch registry checkpoint: %w", err)
	}
	if !validRegistryCheckpoint(checkpoint) {
		return RegistryCheckpoint{}, ErrMalformedCheckpoint
	}
	return cloneRegistryCheckpoint(checkpoint), nil
}

func (r *RepositoryRegistry) save(ctx context.Context, checkpoint RegistryCheckpoint) error {
	previousRevision := checkpoint.Revision
	checkpoint.Revision++
	if !validRegistryCheckpoint(checkpoint) {
		return ErrMalformedCheckpoint
	}
	if err := r.repository.CompareAndSwap(ctx, previousRevision, checkpoint); err != nil {
		return fmt.Errorf("save Watch registry checkpoint: %w", err)
	}
	return nil
}

func validRegistryCheckpoint(checkpoint RegistryCheckpoint) bool {
	if checkpoint.SchemaVersion != RegistryCheckpointVersion || len(checkpoint.Watches) > RegistryRepositoryLimit {
		return false
	}
	ids := make(map[string]struct{}, len(checkpoint.Watches))
	labels := make(map[string]struct{}, len(checkpoint.Watches))
	var watchRevisions uint64
	for _, entry := range checkpoint.Watches {
		if !validRepositoryWatch(entry) {
			return false
		}
		if ^uint64(0)-watchRevisions < uint64(entry.Revision) {
			return false
		}
		if _, exists := ids[entry.ID]; exists {
			return false
		}
		if _, exists := labels[entry.Label]; exists {
			return false
		}
		ids[entry.ID] = struct{}{}
		labels[entry.Label] = struct{}{}
		watchRevisions += entry.Revision
	}
	return watchRevisions == checkpoint.Revision
}

func validRepositoryWatch(entry RepositoryWatch) bool {
	if !validOpaqueReference(entry.ID, 160) || !validLabel(entry.Label) ||
		(entry.State != StateActive && entry.State != StatePaused && entry.State != StateRevoked) ||
		entry.Revision == 0 || entry.CurrentVersion < 1 || entry.CurrentVersion != len(entry.Versions) ||
		entry.CurrentVersion > MaxSourceVersions || len(entry.Changes) != entry.CurrentVersion-1 ||
		len(entry.Changes) > RegistryChangeLimit || entry.CreatedAt.IsZero() || entry.UpdatedAt.Before(entry.CreatedAt) ||
		entry.Retention != RegistryRetentionLabel || len(entry.Versions) == 0 || uint64(entry.Revision) < uint64(entry.CurrentVersion) {
		return false
	}
	versionIDs := make(map[string]struct{}, len(entry.Versions))
	sourceIDs := make(map[string]struct{}, len(entry.Versions))
	var previousRecordedAt time.Time
	for i, version := range entry.Versions {
		if !validOpaqueReference(version.VersionID, 160) || version.Number != i+1 ||
			!validSourceIdentity(version.SourceID, version.SHA256) || version.ByteLength < 0 ||
			version.ImportedAt.IsZero() || version.RecordedAt.IsZero() || version.ImportedAt.After(version.RecordedAt) ||
			version.RecordedAt.Before(previousRecordedAt) {
			return false
		}
		if _, exists := versionIDs[version.VersionID]; exists {
			return false
		}
		if _, exists := sourceIDs[version.SourceID]; exists {
			return false
		}
		versionIDs[version.VersionID] = struct{}{}
		sourceIDs[version.SourceID] = struct{}{}
		previousRecordedAt = version.RecordedAt
	}
	if entry.CreatedAt.After(entry.Versions[0].RecordedAt) || entry.UpdatedAt.Before(previousRecordedAt) {
		return false
	}
	if entry.CurrentVersion == 1 {
		return entry.LastClassification == ClassificationBaseline
	}
	for i, change := range entry.Changes {
		baseline := entry.Versions[i]
		comparison := entry.Versions[i+1]
		wantClassification := ClassificationChanged
		if baseline.SHA256 == comparison.SHA256 {
			wantClassification = ClassificationUnchanged
		}
		if change.Sequence != i+2 || change.Classification != wantClassification ||
			change.Baseline != baseline || change.Comparison != comparison ||
			!change.RecordedAt.Equal(comparison.RecordedAt) {
			return false
		}
		if wantClassification == ClassificationChanged {
			if change.ImpactReferences == nil || !validSourceImpactReferences(*change.ImpactReferences, baseline, snapshotRefFromRepositoryVersion(comparison)) {
				return false
			}
		} else if change.ImpactReferences != nil {
			return false
		}
	}
	return entry.LastClassification == entry.Changes[len(entry.Changes)-1].Classification
}

func validSourceImpactReferences(impact SourceImpactReferences, baseline RepositorySourceVersion, comparison SnapshotRef) bool {
	if impact.BaselineSourceID != baseline.SourceID || impact.BaselineSHA256 != baseline.SHA256 ||
		impact.ComparisonSourceID != comparison.SourceID || impact.ComparisonSHA256 != comparison.SHA256 ||
		len(impact.LineagePath) < 2 || len(impact.LineagePath) > RegistryPathLimit ||
		impact.LineagePath[0] != baseline.SourceID || impact.LineagePath[len(impact.LineagePath)-1] != comparison.SourceID ||
		len(impact.Assertions) > RegistryAssertionLimit || len(impact.Operations) > RegistryOperationLimit {
		return false
	}
	pathSources := make(map[string]struct{}, len(impact.LineagePath))
	for _, sourceID := range impact.LineagePath {
		if !validOpaqueReference(sourceID, 160) {
			return false
		}
		if _, duplicate := pathSources[sourceID]; duplicate {
			return false
		}
		pathSources[sourceID] = struct{}{}
	}
	assertions := make(map[string]ImpactAssertionReference, len(impact.Assertions))
	for _, assertion := range impact.Assertions {
		if !validOpaqueReference(assertion.AssertionID, 160) || assertion.Version < 1 ||
			!validSourceIdentity(assertion.SourceID, assertion.SourceSHA256) || !assertion.PotentiallyAffected ||
			!validStatusToken(assertion.QuoteStatus) || len(assertion.Path) == 0 || len(assertion.Path) > RegistryPathLimit ||
			assertion.Path[0] != baseline.SourceID || assertion.Path[len(assertion.Path)-1] != assertion.SourceID {
			return false
		}
		if _, onPath := pathSources[assertion.SourceID]; !onPath {
			return false
		}
		for i, sourceID := range assertion.Path {
			if i >= len(impact.LineagePath) || impact.LineagePath[i] != sourceID {
				return false
			}
		}
		if assertion.SourceID == baseline.SourceID && assertion.SourceSHA256 != baseline.SHA256 {
			return false
		}
		if assertion.SourceID == comparison.SourceID && assertion.SourceSHA256 != comparison.SHA256 {
			return false
		}
		key := assertion.AssertionID + "/" + fmt.Sprint(assertion.Version)
		if _, duplicate := assertions[key]; duplicate {
			return false
		}
		assertions[key] = assertion
	}
	operations := make(map[string]struct{}, len(impact.Operations))
	for _, operation := range impact.Operations {
		if !validOpaqueReference(operation.OperationID, 160) || !validStatusToken(operation.AuthorizationStatus) ||
			!validStatusToken(operation.ExecutionStatus) || len(operation.Evidence) == 0 {
			return false
		}
		if _, duplicate := operations[operation.OperationID]; duplicate {
			return false
		}
		operations[operation.OperationID] = struct{}{}
		seenEvidence := make(map[string]struct{}, len(operation.Evidence))
		for _, evidence := range operation.Evidence {
			key := evidence.AssertionID + "/" + fmt.Sprint(evidence.Version)
			retained, exists := assertions[key]
			if !exists || evidence.CurrentVersion < 1 || retained.SourceID != evidence.SourceID || retained.SourceSHA256 != evidence.SourceSHA256 {
				return false
			}
			current, currentExists := assertions[evidence.AssertionID+"/"+fmt.Sprint(evidence.CurrentVersion)]
			if !currentExists || evidence.CurrentVersionMatch != (evidence.Version == evidence.CurrentVersion) ||
				evidence.CurrentSourceMatch != (evidence.SourceID == current.SourceID && evidence.SourceSHA256 == current.SourceSHA256) {
				return false
			}
			if _, duplicate := seenEvidence[key]; duplicate {
				return false
			}
			seenEvidence[key] = struct{}{}
		}
	}
	return true
}

func validStatusToken(value string) bool {
	if value == "" || len(value) > 40 || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if !((r >= 'a' && r <= 'z') || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func repositorySourceVersion(versionID string, number int, snapshot SnapshotRef, at time.Time) RepositorySourceVersion {
	return RepositorySourceVersion{
		VersionID: versionID, Number: number, SourceID: snapshot.SourceID, SHA256: snapshot.SHA256,
		ByteLength: snapshot.ByteLength, ImportedAt: snapshot.ImportedAt.UTC(), RecordedAt: at.UTC(),
	}
}

func snapshotRefFromRepositoryVersion(version RepositorySourceVersion) SnapshotRef {
	return SnapshotRef{SourceID: version.SourceID, SHA256: version.SHA256, ByteLength: version.ByteLength, ImportedAt: version.ImportedAt}
}

func cloneSourceImpactReferences(impact SourceImpactReferences) SourceImpactReferences {
	impact.LineagePath = append([]string(nil), impact.LineagePath...)
	impact.Assertions = append([]ImpactAssertionReference(nil), impact.Assertions...)
	for i := range impact.Assertions {
		impact.Assertions[i].Path = append([]string(nil), impact.Assertions[i].Path...)
	}
	impact.Operations = append([]ImpactOperationReference(nil), impact.Operations...)
	for i := range impact.Operations {
		impact.Operations[i].Evidence = append([]ImpactOperationEvidenceReference(nil), impact.Operations[i].Evidence...)
	}
	return impact
}

func cloneClassifiedSourceChange(change ClassifiedSourceChange) ClassifiedSourceChange {
	if change.ImpactReferences != nil {
		impact := cloneSourceImpactReferences(*change.ImpactReferences)
		change.ImpactReferences = &impact
	}
	return change
}

func cloneRepositoryWatch(entry RepositoryWatch) RepositoryWatch {
	entry.Versions = append([]RepositorySourceVersion(nil), entry.Versions...)
	entry.Changes = append([]ClassifiedSourceChange(nil), entry.Changes...)
	for i := range entry.Changes {
		entry.Changes[i] = cloneClassifiedSourceChange(entry.Changes[i])
	}
	return entry
}

func cloneRegistryCheckpoint(checkpoint RegistryCheckpoint) RegistryCheckpoint {
	checkpoint.Watches = append([]RepositoryWatch(nil), checkpoint.Watches...)
	for i := range checkpoint.Watches {
		checkpoint.Watches[i] = cloneRepositoryWatch(checkpoint.Watches[i])
	}
	return checkpoint
}
