package privatepersonal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

const MaxCredentialValueBytes = 1 << 20

func (s *store) Load(ctx context.Context, binding credentialvault.Binding) ([]byte, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return nil, err
	}
	if err := binding.Validate(); err != nil {
		return nil, err
	}
	var value []byte
	err := s.conn.QueryRowContext(ctx, `SELECT secret FROM bhg_private_personal_credentials WHERE owner_id = ? AND provider_id = ? AND account_fingerprint = ? AND purpose = ?`, binding.OwnerID, binding.ProviderID, binding.AccountFingerprint, binding.Purpose).Scan(&value)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil, err
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, credentialvault.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%w: read credential record: %v", ErrUnavailable, err)
	}
	if len(value) == 0 || len(value) > MaxCredentialValueBytes {
		wipe(value)
		return nil, fmt.Errorf("%w: credential record size is invalid", ErrCorruptStore)
	}
	result := append([]byte(nil), value...)
	wipe(value)
	return result, nil
}

func (s *store) Save(ctx context.Context, binding credentialvault.Binding, value []byte) error {
	if err := s.ensureOpen(ctx); err != nil {
		return err
	}
	if err := binding.Validate(); err != nil {
		return err
	}
	if len(value) == 0 || len(value) > MaxCredentialValueBytes {
		return ErrCredentialInvalid
	}
	copyValue := append([]byte(nil), value...)
	defer wipe(copyValue)
	_, err := s.conn.ExecContext(ctx, `INSERT INTO bhg_private_personal_credentials(owner_id, provider_id, account_fingerprint, purpose, secret) VALUES (?, ?, ?, ?, ?) ON CONFLICT(owner_id, provider_id, account_fingerprint, purpose) DO UPDATE SET secret = excluded.secret`, binding.OwnerID, binding.ProviderID, binding.AccountFingerprint, binding.Purpose, copyValue)
	if err != nil {
		return fmt.Errorf("%w: write credential record: %v", ErrUnavailable, err)
	}
	return nil
}

func (s *store) Delete(ctx context.Context, binding credentialvault.Binding) error {
	if err := s.ensureOpen(ctx); err != nil {
		return err
	}
	if err := binding.Validate(); err != nil {
		return err
	}
	result, err := s.conn.ExecContext(ctx, `DELETE FROM bhg_private_personal_credentials WHERE owner_id = ? AND provider_id = ? AND account_fingerprint = ? AND purpose = ?`, binding.OwnerID, binding.ProviderID, binding.AccountFingerprint, binding.Purpose)
	if err != nil {
		return fmt.Errorf("%w: delete credential record: %v", ErrUnavailable, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("%w: verify credential deletion: %v", ErrUnavailable, err)
	}
	if count == 0 {
		return credentialvault.ErrNotFound
	}
	return nil
}

// Status has no qualified result branch yet: Open creates only a
// SyntheticOnly candidate, and this package has no verifier for installed
// per-OS storage evidence. A successful SQLCipher probe is necessary, but is
// not sufficient to enable real-data import.
func (s *store) Status(ctx context.Context) (Status, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return Status{State: "unavailable", Locked: true, RealDataImportAllowed: false, Reason: err.Error()}, err
	}
	engineVersion := s.engine.CipherVersion
	reason := "synthetic fixtures only; the SQLCipher database/sql driver, Windows service identity, key owner, same-user access boundary, backup and restore quarantine, deletion, redaction, and installed workflow are not yet qualified"
	if s.testOnly {
		engineVersion = "test-only unencrypted SQLite"
		reason = "synthetic behavioral test backend only; no encryption or product qualification; real-data import remains disabled"
	} else if engineVersion == "" {
		engineVersion = "unknown"
	}
	return Status{
		State: "synthetic-only-unqualified", EngineVersion: engineVersion, Locked: false,
		RealDataImportAllowed: false, Reason: reason,
	}, nil
}

func wipe(value []byte) {
	for index := range value {
		value[index] = 0
	}
}
