package outbox

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWatchChangeIdentityMatchesOutboxEnqueue(t *testing.T) {
	t.Parallel()
	fixture := newOutboxFixture(t)
	change := validWatchChange()
	grantID := testGrantID("watch-change-identity")
	fixture.grants.allow(grantID, change, fixture.now.Add(time.Hour))
	input := change
	input.WatchID = " " + input.WatchID + " "
	input.CurrentSHA256 = " " + input.CurrentSHA256 + " "

	eventID, digest, err := WatchChangeIdentity(input)
	if err != nil {
		t.Fatalf("WatchChangeIdentity() error = %v, want nil", err)
	}
	stored, duplicate, err := fixture.outbox.Enqueue(context.Background(), grantID, input)
	if err != nil || duplicate {
		t.Fatalf("Outbox.Enqueue(normalized Watch change) = (%+v, %t, %v), want new event", stored, duplicate, err)
	}
	if eventID != stored.EventID || digest != stored.ContentSHA256 {
		t.Errorf("WatchChangeIdentity() = (%q, %q), Enqueue() = (%q, %q); want matching canonical identity", eventID, digest, stored.EventID, stored.ContentSHA256)
	}
}

func TestWatchChangeIdentityUsesTheSameBindingForChangedContent(t *testing.T) {
	t.Parallel()
	change := validWatchChange()
	eventID, digest, err := WatchChangeIdentity(change)
	if err != nil {
		t.Fatalf("WatchChangeIdentity(original) error = %v, want nil", err)
	}
	changed := change
	changed.BaselineSHA256 = strings.Repeat("c", 64)
	changedEventID, changedDigest, err := WatchChangeIdentity(changed)
	if err != nil {
		t.Fatalf("WatchChangeIdentity(changed) error = %v, want nil", err)
	}
	if changedEventID != eventID || changedDigest == digest {
		t.Errorf("WatchChangeIdentity(changed) = (%q, %q), want same event ID %q and a changed content digest", changedEventID, changedDigest, eventID)
	}
}

func TestWatchChangeIdentityRejectsMalformedChanges(t *testing.T) {
	t.Parallel()
	change := validWatchChange()
	change.CurrentSHA256 = strings.Repeat("z", 64)
	if eventID, digest, err := WatchChangeIdentity(change); !errors.Is(err, ErrInvalidEvent) || eventID != "" || digest != "" {
		t.Errorf("WatchChangeIdentity(malformed change) = (%q, %q, %v), want empty identity and ErrInvalidEvent", eventID, digest, err)
	}
}
