//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
	"golang.org/x/sys/windows"
)

func TestExecutionLedgerKeyEnvelopeHasSeparatePurposeMagic(t *testing.T) {
	directory := t.TempDir()
	personalPath := filepath.Join(directory, keyFileName)
	executionPath := filepath.Join(directory, executionLedgerKeyName)
	blob := []byte("SYNTHETIC-DPAPI-KEY-ENVELOPE")
	if err := writeKeyEnvelope(personalPath, blob); err != nil {
		t.Fatalf("writeKeyEnvelope(personal key) error = %v, want nil", err)
	}
	if err := writeKeyEnvelopeWithMagic(executionPath, executionLedgerEnvelopeMagic, blob); err != nil {
		t.Fatalf("writeKeyEnvelopeWithMagic(execution key) error = %v, want nil", err)
	}
	got, err := readKeyEnvelopeWithMagic(executionPath, executionLedgerEnvelopeMagic)
	if err != nil || !bytes.Equal(got, blob) {
		t.Fatalf("readKeyEnvelopeWithMagic(execution key) = %q, %v; want exact synthetic blob", got, err)
	}
	wipe(got)
	if _, err := readKeyEnvelopeWithMagic(executionPath, keyEnvelopeMagic); err == nil {
		t.Fatal("readKeyEnvelopeWithMagic(execution file as personal key) succeeded; want purpose-magic rejection")
	}
	if _, err := readKeyEnvelopeWithMagic(personalPath, executionLedgerEnvelopeMagic); err == nil {
		t.Fatal("readKeyEnvelopeWithMagic(personal file as execution key) succeeded; want purpose-magic rejection")
	}
}

func TestExecutionLedgerSQLCipherCloseReopenAndWrongKeyRefusal(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	ledgerDirectory := filepath.Join(root, executionLedgerDirectoryName)
	markerRoot := filepath.Join(root, "markers")
	if err := os.Mkdir(ledgerDirectory, 0o700); err != nil {
		t.Fatalf("create synthetic execution ledger directory: %v", err)
	}
	if err := os.Mkdir(markerRoot, 0o700); err != nil {
		t.Fatalf("create synthetic marker root: %v", err)
	}
	databasePath := filepath.Join(ledgerDirectory, executionLedgerDatabaseName)
	if err := writeKeyEnvelopeWithMagic(
		filepath.Join(ledgerDirectory, executionLedgerKeyName),
		executionLedgerEnvelopeMagic,
		[]byte("synthetic DPAPI envelope"),
	); err != nil {
		t.Fatalf("write synthetic execution key envelope: %v", err)
	}
	key := bytes.Repeat([]byte{0x3d}, sqlcipher.RequiredKeyBytes)
	ledger, err := openExecutionLedgerWithKey(ctx, databasePath, markerRoot, key, true)
	if err != nil {
		t.Fatalf("openExecutionLedgerWithKey(create synthetic ledger) error = %v, want nil", err)
	}
	if quarantined, err := ledger.RestoreQuarantined(ctx); err != nil || quarantined {
		t.Fatalf("RestoreQuarantined(first synthetic ledger) = %t, %v; want false, nil", quarantined, err)
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close first synthetic SQLCipher ledger: %v", err)
	}
	if err := validateExecutionLedgerDirectoryContents(ledgerDirectory); err != nil {
		t.Fatalf("validateExecutionLedgerDirectoryContents(after first close) error = %v, want nil", err)
	}

	wrongKey := bytes.Repeat([]byte{0x7a}, sqlcipher.RequiredKeyBytes)
	if _, err := openExecutionLedgerWithKey(ctx, databasePath, markerRoot, wrongKey, false); err == nil {
		t.Fatal("openExecutionLedgerWithKey(wrong key) succeeded; want refusal")
	}
	reopened, err := openExecutionLedgerWithKey(ctx, databasePath, markerRoot, key, false)
	if err != nil {
		t.Fatalf("openExecutionLedgerWithKey(reopen synthetic ledger) error = %v, want nil", err)
	}
	if quarantined, err := reopened.RestoreQuarantined(ctx); err != nil || quarantined {
		t.Fatalf("RestoreQuarantined(reopened synthetic ledger) = %t, %v; want false, nil", quarantined, err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("close reopened synthetic SQLCipher ledger: %v", err)
	}
	if err := validateExecutionLedgerDirectoryContents(ledgerDirectory); err != nil {
		t.Fatalf("validateExecutionLedgerDirectoryContents(after reopen) error = %v, want nil", err)
	}
}

func TestLegacyExecutionLedgerIsPreservedAndRejected(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, executionLedgerDatabaseName)
	contents := []byte("synthetic legacy database marker")
	if err := os.WriteFile(legacy, contents, 0o600); err != nil {
		t.Fatalf("write synthetic legacy marker: %v", err)
	}
	if err := rejectLegacyExecutionLedger(root); !errors.Is(err, ErrLegacyExecutionLedger) {
		t.Fatalf("rejectLegacyExecutionLedger(synthetic legacy state) = %v, want ErrLegacyExecutionLedger", err)
	}
	got, err := os.ReadFile(legacy)
	if err != nil || !bytes.Equal(got, contents) {
		t.Fatalf("legacy execution file after rejection = %q, %v; want unchanged synthetic bytes", got, err)
	}
}

func TestExecutionLedgerOpenerRejectsOrdinaryIdentityBeforeCreatingState(t *testing.T) {
	currentUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("read execution-ledger test identity: %v", err)
	}
	if currentUser.User.Sid.String() == "S-1-5-19" {
		t.Skip("ordinary-identity rejection requires a non-LocalService test process")
	}
	root := filepath.Join(t.TempDir(), "service-data-must-not-be-created")
	markerRoot := filepath.Join(t.TempDir(), "service-marker-must-not-be-created")
	_, err = OpenExecutionLedger(context.Background(), ExecutionLedgerConfig{
		OwnerSID: "S-1-5-21-111111111-222222222-333333333-1001",
		DataRoot: root, MarkerRoot: markerRoot,
	})
	if !errors.Is(err, ErrWrongIdentity) {
		t.Fatalf("OpenExecutionLedger(ordinary process) error = %v, want ErrWrongIdentity", err)
	}
	if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("execution ledger data root after identity denial = %v, want no directory", err)
	}
	if _, err := os.Lstat(markerRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("execution ledger marker root after identity denial = %v, want no directory", err)
	}
}
