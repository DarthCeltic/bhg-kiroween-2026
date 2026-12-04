package gmail

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"html"
	"mime"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	labelIDPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,225}$`)
	stripHTMLTag    = regexp.MustCompile(`<[^>]*>`)
	stripActiveTags = []*regexp.Regexp{
		regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script\s*>`),
		regexp.MustCompile(`(?is)<style\b[^>]*>.*?</style\s*>`),
		regexp.MustCompile(`(?is)<iframe\b[^>]*>.*?</iframe\s*>`),
		regexp.MustCompile(`(?is)<object\b[^>]*>.*?</object\s*>`),
		regexp.MustCompile(`(?is)<embed\b[^>]*>.*?</embed\s*>`),
	}
	blockHTMLTag = regexp.MustCompile(`(?i)</(p|div|br|li|tr|h[1-6])\s*>`)
)

type threadListResponse struct {
	Threads       []threadListItem `json:"threads"`
	NextPageToken string           `json:"nextPageToken"`
}

type threadListItem struct {
	ID string `json:"id"`
}

type gmailThread struct {
	ID        string         `json:"id"`
	HistoryID string         `json:"historyId"`
	Snippet   string         `json:"snippet"`
	Messages  []gmailMessage `json:"messages"`
}

type gmailMessage struct {
	ID           string    `json:"id"`
	ThreadID     string    `json:"threadId"`
	LabelIDs     []string  `json:"labelIds"`
	InternalDate string    `json:"internalDate"`
	HistoryID    string    `json:"historyId"`
	Payload      gmailPart `json:"payload"`
}

type gmailPart struct {
	PartID   string        `json:"partId"`
	MimeType string        `json:"mimeType"`
	Filename string        `json:"filename"`
	Headers  []gmailHeader `json:"headers"`
	Body     gmailPartBody `json:"body"`
	Parts    []gmailPart   `json:"parts"`
}

type gmailPartBody struct {
	AttachmentID string `json:"attachmentId"`
	Size         int64  `json:"size"`
	Data         string `json:"data"`
}

type gmailHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type historyResponse struct {
	History       []historyRecord `json:"history"`
	NextPageToken string          `json:"nextPageToken"`
	HistoryID     string          `json:"historyId"`
}

type historyRecord struct {
	MessagesAdded []historyMessage `json:"messagesAdded"`
	LabelsAdded   []historyLabel   `json:"labelsAdded"`
	LabelsRemoved []historyLabel   `json:"labelsRemoved"`
}

type historyMessage struct {
	Message historyIDPair `json:"message"`
}

type historyLabel struct {
	Message historyIDPair `json:"message"`
}

type historyIDPair struct {
	ID       string `json:"id"`
	ThreadID string `json:"threadId"`
}

// ListThreads begins a bounded owner-reviewed Gmail selection. Provider page
// tokens and provider thread IDs are stored only in the protected mailbox
// store; the returned page contains opaque handles instead.
func (c *Client) ListThreads(ctx context.Context, owner OwnerSession, selection Selection) (ThreadPage, error) {
	selection, err := normalizeSelection(selection)
	if err != nil {
		return ThreadPage{}, err
	}
	account, bundle, opCtx, release, err := c.ensureConnected(ctx, owner)
	if err != nil {
		return ThreadPage{}, err
	}
	defer release()
	defer bundle.wipe()
	if _, err := c.getProfile(opCtx, owner.OwnerID, account, &bundle); err != nil {
		return ThreadPage{}, err
	}
	return c.fetchThreadPage(opCtx, owner, account, &bundle, selection, "", 0)
}

// NextThreadPage retrieves a page using an opaque handle. Google's page token
// never leaves the protected store.
func (c *Client) NextThreadPage(ctx context.Context, owner OwnerSession, pageHandle string) (ThreadPage, error) {
	account, bundle, opCtx, release, err := c.ensureConnected(ctx, owner)
	if err != nil {
		return ThreadPage{}, err
	}
	defer release()
	defer bundle.wipe()
	if strings.TrimSpace(pageHandle) == "" || len(pageHandle) > 128 {
		return ThreadPage{}, ErrSelectionHandleInvalid
	}
	cursor, err := c.mailbox.LoadPageCursor(opCtx, owner.OwnerID, owner.SessionID, account.Fingerprint, pageHandle)
	if err != nil {
		return ThreadPage{}, ErrSelectionHandleInvalid
	}
	if cursor.Handle != pageHandle || cursor.OwnerSessionID != owner.SessionID || cursor.AccountFingerprint != account.Fingerprint || !cursor.ExpiresAt.After(c.nowUTC()) || cursor.ProviderPageToken == "" {
		return ThreadPage{}, ErrSelectionHandleInvalid
	}
	if _, err := c.getProfile(opCtx, owner.OwnerID, account, &bundle); err != nil {
		return ThreadPage{}, err
	}
	if !cursor.ExpiresAt.After(c.nowUTC()) {
		return ThreadPage{}, ErrSelectionHandleInvalid
	}
	return c.fetchThreadPage(opCtx, owner, account, &bundle, cursor.Selection, cursor.ProviderPageToken, cursor.ListedTotal)
}

func (c *Client) fetchThreadPage(ctx context.Context, owner OwnerSession, account StoredAccount, bundle *tokenBundle, selection Selection, providerPageToken string, listedTotal int) (ThreadPage, error) {
	remaining := selection.MaxThreads - listedTotal
	if remaining <= 0 {
		return ThreadPage{}, ErrSelectionInvalid
	}
	pageSize := remaining
	if pageSize > MaxPageSize {
		pageSize = MaxPageSize
	}
	query, err := selectionQuery(selection)
	if err != nil {
		return ThreadPage{}, err
	}
	values := url.Values{}
	values.Set("maxResults", strconv.Itoa(pageSize))
	values.Set("q", query)
	values.Set("includeSpamTrash", "false")
	for _, labelID := range selection.LabelIDs {
		values.Add("labelIds", labelID)
	}
	if providerPageToken != "" {
		values.Set("pageToken", providerPageToken)
	}
	response, err := c.gmailGET(ctx, owner.OwnerID, account, bundle, gmailAPIBaseURL+"/threads", values)
	if err != nil {
		return ThreadPage{}, err
	}
	defer wipe(response)
	var listed threadListResponse
	if err := json.Unmarshal(response, &listed); err != nil || len(listed.Threads) > pageSize || len(listed.NextPageToken) > 4096 {
		return ThreadPage{}, ErrProviderResponseInvalid
	}
	options := make([]ThreadOption, 0, len(listed.Threads))
	for _, item := range listed.Threads {
		if !validProviderID(item.ID) {
			return ThreadPage{}, ErrProviderResponseInvalid
		}
		metadata, err := c.getThread(ctx, owner.OwnerID, account, bundle, item.ID, "metadata")
		if err != nil {
			return ThreadPage{}, err
		}
		option, candidate, err := summarizeThread(metadata)
		if err != nil || candidate.ProviderThreadID != item.ID || !threadMatchesSelection(metadata, selection) {
			return ThreadPage{}, ErrProviderResponseInvalid
		}
		handle, err := randomHandle()
		if err != nil {
			return ThreadPage{}, ErrUnavailable
		}
		option.Handle = handle
		selected := SelectedThread{OwnerSessionID: owner.SessionID, AccountFingerprint: account.Fingerprint, ProviderThreadID: item.ID, Selection: cloneSelection(selection), ExpiresAt: c.nowUTC().Add(pageHandleTTL)}
		if err := c.mailbox.SaveThreadSelection(ctx, owner.OwnerID, owner.SessionID, account.Fingerprint, handle, selected); err != nil {
			return ThreadPage{}, ErrProtectedMailboxUnavailable
		}
		options = append(options, option)
	}
	total := listedTotal + len(options)
	page := ThreadPage{Threads: options, Selection: cloneSelection(selection), ListedTotal: total, SelectionLimit: selection.MaxThreads, AttachmentPolicy: "excluded"}
	if listed.NextPageToken != "" && total < selection.MaxThreads {
		pageHandle, err := randomHandle()
		if err != nil {
			return ThreadPage{}, ErrUnavailable
		}
		cursor := PageCursor{Handle: pageHandle, OwnerSessionID: owner.SessionID, AccountFingerprint: account.Fingerprint, Selection: cloneSelection(selection), ProviderPageToken: listed.NextPageToken, ListedTotal: total, ExpiresAt: c.nowUTC().Add(pageHandleTTL)}
		if err := c.mailbox.SavePageCursor(ctx, owner.OwnerID, cursor); err != nil {
			return ThreadPage{}, ErrProtectedMailboxUnavailable
		}
		page.NextPageHandle = pageHandle
	}
	return page, nil
}

// CaptureThread fetches one exact selected thread, stores the exact Gmail API
// response and provenance in the protected source store, and returns only a
// safe display projection. It never fetches Gmail attachment resources.
func (c *Client) CaptureThread(ctx context.Context, owner OwnerSession, threadHandle string) (CapturedThread, error) {
	lease, ok := c.ownerSessions.(OwnerSessionCommitLease)
	if !ok {
		return CapturedThread{}, ErrUnavailable
	}
	account, bundle, opCtx, release, err := c.ensureConnected(ctx, owner)
	if err != nil {
		return CapturedThread{}, err
	}
	defer release()
	defer bundle.wipe()
	checkOwner := func() error {
		if opCtx.Err() != nil {
			return ErrUnavailable
		}
		if err := c.validateOwner(opCtx, owner); err != nil {
			return err
		}
		if opCtx.Err() != nil {
			return ErrUnavailable
		}
		return nil
	}
	if strings.TrimSpace(threadHandle) == "" || len(threadHandle) > 128 {
		return CapturedThread{}, ErrSelectionHandleInvalid
	}
	selected, err := c.mailbox.LoadThreadSelection(opCtx, owner.OwnerID, owner.SessionID, account.Fingerprint, threadHandle)
	if err != nil || selected.OwnerSessionID != owner.SessionID || selected.AccountFingerprint != account.Fingerprint || !selected.ExpiresAt.After(c.nowUTC()) || !validProviderID(selected.ProviderThreadID) {
		return CapturedThread{}, ErrSelectionHandleInvalid
	}
	if _, err := c.getProfile(opCtx, owner.OwnerID, account, &bundle); err != nil {
		return CapturedThread{}, err
	}
	if err := checkOwner(); err != nil {
		return CapturedThread{}, err
	}
	if !selected.ExpiresAt.After(c.nowUTC()) {
		return CapturedThread{}, ErrSelectionHandleInvalid
	}
	metadata, err := c.getThread(opCtx, owner.OwnerID, account, &bundle, selected.ProviderThreadID, "metadata")
	if err != nil {
		return CapturedThread{}, err
	}
	if err := checkOwner(); err != nil {
		return CapturedThread{}, err
	}
	if !threadMatchesSelection(metadata, selected.Selection) {
		return CapturedThread{}, ErrSelectionHandleInvalid
	}
	response, err := c.getThreadBytes(opCtx, owner.OwnerID, account, &bundle, selected.ProviderThreadID, "full")
	if err != nil {
		return CapturedThread{}, err
	}
	defer wipe(response)
	thread, err := parseThread(response)
	if err != nil || thread.ID != selected.ProviderThreadID || len(thread.Messages) == 0 || len(thread.Messages) > MaxThreadMessages || !threadMatchesSelection(thread, selected.Selection) {
		return CapturedThread{}, ErrProviderResponseInvalid
	}
	if threadHasAttachments(thread) {
		return CapturedThread{}, ErrAttachmentsUnsupported
	}
	if int64(len(response)) > MaxThreadBytes {
		return CapturedThread{}, ErrSourceTooLarge
	}
	views, messageIDs, err := displayMessages(thread)
	if err != nil {
		return CapturedThread{}, err
	}
	digest := sha256.Sum256(response)
	retrieved := c.nowUTC()
	source := SourceRecord{
		ProviderID:         ProviderID,
		AccountFingerprint: account.Fingerprint,
		ProviderThreadID:   thread.ID,
		ProviderMessageIDs: messageIDs,
		RetrievedAt:        retrieved,
		SHA256:             hex.EncodeToString(digest[:]),
		RawResponse:        append([]byte(nil), response...),
		DisplayMessages:    cloneMessageViews(views),
	}
	if err := BindMessageRefs(&source); err != nil {
		wipe(source.RawResponse)
		return CapturedThread{}, err
	}
	views = source.DisplayMessages
	if err := checkOwner(); err != nil {
		wipe(source.RawResponse)
		return CapturedThread{}, err
	}
	var ref string
	var duplicate bool
	// The provider read is complete. Serialize only the final protected-store
	// commit with owner-session revocation, as the OAuth token commit does.
	err = lease.WithValidOwnerSession(opCtx, owner, func() error {
		if opCtx.Err() != nil {
			return ErrUnavailable
		}
		var saveErr error
		ref, duplicate, saveErr = c.mailbox.SaveCapturedSource(opCtx, owner.OwnerID, source)
		if saveErr != nil {
			return ErrProtectedMailboxUnavailable
		}
		return nil
	})
	wipe(source.RawResponse)
	if err != nil {
		return CapturedThread{}, err
	}
	return CapturedThread{SourceRef: ref, SHA256: source.SHA256, RetrievedAt: retrieved, Messages: views, Duplicate: duplicate}, nil
}

func normalizeSelection(selection Selection) (Selection, error) {
	selection.Query = strings.TrimSpace(selection.Query)
	if len(selection.Query) > MaxQueryBytes || selection.After.IsZero() || selection.Before.IsZero() || !selection.Before.After(selection.After) || selection.Before.Sub(selection.After) > time.Duration(MaxSelectionDays)*24*time.Hour {
		return Selection{}, ErrSelectionInvalid
	}
	for _, value := range selection.Query {
		if unicode.IsControl(value) {
			return Selection{}, ErrSelectionInvalid
		}
	}
	if selection.MaxThreads < 1 || selection.MaxThreads > MaxSelection || len(selection.LabelIDs) > MaxLabelIDs {
		return Selection{}, ErrSelectionInvalid
	}
	labels := cloneLabels(selection.LabelIDs)
	sort.Strings(labels)
	for index, label := range labels {
		if !labelIDPattern.MatchString(label) || (index > 0 && labels[index-1] == label) {
			return Selection{}, ErrSelectionInvalid
		}
	}
	selection.LabelIDs = labels
	selection.After = selection.After.UTC()
	selection.Before = selection.Before.UTC()
	selection.AttachmentPolicy = "excluded"
	return selection, nil
}

func cloneSelection(selection Selection) Selection {
	selection.LabelIDs = cloneLabels(selection.LabelIDs)
	return selection
}

func selectionQuery(selection Selection) (string, error) {
	validated, err := normalizeSelection(selection)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, 3)
	if validated.Query != "" {
		parts = append(parts, validated.Query)
	}
	parts = append(parts, "after:"+strconv.FormatInt(validated.After.Unix(), 10), "before:"+strconv.FormatInt(validated.Before.Unix(), 10))
	return strings.Join(parts, " "), nil
}

func (c *Client) getThread(ctx context.Context, ownerID string, account StoredAccount, bundle *tokenBundle, threadID, format string) (gmailThread, error) {
	bytes, err := c.getThreadBytes(ctx, ownerID, account, bundle, threadID, format)
	if err != nil {
		return gmailThread{}, err
	}
	defer wipe(bytes)
	var thread gmailThread
	if err := json.Unmarshal(bytes, &thread); err != nil || thread.ID != threadID || len(thread.Messages) > MaxThreadMessages {
		return gmailThread{}, ErrProviderResponseInvalid
	}
	return thread, nil
}

func (c *Client) getThreadBytes(ctx context.Context, ownerID string, account StoredAccount, bundle *tokenBundle, threadID, format string) ([]byte, error) {
	if !validProviderID(threadID) || (format != "metadata" && format != "full") {
		return nil, ErrProviderResponseInvalid
	}
	values := url.Values{}
	values.Set("format", format)
	if format == "metadata" {
		values.Add("metadataHeaders", "From")
		values.Add("metadataHeaders", "Subject")
		values.Add("metadataHeaders", "Date")
	}
	path := gmailAPIBaseURL + "/threads/" + url.PathEscape(threadID)
	return c.gmailGET(ctx, ownerID, account, bundle, path, values)
}

func summarizeThread(thread gmailThread) (ThreadOption, ThreadCandidate, error) {
	if thread.ID == "" || len(thread.Messages) == 0 {
		return ThreadOption{}, ThreadCandidate{}, ErrProviderResponseInvalid
	}
	latest := thread.Messages[len(thread.Messages)-1]
	headers := headerMap(latest.Payload.Headers)
	subject := safeHeader(headers["subject"])
	from := safeHeader(headers["from"])
	date := parseMessageDate(latest.InternalDate, headers["date"])
	if subject == "" || from == "" || date.IsZero() {
		return ThreadOption{}, ThreadCandidate{}, ErrProviderResponseInvalid
	}
	option := ThreadOption{Subject: subject, From: from, Date: date, Snippet: inertSnippet(thread.Snippet)}
	return option, ThreadCandidate{ProviderThreadID: thread.ID, Option: option}, nil
}

func threadMatchesSelection(thread gmailThread, selection Selection) bool {
	validated, err := normalizeSelection(selection)
	if err != nil || len(thread.Messages) == 0 {
		return false
	}
	for _, message := range thread.Messages {
		headers := headerMap(message.Payload.Headers)
		date := parseMessageDate(message.InternalDate, headers["date"])
		if date.Before(validated.After) || !date.Before(validated.Before) {
			continue
		}
		if len(validated.LabelIDs) == 0 || containsAll(message.LabelIDs, validated.LabelIDs) {
			return true
		}
	}
	return false
}

func containsAll(actual, expected []string) bool {
	set := make(map[string]struct{}, len(actual))
	for _, value := range actual {
		set[value] = struct{}{}
	}
	for _, value := range expected {
		if _, ok := set[value]; !ok {
			return false
		}
	}
	return true
}

func parseThread(response []byte) (gmailThread, error) {
	if len(response) == 0 || int64(len(response)) > MaxThreadBytes || !utf8.Valid(response) {
		return gmailThread{}, ErrSourceTooLarge
	}
	var thread gmailThread
	if err := json.Unmarshal(response, &thread); err != nil {
		return gmailThread{}, ErrProviderResponseInvalid
	}
	return thread, nil
}

func displayMessages(thread gmailThread) ([]MessageView, []string, error) {
	views := make([]MessageView, 0, len(thread.Messages))
	messageIDs := make([]string, 0, len(thread.Messages))
	var combinedBytes int
	for _, message := range thread.Messages {
		if !validProviderID(message.ID) || message.ThreadID != thread.ID {
			return nil, nil, ErrProviderResponseInvalid
		}
		headers := headerMap(message.Payload.Headers)
		body, err := textFromPart(message.Payload)
		if err != nil {
			return nil, nil, err
		}
		combinedBytes += len(body)
		if combinedBytes > MaxThreadBytes {
			return nil, nil, ErrSourceTooLarge
		}
		views = append(views, MessageView{From: safeHeader(headers["from"]), Subject: safeHeader(headers["subject"]), Date: parseMessageDate(message.InternalDate, headers["date"]), BodyText: body})
		messageIDs = append(messageIDs, message.ID)
	}
	return views, messageIDs, nil
}

func threadHasAttachments(thread gmailThread) bool {
	for _, message := range thread.Messages {
		if partHasAttachment(message.Payload) {
			return true
		}
	}
	return false
}

func partHasAttachment(part gmailPart) bool {
	if part.Filename != "" || part.Body.AttachmentID != "" {
		return true
	}
	if len(part.Parts) > 0 {
		for _, child := range part.Parts {
			if partHasAttachment(child) {
				return true
			}
		}
		return false
	}
	switch strings.ToLower(part.MimeType) {
	case "", "text/plain", "text/html":
		return false
	default:
		return part.Body.Size > 0 || part.Body.Data != ""
	}
}

func textFromPart(part gmailPart) (string, error) {
	if part.Filename != "" || part.Body.AttachmentID != "" {
		return "", nil
	}
	if len(part.Parts) > 0 {
		var plain, rich string
		for _, child := range part.Parts {
			value, err := textFromPart(child)
			if err != nil {
				return "", err
			}
			switch strings.ToLower(child.MimeType) {
			case "text/plain":
				if plain == "" {
					plain = value
				}
			case "text/html":
				if rich == "" {
					rich = sanitizeHTML(value)
				}
			}
		}
		if plain != "" {
			return plain, nil
		}
		return rich, nil
	}
	if part.Body.Data == "" || (part.MimeType != "text/plain" && part.MimeType != "text/html") {
		return "", nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(part.Body.Data)
	if err != nil {
		decoded, err = base64.URLEncoding.DecodeString(part.Body.Data)
	}
	if err != nil {
		return "", ErrProviderResponseInvalid
	}
	defer wipe(decoded)
	text := strings.ToValidUTF8(string(decoded), "\uFFFD")
	if part.MimeType == "text/html" {
		text = sanitizeHTML(text)
	}
	return inertText(text), nil
}

func sanitizeHTML(value string) string {
	for _, pattern := range stripActiveTags {
		value = pattern.ReplaceAllString(value, " ")
	}
	value = blockHTMLTag.ReplaceAllString(value, "\n")
	value = stripHTMLTag.ReplaceAllString(value, " ")
	return html.UnescapeString(value)
}

func inertText(value string) string {
	value = strings.ReplaceAll(value, "\x00", "\uFFFD")
	return strings.TrimSpace(value)
}

func inertSnippet(value string) string {
	value = strings.ToValidUTF8(value, "\uFFFD")
	return inertText(value)
}

func headerMap(headers []gmailHeader) map[string]string {
	result := make(map[string]string, len(headers))
	decoder := new(mime.WordDecoder)
	for _, header := range headers {
		name := strings.ToLower(strings.TrimSpace(header.Name))
		if name == "" || len(header.Value) > 8192 || strings.ContainsAny(header.Value, "\r\n\x00") {
			continue
		}
		value := header.Value
		if decoded, err := decoder.DecodeHeader(value); err == nil {
			value = decoded
		}
		if _, exists := result[name]; !exists {
			result[name] = strings.ToValidUTF8(value, "\uFFFD")
		}
	}
	return result
}

func safeHeader(value string) string {
	value = strings.ToValidUTF8(value, "\uFFFD")
	var builder strings.Builder
	for _, char := range value {
		if char == '\t' || !unicode.IsControl(char) {
			builder.WriteRune(char)
		} else {
			builder.WriteRune('\uFFFD')
		}
	}
	return strings.TrimSpace(builder.String())
}

func parseMessageDate(internalMillis, headerDate string) time.Time {
	if internalMillis != "" && len(internalMillis) <= 20 {
		if millis, err := strconv.ParseInt(internalMillis, 10, 64); err == nil && millis > 0 {
			return time.UnixMilli(millis).UTC()
		}
	}
	if headerDate != "" {
		if parsed, err := time.Parse(time.RFC1123Z, headerDate); err == nil {
			return parsed.UTC()
		}
		if parsed, err := time.Parse(time.RFC822Z, headerDate); err == nil {
			return parsed.UTC()
		}
	}
	return time.Time{}
}

func validProviderID(value string) bool {
	if value == "" || len(value) > 256 {
		return false
	}
	for _, char := range value {
		if unicode.IsControl(char) || unicode.IsSpace(char) {
			return false
		}
	}
	return true
}

func randomHandle() (string, error) {
	value, err := randomBytes(24)
	if err != nil {
		return "", err
	}
	defer wipe(value)
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func cloneMessageViews(values []MessageView) []MessageView {
	result := make([]MessageView, len(values))
	copy(result, values)
	return result
}
