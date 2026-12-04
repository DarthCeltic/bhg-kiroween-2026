package outbox

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestWatchWakeGrantRedactsFieldsFromJSONAndFormatting(t *testing.T) {
	t.Parallel()
	grant := WatchWakeGrant{
		GrantID:       "grant_0123456789abcdef0123456789abcdef",
		OwnerID:       "bhg-owner:" + strings.Repeat("a", 64),
		EventID:       "watch-event:" + strings.Repeat("b", 64),
		ContentSHA256: strings.Repeat("c", 64),
		ExpiresAt:     time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC),
	}
	encoded, err := json.Marshal(grant)
	if err != nil {
		t.Fatalf("json.Marshal(grant) error = %v, want nil", err)
	}
	formatted := fmt.Sprintf("%+v %#v", grant, grant)
	for _, value := range []string{grant.GrantID, grant.OwnerID, grant.EventID, grant.ContentSHA256} {
		if strings.Contains(string(encoded), value) || strings.Contains(formatted, value) {
			t.Errorf("WatchWakeGrant serialization or formatting exposed bound grant data")
		}
	}
}
