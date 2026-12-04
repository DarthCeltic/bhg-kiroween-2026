package sqlcipher

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
)

func TestSyntheticQuarantineConsumerReturnsImmutableNonActivatableReceipt(t *testing.T) {
	root, backupPath, quarantinePath, key, wantStoreID, wantRevision := makeQuarantineFixture(t)
	consumer := NewSyntheticQuarantineConsumer()

	receipt, err := consumer.Consume(root, backupPath, quarantinePath, key)
	if err != nil {
		t.Fatalf("Consume(valid synthetic SQLCipher snapshot) error = %v, want nil", err)
	}
	view := receipt.View()
	if view.State != "verified-quarantined" || view.SourceSnapshotSHA256 == "" ||
		view.SourceSnapshotSHA256 != view.QuarantineSHA256 || !view.KeyCheckPassed ||
		!view.CipherIntegrityPassed || !view.ReadOnly || view.SchemaVersion != 1 ||
		view.StoreID != wantStoreID || view.Revision != int64(wantRevision) ||
		view.GmailSourceCount != 1 || view.ContinuityItemCount != 1 ||
		view.DeletionCheckpointState != "unavailable" || view.RecoveryComplete || view.ActivationAllowed {
		t.Fatalf("receipt.View() = %+v; want digest-bound SQLCipher key/integrity result and permanently non-activatable quarantine metadata", view)
	}

	mutatedView := view
	mutatedView.State = "activated"
	mutatedView.SourceSnapshotSHA256 = "caller-mutated"
	mutatedView.KeyCheckPassed = false
	mutatedView.ActivationAllowed = true
	if unchanged := receipt.View(); unchanged != view {
		t.Fatalf("receipt metadata changed through returned view: before %+v, after %+v", view, unchanged)
	}
}

func TestSyntheticQuarantineConsumerRejectsWrongKeyTamperDuplicateAndOutOfRoot(t *testing.T) {
	t.Run("wrong key", func(t *testing.T) {
		root, backupPath, _, key, _, _ := makeQuarantineFixture(t)
		wrongKey := append([]byte(nil), key...)
		wrongKey[0] ^= 0xff
		defer wipe(wrongKey)
		consumer := NewSyntheticQuarantineConsumer()
		candidate := filepath.Join(root, "quarantine", "wrong-key.db")

		receipt, err := consumer.Consume(root, backupPath, candidate, wrongKey)
		if err == nil || receipt.View().State != "" {
			t.Fatalf("Consume(wrong key) = receipt %+v, error %v; want refusal without a receipt", receipt.View(), err)
		}
	})

	t.Run("tampered snapshot", func(t *testing.T) {
		root, backupPath, _, key, _, _ := makeQuarantineFixture(t)
		tamperedSource := filepath.Join(root, "tampered-source.db")
		if err := copyCandidateFileForTest(backupPath, tamperedSource); err != nil {
			t.Fatalf("copy snapshot for tamper fixture: %v", err)
		}
		file, err := os.OpenFile(tamperedSource, os.O_RDWR, 0)
		if err != nil {
			t.Fatalf("open tamper fixture: %v", err)
		}
		var changed [1]byte
		if _, err := file.ReadAt(changed[:], 100); err != nil {
			_ = file.Close()
			t.Fatalf("read ciphertext tamper byte: %v", err)
		}
		changed[0] ^= 0x01
		if _, err := file.WriteAt(changed[:], 100); err != nil {
			_ = file.Close()
			t.Fatalf("write ciphertext tamper byte: %v", err)
		}
		if err := file.Close(); err != nil {
			t.Fatalf("close tampered snapshot: %v", err)
		}

		consumer := NewSyntheticQuarantineConsumer()
		receipt, err := consumer.Consume(root, tamperedSource, filepath.Join(root, "quarantine", "tampered.db"), key)
		if err == nil || receipt.View().State != "" {
			t.Fatalf("Consume(tampered snapshot) = receipt %+v, error %v; want refusal without a receipt", receipt.View(), err)
		}
	})

	t.Run("duplicate content digest", func(t *testing.T) {
		root, backupPath, quarantinePath, key, _, _ := makeQuarantineFixture(t)
		consumer := NewSyntheticQuarantineConsumer()
		first, err := consumer.Consume(root, backupPath, quarantinePath, key)
		if err != nil {
			t.Fatalf("Consume(first candidate) error = %v, want nil", err)
		}
		duplicateSource := filepath.Join(root, "duplicate-source.db")
		if err := copyCandidateFileForTest(backupPath, duplicateSource); err != nil {
			t.Fatalf("copy candidate with duplicate contents: %v", err)
		}
		duplicatePath := filepath.Join(root, "quarantine", "duplicate.db")
		duplicate, err := consumer.Consume(root, duplicateSource, duplicatePath, key)
		if !errors.Is(err, ErrDuplicateQuarantineSnapshot) || duplicate.View().State != "" {
			t.Fatalf("Consume(duplicate candidate) = receipt %+v, error %v; want duplicate rejection without a second receipt", duplicate.View(), err)
		}
		if unchanged := first.View(); unchanged.State != "verified-quarantined" || unchanged.ActivationAllowed {
			t.Fatalf("original receipt after duplicate attempt = %+v; want unchanged non-activatable receipt", unchanged)
		}
	})

	t.Run("source and destination outside root", func(t *testing.T) {
		root, backupPath, _, key, _, _ := makeQuarantineFixture(t)
		outsideRoot := t.TempDir()
		outsideSource := filepath.Join(outsideRoot, "outside-source.db")
		if err := copyCandidateFileForTest(backupPath, outsideSource); err != nil {
			t.Fatalf("copy snapshot outside quarantine root: %v", err)
		}
		consumer := NewSyntheticQuarantineConsumer()
		insideDestination := filepath.Join(root, "quarantine", "outside-source.db")
		if receipt, err := consumer.Consume(root, outsideSource, insideDestination, key); err == nil || receipt.View().State != "" {
			t.Fatalf("Consume(out-of-root source) = receipt %+v, error %v; want rejection without a receipt", receipt.View(), err)
		}
		if _, err := os.Lstat(insideDestination); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("destination after out-of-root source rejection = %v; want no candidate file", err)
		}

		outsideDestination := filepath.Join(outsideRoot, "outside-destination.db")
		if receipt, err := consumer.Consume(root, backupPath, outsideDestination, key); err == nil || receipt.View().State != "" {
			t.Fatalf("Consume(out-of-root destination) = receipt %+v, error %v; want rejection without a receipt", receipt.View(), err)
		}
		if _, err := os.Lstat(outsideDestination); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("out-of-root destination after rejection = %v; want no candidate file", err)
		}
	})
}

func TestSyntheticQuarantineConsumerSerializesConcurrentDuplicateCandidates(t *testing.T) {
	root, backupPath, _, key, _, _ := makeQuarantineFixture(t)
	consumer := NewSyntheticQuarantineConsumer()
	const attempts = 4
	type result struct {
		receipt QuarantineReceipt
		err     error
	}
	results := make(chan result, attempts)
	var workers sync.WaitGroup
	for index := 0; index < attempts; index++ {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			path := filepath.Join(root, "quarantine", "concurrent-"+strconv.Itoa(index)+".db")
			receipt, err := consumer.Consume(root, backupPath, path, key)
			results <- result{receipt: receipt, err: err}
		}(index)
	}
	workers.Wait()
	close(results)

	accepted := 0
	duplicates := 0
	for result := range results {
		if result.err == nil {
			view := result.receipt.View()
			if view.State != "verified-quarantined" || view.ActivationAllowed {
				t.Errorf("concurrent accepted receipt = %+v; want verified but non-activatable", view)
			}
			accepted++
			continue
		}
		if errors.Is(result.err, ErrDuplicateQuarantineSnapshot) && result.receipt.View().State == "" {
			duplicates++
			continue
		}
		t.Errorf("concurrent Consume() error = %v with receipt %+v; want one acceptance and duplicate denials", result.err, result.receipt.View())
	}
	if accepted != 1 || duplicates != attempts-1 {
		t.Fatalf("concurrent accepted candidates = %d, duplicate refusals = %d; want 1 and %d", accepted, duplicates, attempts-1)
	}
}
