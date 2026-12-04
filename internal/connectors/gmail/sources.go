package gmail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

// ListSources returns a bounded, text-free index of this owner's imported
// Gmail sources. It needs a current BHG owner session but no live Google
// connection, so protected imported sources remain recoverable after restart
// or Gmail disconnect.
func (c *Client) ListSources(ctx context.Context, owner OwnerSession, limit int) ([]StoredSourceSummary, error) {
	if limit < 1 || limit > MaxSelection {
		return nil, ErrSelectionInvalid
	}
	opCtx, release, err := c.beginOperation(ctx, owner)
	if err != nil {
		return nil, err
	}
	defer release()

	sources, err := c.mailbox.ListCapturedSources(opCtx, owner.OwnerID, limit)
	if err != nil {
		return nil, ErrProtectedMailboxUnavailable
	}
	if len(sources) > limit {
		return nil, ErrProtectedMailboxUnavailable
	}
	for _, source := range sources {
		if !validSourceSummary(source) {
			return nil, ErrProtectedMailboxUnavailable
		}
	}
	return sources, nil
}

// ReadSource loads one exact owner/account/source binding after restart. It
// verifies the persisted digest and rebuilds the inert text projection from
// exact source bytes; the stored projection is never trusted as source data.
// The raw provider response remains inside the adapter and is not returned.
func (c *Client) ReadSource(ctx context.Context, owner OwnerSession, accountFingerprint, sourceRef string) (CapturedThread, error) {
	opCtx, release, err := c.beginOperation(ctx, owner)
	if err != nil {
		return CapturedThread{}, err
	}
	defer release()
	if !validFingerprint(accountFingerprint) || strings.TrimSpace(sourceRef) == "" || len(sourceRef) > 128 {
		return CapturedThread{}, ErrSourceNotFound
	}

	source, err := c.mailbox.LoadCapturedSource(opCtx, owner.OwnerID, accountFingerprint, sourceRef)
	if err != nil {
		if errors.Is(err, credentialvault.ErrNotFound) {
			return CapturedThread{}, ErrSourceNotFound
		}
		return CapturedThread{}, ErrProtectedMailboxUnavailable
	}
	defer wipe(source.RawResponse)
	if source.ProviderID != ProviderID || source.AccountFingerprint != accountFingerprint || !validProviderID(source.ProviderThreadID) || source.RetrievedAt.IsZero() || len(source.RawResponse) == 0 || int64(len(source.RawResponse)) > MaxThreadBytes || !validDigest(source.SHA256) {
		return CapturedThread{}, ErrProviderResponseInvalid
	}
	digest := sha256.Sum256(source.RawResponse)
	if !strings.EqualFold(source.SHA256, hex.EncodeToString(digest[:])) {
		return CapturedThread{}, ErrProviderResponseInvalid
	}
	thread, err := parseThread(source.RawResponse)
	if err != nil || thread.ID != source.ProviderThreadID || len(thread.Messages) == 0 || len(thread.Messages) > MaxThreadMessages || threadHasAttachments(thread) {
		return CapturedThread{}, ErrProviderResponseInvalid
	}
	views, messageIDs, err := displayMessages(thread)
	if err != nil || !sameStringSequence(messageIDs, source.ProviderMessageIDs) {
		return CapturedThread{}, ErrProviderResponseInvalid
	}
	if err := ValidateMessageRefs(source); err != nil {
		return CapturedThread{}, ErrProviderResponseInvalid
	}
	readback := source
	readback.DisplayMessages = views
	if err := BindMessageRefs(&readback); err != nil {
		return CapturedThread{}, ErrProviderResponseInvalid
	}
	for index := range readback.DisplayMessages {
		if readback.DisplayMessages[index].MessageRef != source.DisplayMessages[index].MessageRef {
			return CapturedThread{}, ErrProviderResponseInvalid
		}
	}
	return CapturedThread{SourceRef: sourceRef, SHA256: hex.EncodeToString(digest[:]), RetrievedAt: source.RetrievedAt, Messages: readback.DisplayMessages}, nil
}

func validSourceSummary(source StoredSourceSummary) bool {
	return strings.TrimSpace(source.SourceRef) != "" && len(source.SourceRef) <= 128 &&
		validFingerprint(source.AccountFingerprint) && validDigest(source.SHA256) &&
		!source.RetrievedAt.IsZero() && source.ByteLength > 0 && source.ByteLength <= MaxThreadBytes &&
		source.MessageCount > 0 && source.MessageCount <= MaxThreadMessages
}

func validFingerprint(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validDigest(value string) bool { return validFingerprint(value) }

func sameStringSequence(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
