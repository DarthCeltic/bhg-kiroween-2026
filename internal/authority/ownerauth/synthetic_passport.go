package ownerauth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/go-webauthn/webauthn/protocol"
)

var (
	ErrSyntheticPassportAlreadySaved = errors.New("synthetic Passport item is already saved")
	ErrSyntheticPassportSavePending  = errors.New("synthetic Passport save ceremony is already pending")
)

const (
	syntheticPassportItemID       = "passport.synthetic.payment-term.v1"
	syntheticPassportActionID     = "bhg.synthetic.passport.save.v1"
	syntheticPassportOperation    = "passport.save_synthetic_item"
	syntheticPassportAccount      = "bhg-local:synthetic-passport"
	syntheticPassportPolicyID     = "bhg.owner_verified_synthetic_passport.v1"
	syntheticPassportSourceRef    = "bhg://fixtures/synthetic-agreement/payment-terms-v1"
	syntheticPassportSource       = "BHG SYNTHETIC AGREEMENT\n2.1 Payment Terms: Payment is due within 30 calendar days after the invoice date.\n"
	syntheticPassportSectionLabel = "2.1 Payment Terms"
	syntheticPassportQuote        = "Payment is due within 30 calendar days after the invoice date."
	syntheticPassportTitle        = "Payment term from synthetic agreement"
)

// SyntheticPassportCitation identifies the fixed synthetic source passage.
// Byte offsets are zero-based and half-open in the exact UTF-8 source bytes.
type SyntheticPassportCitation struct {
	SectionLabel string `json:"section_label"`
	StartByte    int    `json:"start_byte"`
	EndByte      int    `json:"end_byte"`
	Quote        string `json:"quote"`
	QuoteSHA256  string `json:"quote_sha256"`
}

// SyntheticPassportItem is one fixed, versioned synthetic Passport item.
// It contains no user-supplied content, credentials, or real personal data.
type SyntheticPassportItem struct {
	ItemID       string                    `json:"item_id"`
	Title        string                    `json:"title"`
	Text         string                    `json:"text"`
	SourceRef    string                    `json:"source_ref"`
	SourceSHA256 string                    `json:"source_sha256"`
	Citation     SyntheticPassportCitation `json:"citation"`
	VerifiedAt   string                    `json:"verified_at"`
	SavedAt      string                    `json:"saved_at"`
}

// SyntheticPassportSaveOptions binds a fresh UV-required owner ceremony to
// the service-built fixed item. The item is presented before verification.
type SyntheticPassportSaveOptions struct {
	CeremonyID   string                        `json:"ceremony_id"`
	Action       authority.OwnerAction         `json:"action"`
	ActionSHA256 string                        `json:"action_sha256"`
	Options      *protocol.CredentialAssertion `json:"options"`
	Item         SyntheticPassportItem         `json:"item"`
	ExpiresAt    time.Time                     `json:"expires_at"`
}

// BeginSyntheticPassportSave starts the sole synthetic Passport save action.
// It refuses an existing item or another live ceremony and accepts no caller
// content, source reference, or target override.
func (m *Manager) BeginSyntheticPassportSave(ctx context.Context) (SyntheticPassportSaveOptions, error) {
	if m == nil || ctx == nil {
		return SyntheticPassportSaveOptions{}, ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return SyntheticPassportSaveOptions{}, err
	}
	item, err := fixedSyntheticPassportItem()
	if err != nil {
		return SyntheticPassportSaveOptions{}, fmt.Errorf("build fixed synthetic Passport item: %w", ErrUnavailable)
	}
	action, err := fixedSyntheticPassportAction(item)
	if err != nil {
		return SyntheticPassportSaveOptions{}, fmt.Errorf("build fixed synthetic Passport action: %w", ErrUnavailable)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil || m.challengeStore == nil {
		return SyntheticPassportSaveOptions{}, ErrUnavailable
	}
	if _, found, err := m.readSyntheticPassportItemLocked(ctx); err != nil {
		return SyntheticPassportSaveOptions{}, err
	} else if found {
		return SyntheticPassportSaveOptions{}, ErrSyntheticPassportAlreadySaved
	}
	now := time.Now()
	for ceremonyID, pending := range m.actionSessions {
		if !now.Before(pending.expires) {
			delete(m.actionSessions, ceremonyID)
			continue
		}
		if pending.action == action {
			return SyntheticPassportSaveOptions{}, ErrSyntheticPassportSavePending
		}
	}
	user, err := m.loadUserLocked(ctx)
	if err != nil {
		return SyntheticPassportSaveOptions{}, err
	}
	if len(user.credentials) == 0 {
		return SyntheticPassportSaveOptions{}, ErrCredentialNotEnrolled
	}
	options, err := m.beginOwnerActionLocked(ctx, action, user)
	if err != nil {
		return SyntheticPassportSaveOptions{}, err
	}
	return SyntheticPassportSaveOptions{
		CeremonyID: options.CeremonyID, Action: action, ActionSHA256: options.ActionSHA256,
		Options: options.Options, Item: item, ExpiresAt: options.ExpiresAt,
	}, nil
}

// CompleteSyntheticPassportSave verifies the exact fresh UV-required action
// and persists only the built-in synthetic item. No caller-supplied item or
// text is accepted.
func (m *Manager) CompleteSyntheticPassportSave(ctx context.Context, ceremonyID string, assertion []byte) (SyntheticPassportItem, error) {
	if m == nil || ctx == nil || ceremonyID == "" || len(assertion) == 0 || len(assertion) > maxAssertionBytes {
		return SyntheticPassportItem{}, ErrOwnerActionRejected
	}
	if err := ctx.Err(); err != nil {
		return SyntheticPassportItem{}, err
	}
	item, err := fixedSyntheticPassportItem()
	if err != nil {
		return SyntheticPassportItem{}, ErrUnavailable
	}
	action, err := fixedSyntheticPassportAction(item)
	if err != nil {
		return SyntheticPassportItem{}, ErrUnavailable
	}
	m.mu.Lock()
	if m.closed || m.db == nil || m.challengeStore == nil {
		m.mu.Unlock()
		return SyntheticPassportItem{}, ErrUnavailable
	}
	pending, found := m.actionSessions[ceremonyID]
	if !found || pending.action != action || !time.Now().Before(pending.expires) {
		if found {
			delete(m.actionSessions, ceremonyID)
		}
		m.mu.Unlock()
		return SyntheticPassportItem{}, ErrOwnerActionRejected
	}
	m.mu.Unlock()

	var saved SyntheticPassportItem
	_, err = m.CompleteOwnerActionWithCommit(ctx, ceremonyID, action, assertion, func(proof authority.VerifiedOwnerAction) error {
		var commitErr error
		saved, commitErr = m.recordSyntheticPassportItem(ctx, ceremonyID, proof)
		return commitErr
	})
	if err != nil {
		return SyntheticPassportItem{}, err
	}
	return saved, nil
}

// CancelSyntheticPassportSave cancels only the exact live synthetic save
// ceremony. A completed, expired, canceled, or mismatched ceremony is refused.
func (m *Manager) CancelSyntheticPassportSave(ctx context.Context, ceremonyID string) error {
	if m == nil || ctx == nil || ceremonyID == "" {
		return ErrOwnerActionRejected
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	item, err := fixedSyntheticPassportItem()
	if err != nil {
		return ErrUnavailable
	}
	action, err := fixedSyntheticPassportAction(item)
	if err != nil {
		return ErrUnavailable
	}
	m.verificationMu.Lock()
	defer m.verificationMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil || m.challengeStore == nil {
		return ErrUnavailable
	}
	pending, ok := m.actionSessions[ceremonyID]
	if !ok || pending.action != action || !time.Now().Before(pending.expires) {
		if ok {
			delete(m.actionSessions, ceremonyID)
		}
		return ErrOwnerActionRejected
	}
	if err := m.challengeStore.Cancel(ceremonyID, action); err != nil {
		delete(m.actionSessions, ceremonyID)
		return ErrOwnerActionRejected
	}
	delete(m.actionSessions, ceremonyID)
	return nil
}

// SyntheticPassportItem returns the fixed item after owner verification. The
// record is local to this ownerauth SQLite manager and does not qualify or
// represent SQLCipher-backed product storage.
func (m *Manager) SyntheticPassportItem(ctx context.Context) (SyntheticPassportItem, bool, error) {
	if m == nil || ctx == nil {
		return SyntheticPassportItem{}, false, ErrUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return SyntheticPassportItem{}, false, ErrUnavailable
	}
	return m.readSyntheticPassportItemLocked(ctx)
}

func (m *Manager) recordSyntheticPassportItem(ctx context.Context, ceremonyID string, proof authority.VerifiedOwnerAction) (SyntheticPassportItem, error) {
	if m == nil || ctx == nil || ceremonyID == "" {
		return SyntheticPassportItem{}, ErrOwnerActionRejected
	}
	baseItem, err := fixedSyntheticPassportItem()
	if err != nil {
		return SyntheticPassportItem{}, ErrUnavailable
	}
	action, err := fixedSyntheticPassportAction(baseItem)
	if err != nil {
		return SyntheticPassportItem{}, ErrUnavailable
	}
	evidence := proof.Evidence()
	now := time.Now().UTC()
	challengeBytes, challengeErr := base64.RawURLEncoding.DecodeString(evidence.ChallengeID)
	if !proof.Matches(action) || proof.ChallengeID() != ceremonyID || evidence.ActionSHA256 != mustOwnerActionSHA256(action) ||
		challengeErr != nil || len(challengeBytes) != 24 || !isDigest(evidence.CredentialSHA256) ||
		evidence.VerifiedAt.IsZero() || evidence.ExpiresAt.IsZero() || !evidence.VerifiedAt.Before(evidence.ExpiresAt) ||
		evidence.VerifiedAt.After(now) || !now.Before(evidence.ExpiresAt) || evidence.ExpiresAt.Sub(evidence.VerifiedAt) > maxCeremonyLifetime {
		return SyntheticPassportItem{}, ErrOwnerActionRejected
	}

	savedAt := now
	item := baseItem
	item.VerifiedAt = evidence.VerifiedAt.UTC().Format(time.RFC3339Nano)
	item.SavedAt = savedAt.Format(time.RFC3339Nano)
	encodedItem, err := json.Marshal(item)
	if err != nil {
		return SyntheticPassportItem{}, ErrOwnerActionRejected
	}
	encodedAction, err := json.Marshal(action)
	if err != nil {
		return SyntheticPassportItem{}, ErrOwnerActionRejected
	}
	actionSHA := mustOwnerActionSHA256(action)

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return SyntheticPassportItem{}, ErrUnavailable
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return SyntheticPassportItem{}, fmt.Errorf("begin synthetic Passport item save: %w", ErrUnavailable)
	}
	defer func() { _ = tx.Rollback() }()
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM protected_synthetic_passport_item").Scan(&count); err != nil {
		return SyntheticPassportItem{}, fmt.Errorf("check synthetic Passport item state: %w", ErrUnavailable)
	}
	if count != 0 {
		if count == 1 {
			return SyntheticPassportItem{}, ErrSyntheticPassportAlreadySaved
		}
		return SyntheticPassportItem{}, ErrUnavailable
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO protected_synthetic_passport_item
		(singleton, record_version, item_id, item_json, action_json, action_sha256, challenge_id,
		credential_sha256, verified_at_utc, verification_expires_at_utc, saved_at_utc)
		VALUES (1, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, item.ItemID, string(encodedItem), string(encodedAction), actionSHA,
		evidence.ChallengeID, evidence.CredentialSHA256, evidence.VerifiedAt.UTC().Format(time.RFC3339Nano),
		evidence.ExpiresAt.UTC().Format(time.RFC3339Nano), savedAt.Format(time.RFC3339Nano))
	if err != nil {
		return SyntheticPassportItem{}, fmt.Errorf("persist synthetic Passport item: %w", ErrUnavailable)
	}
	if err := tx.Commit(); err != nil {
		return SyntheticPassportItem{}, fmt.Errorf("commit synthetic Passport item: %w", ErrUnavailable)
	}
	return item, nil
}

// readSyntheticPassportItemLocked requires m.mu and validates every stored
// field against the one fixed source, item, and action before returning it.
func (m *Manager) readSyntheticPassportItemLocked(ctx context.Context) (SyntheticPassportItem, bool, error) {
	var rowCount int
	if err := m.db.QueryRowContext(ctx, "SELECT count(*) FROM protected_synthetic_passport_item").Scan(&rowCount); err != nil {
		return SyntheticPassportItem{}, false, fmt.Errorf("count synthetic Passport items: %w", ErrUnavailable)
	}
	if rowCount == 0 {
		return SyntheticPassportItem{}, false, nil
	}
	if rowCount != 1 {
		return SyntheticPassportItem{}, false, fmt.Errorf("synthetic Passport item count is invalid: %w", ErrUnavailable)
	}
	var version int
	var itemID, itemJSON, actionJSON, actionSHA, challengeID, credentialSHA string
	var verifiedAtRaw, expiresAtRaw, savedAtRaw string
	err := m.db.QueryRowContext(ctx, `SELECT record_version, item_id, item_json, action_json, action_sha256,
		challenge_id, credential_sha256, verified_at_utc, verification_expires_at_utc, saved_at_utc
		FROM protected_synthetic_passport_item WHERE singleton=1`).Scan(&version, &itemID, &itemJSON, &actionJSON,
		&actionSHA, &challengeID, &credentialSHA, &verifiedAtRaw, &expiresAtRaw, &savedAtRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return SyntheticPassportItem{}, false, fmt.Errorf("synthetic Passport singleton row is missing: %w", ErrUnavailable)
	}
	if err != nil {
		return SyntheticPassportItem{}, false, fmt.Errorf("read synthetic Passport item: %w", ErrUnavailable)
	}
	baseItem, err := fixedSyntheticPassportItem()
	if err != nil {
		return SyntheticPassportItem{}, false, ErrUnavailable
	}
	action, err := fixedSyntheticPassportAction(baseItem)
	if err != nil {
		return SyntheticPassportItem{}, false, ErrUnavailable
	}
	verifiedAt, verifiedErr := time.Parse(time.RFC3339Nano, verifiedAtRaw)
	expiresAt, expiresErr := time.Parse(time.RFC3339Nano, expiresAtRaw)
	savedAt, savedErr := time.Parse(time.RFC3339Nano, savedAtRaw)
	challengeBytes, challengeErr := base64.RawURLEncoding.DecodeString(challengeID)
	var storedAction authority.OwnerAction
	var storedItem SyntheticPassportItem
	if version != 1 || itemID != syntheticPassportItemID || json.Unmarshal([]byte(actionJSON), &storedAction) != nil ||
		storedAction != action || json.Unmarshal([]byte(itemJSON), &storedItem) != nil ||
		verifiedErr != nil || expiresErr != nil || savedErr != nil || challengeErr != nil || len(challengeBytes) != 24 ||
		!isDigest(credentialSHA) || actionSHA != mustOwnerActionSHA256(action) ||
		!verifiedAt.Before(expiresAt) || verifiedAt.After(savedAt) || !savedAt.Before(expiresAt) ||
		expiresAt.Sub(verifiedAt) > maxCeremonyLifetime {
		return SyntheticPassportItem{}, false, fmt.Errorf("synthetic Passport item failed integrity validation: %w", ErrUnavailable)
	}
	baseItem.VerifiedAt = verifiedAt.UTC().Format(time.RFC3339Nano)
	baseItem.SavedAt = savedAt.UTC().Format(time.RFC3339Nano)
	encodedExpected, err := json.Marshal(baseItem)
	if err != nil || !bytes.Equal(encodedExpected, []byte(itemJSON)) || storedItem != baseItem ||
		storedItem.ItemID != syntheticPassportItemID || storedItem.SourceSHA256 != baseItem.SourceSHA256 ||
		storedItem.Citation.QuoteSHA256 != baseItem.Citation.QuoteSHA256 {
		return SyntheticPassportItem{}, false, fmt.Errorf("synthetic Passport item content failed integrity validation: %w", ErrUnavailable)
	}
	encodedAction, err := json.Marshal(action)
	if err != nil || !bytes.Equal(encodedAction, []byte(actionJSON)) {
		return SyntheticPassportItem{}, false, fmt.Errorf("synthetic Passport action encoding failed integrity validation: %w", ErrUnavailable)
	}
	return baseItem, true, nil
}

func fixedSyntheticPassportItem() (SyntheticPassportItem, error) {
	sourceBytes := []byte(syntheticPassportSource)
	quoteBytes := []byte(syntheticPassportQuote)
	if !strings.Contains(syntheticPassportSource, syntheticPassportSectionLabel+": "+syntheticPassportQuote) ||
		bytes.Count(sourceBytes, quoteBytes) != 1 {
		return SyntheticPassportItem{}, ErrUnavailable
	}
	start := bytes.Index(sourceBytes, quoteBytes)
	if start < 0 || start+len(quoteBytes) > len(sourceBytes) {
		return SyntheticPassportItem{}, ErrUnavailable
	}
	sourceSHA := sha256.Sum256(sourceBytes)
	quoteSHA := sha256.Sum256(quoteBytes)
	return SyntheticPassportItem{
		ItemID: syntheticPassportItemID, Title: syntheticPassportTitle, Text: syntheticPassportQuote,
		SourceRef: syntheticPassportSourceRef, SourceSHA256: hex.EncodeToString(sourceSHA[:]),
		Citation: SyntheticPassportCitation{
			SectionLabel: syntheticPassportSectionLabel, StartByte: start, EndByte: start + len(quoteBytes),
			Quote: syntheticPassportQuote, QuoteSHA256: hex.EncodeToString(quoteSHA[:]),
		},
	}, nil
}

func fixedSyntheticPassportAction(item SyntheticPassportItem) (authority.OwnerAction, error) {
	item.VerifiedAt = ""
	item.SavedAt = ""
	encodedItem, err := json.Marshal(item)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	payloadDigest := sha256.Sum256(encodedItem)
	evidence, err := json.Marshal(struct {
		SourceRef    string                    `json:"source_ref"`
		SourceSHA256 string                    `json:"source_sha256"`
		Citation     SyntheticPassportCitation `json:"citation"`
	}{SourceRef: item.SourceRef, SourceSHA256: item.SourceSHA256, Citation: item.Citation})
	if err != nil {
		return authority.OwnerAction{}, err
	}
	evidenceDigest := sha256.Sum256(evidence)
	return authority.OwnerAction{
		ActionID: syntheticPassportActionID, Operation: syntheticPassportOperation,
		AccountIdentity: syntheticPassportAccount, PayloadSHA256: hex.EncodeToString(payloadDigest[:]),
		EvidenceSHA256: hex.EncodeToString(evidenceDigest[:]), PolicyID: syntheticPassportPolicyID, PolicyVersion: 1,
	}, nil
}

func mustOwnerActionSHA256(action authority.OwnerAction) string {
	digest, err := action.DigestSHA256()
	if err != nil {
		return ""
	}
	return digest
}
