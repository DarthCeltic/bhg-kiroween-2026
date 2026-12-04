package ownerauth

import (
	"strings"
	"testing"
)

func TestOwnerIDIsOpaqueStableAndUnavailableAfterClose(t *testing.T) {
	var nilManager *Manager
	if _, err := nilManager.OwnerID(); err != ErrUnavailable {
		t.Fatalf("nil Manager.OwnerID() error = %v, want ErrUnavailable", err)
	}

	manager := openTestManager(t)
	first, err := manager.OwnerID()
	if err != nil {
		t.Fatalf("OwnerID() error = %v, want nil", err)
	}
	second, err := manager.OwnerID()
	if err != nil {
		t.Fatalf("second OwnerID() error = %v, want nil", err)
	}
	if first == "" || first != second || first != ownerIDForHandle(manager.userID) || !strings.HasPrefix(first, "bhg-owner:") {
		t.Fatalf("OwnerID() values = %q and %q, want stable opaque bhg-owner identity", first, second)
	}
	if strings.Contains(first, string(manager.userID)) {
		t.Fatal("OwnerID() exposed the raw service-owned user handle")
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("Manager.Close() error = %v", err)
	}
	if _, err := manager.OwnerID(); err != ErrUnavailable {
		t.Fatalf("OwnerID() after Close error = %v, want ErrUnavailable", err)
	}
}
