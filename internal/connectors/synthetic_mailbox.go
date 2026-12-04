package connectors

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	ErrSyntheticCursor = errors.New("synthetic mailbox cursor is invalid")
	ErrSyntheticFetch  = errors.New("synthetic mailbox fetch failed")
)

// syntheticMailbox is a deterministic fixture provider. It never opens an
// account, reads credentials, or sends a request outside the process.
type syntheticMailbox struct {
	mu                  sync.Mutex
	connected           bool
	permission          PermissionState
	messages            []Message
	fetchCalls          int
	fetchErr            error
	nextCursor          *string
	replayNextFetchFlag bool
	revokeAfterFetch    bool
}

func newSyntheticMailbox() *syntheticMailbox {
	return newSyntheticMailboxWithMessages([]Message{{
		Kind:       SyntheticEventKind,
		ExternalID: "synthetic-mailbox-message-001",
		Cursor:     "synthetic-cursor-001",
		Subject:    "Synthetic agreement message",
		Body:       "[SYNTHETIC FIXTURE] BHG connector lifecycle sample. No personal data or live provider content.",
		OccurredAt: time.Date(2026, time.November, 3, 12, 0, 0, 0, time.UTC),
	}})
}

func newSyntheticMailboxWithMessages(messages []Message) *syntheticMailbox {
	return &syntheticMailbox{
		permission: PermissionNotConnected,
		messages:   cloneMessages(messages),
	}
}

func (p *syntheticMailbox) ID() string { return SyntheticMailboxID }

func (p *syntheticMailbox) DisplayName() string { return "Synthetic mailbox fixture" }

func (p *syntheticMailbox) EventSource() string { return SyntheticEventSource }

func (p *syntheticMailbox) Connect(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.connected = true
	p.permission = PermissionGranted
	return nil
}

func (p *syntheticMailbox) Disconnect(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.connected = false
	p.permission = PermissionNotConnected
	return nil
}

func (p *syntheticMailbox) CheckPermission(ctx context.Context) (PermissionState, error) {
	if err := ctx.Err(); err != nil {
		return PermissionUnknown, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.connected {
		return PermissionNotConnected, nil
	}
	return p.permission, nil
}

func (p *syntheticMailbox) Fetch(ctx context.Context, cursor string) (Page, error) {
	if err := ctx.Err(); err != nil {
		return Page{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fetchCalls++
	if !p.connected {
		return Page{}, ErrNotConnected
	}
	if p.permission != PermissionGranted {
		return Page{}, permissionError(p.permission)
	}
	if p.fetchErr != nil {
		return Page{}, fmt.Errorf("%w: %v", ErrSyntheticFetch, p.fetchErr)
	}
	start := 0
	if p.replayNextFetchFlag {
		p.replayNextFetchFlag = false
	} else if cursor != "" {
		found := false
		for index, message := range p.messages {
			if message.Cursor == cursor {
				start = index + 1
				found = true
				break
			}
		}
		if !found {
			return Page{}, ErrSyntheticCursor
		}
	}
	page := Page{Messages: cloneMessages(p.messages[start:])}
	if len(page.Messages) > 0 {
		page.NextCursor = page.Messages[len(page.Messages)-1].Cursor
	} else {
		page.NextCursor = cursor
	}
	if p.nextCursor != nil {
		page.NextCursor = *p.nextCursor
		p.nextCursor = nil
	}
	if p.revokeAfterFetch {
		p.permission = PermissionRevoked
		p.revokeAfterFetch = false
	}
	return page, nil
}

// setPermissionForTest simulates permission loss from the fake provider only.
func (p *syntheticMailbox) setPermissionForTest(state PermissionState) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.permission = state
}

// replayNextFetch makes exactly one synthetic page replay, regardless of the
// supplied cursor, as a provider may do after a reconnect or cursor race.
func (p *syntheticMailbox) replayNextFetch() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.replayNextFetchFlag = true
}

// revokeAfterNextFetch simulates permission revocation between page retrieval
// and per-message authorization checks.
func (p *syntheticMailbox) revokeAfterNextFetch() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.revokeAfterFetch = true
}

func (p *syntheticMailbox) setFetchErrorForTest(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fetchErr = err
}

func (p *syntheticMailbox) replaceMessagesForTest(messages []Message) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.messages = cloneMessages(messages)
}

func (p *syntheticMailbox) setNextCursorForTest(cursor string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.nextCursor = &cursor
}

func cloneMessages(messages []Message) []Message {
	result := make([]Message, len(messages))
	copy(result, messages)
	for index := range result {
		result[index].Kind = strings.TrimSpace(result[index].Kind)
		result[index].ExternalID = strings.TrimSpace(result[index].ExternalID)
		result[index].Cursor = strings.TrimSpace(result[index].Cursor)
		result[index].Subject = strings.TrimSpace(result[index].Subject)
		if !result[index].OccurredAt.IsZero() {
			result[index].OccurredAt = result[index].OccurredAt.UTC()
		}
	}
	return result
}
