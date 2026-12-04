package privatepersonal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

const (
	gmailSchemaVersion       = 1
	gmailMaxHandleBytes      = 128
	gmailMaxPageTokenBytes   = 8192
	gmailMaxHistoryIDBytes   = 256
	gmailMaxMetadataBytes    = 4 << 20
	gmailMaxDisplayTextBytes = 1 << 20
	gmailMailboxPurpose      = "gmail_mailbox_state"
)

type gmailSourceMetadata struct {
	ProviderID         string
	AccountFingerprint string
	ProviderThreadID   string
	ProviderMessageIDs []string
	RetrievedAt        time.Time
	SHA256             string
	DisplayMessages    []gmail.MessageView
}

var _ gmail.ProtectedMailboxStore = (*store)(nil)

func (s *store) ensureGmailSchema(ctx context.Context) error {
	if err := s.ensureOpen(ctx); err != nil {
		return err
	}
	s.gmailSchemaMu.Lock()
	defer s.gmailSchemaMu.Unlock()
	if s.gmailSchemaReady {
		return nil
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return mailboxError(ctx, "begin protected mailbox schema initialization", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	for _, statement := range []string{
		"CREATE TABLE IF NOT EXISTS bhg_private_personal_gmail_meta (singleton INTEGER PRIMARY KEY CHECK (singleton = 1), schema_version INTEGER NOT NULL)",
		"CREATE TABLE IF NOT EXISTS bhg_private_personal_gmail_accounts (owner_id TEXT PRIMARY KEY, account_fingerprint TEXT NOT NULL, email TEXT NOT NULL, permission TEXT NOT NULL, connected_at TEXT NOT NULL, UNIQUE(owner_id, account_fingerprint))",
		"CREATE TABLE IF NOT EXISTS bhg_private_personal_gmail_history (owner_id TEXT NOT NULL, account_fingerprint TEXT NOT NULL, payload BLOB NOT NULL, PRIMARY KEY(owner_id, account_fingerprint))",
		"CREATE TABLE IF NOT EXISTS bhg_private_personal_gmail_page_cursors (owner_id TEXT NOT NULL, session_id TEXT NOT NULL, account_fingerprint TEXT NOT NULL, handle TEXT NOT NULL, payload BLOB NOT NULL, PRIMARY KEY(owner_id, session_id, account_fingerprint, handle))",
		"CREATE TABLE IF NOT EXISTS bhg_private_personal_gmail_thread_selections (owner_id TEXT NOT NULL, session_id TEXT NOT NULL, account_fingerprint TEXT NOT NULL, handle TEXT NOT NULL, payload BLOB NOT NULL, PRIMARY KEY(owner_id, session_id, account_fingerprint, handle))",
		"CREATE TABLE IF NOT EXISTS bhg_private_personal_gmail_sources (owner_id TEXT NOT NULL, account_fingerprint TEXT NOT NULL, provider_thread_id TEXT NOT NULL, sha256 TEXT NOT NULL, source_ref TEXT NOT NULL UNIQUE, retrieved_at INTEGER NOT NULL, byte_length INTEGER NOT NULL CHECK (byte_length > 0), message_count INTEGER NOT NULL CHECK (message_count > 0), metadata BLOB NOT NULL, raw_response BLOB NOT NULL, PRIMARY KEY(owner_id, account_fingerprint, provider_thread_id, sha256))",
		"CREATE INDEX IF NOT EXISTS bhg_private_personal_gmail_sources_owner_recent ON bhg_private_personal_gmail_sources(owner_id, retrieved_at DESC, source_ref)",
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return mailboxError(ctx, "create protected mailbox schema", err)
		}
	}
	var version int
	err = tx.QueryRowContext(ctx, "SELECT schema_version FROM bhg_private_personal_gmail_meta WHERE singleton = 1").Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := tx.ExecContext(ctx, "INSERT INTO bhg_private_personal_gmail_meta(singleton, schema_version) VALUES (1, ?)", gmailSchemaVersion); err != nil {
			return mailboxError(ctx, "record protected mailbox schema version", err)
		}
	} else if err != nil {
		return mailboxError(ctx, "read protected mailbox schema version", err)
	} else if version != gmailSchemaVersion {
		return fmt.Errorf("%w: protected Gmail schema version %d is unsupported", ErrCorruptStore, version)
	}
	if err := tx.Commit(); err != nil {
		return mailboxError(ctx, "commit protected mailbox schema initialization", err)
	}
	committed = true
	s.gmailSchemaReady = true
	return nil
}

func (s *store) SaveConnectedAccount(ctx context.Context, ownerID string, account gmail.StoredAccount) error {
	if err := s.ensureGmailSchema(ctx); err != nil {
		return err
	}
	if err := validateMailboxBinding(ownerID, account.Fingerprint); err != nil {
		return err
	}
	if !validMailboxEmail(account.Email) || account.Permission != gmail.PermissionConnected || account.ConnectedAt.IsZero() {
		return gmail.ErrProviderResponseInvalid
	}
	if err := validateHistoryState(account.History); err != nil {
		return err
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return mailboxError(ctx, "begin connected Gmail account write", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	var oldFingerprint string
	err = tx.QueryRowContext(ctx, "SELECT account_fingerprint FROM bhg_private_personal_gmail_accounts WHERE owner_id = ?", ownerID).Scan(&oldFingerprint)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return mailboxError(ctx, "read prior Gmail account binding", err)
	}
	if oldFingerprint != "" && oldFingerprint != account.Fingerprint {
		for _, table := range []string{"bhg_private_personal_gmail_history", "bhg_private_personal_gmail_page_cursors", "bhg_private_personal_gmail_thread_selections"} {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE owner_id = ?", ownerID); err != nil {
				return mailboxError(ctx, "clear prior Gmail connector state", err)
			}
		}
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO bhg_private_personal_gmail_accounts(owner_id, account_fingerprint, email, permission, connected_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT(owner_id) DO UPDATE SET account_fingerprint = excluded.account_fingerprint, email = excluded.email, permission = excluded.permission, connected_at = excluded.connected_at",
		ownerID, account.Fingerprint, account.Email, string(account.Permission), account.ConnectedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return mailboxError(ctx, "save connected Gmail account", err)
	}
	payload, err := encodeGmailPayload(account.History)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO bhg_private_personal_gmail_history(owner_id, account_fingerprint, payload) VALUES (?, ?, ?) ON CONFLICT(owner_id, account_fingerprint) DO UPDATE SET payload = excluded.payload", ownerID, account.Fingerprint, payload)
	if err != nil {
		return mailboxError(ctx, "save initial Gmail history state", err)
	}
	if err := tx.Commit(); err != nil {
		return mailboxError(ctx, "commit connected Gmail account", err)
	}
	committed = true
	return nil
}

func (s *store) LoadConnectedAccount(ctx context.Context, ownerID string) (gmail.StoredAccount, error) {
	if err := s.ensureGmailSchema(ctx); err != nil {
		return gmail.StoredAccount{}, err
	}
	if err := validateOwnerID(ownerID); err != nil {
		return gmail.StoredAccount{}, err
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return gmail.StoredAccount{}, mailboxError(ctx, "begin Gmail account read", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	var account gmail.StoredAccount
	var permission, connectedAt string
	err = tx.QueryRowContext(ctx, "SELECT account_fingerprint, email, permission, connected_at FROM bhg_private_personal_gmail_accounts WHERE owner_id = ?", ownerID).Scan(&account.Fingerprint, &account.Email, &permission, &connectedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return gmail.StoredAccount{}, credentialvault.ErrNotFound
	}
	if err != nil {
		return gmail.StoredAccount{}, mailboxError(ctx, "load connected Gmail account", err)
	}
	if err := validateMailboxBinding(ownerID, account.Fingerprint); err != nil {
		return gmail.StoredAccount{}, fmt.Errorf("%w: stored Gmail account binding is invalid", ErrCorruptStore)
	}
	account.Permission = gmail.PermissionState(permission)
	account.ConnectedAt, err = time.Parse(time.RFC3339Nano, connectedAt)
	if err != nil || !validMailboxEmail(account.Email) || !validPermission(account.Permission) || account.ConnectedAt.IsZero() {
		return gmail.StoredAccount{}, fmt.Errorf("%w: stored Gmail account metadata is invalid", ErrCorruptStore)
	}
	if account.Permission == gmail.PermissionConnected {
		account.History, err = loadHistoryPayload(ctx, tx, ownerID, account.Fingerprint)
		if err != nil {
			return gmail.StoredAccount{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return gmail.StoredAccount{}, mailboxError(ctx, "finish Gmail account read", err)
	}
	committed = true
	return account, nil
}

func (s *store) SetAccountPermission(ctx context.Context, ownerID, accountFingerprint string, permission gmail.PermissionState) error {
	if err := s.ensureGmailSchema(ctx); err != nil {
		return err
	}
	if err := validateMailboxBinding(ownerID, accountFingerprint); err != nil {
		return err
	}
	if !validPermission(permission) {
		return gmail.ErrProviderResponseInvalid
	}
	result, err := s.conn.ExecContext(ctx, "UPDATE bhg_private_personal_gmail_accounts SET permission = ? WHERE owner_id = ? AND account_fingerprint = ?", string(permission), ownerID, accountFingerprint)
	if err != nil {
		return mailboxError(ctx, "update Gmail permission state", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return mailboxError(ctx, "verify Gmail permission update", err)
	}
	if count != 1 {
		return credentialvault.ErrNotFound
	}
	return nil
}

func (s *store) ClearConnectionState(ctx context.Context, ownerID, accountFingerprint string) error {
	if err := s.ensureGmailSchema(ctx); err != nil {
		return err
	}
	if err := validateMailboxBinding(ownerID, accountFingerprint); err != nil {
		return err
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return mailboxError(ctx, "begin Gmail disconnect", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	var current string
	err = tx.QueryRowContext(ctx, "SELECT account_fingerprint FROM bhg_private_personal_gmail_accounts WHERE owner_id = ?", ownerID).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		if err := tx.Commit(); err != nil {
			return mailboxError(ctx, "commit idempotent Gmail disconnect", err)
		}
		committed = true
		return nil
	}
	if err != nil {
		return mailboxError(ctx, "read Gmail account before disconnect", err)
	}
	if current != accountFingerprint {
		return credentialvault.ErrNotFound
	}
	for _, statement := range []string{
		"DELETE FROM bhg_private_personal_gmail_accounts WHERE owner_id = ? AND account_fingerprint = ?",
		"DELETE FROM bhg_private_personal_gmail_history WHERE owner_id = ? AND account_fingerprint = ?",
		"DELETE FROM bhg_private_personal_gmail_page_cursors WHERE owner_id = ? AND account_fingerprint = ?",
		"DELETE FROM bhg_private_personal_gmail_thread_selections WHERE owner_id = ? AND account_fingerprint = ?",
	} {
		if _, err := tx.ExecContext(ctx, statement, ownerID, accountFingerprint); err != nil {
			return mailboxError(ctx, "clear Gmail connection state", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return mailboxError(ctx, "commit Gmail disconnect", err)
	}
	committed = true
	return nil
}

func (s *store) SavePageCursor(ctx context.Context, ownerID string, cursor gmail.PageCursor) error {
	if err := s.ensureGmailSchema(ctx); err != nil {
		return err
	}
	if err := validateMailboxBinding(ownerID, cursor.AccountFingerprint); err != nil {
		return err
	}
	if !validPageCursor(cursor) || !cursor.ExpiresAt.After(time.Now()) {
		return gmail.ErrSelectionInvalid
	}
	payload, err := encodeGmailPayload(cursor)
	if err != nil {
		return err
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return mailboxError(ctx, "begin Gmail page cursor write", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := requireConnected(ctx, tx, ownerID, cursor.AccountFingerprint); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "INSERT INTO bhg_private_personal_gmail_page_cursors(owner_id, session_id, account_fingerprint, handle, payload) VALUES (?, ?, ?, ?, ?) ON CONFLICT(owner_id, session_id, account_fingerprint, handle) DO NOTHING", ownerID, cursor.OwnerSessionID, cursor.AccountFingerprint, cursor.Handle, payload)
	if err != nil {
		return mailboxError(ctx, "save Gmail page cursor", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return mailboxError(ctx, "verify Gmail page cursor write", err)
	}
	if changed == 0 {
		var existing []byte
		if err := tx.QueryRowContext(ctx, "SELECT substr(payload, 1, ?) FROM bhg_private_personal_gmail_page_cursors WHERE owner_id = ? AND session_id = ? AND account_fingerprint = ? AND handle = ?", gmailMaxMetadataBytes+1, ownerID, cursor.OwnerSessionID, cursor.AccountFingerprint, cursor.Handle).Scan(&existing); err != nil {
			return mailboxError(ctx, "read existing Gmail page cursor", err)
		}
		if !bytes.Equal(existing, payload) {
			return gmail.ErrSelectionHandleInvalid
		}
	}
	if err := tx.Commit(); err != nil {
		return mailboxError(ctx, "commit Gmail page cursor", err)
	}
	committed = true
	return nil
}

func (s *store) LoadPageCursor(ctx context.Context, ownerID, sessionID, accountFingerprint, handle string) (gmail.PageCursor, error) {
	if err := s.ensureGmailSchema(ctx); err != nil {
		return gmail.PageCursor{}, err
	}
	if err := validateMailboxBinding(ownerID, accountFingerprint); err != nil {
		return gmail.PageCursor{}, err
	}
	if !validMailboxID(sessionID, gmailMaxHandleBytes) || !validHandle(handle) {
		return gmail.PageCursor{}, gmail.ErrSelectionHandleInvalid
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return gmail.PageCursor{}, mailboxError(ctx, "begin Gmail page cursor read", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := requireConnected(ctx, tx, ownerID, accountFingerprint); err != nil {
		return gmail.PageCursor{}, err
	}
	var payload []byte
	err = tx.QueryRowContext(ctx, "SELECT substr(payload, 1, ?) FROM bhg_private_personal_gmail_page_cursors WHERE owner_id = ? AND session_id = ? AND account_fingerprint = ? AND handle = ?", gmailMaxMetadataBytes+1, ownerID, sessionID, accountFingerprint, handle).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return gmail.PageCursor{}, credentialvault.ErrNotFound
	}
	if err != nil {
		return gmail.PageCursor{}, mailboxError(ctx, "load Gmail page cursor", err)
	}
	cursor, err := decodeGmailPayload[gmail.PageCursor](payload)
	if err != nil {
		return gmail.PageCursor{}, err
	}
	if cursor.Handle != handle || cursor.OwnerSessionID != sessionID || cursor.AccountFingerprint != accountFingerprint || !validPageCursor(cursor) {
		return gmail.PageCursor{}, fmt.Errorf("%w: stored Gmail page cursor binding is corrupt", ErrCorruptStore)
	}
	if !cursor.ExpiresAt.After(time.Now()) {
		return gmail.PageCursor{}, gmail.ErrHistoryCursorExpired
	}
	if err := tx.Commit(); err != nil {
		return gmail.PageCursor{}, mailboxError(ctx, "finish Gmail page cursor read", err)
	}
	committed = true
	return cursor, nil
}

func (s *store) SaveThreadSelection(ctx context.Context, ownerID, sessionID, accountFingerprint, handle string, selected gmail.SelectedThread) error {
	if err := s.ensureGmailSchema(ctx); err != nil {
		return err
	}
	if err := validateMailboxBinding(ownerID, accountFingerprint); err != nil {
		return err
	}
	if !validMailboxID(sessionID, gmailMaxHandleBytes) || !validHandle(handle) ||
		selected.OwnerSessionID != sessionID || selected.AccountFingerprint != accountFingerprint || !validSelectedThread(selected) ||
		!selected.ExpiresAt.After(time.Now()) {
		return gmail.ErrSelectionHandleInvalid
	}
	payload, err := encodeGmailPayload(selected)
	if err != nil {
		return err
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return mailboxError(ctx, "begin Gmail thread selection write", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := requireConnected(ctx, tx, ownerID, accountFingerprint); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "INSERT INTO bhg_private_personal_gmail_thread_selections(owner_id, session_id, account_fingerprint, handle, payload) VALUES (?, ?, ?, ?, ?) ON CONFLICT(owner_id, session_id, account_fingerprint, handle) DO NOTHING", ownerID, sessionID, accountFingerprint, handle, payload)
	if err != nil {
		return mailboxError(ctx, "save Gmail thread selection", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return mailboxError(ctx, "verify Gmail thread selection write", err)
	}
	if changed == 0 {
		var existing []byte
		if err := tx.QueryRowContext(ctx, "SELECT substr(payload, 1, ?) FROM bhg_private_personal_gmail_thread_selections WHERE owner_id = ? AND session_id = ? AND account_fingerprint = ? AND handle = ?", gmailMaxMetadataBytes+1, ownerID, sessionID, accountFingerprint, handle).Scan(&existing); err != nil {
			return mailboxError(ctx, "read existing Gmail thread selection", err)
		}
		if !bytes.Equal(existing, payload) {
			return gmail.ErrSelectionHandleInvalid
		}
	}
	if err := tx.Commit(); err != nil {
		return mailboxError(ctx, "commit Gmail thread selection", err)
	}
	committed = true
	return nil
}

func (s *store) LoadThreadSelection(ctx context.Context, ownerID, sessionID, accountFingerprint, handle string) (gmail.SelectedThread, error) {
	if err := s.ensureGmailSchema(ctx); err != nil {
		return gmail.SelectedThread{}, err
	}
	if err := validateMailboxBinding(ownerID, accountFingerprint); err != nil {
		return gmail.SelectedThread{}, err
	}
	if !validMailboxID(sessionID, gmailMaxHandleBytes) || !validHandle(handle) {
		return gmail.SelectedThread{}, gmail.ErrSelectionHandleInvalid
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return gmail.SelectedThread{}, mailboxError(ctx, "begin Gmail thread selection read", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := requireConnected(ctx, tx, ownerID, accountFingerprint); err != nil {
		return gmail.SelectedThread{}, err
	}
	var payload []byte
	err = tx.QueryRowContext(ctx, "SELECT substr(payload, 1, ?) FROM bhg_private_personal_gmail_thread_selections WHERE owner_id = ? AND session_id = ? AND account_fingerprint = ? AND handle = ?", gmailMaxMetadataBytes+1, ownerID, sessionID, accountFingerprint, handle).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return gmail.SelectedThread{}, credentialvault.ErrNotFound
	}
	if err != nil {
		return gmail.SelectedThread{}, mailboxError(ctx, "load Gmail thread selection", err)
	}
	selected, err := decodeGmailPayload[gmail.SelectedThread](payload)
	if err != nil {
		return gmail.SelectedThread{}, err
	}
	if selected.OwnerSessionID != sessionID || selected.AccountFingerprint != accountFingerprint || !validSelectedThread(selected) {
		return gmail.SelectedThread{}, fmt.Errorf("%w: stored Gmail thread selection binding is corrupt", ErrCorruptStore)
	}
	if !selected.ExpiresAt.After(time.Now()) {
		return gmail.SelectedThread{}, gmail.ErrSelectionHandleInvalid
	}
	if err := tx.Commit(); err != nil {
		return gmail.SelectedThread{}, mailboxError(ctx, "finish Gmail thread selection read", err)
	}
	committed = true
	return selected, nil
}

func (s *store) ClearSelections(ctx context.Context, ownerID, accountFingerprint string) error {
	if err := s.ensureGmailSchema(ctx); err != nil {
		return err
	}
	if err := validateMailboxBinding(ownerID, accountFingerprint); err != nil {
		return err
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return mailboxError(ctx, "begin Gmail selection clear", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	for _, table := range []string{"bhg_private_personal_gmail_page_cursors", "bhg_private_personal_gmail_thread_selections"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE owner_id = ? AND account_fingerprint = ?", ownerID, accountFingerprint); err != nil {
			return mailboxError(ctx, "clear Gmail selections", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return mailboxError(ctx, "commit Gmail selection clear", err)
	}
	committed = true
	return nil
}

func (s *store) SaveCapturedSource(ctx context.Context, ownerID string, source gmail.SourceRecord) (string, bool, error) {
	source = cloneGmailSource(source)
	if err := s.ensureGmailSchema(ctx); err != nil {
		return "", false, err
	}
	if err := validateMailboxBinding(ownerID, source.AccountFingerprint); err != nil {
		return "", false, err
	}
	if err := validateGmailSource(source); err != nil {
		return "", false, err
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return "", false, mailboxError(ctx, "begin Gmail source capture", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := requireConnected(ctx, tx, ownerID, source.AccountFingerprint); err != nil {
		return "", false, err
	}
	sourceRef, duplicate, err := saveGmailSourceTx(ctx, tx, ownerID, source)
	if err != nil {
		return "", false, err
	}
	if err := tx.Commit(); err != nil {
		return "", false, mailboxError(ctx, "commit Gmail source capture", err)
	}
	committed = true
	return sourceRef, duplicate, nil
}

func (s *store) ListCapturedSources(ctx context.Context, ownerID string, limit int) ([]gmail.StoredSourceSummary, error) {
	if err := s.ensureGmailSchema(ctx); err != nil {
		return nil, err
	}
	if err := validateOwnerID(ownerID); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 100 {
		return nil, gmail.ErrSelectionInvalid
	}
	rows, err := s.conn.QueryContext(ctx, "SELECT source_ref, account_fingerprint, sha256, retrieved_at, byte_length, message_count FROM bhg_private_personal_gmail_sources WHERE owner_id = ? ORDER BY retrieved_at DESC, source_ref LIMIT ?", ownerID, limit)
	if err != nil {
		return nil, mailboxError(ctx, "list captured Gmail sources", err)
	}
	defer rows.Close()
	summaries := make([]gmail.StoredSourceSummary, 0, limit)
	for rows.Next() {
		var summary gmail.StoredSourceSummary
		var retrievedAt int64
		if err := rows.Scan(&summary.SourceRef, &summary.AccountFingerprint, &summary.SHA256, &retrievedAt, &summary.ByteLength, &summary.MessageCount); err != nil {
			return nil, mailboxError(ctx, "read captured Gmail source summary", err)
		}
		parsed := time.Unix(0, retrievedAt).UTC()
		if retrievedAt <= 0 || !validHandle(summary.SourceRef) || !validFingerprint(summary.AccountFingerprint) ||
			!validDigest(summary.SHA256) || summary.ByteLength <= 0 || summary.ByteLength > gmail.MaxThreadBytes ||
			summary.MessageCount < 1 || summary.MessageCount > gmail.MaxThreadMessages {
			return nil, fmt.Errorf("%w: captured Gmail source summary is corrupt", ErrCorruptStore)
		}
		summary.RetrievedAt = parsed
		summaries = append(summaries, summary)
	}
	if err := rows.Err(); err != nil {
		return nil, mailboxError(ctx, "iterate captured Gmail source summaries", err)
	}
	return summaries, nil
}

func (s *store) LoadCapturedSource(ctx context.Context, ownerID, accountFingerprint, sourceRef string) (gmail.SourceRecord, error) {
	if err := s.ensureGmailSchema(ctx); err != nil {
		return gmail.SourceRecord{}, err
	}
	if err := validateMailboxBinding(ownerID, accountFingerprint); err != nil {
		return gmail.SourceRecord{}, err
	}
	if !validHandle(sourceRef) {
		return gmail.SourceRecord{}, gmail.ErrSourceNotFound
	}
	return loadCapturedSource(ctx, s.conn, ownerID, accountFingerprint, sourceRef)
}

type gmailSourceQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func loadCapturedSource(ctx context.Context, query gmailSourceQuerier, ownerID, accountFingerprint, sourceRef string) (gmail.SourceRecord, error) {
	var metadata, raw []byte
	var storedFingerprint, digest, threadID string
	var retrievedAt int64
	var byteLength int64
	var messageCount int
	err := query.QueryRowContext(ctx, "SELECT account_fingerprint, provider_thread_id, sha256, retrieved_at, byte_length, message_count, substr(metadata, 1, ?), substr(raw_response, 1, ?) FROM bhg_private_personal_gmail_sources WHERE owner_id = ? AND account_fingerprint = ? AND source_ref = ?", gmailMaxMetadataBytes+1, gmail.MaxThreadBytes+1, ownerID, accountFingerprint, sourceRef).Scan(&storedFingerprint, &threadID, &digest, &retrievedAt, &byteLength, &messageCount, &metadata, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return gmail.SourceRecord{}, gmail.ErrSourceNotFound
	}
	if err != nil {
		wipe(metadata)
		wipe(raw)
		return gmail.SourceRecord{}, mailboxError(ctx, "load captured Gmail source", err)
	}
	defer wipe(metadata)
	var stored gmailSourceMetadata
	if err := decodeGmailPayloadInto(metadata, &stored); err != nil {
		wipe(raw)
		return gmail.SourceRecord{}, err
	}
	parsedTime := time.Unix(0, retrievedAt).UTC()
	record := gmail.SourceRecord{
		ProviderID: stored.ProviderID, AccountFingerprint: stored.AccountFingerprint,
		ProviderThreadID: stored.ProviderThreadID, ProviderMessageIDs: append([]string(nil), stored.ProviderMessageIDs...),
		RetrievedAt: stored.RetrievedAt, SHA256: stored.SHA256, RawResponse: raw,
		DisplayMessages: cloneGmailMessages(stored.DisplayMessages),
	}
	actualDigest := sha256.Sum256(record.RawResponse)
	if retrievedAt <= 0 || storedFingerprint != accountFingerprint ||
		threadID != record.ProviderThreadID || digest != record.SHA256 || !parsedTime.Equal(record.RetrievedAt) ||
		byteLength != int64(len(record.RawResponse)) || messageCount != len(record.ProviderMessageIDs) ||
		record.SHA256 != hex.EncodeToString(actualDigest[:]) {
		wipe(record.RawResponse)
		return gmail.SourceRecord{}, fmt.Errorf("%w: captured Gmail source binding or digest is corrupt", ErrCorruptStore)
	}
	if err := validateGmailSource(record); err != nil {
		wipe(record.RawResponse)
		return gmail.SourceRecord{}, fmt.Errorf("%w: captured Gmail source payload is invalid: %v", ErrCorruptStore, err)
	}
	if err := gmail.ValidateMessageRefs(record); err != nil {
		wipe(record.RawResponse)
		return gmail.SourceRecord{}, fmt.Errorf("%w: stored Gmail message references do not match the source record", ErrCorruptStore)
	}
	return record, nil
}

func (s *store) LoadHistoryState(ctx context.Context, ownerID, accountFingerprint string) (gmail.HistoryState, error) {
	if err := s.ensureGmailSchema(ctx); err != nil {
		return gmail.HistoryState{}, err
	}
	if err := validateMailboxBinding(ownerID, accountFingerprint); err != nil {
		return gmail.HistoryState{}, err
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return gmail.HistoryState{}, mailboxError(ctx, "begin Gmail history read", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := requireConnected(ctx, tx, ownerID, accountFingerprint); err != nil {
		return gmail.HistoryState{}, err
	}
	state, err := loadHistoryPayload(ctx, tx, ownerID, accountFingerprint)
	if err != nil {
		return gmail.HistoryState{}, err
	}
	if err := tx.Commit(); err != nil {
		return gmail.HistoryState{}, mailboxError(ctx, "finish Gmail history read", err)
	}
	committed = true
	return state, nil
}

func (s *store) CommitHistoryPage(ctx context.Context, ownerID, accountFingerprint string, expected, next gmail.HistoryState, sources []gmail.SourceRecord) (int, error) {
	copiedSources := make([]gmail.SourceRecord, len(sources))
	for index := range sources {
		copiedSources[index] = cloneGmailSource(sources[index])
	}
	sources = copiedSources
	if err := s.ensureGmailSchema(ctx); err != nil {
		return 0, err
	}
	if err := validateMailboxBinding(ownerID, accountFingerprint); err != nil {
		return 0, err
	}
	if err := validateHistoryState(expected); err != nil {
		return 0, err
	}
	if err := validateHistoryState(next); err != nil {
		return 0, err
	}
	if len(sources) > gmail.MaxHistoryThreads {
		return 0, gmail.ErrSourceTooLarge
	}
	for _, source := range sources {
		if source.AccountFingerprint != accountFingerprint {
			return 0, credentialvault.ErrBindingInvalid
		}
		if err := validateGmailSource(source); err != nil {
			return 0, err
		}
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, mailboxError(ctx, "begin Gmail history page commit", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := requireConnected(ctx, tx, ownerID, accountFingerprint); err != nil {
		return 0, err
	}
	currentBytes, current, err := loadHistoryPayloadBytes(ctx, tx, ownerID, accountFingerprint)
	if err != nil {
		return 0, err
	}
	if !reflect.DeepEqual(current, expected) {
		return 0, gmail.ErrHistoryCursorMissing
	}
	duplicates := 0
	for _, source := range sources {
		_, duplicate, err := saveGmailSourceTx(ctx, tx, ownerID, source)
		if err != nil {
			return 0, err
		}
		if duplicate {
			duplicates++
		}
	}
	nextBytes, err := encodeGmailPayload(next)
	if err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, "UPDATE bhg_private_personal_gmail_history SET payload = ? WHERE owner_id = ? AND account_fingerprint = ? AND payload = ?", nextBytes, ownerID, accountFingerprint, currentBytes)
	if err != nil {
		return 0, mailboxError(ctx, "advance Gmail history state", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return 0, mailboxError(ctx, "verify Gmail history state advance", err)
	}
	if changed != 1 {
		return 0, gmail.ErrHistoryCursorMissing
	}
	if err := tx.Commit(); err != nil {
		return 0, mailboxError(ctx, "commit Gmail history page and sources", err)
	}
	committed = true
	return duplicates, nil
}

func saveGmailSourceTx(ctx context.Context, tx *sql.Tx, ownerID string, source gmail.SourceRecord) (string, bool, error) {
	source.DisplayMessages = cloneGmailMessages(source.DisplayMessages)
	if err := validateGmailSource(source); err != nil {
		return "", false, err
	}
	if err := gmail.BindMessageRefs(&source); err != nil {
		return "", false, err
	}
	metadata := gmailSourceMetadata{
		ProviderID: source.ProviderID, AccountFingerprint: source.AccountFingerprint,
		ProviderThreadID: source.ProviderThreadID, ProviderMessageIDs: append([]string(nil), source.ProviderMessageIDs...),
		RetrievedAt: source.RetrievedAt.UTC(), SHA256: source.SHA256, DisplayMessages: cloneGmailMessages(source.DisplayMessages),
	}
	metadataBytes, err := encodeGmailPayload(metadata)
	if err != nil {
		return "", false, err
	}
	sourceRef, err := newGmailSourceRef()
	if err != nil {
		return "", false, mailboxError(ctx, "generate opaque Gmail source reference", err)
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO bhg_private_personal_gmail_sources(owner_id, account_fingerprint, provider_thread_id, sha256, source_ref, retrieved_at, byte_length, message_count, metadata, raw_response) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(owner_id, account_fingerprint, provider_thread_id, sha256) DO NOTHING",
		ownerID, source.AccountFingerprint, source.ProviderThreadID, source.SHA256, sourceRef,
		source.RetrievedAt.UTC().UnixNano(), len(source.RawResponse), len(source.ProviderMessageIDs), metadataBytes, source.RawResponse)
	if err != nil {
		return "", false, mailboxError(ctx, "save immutable Gmail source", err)
	}
	var existingRef string
	var existingRaw []byte
	err = tx.QueryRowContext(ctx, "SELECT source_ref, substr(raw_response, 1, ?) FROM bhg_private_personal_gmail_sources WHERE owner_id = ? AND account_fingerprint = ? AND provider_thread_id = ? AND sha256 = ?",
		gmail.MaxThreadBytes+1, ownerID, source.AccountFingerprint, source.ProviderThreadID, source.SHA256).Scan(&existingRef, &existingRaw)
	if err != nil {
		return "", false, mailboxError(ctx, "read immutable Gmail source identity", err)
	}
	defer wipe(existingRaw)
	if !bytes.Equal(existingRaw, source.RawResponse) {
		return "", false, fmt.Errorf("%w: captured Gmail source digest collision", ErrCorruptStore)
	}
	return existingRef, existingRef != sourceRef, nil
}

func loadHistoryPayload(ctx context.Context, query interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, ownerID, accountFingerprint string) (gmail.HistoryState, error) {
	_, state, err := loadHistoryPayloadBytes(ctx, query, ownerID, accountFingerprint)
	return state, err
}

func loadHistoryPayloadBytes(ctx context.Context, query interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, ownerID, accountFingerprint string) ([]byte, gmail.HistoryState, error) {
	var payload []byte
	err := query.QueryRowContext(ctx, "SELECT substr(payload, 1, ?) FROM bhg_private_personal_gmail_history WHERE owner_id = ? AND account_fingerprint = ?", gmailMaxMetadataBytes+1, ownerID, accountFingerprint).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, gmail.HistoryState{}, credentialvault.ErrNotFound
	}
	if err != nil {
		return nil, gmail.HistoryState{}, mailboxError(ctx, "load Gmail history state", err)
	}
	state, err := decodeGmailPayload[gmail.HistoryState](payload)
	if err != nil {
		return nil, gmail.HistoryState{}, err
	}
	if err := validateHistoryState(state); err != nil {
		return nil, gmail.HistoryState{}, fmt.Errorf("%w: stored Gmail history state is invalid", ErrCorruptStore)
	}
	return append([]byte(nil), payload...), state, nil
}

func requireConnected(ctx context.Context, query interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, ownerID, accountFingerprint string) error {
	var permission string
	err := query.QueryRowContext(ctx, "SELECT permission FROM bhg_private_personal_gmail_accounts WHERE owner_id = ? AND account_fingerprint = ?", ownerID, accountFingerprint).Scan(&permission)
	if errors.Is(err, sql.ErrNoRows) {
		return gmail.ErrNotConnected
	}
	if err != nil {
		return mailboxError(ctx, "check connected Gmail account", err)
	}
	if gmail.PermissionState(permission) != gmail.PermissionConnected {
		return gmail.ErrPermissionDenied
	}
	return nil
}
