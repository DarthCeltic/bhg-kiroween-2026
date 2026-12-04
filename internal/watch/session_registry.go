// Package watch tracks owner-selected source snapshots for manual, session-only monitoring.
package watch

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	MaxSessionWatches  = 64
	MaxSourceVersions  = 32
	MaxWatchLabelBytes = 120

	StateActive  = "active"
	StatePaused  = "paused"
	StateRevoked = "revoked"

	ClassificationBaseline  = "baseline"
	ClassificationChanged   = "changed"
	ClassificationUnchanged = "unchanged"

	RetentionSessionOnly = "process_session_only"
)

var (
	ErrInvalidRequest   = errors.New("invalid Watch session registry request")
	ErrNotFound         = errors.New("Watch session record not found")
	ErrRegistryFull     = errors.New("Watch session registry limit reached")
	ErrVersionFull      = errors.New("Watch source version limit reached")
	ErrRevisionConflict = errors.New("Watch session record changed before the requested update")
	ErrSourceConflict   = errors.New("source identity conflicts with a recorded snapshot")
	ErrSnapshotMismatch = errors.New("loaded source snapshot does not match the requested identity or digest")
	ErrStateConflict    = errors.New("Watch session record does not allow this state transition")
	ErrNoChangedVersion = errors.New("Watch session has no current changed version to notify")
)

// SnapshotRef contains only metadata for an immutable source already imported
// into BHG. Source text and external URLs are intentionally excluded.
type SnapshotRef struct {
	SourceID   string    `json:"source_id"`
	SHA256     string    `json:"sha256"`
	Filename   string    `json:"filename"`
	ByteLength int       `json:"byte_length"`
	ImportedAt time.Time `json:"imported_at"`
}

// SourceVersion records one owner-selected imported snapshot under a Watch
// entry. The classification compares content digests only; it is not semantic.
type SourceVersion struct {
	VersionID  string    `json:"version_id"`
	Number     int       `json:"number"`
	SourceID   string    `json:"source_id"`
	SHA256     string    `json:"sha256"`
	Filename   string    `json:"filename"`
	ByteLength int       `json:"byte_length"`
	ImportedAt time.Time `json:"imported_at"`
	RecordedAt time.Time `json:"recorded_at"`
}

// SessionWatch keeps one owner-labeled set of explicitly imported versions.
// It is not durable, does not fetch sources, and contains no source text.
type SessionWatch struct {
	ID                 string          `json:"id"`
	Label              string          `json:"label"`
	State              string          `json:"state"`
	Revision           uint64          `json:"revision"`
	CurrentVersion     int             `json:"current_version"`
	LastClassification string          `json:"last_classification"`
	Versions           []SourceVersion `json:"versions"`
	CreatedAt          time.Time       `json:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
	Retention          string          `json:"retention"`
}

// CurrentChangedPair binds a proposal to the exact latest pair of one active,
// process-session Watch record. It contains identifiers and digests only.
type CurrentChangedPair struct {
	WatchID             string `json:"watch_id"`
	Revision            uint64 `json:"revision"`
	BaselineVersionID   string `json:"baseline_version_id"`
	BaselineSourceID    string `json:"baseline_source_id"`
	BaselineSHA256      string `json:"baseline_sha256"`
	ComparisonVersionID string `json:"comparison_version_id"`
	ComparisonSourceID  string `json:"comparison_source_id"`
	ComparisonSHA256    string `json:"comparison_sha256"`
}

// SessionRegistry owns only in-process Watch metadata. AddVersionWithLoader
// performs its selected local read only after the entry passes state checks.
type SessionRegistry struct {
	mu      sync.Mutex
	entries map[string]SessionWatch
	order   []string
	now     func() time.Time
}

func NewSessionRegistry() *SessionRegistry {
	return &SessionRegistry{entries: make(map[string]SessionWatch), now: func() time.Time { return time.Now().UTC() }}
}

func (r *SessionRegistry) List() []SessionWatch {
	if r == nil {
		return []SessionWatch{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entries := make([]SessionWatch, 0, len(r.order))
	for _, id := range r.order {
		entries = append(entries, cloneSessionWatch(r.entries[id]))
	}
	return entries
}

// WithCurrentChangedPair runs a bounded local action while the exact latest
// pair stays fixed. Source-version recording and state changes use this same
// lock, so a proposal cannot commit after a newer revision wins the race.
// The action must not reenter this registry.
func (r *SessionRegistry) WithCurrentChangedPair(pair CurrentChangedPair, action func() error) error {
	if r == nil || action == nil || pair.WatchID == "" || pair.Revision == 0 ||
		pair.BaselineVersionID == "" || pair.ComparisonVersionID == "" ||
		!validSourceIdentity(pair.BaselineSourceID, pair.BaselineSHA256) ||
		!validSourceIdentity(pair.ComparisonSourceID, pair.ComparisonSHA256) {
		return ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.entries[pair.WatchID]
	if !ok || entry.State != StateActive || entry.Revision != pair.Revision ||
		entry.LastClassification != ClassificationChanged || len(entry.Versions) < 2 ||
		entry.CurrentVersion != len(entry.Versions) {
		return ErrRevisionConflict
	}
	baseline := entry.Versions[len(entry.Versions)-2]
	comparison := entry.Versions[len(entry.Versions)-1]
	if baseline.Number+1 != comparison.Number || comparison.Number != entry.CurrentVersion ||
		baseline.VersionID != pair.BaselineVersionID || baseline.SourceID != pair.BaselineSourceID ||
		baseline.SHA256 != pair.BaselineSHA256 || comparison.VersionID != pair.ComparisonVersionID ||
		comparison.SourceID != pair.ComparisonSourceID || comparison.SHA256 != pair.ComparisonSHA256 ||
		baseline.SHA256 == comparison.SHA256 {
		return ErrRevisionConflict
	}
	// The current Workbench handoff selects only source IDs. A second active
	// Watch with the same latest pair makes that handoff ambiguous.
	for id, other := range r.entries {
		if id == pair.WatchID || other.State != StateActive || other.LastClassification != ClassificationChanged ||
			len(other.Versions) < 2 || other.CurrentVersion != len(other.Versions) {
			continue
		}
		otherBaseline := other.Versions[len(other.Versions)-2]
		otherComparison := other.Versions[len(other.Versions)-1]
		if otherBaseline.SourceID == pair.BaselineSourceID && otherBaseline.SHA256 == pair.BaselineSHA256 &&
			otherComparison.SourceID == pair.ComparisonSourceID && otherComparison.SHA256 == pair.ComparisonSHA256 {
			return ErrRevisionConflict
		}
	}
	return action()
}

// CurrentChangedPairMatches checks a retained proposal without touching bytes.
func (r *SessionRegistry) CurrentChangedPairMatches(pair CurrentChangedPair) bool {
	return r.WithCurrentChangedPair(pair, func() error { return nil }) == nil
}

func (r *SessionRegistry) Register(label string, snapshot SnapshotRef) (SessionWatch, bool, error) {
	if r == nil || !validLabel(label) || !validSnapshot(snapshot) {
		return SessionWatch{}, false, ErrInvalidRequest
	}
	label = strings.TrimSpace(label)
	createdAt := r.now()

	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range r.order {
		entry := r.entries[id]
		if entry.Label == label && entry.Versions[0].SourceID == snapshot.SourceID {
			if entry.Versions[0].SHA256 != snapshot.SHA256 {
				return SessionWatch{}, false, ErrSourceConflict
			}
			return cloneSessionWatch(entry), false, nil
		}
	}
	if len(r.order) >= MaxSessionWatches {
		return SessionWatch{}, false, ErrRegistryFull
	}
	id, err := randomID("watch")
	if err != nil {
		return SessionWatch{}, false, fmt.Errorf("create Watch session ID: %w", err)
	}
	versionID, err := randomID("version")
	if err != nil {
		return SessionWatch{}, false, fmt.Errorf("create Watch version ID: %w", err)
	}
	version := sourceVersion(versionID, 1, snapshot, createdAt)
	entry := SessionWatch{
		ID: id, Label: label, State: StateActive, Revision: 1, CurrentVersion: 1,
		LastClassification: ClassificationBaseline, Versions: []SourceVersion{version},
		CreatedAt: createdAt, UpdatedAt: createdAt, Retention: RetentionSessionOnly,
	}
	r.entries[id] = entry
	r.order = append(r.order, id)
	return cloneSessionWatch(entry), true, nil
}

// AddVersion appends an explicitly selected imported snapshot using an
// optimistic revision check. Replayed source IDs are idempotent; a new source
// digest is classified by exact SHA-256 equality with the current version.
func (r *SessionRegistry) AddVersion(id string, expectedRevision uint64, snapshot SnapshotRef) (SessionWatch, bool, error) {
	if !validSnapshot(snapshot) {
		return SessionWatch{}, false, ErrInvalidRequest
	}
	return r.AddVersionWithLoader(id, expectedRevision, snapshot.SourceID, snapshot.SHA256, func() (SnapshotRef, error) {
		return snapshot, nil
	})
}

// AddVersionWithLoader records one explicitly selected imported snapshot. It
// checks replay, revision, and active state before invoking load. The callback
// runs under the registry lock, so a pause or revocation accepted first blocks
// the read; callers must keep it local, bounded, and read-only.
func (r *SessionRegistry) AddVersionWithLoader(id string, expectedRevision uint64, sourceID, expectedSHA256 string, load func() (SnapshotRef, error)) (SessionWatch, bool, error) {
	entry, added, _, err := r.AddVersionWithLoaderAndNotify(id, expectedRevision, sourceID, expectedSHA256, load, nil)
	return entry, added, err
}

// AddVersionWithLoaderAndNotify appends one exact source snapshot and invokes
// notify under the registry lock only for a current changed version. A replay
// of that same current version may retry a failed queue operation without
// rereading the source or creating a second version. notify must be a bounded,
// local in-memory operation and must not reenter this registry.
func (r *SessionRegistry) AddVersionWithLoaderAndNotify(
	id string,
	expectedRevision uint64,
	sourceID, expectedSHA256 string,
	load func() (SnapshotRef, error),
	notify func(SessionWatch, SourceVersion, SourceVersion) error,
) (SessionWatch, bool, error, error) {
	if r == nil || id == "" || expectedRevision == 0 || !validSourceIdentity(sourceID, expectedSHA256) || load == nil {
		return SessionWatch{}, false, nil, ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.entries[id]
	if !ok {
		return SessionWatch{}, false, nil, ErrNotFound
	}
	for index, prior := range entry.Versions {
		if prior.SourceID == sourceID {
			if prior.SHA256 != expectedSHA256 {
				return SessionWatch{}, false, nil, ErrSourceConflict
			}
			var notifyErr error
			if notify != nil && entry.State == StateActive && index == len(entry.Versions)-1 && entry.LastClassification == ClassificationChanged && index > 0 {
				notifyErr = notify(cloneSessionWatch(entry), entry.Versions[index-1], prior)
			}
			return cloneSessionWatch(entry), false, notifyErr, nil
		}
	}
	if entry.Revision != expectedRevision {
		return SessionWatch{}, false, nil, ErrRevisionConflict
	}
	if entry.State != StateActive {
		return SessionWatch{}, false, nil, ErrStateConflict
	}
	if len(entry.Versions) >= MaxSourceVersions {
		return SessionWatch{}, false, nil, ErrVersionFull
	}
	snapshot, err := load()
	if err != nil {
		return SessionWatch{}, false, nil, err
	}
	if !validSnapshot(snapshot) {
		return SessionWatch{}, false, nil, ErrInvalidRequest
	}
	if snapshot.SourceID != sourceID || snapshot.SHA256 != expectedSHA256 {
		return SessionWatch{}, false, nil, ErrSnapshotMismatch
	}
	classification := ClassificationChanged
	if entry.Versions[len(entry.Versions)-1].SHA256 == snapshot.SHA256 {
		classification = ClassificationUnchanged
	}
	now := r.now()
	versionID, err := randomID("version")
	if err != nil {
		return SessionWatch{}, false, nil, fmt.Errorf("create Watch version ID: %w", err)
	}
	previous := entry.Versions[len(entry.Versions)-1]
	entry.CurrentVersion++
	entry.Revision++
	entry.LastClassification = classification
	current := sourceVersion(versionID, entry.CurrentVersion, snapshot, now)
	entry.Versions = append(entry.Versions, current)
	entry.UpdatedAt = now
	r.entries[id] = entry
	var notifyErr error
	if notify != nil && classification == ClassificationChanged {
		notifyErr = notify(cloneSessionWatch(entry), previous, current)
	}
	return cloneSessionWatch(entry), true, notifyErr, nil
}

// NotifyCurrentChanged retries notification for the exact current changed
// version pair without rereading imported evidence or accepting caller IDs.
// notify runs under the registry lock and must be bounded, local, and non-reentrant.
func (r *SessionRegistry) NotifyCurrentChanged(id string, notify func(SessionWatch, SourceVersion, SourceVersion) error) (SessionWatch, error, error) {
	if r == nil || id == "" || notify == nil {
		return SessionWatch{}, nil, ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.entries[id]
	if !ok {
		return SessionWatch{}, nil, ErrNotFound
	}
	if entry.State != StateActive {
		return cloneSessionWatch(entry), nil, ErrStateConflict
	}
	if len(entry.Versions) < 2 || entry.LastClassification != ClassificationChanged || entry.Versions[len(entry.Versions)-1].Number != entry.CurrentVersion {
		return cloneSessionWatch(entry), nil, ErrNoChangedVersion
	}
	previous := entry.Versions[len(entry.Versions)-2]
	current := entry.Versions[len(entry.Versions)-1]
	return cloneSessionWatch(entry), notify(cloneSessionWatch(entry), previous, current), nil
}

// SetState pauses, resumes, or permanently revokes a session Watch entry.
// Revoked records remain visible in the session history and cannot resume.
func (r *SessionRegistry) SetState(id string, expectedRevision uint64, nextState string) (SessionWatch, error) {
	if r == nil || id == "" || expectedRevision == 0 || (nextState != StateActive && nextState != StatePaused && nextState != StateRevoked) {
		return SessionWatch{}, ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.entries[id]
	if !ok {
		return SessionWatch{}, ErrNotFound
	}
	if entry.Revision != expectedRevision {
		return SessionWatch{}, ErrRevisionConflict
	}
	if entry.State == StateRevoked && nextState != StateRevoked {
		return SessionWatch{}, ErrStateConflict
	}
	if nextState == entry.State {
		return cloneSessionWatch(entry), nil
	}
	entry.State = nextState
	entry.Revision++
	entry.UpdatedAt = r.now()
	r.entries[id] = entry
	return cloneSessionWatch(entry), nil
}

func validLabel(label string) bool {
	label = strings.TrimSpace(label)
	return label != "" && len([]byte(label)) <= MaxWatchLabelBytes
}

func validSnapshot(snapshot SnapshotRef) bool {
	if !validSourceIdentity(snapshot.SourceID, snapshot.SHA256) || snapshot.Filename == "" || len(snapshot.Filename) > 255 ||
		snapshot.ByteLength < 0 || snapshot.ImportedAt.IsZero() || len(snapshot.SHA256) != 64 {
		return false
	}
	return true
}

func validSourceIdentity(sourceID, sha256 string) bool {
	if sourceID == "" || len(sourceID) > 160 || len(sha256) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(sha256)
	return err == nil && len(decoded) == 32 && sha256 == strings.ToLower(sha256)
}

func sourceVersion(versionID string, number int, snapshot SnapshotRef, at time.Time) SourceVersion {
	return SourceVersion{
		VersionID: versionID, Number: number, SourceID: snapshot.SourceID, SHA256: snapshot.SHA256,
		Filename: snapshot.Filename, ByteLength: snapshot.ByteLength,
		ImportedAt: snapshot.ImportedAt.UTC(), RecordedAt: at,
	}
}

func cloneSessionWatch(entry SessionWatch) SessionWatch {
	entry.Versions = append([]SourceVersion(nil), entry.Versions...)
	return entry
}

func randomID(prefix string) (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return prefix + "-" + hex.EncodeToString(raw[:]), nil
}
