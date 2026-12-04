//go:build windows && (!cgo || !bhg_sqlcipher)

package windowsprotectedstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFullForgetGuardFallbackBlocksUnverifiableJournal(t *testing.T) {
	root := t.TempDir()
	if err := requireNoPendingFullForget(context.Background(), root); err != nil {
		t.Fatalf("requireNoPendingFullForget(empty root) = %v, want nil", err)
	}

	record := filepath.Join(root, fullForgetRecordName)
	if err := os.WriteFile(record, []byte(`{"state":"complete"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := requireNoPendingFullForget(context.Background(), root); !errors.Is(err, ErrFullForgetPending) {
		t.Fatalf("requireNoPendingFullForget(unverified record) = %v, want ErrFullForgetPending", err)
	}
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}

	stage := filepath.Join(root, fullForgetStageName)
	if err := os.WriteFile(stage, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := requireNoPendingFullForget(context.Background(), root); !errors.Is(err, ErrFullForgetJournalInvalid) {
		t.Fatalf("requireNoPendingFullForget(stage) = %v, want ErrFullForgetJournalInvalid", err)
	}
}
