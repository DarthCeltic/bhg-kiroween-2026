package gmail

import (
	"context"
	"reflect"
	"sort"
	"strings"
	"sync"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

var testOwner = OwnerSession{OwnerID: "owner-test", SessionID: "session-test"}

type fakeCredentialStore struct {
	mu        sync.Mutex
	items     map[string][]byte
	loadErr   error
	saveErr   error
	deleteErr error
}

func newFakeCredentialStore() *fakeCredentialStore {
	return &fakeCredentialStore{items: make(map[string][]byte)}
}

func (store *fakeCredentialStore) Load(_ context.Context, binding credentialvault.Binding) ([]byte, error) {
	if err := binding.Validate(); err != nil {
		return nil, err
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.loadErr != nil {
		return nil, store.loadErr
	}
	value, ok := store.items[credentialKey(binding)]
	if !ok {
		return nil, credentialvault.ErrNotFound
	}
	return append([]byte(nil), value...), nil
}

func (store *fakeCredentialStore) Save(_ context.Context, binding credentialvault.Binding, value []byte) error {
	if err := binding.Validate(); err != nil {
		return err
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.saveErr != nil {
		return store.saveErr
	}
	store.items[credentialKey(binding)] = append([]byte(nil), value...)
	return nil
}

func (store *fakeCredentialStore) Delete(_ context.Context, binding credentialvault.Binding) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.deleteErr != nil {
		return store.deleteErr
	}
	key := credentialKey(binding)
	if _, ok := store.items[key]; !ok {
		return credentialvault.ErrNotFound
	}
	delete(store.items, key)
	return nil
}

func (store *fakeCredentialStore) raw(binding credentialvault.Binding) []byte {
	store.mu.Lock()
	defer store.mu.Unlock()
	return append([]byte(nil), store.items[credentialKey(binding)]...)
}

func credentialKey(binding credentialvault.Binding) string {
	return binding.OwnerID + "|" + binding.ProviderID + "|" + binding.AccountFingerprint + "|" + binding.Purpose
}

type fakeMailboxStore struct {
	mu                        sync.Mutex
	accounts                  map[string]StoredAccount
	pages                     map[string]PageCursor
	threads                   map[string]SelectedThread
	sources                   map[string]SourceRecord
	history                   map[string]HistoryState
	err                       error
	cancelBeforeHistoryCommit func()
}

func newFakeMailboxStore() *fakeMailboxStore {
	return &fakeMailboxStore{accounts: make(map[string]StoredAccount), pages: make(map[string]PageCursor), threads: make(map[string]SelectedThread), sources: make(map[string]SourceRecord), history: make(map[string]HistoryState)}
}

func (store *fakeMailboxStore) SaveConnectedAccount(_ context.Context, ownerID string, account StoredAccount) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.err != nil {
		return store.err
	}
	store.accounts[ownerID] = account
	store.history[ownerID+"|"+account.Fingerprint] = cloneHistoryState(account.History)
	return nil
}

func (store *fakeMailboxStore) LoadConnectedAccount(_ context.Context, ownerID string) (StoredAccount, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.err != nil {
		return StoredAccount{}, store.err
	}
	account, ok := store.accounts[ownerID]
	if !ok {
		return StoredAccount{}, credentialvault.ErrNotFound
	}
	account.History = cloneHistoryState(account.History)
	return account, nil
}

func (store *fakeMailboxStore) SetAccountPermission(_ context.Context, ownerID, fingerprint string, permission PermissionState) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.err != nil {
		return store.err
	}
	account, ok := store.accounts[ownerID]
	if !ok || account.Fingerprint != fingerprint {
		return credentialvault.ErrNotFound
	}
	account.Permission = permission
	store.accounts[ownerID] = account
	return nil
}

func (store *fakeMailboxStore) ClearConnectionState(_ context.Context, ownerID, fingerprint string) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.err != nil {
		return store.err
	}
	if account, ok := store.accounts[ownerID]; ok && account.Fingerprint != fingerprint {
		return ErrSelectionHandleInvalid
	}
	delete(store.accounts, ownerID)
	delete(store.history, ownerID+"|"+fingerprint)
	for key, page := range store.pages {
		if page.AccountFingerprint == fingerprint && strings.HasPrefix(key, ownerID+"|") {
			delete(store.pages, key)
		}
	}
	for key, selection := range store.threads {
		if selection.AccountFingerprint == fingerprint && strings.HasPrefix(key, ownerID+"|") {
			delete(store.threads, key)
		}
	}
	return nil
}

func (store *fakeMailboxStore) SavePageCursor(_ context.Context, ownerID string, cursor PageCursor) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.err != nil {
		return store.err
	}
	cursor.Selection = cloneSelection(cursor.Selection)
	store.pages[ownerID+"|"+cursor.Handle] = cursor
	return nil
}

func (store *fakeMailboxStore) LoadPageCursor(_ context.Context, ownerID, sessionID, fingerprint, handle string) (PageCursor, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.err != nil {
		return PageCursor{}, store.err
	}
	cursor, ok := store.pages[ownerID+"|"+handle]
	if !ok || cursor.OwnerSessionID != sessionID || cursor.AccountFingerprint != fingerprint {
		return PageCursor{}, credentialvault.ErrNotFound
	}
	cursor.Selection = cloneSelection(cursor.Selection)
	return cursor, nil
}

func (store *fakeMailboxStore) SaveThreadSelection(_ context.Context, ownerID, sessionID, fingerprint, handle string, selection SelectedThread) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.err != nil {
		return store.err
	}
	if selection.OwnerSessionID != sessionID || selection.AccountFingerprint != fingerprint {
		return ErrSelectionHandleInvalid
	}
	selection.Selection = cloneSelection(selection.Selection)
	store.threads[ownerID+"|"+handle] = selection
	return nil
}

func (store *fakeMailboxStore) LoadThreadSelection(_ context.Context, ownerID, sessionID, fingerprint, handle string) (SelectedThread, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.err != nil {
		return SelectedThread{}, store.err
	}
	selection, ok := store.threads[ownerID+"|"+handle]
	if !ok || selection.OwnerSessionID != sessionID || selection.AccountFingerprint != fingerprint {
		return SelectedThread{}, credentialvault.ErrNotFound
	}
	selection.Selection = cloneSelection(selection.Selection)
	return selection, nil
}

func (store *fakeMailboxStore) ClearSelections(_ context.Context, ownerID, fingerprint string) error {
	return store.ClearConnectionState(context.Background(), ownerID, fingerprint)
}

func (store *fakeMailboxStore) SaveCapturedSource(_ context.Context, ownerID string, source SourceRecord) (string, bool, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.err != nil {
		return "", false, store.err
	}
	return store.saveSourceLocked(ownerID, source)
}

func (store *fakeMailboxStore) saveSourceLocked(ownerID string, source SourceRecord) (string, bool, error) {
	key := ownerID + "|" + source.AccountFingerprint + "|" + source.ProviderThreadID + "|" + source.SHA256
	if _, ok := store.sources[key]; ok {
		return "source-" + source.SHA256[:16], true, nil
	}
	source.RawResponse = append([]byte(nil), source.RawResponse...)
	source.ProviderMessageIDs = append([]string(nil), source.ProviderMessageIDs...)
	source.DisplayMessages = cloneMessageViews(source.DisplayMessages)
	store.sources[key] = source
	return "source-" + source.SHA256[:16], false, nil
}

func (store *fakeMailboxStore) ListCapturedSources(_ context.Context, ownerID string, limit int) ([]StoredSourceSummary, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.err != nil {
		return nil, store.err
	}
	if limit < 1 || limit > MaxSelection {
		return nil, ErrSelectionInvalid
	}
	result := make([]StoredSourceSummary, 0)
	for key, source := range store.sources {
		if !strings.HasPrefix(key, ownerID+"|") {
			continue
		}
		result = append(result, StoredSourceSummary{
			SourceRef:          "source-" + source.SHA256[:16],
			AccountFingerprint: source.AccountFingerprint,
			SHA256:             source.SHA256,
			RetrievedAt:        source.RetrievedAt,
			ByteLength:         int64(len(source.RawResponse)),
			MessageCount:       len(source.DisplayMessages),
		})
	}
	sort.Slice(result, func(left, right int) bool {
		if result[left].RetrievedAt.Equal(result[right].RetrievedAt) {
			return result[left].SourceRef < result[right].SourceRef
		}
		return result[left].RetrievedAt.After(result[right].RetrievedAt)
	})
	if len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}

func (store *fakeMailboxStore) LoadCapturedSource(_ context.Context, ownerID, fingerprint, sourceRef string) (SourceRecord, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.err != nil {
		return SourceRecord{}, store.err
	}
	for key, source := range store.sources {
		if !strings.HasPrefix(key, ownerID+"|"+fingerprint+"|") || "source-"+source.SHA256[:16] != sourceRef {
			continue
		}
		source.RawResponse = append([]byte(nil), source.RawResponse...)
		source.ProviderMessageIDs = append([]string(nil), source.ProviderMessageIDs...)
		source.DisplayMessages = cloneMessageViews(source.DisplayMessages)
		return source, nil
	}
	return SourceRecord{}, credentialvault.ErrNotFound
}

func (store *fakeMailboxStore) LoadHistoryState(_ context.Context, ownerID, fingerprint string) (HistoryState, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.err != nil {
		return HistoryState{}, store.err
	}
	state, ok := store.history[ownerID+"|"+fingerprint]
	if !ok {
		return HistoryState{}, credentialvault.ErrNotFound
	}
	return cloneHistoryState(state), nil
}

func (store *fakeMailboxStore) CommitHistoryPage(ctx context.Context, ownerID, fingerprint string, expected, next HistoryState, sources []SourceRecord) (int, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(sources) > 0 && store.cancelBeforeHistoryCommit != nil {
		cancel := store.cancelBeforeHistoryCommit
		store.cancelBeforeHistoryCommit = nil
		cancel()
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if store.err != nil {
		return 0, store.err
	}
	key := ownerID + "|" + fingerprint
	current, ok := store.history[key]
	if !ok || !reflect.DeepEqual(current, expected) {
		return 0, ErrProtectedMailboxUnavailable
	}
	duplicates := 0
	for _, source := range sources {
		_, duplicate, err := store.saveSourceLocked(ownerID, source)
		if err != nil {
			return 0, err
		}
		if duplicate {
			duplicates++
		}
	}
	store.history[key] = cloneHistoryState(next)
	if account, ok := store.accounts[ownerID]; ok && account.Fingerprint == fingerprint {
		account.History = cloneHistoryState(next)
		store.accounts[ownerID] = account
	}
	return duplicates, nil
}

func (store *fakeMailboxStore) sourceCount() int {
	store.mu.Lock()
	defer store.mu.Unlock()
	return len(store.sources)
}

type fakeSessions struct {
	mu    sync.Mutex
	valid map[string]bool
}

func newFakeSessions() *fakeSessions {
	return &fakeSessions{valid: map[string]bool{sessionKey(testOwner): true}}
}

func (sessions *fakeSessions) ValidateOwnerSession(_ context.Context, owner OwnerSession) error {
	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	if sessions.valid[sessionKey(owner)] {
		return nil
	}
	return ErrOwnerSessionInvalid
}

func (sessions *fakeSessions) WithValidOwnerSession(ctx context.Context, owner OwnerSession, commit func() error) error {
	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !sessions.valid[sessionKey(owner)] {
		return ErrOwnerSessionInvalid
	}
	return commit()
}

func sessionKey(owner OwnerSession) string { return owner.OwnerID + "|" + owner.SessionID }

func (sessions *fakeSessions) setValid(owner OwnerSession, valid bool) {
	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	sessions.valid[sessionKey(owner)] = valid
}

var _ credentialvault.Store = (*fakeCredentialStore)(nil)
var _ ProtectedMailboxStore = (*fakeMailboxStore)(nil)
var _ OwnerSessionValidator = (*fakeSessions)(nil)
