//go:build windows

package spike

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/sys/windows"
	"modernc.org/sqlite"
)

const (
	containerMagic       = "BHGSPK02"
	containerVersion     = byte(1)
	containerHeaderSize  = len(containerMagic) + 1 + 4
	keySize              = 32
	maxPlaintextBytes    = 32 << 20
	maxProtectedKeyBytes = 16 << 10
	maxEnvelopeBytes     = maxPlaintextBytes + maxProtectedKeyBytes + 128
)

var errUnreadableStore = errors.New("protected storage spike: existing store is unreadable")

type committedCleanupError struct{ err error }

func (e committedCleanupError) Error() string {
	return fmt.Sprintf("snapshot committed; previous in-memory database cleanup failed: %v", e.err)
}

func (e committedCleanupError) Unwrap() error { return e.err }

func (e committedCleanupError) Committed() bool { return true }

type serializer interface {
	Serialize() ([]byte, error)
	Deserialize([]byte) error
}

var memoryDriverSequence atomic.Uint64

func memoryOnlyAuthorizer(action sqlite.AuthorizerActionCode, arg1, arg2, databaseName, _ string) sqlite.AuthorizerReturnCode {
	switch action {
	case sqlite.AuthAttach, sqlite.AuthDetach, sqlite.AuthCreateVTable, sqlite.AuthDropVTable:
		return sqlite.AuthorizerDeny
	case sqlite.AuthCreateTempIndex, sqlite.AuthCreateTempTable, sqlite.AuthCreateTempTrigger, sqlite.AuthCreateTempView,
		sqlite.AuthDropTempIndex, sqlite.AuthDropTempTable, sqlite.AuthDropTempTrigger, sqlite.AuthDropTempView:
		return sqlite.AuthorizerDeny
	case sqlite.AuthDelete, sqlite.AuthInsert, sqlite.AuthUpdate:
		if strings.EqualFold(databaseName, "temp") {
			return sqlite.AuthorizerDeny
		}
	case sqlite.AuthPragma:
		name := strings.ToLower(arg1)
		switch name {
		case "temp_store":
			if arg2 == "" || strings.EqualFold(arg2, "memory") || arg2 == "2" {
				return sqlite.AuthorizerOK
			}
		case "journal_mode":
			if arg2 == "" || strings.EqualFold(arg2, "memory") {
				return sqlite.AuthorizerOK
			}
		case "foreign_keys", "secure_delete":
			if arg2 == "" || strings.EqualFold(arg2, "on") || arg2 == "1" {
				return sqlite.AuthorizerOK
			}
		case "quick_check":
			if arg2 == "" {
				return sqlite.AuthorizerOK
			}
		case "page_count":
			if arg2 == "" {
				return sqlite.AuthorizerOK
			}
		}
		return sqlite.AuthorizerDeny
	case sqlite.AuthFunction:
		if strings.EqualFold(arg2, "load_extension") {
			return sqlite.AuthorizerDeny
		}
	}
	return sqlite.AuthorizerOK
}

// Store is a Windows-only feasibility prototype. SQLite pages remain in memory;
// the only durable database representation is an authenticated AES-GCM snapshot.
type Store struct {
	mu           sync.Mutex
	path         string
	key          []byte
	protectedKey []byte
	db           *sql.DB
}

func Create(ctx context.Context, path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("snapshot path is required")
	}
	if err := cleanPendingFiles(path); err != nil {
		return nil, fmt.Errorf("clean pending encrypted snapshot files: %w", err)
	}
	if _, err := os.Lstat(path); err == nil {
		return nil, fmt.Errorf("snapshot already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect snapshot path: %w", err)
	}

	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate vault key: %w", err)
	}
	protectedKey, err := protectCurrentUser(key)
	if err != nil {
		zero(key)
		return nil, fmt.Errorf("protect vault key: %w", err)
	}

	db, _, err := newMemoryDB(ctx, false)
	if err != nil {
		zero(key)
		zero(protectedKey)
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE records (
		id TEXT PRIMARY KEY,
		value TEXT NOT NULL,
		filename TEXT NOT NULL,
		history TEXT NOT NULL
	)`); err != nil {
		_ = db.Close()
		zero(key)
		zero(protectedKey)
		return nil, fmt.Errorf("create synthetic schema: %w", err)
	}
	store := &Store{path: path, key: key, protectedKey: protectedKey, db: db}
	if err := store.persist(ctx, db, false); err != nil {
		_ = db.Close()
		zero(key)
		zero(protectedKey)
		return nil, err
	}
	return store, nil
}

func Open(ctx context.Context, path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("snapshot path is required")
	}
	if err := cleanPendingFiles(path); err != nil {
		return nil, fmt.Errorf("clean pending encrypted snapshot files: %w", err)
	}
	envelope, err := readRegularBounded(path, maxEnvelopeBytes)
	if err != nil {
		return nil, fmt.Errorf("read encrypted snapshot: %w", err)
	}
	protectedKey, err := extractProtectedKey(envelope)
	if err != nil {
		zero(envelope)
		return nil, fmt.Errorf("read protected key envelope: %w", err)
	}
	key, err := unprotectCurrentUser(protectedKey)
	if err != nil {
		zero(envelope)
		zero(protectedKey)
		return nil, fmt.Errorf("unprotect vault key: %w", err)
	}
	if len(key) != keySize {
		zero(envelope)
		zero(protectedKey)
		zero(key)
		return nil, fmt.Errorf("%w: invalid key length", errUnreadableStore)
	}
	plain, err := openEnvelope(key, envelope)
	zero(envelope)
	if err != nil {
		zero(key)
		zero(protectedKey)
		return nil, fmt.Errorf("%w: snapshot authentication failed", errUnreadableStore)
	}
	defer zero(plain)

	db, authorizerEnabled, err := newMemoryDB(ctx, true)
	if err != nil {
		zero(key)
		zero(protectedKey)
		return nil, err
	}
	if err := deserialize(ctx, db, plain); err != nil {
		_ = db.Close()
		zero(key)
		zero(protectedKey)
		return nil, fmt.Errorf("%w: deserialize encrypted database: %v", errUnreadableStore, err)
	}
	if err := enableMemoryAuthorizer(ctx, db, authorizerEnabled); err != nil {
		_ = db.Close()
		zero(key)
		zero(protectedKey)
		return nil, fmt.Errorf("%w: install in-memory SQLite authorizer: %v", errUnreadableStore, err)
	}
	if err := verifyMemoryDB(ctx, db); err != nil {
		_ = db.Close()
		zero(key)
		zero(protectedKey)
		return nil, fmt.Errorf("%w: memory-only SQLite policy changed after deserialize: %v", errUnreadableStore, err)
	}
	if err := quickCheck(ctx, db); err != nil {
		_ = db.Close()
		zero(key)
		zero(protectedKey)
		return nil, fmt.Errorf("%w: database integrity check failed: %v", errUnreadableStore, err)
	}
	return &Store{path: path, key: key, protectedKey: protectedKey, db: db}, nil
}

// Update clones the last committed in-memory database, applies a transaction,
// persists its encrypted snapshot, and swaps it into service only after the
// durable replace succeeds. A failed save leaves both the active DB and file
// at the previous committed state.
func (s *Store) Update(ctx context.Context, apply func(*sql.Tx) error) error {
	if apply == nil {
		return errors.New("update callback is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil || len(s.key) != keySize {
		return errors.New("store is closed")
	}

	current, err := serialize(ctx, s.db)
	if err != nil {
		return fmt.Errorf("serialize committed database: %w", err)
	}
	defer zero(current)

	candidate, authorizerEnabled, err := newMemoryDB(ctx, true)
	if err != nil {
		return err
	}
	if err := deserialize(ctx, candidate, current); err != nil {
		_ = candidate.Close()
		return fmt.Errorf("clone committed database: %w", err)
	}
	if err := enableMemoryAuthorizer(ctx, candidate, authorizerEnabled); err != nil {
		_ = candidate.Close()
		return fmt.Errorf("enable candidate SQLite authorizer: %w", err)
	}
	if err := verifyMemoryDB(ctx, candidate); err != nil {
		_ = candidate.Close()
		return fmt.Errorf("verify candidate memory-only policy: %w", err)
	}
	tx, err := candidate.BeginTx(ctx, nil)
	if err != nil {
		_ = candidate.Close()
		return fmt.Errorf("begin candidate update: %w", err)
	}
	if err := apply(tx); err != nil {
		_ = tx.Rollback()
		_ = candidate.Close()
		return fmt.Errorf("apply candidate update: %w", err)
	}
	if err := tx.Commit(); err != nil {
		_ = candidate.Close()
		return fmt.Errorf("commit candidate update: %w", err)
	}
	if err := s.persist(ctx, candidate, true); err != nil {
		_ = candidate.Close()
		return err
	}

	previous := s.db
	s.db = candidate
	if err := previous.Close(); err != nil {
		return committedCleanupError{err: err}
	}
	return nil
}

func (s *Store) ReadValue(ctx context.Context, id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return "", errors.New("store is closed")
	}
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM records WHERE id = ?`, id).Scan(&value)
	return value, err
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	zero(s.key)
	s.key = nil
	zero(s.protectedKey)
	s.protectedKey = nil
	if s.db == nil {
		return nil
	}
	err := s.db.Close()
	s.db = nil
	return err
}

func (s *Store) persist(ctx context.Context, db *sql.DB, replace bool) error {
	plain, err := serialize(ctx, db)
	if err != nil {
		return fmt.Errorf("serialize database for persistence: %w", err)
	}
	defer zero(plain)
	envelope, err := sealEnvelope(s.key, s.protectedKey, plain)
	if err != nil {
		return fmt.Errorf("seal encrypted database snapshot: %w", err)
	}
	defer zero(envelope)
	if err := atomicWrite(s.path, envelope, replace); err != nil {
		return fmt.Errorf("replace encrypted database snapshot: %w", err)
	}
	return nil
}

func newMemoryDB(ctx context.Context, deferAuthorizer bool) (*sql.DB, *atomic.Bool, error) {
	authorizerEnabled := &atomic.Bool{}
	authorizerEnabled.Store(!deferAuthorizer)
	driver := &sqlite.Driver{}
	driver.RegisterConnectionHook(func(driverConn sqlite.ExecQuerierContext, _ string) error {
		if !authorizerEnabled.Load() {
			return nil
		}
		registerer, ok := driverConn.(sqlite.AuthorizerRegisterer)
		if !ok {
			return errors.New("SQLite connection does not support an authorizer")
		}
		return registerer.RegisterAuthorizer(memoryOnlyAuthorizer)
	})
	driverName := fmt.Sprintf("bhg-protected-storage-spike-%d", memoryDriverSequence.Add(1))
	sql.Register(driverName, driver)
	db, err := sql.Open(driverName, ":memory:")
	if err != nil {
		return nil, nil, fmt.Errorf("open in-memory SQLite database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	for _, statement := range []string{
		`PRAGMA temp_store = MEMORY`,
		`PRAGMA journal_mode = MEMORY`,
		`PRAGMA foreign_keys = ON`,
		`PRAGMA secure_delete = ON`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			_ = db.Close()
			return nil, nil, fmt.Errorf("configure in-memory SQLite (%s): %w", statement, err)
		}
	}
	if err := verifyMemoryDB(ctx, db); err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	return db, authorizerEnabled, nil
}

func enableMemoryAuthorizer(ctx context.Context, db *sql.DB, enabled *atomic.Bool) error {
	if enabled.Load() {
		return nil
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	err = conn.Raw(func(driverConn any) error {
		registerer, ok := driverConn.(sqlite.AuthorizerRegisterer)
		if !ok {
			return errors.New("SQLite connection does not support an authorizer")
		}
		return registerer.RegisterAuthorizer(memoryOnlyAuthorizer)
	})
	closeErr := conn.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	enabled.Store(true)
	return nil
}

func verifyMemoryDB(ctx context.Context, db *sql.DB) error {
	var tempStore int
	if err := db.QueryRowContext(ctx, `PRAGMA temp_store`).Scan(&tempStore); err != nil {
		return fmt.Errorf("read temp_store policy: %w", err)
	}
	if tempStore != 2 {
		return fmt.Errorf("temp_store is %d, want MEMORY (2)", tempStore)
	}
	var journalMode string
	if err := db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&journalMode); err != nil {
		return fmt.Errorf("read journal_mode policy: %w", err)
	}
	if !strings.EqualFold(journalMode, "memory") {
		return fmt.Errorf("journal_mode is %q, want memory", journalMode)
	}
	return nil
}

func serialize(ctx context.Context, db *sql.DB) ([]byte, error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	var data []byte
	err = conn.Raw(func(driverConn any) error {
		dbSerializer, ok := driverConn.(serializer)
		if !ok {
			return errors.New("SQLite connection does not support serialization")
		}
		var err error
		data, err = dbSerializer.Serialize()
		return err
	})
	if err != nil {
		zero(data)
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("SQLite returned an empty serialization")
	}
	if len(data) > maxPlaintextBytes {
		zero(data)
		return nil, fmt.Errorf("serialized database exceeds %d-byte spike limit", maxPlaintextBytes)
	}
	return data, nil
}

func deserialize(ctx context.Context, db *sql.DB, data []byte) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	err = conn.Raw(func(driverConn any) error {
		dbSerializer, ok := driverConn.(serializer)
		if !ok {
			return errors.New("SQLite connection does not support deserialization")
		}
		return dbSerializer.Deserialize(data)
	})
	closeErr := conn.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return nil
}

func quickCheck(ctx context.Context, db *sql.DB) error {
	var result string
	if err := db.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("quick_check returned %q", result)
	}
	return nil
}

func sealEnvelope(key, protectedKey, plaintext []byte) ([]byte, error) {
	if len(plaintext) > maxPlaintextBytes {
		return nil, fmt.Errorf("snapshot exceeds %d-byte spike limit", maxPlaintextBytes)
	}
	if len(protectedKey) == 0 || len(protectedKey) > maxProtectedKeyBytes {
		return nil, fmt.Errorf("protected key blob length is outside the spike bounds")
	}
	aead, err := newAEAD(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate snapshot nonce: %w", err)
	}
	header := make([]byte, containerHeaderSize)
	copy(header, containerMagic)
	header[len(containerMagic)] = containerVersion
	binary.BigEndian.PutUint32(header[len(containerMagic)+1:], uint32(len(protectedKey)))
	aad := make([]byte, 0, len(header)+len(protectedKey))
	aad = append(aad, header...)
	aad = append(aad, protectedKey...)
	defer zero(aad)
	out := make([]byte, 0, len(aad)+len(nonce)+len(plaintext)+aead.Overhead())
	out = append(out, header...)
	out = append(out, protectedKey...)
	out = append(out, nonce...)
	out = aead.Seal(out, nonce, plaintext, aad)
	return out, nil
}

func openEnvelope(key, envelope []byte) ([]byte, error) {
	protectedKey, nonce, ciphertext, aad, err := parseEnvelope(envelope)
	if err != nil {
		return nil, err
	}
	defer zero(protectedKey)
	defer zero(aad)
	aead, err := newAEAD(key)
	if err != nil {
		return nil, err
	}
	plaintext, err := aead.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, err
	}
	return plaintext, nil
}

func extractProtectedKey(envelope []byte) ([]byte, error) {
	protectedKey, _, _, aad, err := parseEnvelope(envelope)
	zero(aad)
	return protectedKey, err
}

func parseEnvelope(envelope []byte) (protectedKey, nonce, ciphertext, aad []byte, err error) {
	if len(envelope) > maxEnvelopeBytes {
		return nil, nil, nil, nil, errors.New("snapshot exceeds spike size limit")
	}
	minimumHeader := containerHeaderSize + 1 + 12 + 16
	if len(envelope) < minimumHeader {
		return nil, nil, nil, nil, errors.New("snapshot header is truncated")
	}
	header := envelope[:containerHeaderSize]
	if subtle.ConstantTimeCompare(header[:len(containerMagic)], []byte(containerMagic)) != 1 || header[len(containerMagic)] != containerVersion {
		return nil, nil, nil, nil, errors.New("snapshot format is unsupported")
	}
	keyLen := binary.BigEndian.Uint32(header[len(containerMagic)+1:])
	if keyLen == 0 || keyLen > maxProtectedKeyBytes {
		return nil, nil, nil, nil, errors.New("protected key blob length is invalid")
	}
	keyStart := containerHeaderSize
	keyEnd := keyStart + int(keyLen)
	nonceEnd := keyEnd + 12
	if len(envelope) < nonceEnd+16 {
		return nil, nil, nil, nil, errors.New("snapshot ciphertext is truncated")
	}
	protectedKey = append([]byte(nil), envelope[keyStart:keyEnd]...)
	aad = append([]byte(nil), envelope[:keyEnd]...)
	return protectedKey, envelope[keyEnd:nonceEnd], envelope[nonceEnd:], aad, nil
}

func readRegularBounded(path string, maximum int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("path %q is not a regular file", filepath.Base(path))
	}
	if info.Size() < 0 || info.Size() > maximum {
		return nil, fmt.Errorf("file %q exceeds the %d-byte limit", filepath.Base(path), maximum)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maximum+1))
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > maximum {
		zero(content)
		return nil, fmt.Errorf("file %q grew beyond the %d-byte limit", filepath.Base(path), maximum)
	}
	return content, nil
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != keySize {
		return nil, fmt.Errorf("vault key must contain %d bytes", keySize)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func atomicWrite(finalPath string, data []byte, replace bool) error {
	dir := filepath.Dir(finalPath)
	if dir == "" {
		dir = "."
	}
	prefix := filepath.Base(finalPath)
	if prefix == "." || prefix == string(filepath.Separator) || prefix == "" {
		return errors.New("invalid snapshot filename")
	}
	temp, err := os.CreateTemp(dir, "."+prefix+"-*.pending")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tempPath)
		}
	}()
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	from, err := windows.UTF16PtrFromString(tempPath)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(finalPath)
	if err != nil {
		return err
	}
	flags := uint32(windows.MOVEFILE_WRITE_THROUGH)
	if replace {
		flags |= windows.MOVEFILE_REPLACE_EXISTING
	}
	if err := windows.MoveFileEx(from, to, flags); err != nil {
		return err
	}
	committed = true
	return nil
}

func cleanPendingFiles(path string) error {
	dir := filepath.Dir(path)
	if dir == "" {
		dir = "."
	}
	prefix := "." + filepath.Base(path) + "-"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), prefix) || !strings.HasSuffix(entry.Name(), ".pending") {
			continue
		}
		name := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(name)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unexpected non-regular pending path %q", entry.Name())
		}
		if err := os.Remove(name); err != nil {
			return err
		}
	}
	return nil
}

func zero(data []byte) {
	for i := range data {
		data[i] = 0
	}
}
