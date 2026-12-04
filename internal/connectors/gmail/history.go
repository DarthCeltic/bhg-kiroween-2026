package gmail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strconv"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

// SyncHistory retrieves bounded Gmail history under an explicit current
// selection. Arbitrary search queries are rejected because Gmail history
// changes cannot be safely re-evaluated against their search semantics.
// Provider page/history tokens and pending thread IDs remain in the protected
// mailbox store between page checkpoints.
func (c *Client) SyncHistory(ctx context.Context, owner OwnerSession, selection Selection) (HistoryReceipt, error) {
	selection, err := normalizeSelection(selection)
	if err != nil {
		return HistoryReceipt{}, err
	}
	if selection.Query != "" {
		return HistoryReceipt{}, ErrHistorySelectionUnsupported
	}
	account, bundle, opCtx, release, err := c.ensureConnected(ctx, owner)
	if err != nil {
		return HistoryReceipt{}, err
	}
	defer release()
	defer bundle.wipe()
	state, err := c.mailbox.LoadHistoryState(opCtx, owner.OwnerID, account.Fingerprint)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return HistoryReceipt{}, ErrHistoryCursorMissing
	}
	if err != nil {
		return HistoryReceipt{}, ErrProtectedMailboxUnavailable
	}
	if state.StartHistoryID == "" {
		return HistoryReceipt{}, ErrHistoryCursorMissing
	}
	if !validHistoryID(state.StartHistoryID) || len(state.PageToken) > 4096 || len(state.NextPageToken) > 4096 ||
		(state.TargetHistoryID != "" && !validHistoryID(state.TargetHistoryID)) || len(state.PendingThreadIDs) > MaxHistoryThreads*4 ||
		(state.SelectionSHA256 != "" && !validDigest(state.SelectionSHA256)) {
		return HistoryReceipt{}, ErrProtectedMailboxUnavailable
	}
	for _, threadID := range state.PendingThreadIDs {
		if !validProviderID(threadID) {
			return HistoryReceipt{}, ErrProtectedMailboxUnavailable
		}
	}
	selectionDigest := historySelectionSHA256(selection)
	if !validDigest(selectionDigest) {
		return HistoryReceipt{}, ErrSelectionInvalid
	}
	profile, err := c.getProfile(opCtx, owner.OwnerID, account, &bundle)
	if err != nil {
		return HistoryReceipt{}, err
	}
	if state.SelectionSHA256 != selectionDigest {
		reason := HistoryResyncSelectionChanged
		if state.SelectionSHA256 == "" {
			reason = HistoryResyncSelectionUnbound
		}
		return c.resyncBoundedSelection(opCtx, owner, account, &bundle, selection, state, profile.HistoryID, selectionDigest, reason)
	}
	receipt := HistoryReceipt{SyncedAt: c.nowUTC()}
	processedPages := 0
	examined := 0
	for processedPages < MaxHistoryPages && examined < MaxHistoryThreads {
		if err := opCtx.Err(); err != nil {
			return HistoryReceipt{}, ErrUnavailable
		}
		if len(state.PendingThreadIDs) == 0 {
			page, err := c.fetchHistoryPage(opCtx, owner.OwnerID, account, &bundle, state)
			if errors.Is(err, ErrHistoryCursorExpired) {
				return c.resyncBoundedSelection(opCtx, owner, account, &bundle, selection, state, profile.HistoryID, selectionDigest, HistoryResyncCursorExpired)
			}
			if err != nil {
				return HistoryReceipt{}, err
			}
			next := cloneHistoryState(state)
			next.PendingThreadIDs = page.threadIDs
			next.NextPageToken = page.nextPageToken
			next.TargetHistoryID = page.historyID
			if len(next.PendingThreadIDs) == 0 {
				advanceHistoryPage(&next)
			}
			if _, err := c.mailbox.CommitHistoryPage(opCtx, owner.OwnerID, account.Fingerprint, state, next, nil); err != nil {
				return HistoryReceipt{}, ErrProtectedMailboxUnavailable
			}
			state = next
			processedPages++
			if len(state.PendingThreadIDs) == 0 && state.StartHistoryID == profile.HistoryID && state.PageToken == "" {
				break
			}
			if len(state.PendingThreadIDs) == 0 {
				continue
			}
		}

		remaining := MaxHistoryThreads - examined
		batchSize := len(state.PendingThreadIDs)
		if batchSize > remaining {
			batchSize = remaining
		}
		examined += batchSize
		sources := make([]SourceRecord, 0, batchSize)
		for _, threadID := range state.PendingThreadIDs[:batchSize] {
			source, matched, err := c.captureHistoryThread(opCtx, owner.OwnerID, account, &bundle, threadID, selection)
			if errors.Is(err, ErrThreadNoLongerAvailable) {
				continue
			}
			if err != nil {
				wipeHistorySourceResponses(sources)
				return HistoryReceipt{}, err
			}
			if matched {
				sources = append(sources, source)
			}
		}
		next := cloneHistoryState(state)
		next.PendingThreadIDs = append([]string(nil), state.PendingThreadIDs[batchSize:]...)
		if len(next.PendingThreadIDs) == 0 {
			advanceHistoryPage(&next)
		}
		duplicates, err := c.mailbox.CommitHistoryPage(opCtx, owner.OwnerID, account.Fingerprint, state, next, sources)
		wipeHistorySourceResponses(sources)
		if err != nil {
			return HistoryReceipt{}, ErrProtectedMailboxUnavailable
		}
		receipt.Duplicates += duplicates
		receipt.Captured += len(sources) - duplicates
		state = next
		if len(state.PendingThreadIDs) == 0 && state.PageToken == "" && state.StartHistoryID == profile.HistoryID {
			break
		}
	}
	receipt.More = state.PageToken != "" || state.NextPageToken != "" || state.TargetHistoryID != "" || len(state.PendingThreadIDs) > 0 || state.StartHistoryID != profile.HistoryID
	return receipt, nil
}

// resyncBoundedSelection replaces a stale, expired, or unbound cursor only
// after a complete bounded read of the current date/label selection. Source
// batches are checkpointed without advancing the cursor, so an interrupted
// retry re-lists the same bounded selection and relies on source deduplication.
func (c *Client) resyncBoundedSelection(ctx context.Context, owner OwnerSession, account StoredAccount, bundle *tokenBundle, selection Selection, expected HistoryState, currentHistoryID, selectionDigest, reason string) (HistoryReceipt, error) {
	threadIDs, err := c.listSelectedResyncThreadIDs(ctx, owner.OwnerID, account, bundle, selection)
	if err != nil {
		return HistoryReceipt{}, err
	}

	receipt := HistoryReceipt{SyncedAt: c.nowUTC(), FullResync: true, ResyncReason: reason}
	next := HistoryState{StartHistoryID: currentHistoryID, SelectionSHA256: selectionDigest}
	if len(threadIDs) == 0 {
		if _, err := c.mailbox.CommitHistoryPage(ctx, owner.OwnerID, account.Fingerprint, expected, next, nil); err != nil {
			return HistoryReceipt{}, ErrProtectedMailboxUnavailable
		}
		return receipt, nil
	}

	for start := 0; start < len(threadIDs); start += MaxPageSize {
		end := start + MaxPageSize
		if end > len(threadIDs) {
			end = len(threadIDs)
		}
		sources := make([]SourceRecord, 0, end-start)
		for _, threadID := range threadIDs[start:end] {
			if err := ctx.Err(); err != nil {
				wipeHistorySourceResponses(sources)
				return HistoryReceipt{}, ErrUnavailable
			}
			source, matched, err := c.captureHistoryThread(ctx, owner.OwnerID, account, bundle, threadID, selection)
			if errors.Is(err, ErrThreadNoLongerAvailable) {
				continue
			}
			if err != nil {
				wipeHistorySourceResponses(sources)
				return HistoryReceipt{}, err
			}
			if matched {
				sources = append(sources, source)
			}
		}

		commitState := expected
		if end == len(threadIDs) {
			commitState = next
		}
		duplicates, err := c.mailbox.CommitHistoryPage(ctx, owner.OwnerID, account.Fingerprint, expected, commitState, sources)
		wipeHistorySourceResponses(sources)
		if err != nil {
			return HistoryReceipt{}, ErrProtectedMailboxUnavailable
		}
		receipt.Duplicates += duplicates
		receipt.Captured += len(sources) - duplicates
	}
	return receipt, nil
}

// Store implementations retain their own copy; clear the adapter's temporary
// provider bytes after each page outcome.
func wipeHistorySourceResponses(sources []SourceRecord) {
	for index := range sources {
		wipe(sources[index].RawResponse)
		sources[index].RawResponse = nil
	}
}

func (c *Client) listSelectedResyncThreadIDs(ctx context.Context, ownerID string, account StoredAccount, bundle *tokenBundle, selection Selection) ([]string, error) {
	query, err := selectionQuery(selection)
	if err != nil || selection.Query != "" {
		return nil, ErrHistorySelectionUnsupported
	}
	threadIDs := make([]string, 0, selection.MaxThreads)
	seenIDs := make(map[string]struct{}, selection.MaxThreads)
	seenPageTokens := make(map[string]struct{}, MaxHistoryPages)
	pageToken := ""
	for pageIndex := 0; pageIndex < MaxHistoryPages && len(threadIDs) < selection.MaxThreads; pageIndex++ {
		if err := ctx.Err(); err != nil {
			return nil, ErrUnavailable
		}
		pageSize := selection.MaxThreads - len(threadIDs)
		if pageSize > MaxPageSize {
			pageSize = MaxPageSize
		}
		values := url.Values{
			"maxResults":       {strconv.Itoa(pageSize)},
			"q":                {query},
			"includeSpamTrash": {"false"},
		}
		for _, labelID := range selection.LabelIDs {
			values.Add("labelIds", labelID)
		}
		if pageToken != "" {
			values.Set("pageToken", pageToken)
		}
		response, err := c.gmailGET(ctx, ownerID, account, bundle, gmailAPIBaseURL+"/threads", values)
		if err != nil {
			return nil, err
		}
		var listed threadListResponse
		decodeErr := json.Unmarshal(response, &listed)
		wipe(response)
		if decodeErr != nil || len(listed.Threads) > pageSize || len(listed.NextPageToken) > 4096 {
			return nil, ErrProviderResponseInvalid
		}
		for _, item := range listed.Threads {
			if !validProviderID(item.ID) {
				return nil, ErrProviderResponseInvalid
			}
			if _, duplicate := seenIDs[item.ID]; duplicate {
				continue
			}
			metadata, err := c.getThread(ctx, ownerID, account, bundle, item.ID, "metadata")
			if errors.Is(err, ErrThreadNoLongerAvailable) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if !threadMatchesSelection(metadata, selection) {
				return nil, ErrProviderResponseInvalid
			}
			seenIDs[item.ID] = struct{}{}
			threadIDs = append(threadIDs, item.ID)
			if len(threadIDs) == selection.MaxThreads {
				break
			}
		}
		if listed.NextPageToken == "" || len(threadIDs) >= selection.MaxThreads {
			pageToken = ""
			break
		}
		if _, repeated := seenPageTokens[listed.NextPageToken]; repeated {
			return nil, ErrProviderResponseInvalid
		}
		seenPageTokens[listed.NextPageToken] = struct{}{}
		pageToken = listed.NextPageToken
	}
	if pageToken != "" && len(threadIDs) < selection.MaxThreads {
		return nil, ErrProviderResponseInvalid
	}
	sort.Strings(threadIDs)
	return threadIDs, nil
}

type fetchedHistoryPage struct {
	threadIDs     []string
	nextPageToken string
	historyID     string
}

func (c *Client) fetchHistoryPage(ctx context.Context, ownerID string, account StoredAccount, bundle *tokenBundle, state HistoryState) (fetchedHistoryPage, error) {
	if !validHistoryID(state.StartHistoryID) {
		return fetchedHistoryPage{}, ErrHistoryCursorMissing
	}
	query := url.Values{}
	query.Set("startHistoryId", state.StartHistoryID)
	query.Set("maxResults", "500")
	if state.PageToken != "" {
		query.Set("pageToken", state.PageToken)
	}
	query.Add("historyTypes", "messageAdded")
	query.Add("historyTypes", "labelAdded")
	query.Add("historyTypes", "labelRemoved")
	response, err := c.gmailGET(ctx, ownerID, account, bundle, gmailAPIBaseURL+"/history", query)
	if err != nil {
		return fetchedHistoryPage{}, err
	}
	defer wipe(response)
	var result historyResponse
	// A page cannot advance to the same provider token it was fetched with.
	// Reject the replay before its sources or cursor are checkpointed.
	if err := json.Unmarshal(response, &result); err != nil || !validHistoryID(result.HistoryID) || len(result.NextPageToken) > 4096 ||
		(state.PageToken != "" && result.NextPageToken == state.PageToken) {
		return fetchedHistoryPage{}, ErrProviderResponseInvalid
	}
	seen := make(map[string]struct{})
	threadIDs := make([]string, 0)
	add := func(message historyIDPair) error {
		if message.ThreadID == "" {
			return nil
		}
		if !validProviderID(message.ThreadID) {
			return ErrProviderResponseInvalid
		}
		if _, exists := seen[message.ThreadID]; exists {
			return nil
		}
		seen[message.ThreadID] = struct{}{}
		threadIDs = append(threadIDs, message.ThreadID)
		if len(threadIDs) > MaxHistoryThreads*4 {
			return ErrSourceTooLarge
		}
		return nil
	}
	for _, record := range result.History {
		for _, message := range record.MessagesAdded {
			if err := add(message.Message); err != nil {
				return fetchedHistoryPage{}, err
			}
		}
		for _, label := range record.LabelsAdded {
			if err := add(label.Message); err != nil {
				return fetchedHistoryPage{}, err
			}
		}
		for _, label := range record.LabelsRemoved {
			if err := add(label.Message); err != nil {
				return fetchedHistoryPage{}, err
			}
		}
	}
	sort.Strings(threadIDs)
	return fetchedHistoryPage{threadIDs: threadIDs, nextPageToken: result.NextPageToken, historyID: result.HistoryID}, nil
}

func (c *Client) captureHistoryThread(ctx context.Context, ownerID string, account StoredAccount, bundle *tokenBundle, threadID string, selection Selection) (SourceRecord, bool, error) {
	metadata, err := c.getThread(ctx, ownerID, account, bundle, threadID, "metadata")
	if err != nil {
		return SourceRecord{}, false, err
	}
	if !threadMatchesSelection(metadata, selection) {
		return SourceRecord{}, false, nil
	}
	response, err := c.getThreadBytes(ctx, ownerID, account, bundle, threadID, "full")
	if err != nil {
		return SourceRecord{}, false, err
	}
	defer wipe(response)
	thread, err := parseThread(response)
	if err != nil || thread.ID != threadID || !threadMatchesSelection(thread, selection) || len(thread.Messages) == 0 {
		return SourceRecord{}, false, ErrProviderResponseInvalid
	}
	if threadHasAttachments(thread) {
		return SourceRecord{}, false, ErrAttachmentsUnsupported
	}
	views, messageIDs, err := displayMessages(thread)
	if err != nil {
		return SourceRecord{}, false, err
	}
	digest := sha256Bytes(response)
	source := SourceRecord{ProviderID: ProviderID, AccountFingerprint: account.Fingerprint, ProviderThreadID: thread.ID, ProviderMessageIDs: messageIDs, RetrievedAt: c.nowUTC(), SHA256: digest, RawResponse: append([]byte(nil), response...), DisplayMessages: views}
	if err := BindMessageRefs(&source); err != nil {
		wipe(source.RawResponse)
		return SourceRecord{}, false, err
	}
	return source, true, nil
}

func cloneHistoryState(state HistoryState) HistoryState {
	state.PendingThreadIDs = append([]string(nil), state.PendingThreadIDs...)
	return state
}

func advanceHistoryPage(state *HistoryState) {
	if state.NextPageToken != "" {
		state.PageToken = state.NextPageToken
		state.NextPageToken = ""
		return
	}
	if state.TargetHistoryID != "" {
		state.StartHistoryID = state.TargetHistoryID
	}
	state.PageToken = ""
	state.NextPageToken = ""
	state.TargetHistoryID = ""
}

func sha256Bytes(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}

func historySelectionSHA256(selection Selection) string {
	normalized, err := normalizeSelection(selection)
	if err != nil {
		return ""
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return ""
	}
	return sha256Bytes(encoded)
}
