package windowscredentialstore

import (
	"context"
	"errors"
	"testing"
)

func TestProtectorRejectsInvalidKeyAndCancelledContext(t *testing.T) {
	protector := New()
	ownerSID := "S-1-5-21-111-222-333-1001"
	if _, err := protector.ProtectForOwner(context.Background(), ownerSID, []byte("short")); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("ProtectForOwner(short key) error = %v, want ErrInvalidKey", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := protector.ProtectForOwner(ctx, ownerSID, make([]byte, DatabaseKeyBytes)); !errors.Is(err, context.Canceled) {
		t.Fatalf("ProtectForOwner(cancelled context) error = %v, want context.Canceled", err)
	}
	if _, err := protector.UnprotectForOwner(context.Background(), ownerSID, nil); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("UnprotectForOwner(empty blob) error = %v, want ErrInvalidKey", err)
	}
}

func TestOwnerBoundEntropyIsCanonicalAndOwnerSpecific(t *testing.T) {
	first, err := ownerBoundEntropy("S-1-5-21-111-222-333-1001")
	if err != nil {
		t.Fatalf("ownerBoundEntropy(first owner) = %v, want deterministic owner binding", err)
	}
	again, err := ownerBoundEntropy("S-1-5-21-111-222-333-1001")
	if err != nil || string(first) != string(again) {
		t.Fatalf("ownerBoundEntropy(repeated owner) = %x, %v; want stable entropy %x", again, err, first)
	}
	other, err := ownerBoundEntropy("S-1-5-21-111-222-333-1002")
	if err != nil || string(first) == string(other) {
		t.Fatalf("ownerBoundEntropy(other owner) = %x, %v; want a distinct binding", other, err)
	}
	for _, invalid := range []string{"", " S-1-5-21-111-222-333-1001", "S-1-05-21-111-222-333-1001", "S-1-5-21-011-222-333-1001", "S-1-5-18", "S-1-5-19", "S-1-5-20", "S-1-5-21-not-a-number"} {
		if _, err := ownerBoundEntropy(invalid); !errors.Is(err, ErrInvalidOwnerSID) {
			t.Errorf("ownerBoundEntropy(%q) error = %v, want ErrInvalidOwnerSID", invalid, err)
		}
	}
}
