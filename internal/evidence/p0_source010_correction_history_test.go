package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"
)

func TestSyntheticSourceCorrectionRetainsExactEvidenceAndHistory(t *testing.T) {
	store := NewStore()
	originalBytes := []byte("Synthetic agreement version one: payment is due in 30 days.\n")
	original, err := store.ImportWithScope(originalBytes, "synthetic-agreement-v1.txt", "text/plain", "", "project-p0", "agreement-p0")
	if err != nil {
		t.Fatalf("ImportWithScope(original synthetic source): %v", err)
	}
	originalSpan, err := store.CreateSpan(original.ID, 0, len(originalBytes))
	if err != nil {
		t.Fatalf("CreateSpan(original synthetic source): %v", err)
	}
	previous, err := store.AcceptAssertion(AssertionInput{
		SpanID: originalSpan.ID, ProjectID: "project-p0", AgreementID: "agreement-p0",
		Predicate: "payment term", Value: "30 days", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if err != nil {
		t.Fatalf("AcceptAssertion(original synthetic claim): %v", err)
	}
	historyBeforeCorrection := store.Overview().History

	correctedBytes := []byte("Synthetic agreement amendment: payment is due in 15 days.\n")
	corrected, err := store.ImportWithScope(correctedBytes, "synthetic-agreement-v2.txt", "text/plain", "", "project-p0", "agreement-p0")
	if err != nil {
		t.Fatalf("ImportWithScope(corrected synthetic source): %v", err)
	}
	lineage, err := store.DeclareSourcePredecessor(corrected.ID, original.ID)
	if err != nil {
		t.Fatalf("DeclareSourcePredecessor(corrected, original): %v", err)
	}
	correctedSpan, err := store.CreateSpan(corrected.ID, 0, len(correctedBytes))
	if err != nil {
		t.Fatalf("CreateSpan(corrected synthetic source): %v", err)
	}
	successor, err := store.AcceptAssertion(AssertionInput{
		SpanID: correctedSpan.ID, ProjectID: "project-p0", AgreementID: "agreement-p0",
		Predicate: "payment term", Value: "15 days", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
		SupersedesAssertionID: previous.ID,
	})
	if err != nil {
		t.Fatalf("AcceptAssertion(corrected synthetic claim): %v", err)
	}

	originalDetail, err := store.Detail(original.ID)
	if err != nil {
		t.Fatalf("Detail(original source after correction): %v", err)
	}
	correctedDetail, err := store.Detail(corrected.ID)
	if err != nil {
		t.Fatalf("Detail(corrected source): %v", err)
	}
	if originalDetail.Text != string(originalBytes) || correctedDetail.Text != string(correctedBytes) {
		t.Fatalf("source bytes after correction = %q / %q; want both exact immutable synthetic inputs", originalDetail.Text, correctedDetail.Text)
	}
	if originalDetail.Source.SHA256 != digestForSyntheticSourceTest(originalBytes) ||
		correctedDetail.Source.SHA256 != digestForSyntheticSourceTest(correctedBytes) ||
		originalDetail.Source.ByteLength != len(originalBytes) || correctedDetail.Source.ByteLength != len(correctedBytes) {
		t.Fatalf("source metadata after correction = original(%d,%s) corrected(%d,%s); want exact byte lengths and SHA-256 digests",
			originalDetail.Source.ByteLength, originalDetail.Source.SHA256, correctedDetail.Source.ByteLength, correctedDetail.Source.SHA256)
	}

	overview := store.Overview()
	if len(overview.Assertions) != 2 || overview.Assertions[0] != previous || overview.Assertions[1] != successor {
		t.Fatalf("retained assertion history = %+v; want exact old and new accepted records", overview.Assertions)
	}
	if previous.Version != 1 || successor.Version != 2 || successor.SupersedesAssertion != previous.ID ||
		previous.SourceID != original.ID || previous.SourceSHA256 != originalDetail.Source.SHA256 ||
		successor.SourceID != corrected.ID || successor.SourceSHA256 != correctedDetail.Source.SHA256 {
		t.Fatalf("old/new assertion lineage = old(%+v) new(%+v); want versions 1/2 bound to their immutable source snapshots", previous, successor)
	}
	if len(overview.SourceLineage) != 1 || overview.SourceLineage[0] != lineage ||
		lineage.SourceID != corrected.ID || lineage.PredecessorSourceID != original.ID || lineage.Version != 1 {
		t.Fatalf("owner-declared source lineage = %+v / %+v; want corrected source linked to original at version one", overview.SourceLineage, lineage)
	}
	preview, err := store.PreviewSourceLineage(original.ID)
	if err != nil {
		t.Fatalf("PreviewSourceLineage(original source): %v", err)
	}
	if preview.LineageVerified || len(preview.Descendants) != 1 || preview.Descendants[0].SourceID != corrected.ID ||
		len(preview.Assertions) != 2 {
		t.Fatalf("lineage preview = %+v; want unverified owner-declared path and both source-bound assertions", preview)
	}

	if len(overview.History) <= len(historyBeforeCorrection) {
		t.Fatalf("history length after correction = %d, prior length %d; want append-only correction events", len(overview.History), len(historyBeforeCorrection))
	}
	for i, prior := range historyBeforeCorrection {
		if overview.History[i] != prior {
			t.Fatalf("history event %d changed during correction: before %+v after %+v", i+1, prior, overview.History[i])
		}
	}
	verifySyntheticEvidenceHistory(t, overview.History)
}

func digestForSyntheticSourceTest(content []byte) string {
	digest := sha256.Sum256(content)
	return hex.EncodeToString(digest[:])
}

func verifySyntheticEvidenceHistory(t *testing.T, events []HistoryEvent) {
	t.Helper()
	previousHash := ""
	for i, event := range events {
		if event.Sequence != uint64(i+1) || event.PreviousHash != previousHash {
			t.Fatalf("history event %d sequence/previous hash = %d/%q, want %d/%q", i+1, event.Sequence, event.PreviousHash, i+1, previousHash)
		}
		material := fmt.Sprintf("%d\n%s\n%s\n%s\n%s\n%s", event.Sequence, event.Kind, event.EntityID,
			event.DetailDigest, event.OccurredAt.UTC().Format(time.RFC3339Nano), event.PreviousHash)
		digest := sha256.Sum256([]byte(material))
		wantHash := hex.EncodeToString(digest[:])
		if event.Hash != wantHash {
			t.Fatalf("history event %d hash = %q, independently recomputed %q", i+1, event.Hash, wantHash)
		}
		previousHash = event.Hash
	}
}
