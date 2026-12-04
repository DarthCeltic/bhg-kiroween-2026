package connectors

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestPaperlessPilotRequiresSyntheticConsentAndRechecksPermission(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pilot, err := NewSyntheticPaperlessPilot(agentcontext.NewWakeCoordinator())
	if err != nil {
		t.Fatalf("NewSyntheticPaperlessPilot() error = %v, want nil", err)
	}
	if _, err := pilot.ListDocuments(ctx); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("PaperlessPilot.ListDocuments(before connect) error = %v, want ErrNotConnected", err)
	}
	if snapshot, err := pilot.Connect(ctx, false); !errors.Is(err, ErrPaperlessSyntheticConfirmation) || snapshot.Connector.State != StateDisconnected {
		t.Fatalf("PaperlessPilot.Connect(unconfirmed) = (%+v, %v), want disconnected and ErrPaperlessSyntheticConfirmation", snapshot, err)
	}
	snapshot, err := pilot.Connect(ctx, true)
	if err != nil || snapshot.Connector.State != StateConnected || snapshot.Connector.CredentialsLoaded || !snapshot.Connector.SessionOnly {
		t.Fatalf("PaperlessPilot.Connect(confirmed) = (%+v, %v), want connected synthetic session without credentials", snapshot, err)
	}
	documents, err := pilot.ListDocuments(ctx)
	if err != nil || len(documents) != 2 || documents[0].DocumentID != "paperless-synthetic-cafe-policy" || len(documents[0].Versions) != 2 {
		t.Fatalf("PaperlessPilot.ListDocuments() = (%+v, %v), want two bounded synthetic document summaries", documents, err)
	}
	preview, err := pilot.PreviewSelection(ctx, documents[0].DocumentID, "v1")
	if err != nil {
		t.Fatalf("PaperlessPilot.PreviewSelection(V1) error = %v, want nil", err)
	}
	digest := sha256.Sum256([]byte(preview.SourceText))
	if preview.SourceSHA256 != hex.EncodeToString(digest[:]) || preview.ByteLength != len([]byte(preview.SourceText)) ||
		preview.PassageEndByte-preview.PassageStartByte != len([]byte(preview.PassageQuote)) ||
		string([]byte(preview.SourceText)[preview.PassageStartByte:preview.PassageEndByte]) != preview.PassageQuote || preview.Trust != "untrusted_synthetic_document" {
		t.Fatalf("PaperlessPilot.PreviewSelection(V1) = %+v, want exact digest, UTF-8 passage, and untrusted synthetic labeling", preview)
	}
	if !strings.Contains(preview.PassageQuote, "$17 per hour") || strings.Contains(preview.SourceText, "real document") == false {
		t.Fatalf("PaperlessPilot.PreviewSelection(V1) passage/source = %q / %q, want synthetic $17 passage and explicit fixture text", preview.PassageQuote, preview.SourceText)
	}
	pilot.provider.setPermissionForTest(PermissionRevoked)
	if _, err := pilot.PreviewSelection(ctx, documents[0].DocumentID, "v1"); !errors.Is(err, ErrPermissionRevoked) {
		t.Fatalf("PaperlessPilot.PreviewSelection(revoked) error = %v, want ErrPermissionRevoked", err)
	}
}

func TestPaperlessPilotV1V2ChangeInvalidatesOnlyDependentApprovalAndDisconnectRetainsCopies(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pilot := newConnectedPaperlessPilot(t)

	policyV1 := paperlessImportForVersion(t, pilot, "paperless-synthetic-cafe-policy", "v1")
	v1Receipt, err := pilot.ImportSelection(ctx, policyV1)
	if err != nil || v1Receipt.Duplicate || len(v1Receipt.InvalidatedApprovalIDs) != 0 {
		t.Fatalf("PaperlessPilot.ImportSelection(policy V1) = (%+v, %v), want a new copy and no invalidation", v1Receipt, err)
	}
	policyV1Replay, err := pilot.ImportSelection(ctx, policyV1)
	if err != nil || !policyV1Replay.Duplicate || len(policyV1Replay.Snapshot.ImportedCopies) != 1 || len(policyV1Replay.InvalidatedApprovalIDs) != 0 {
		t.Fatalf("PaperlessPilot.ImportSelection(policy V1 replay) = (%+v, %v), want idempotent replay", policyV1Replay, err)
	}

	unrelatedV1 := paperlessImportForVersion(t, pilot, "paperless-synthetic-mileage-policy", "v1")
	if _, err := pilot.ImportSelection(ctx, unrelatedV1); err != nil {
		t.Fatalf("PaperlessPilot.ImportSelection(unrelated V1) error = %v, want nil", err)
	}
	policyV2 := paperlessImportForVersion(t, pilot, "paperless-synthetic-cafe-policy", "v2")
	v2Receipt, err := pilot.ImportSelection(ctx, policyV2)
	if err != nil {
		t.Fatalf("PaperlessPilot.ImportSelection(policy V2) error = %v, want nil", err)
	}
	dependentApprovalID := paperlessApprovalID(policyV1.DocumentID, "v1")
	if v2Receipt.Duplicate || len(v2Receipt.InvalidatedApprovalIDs) != 1 || v2Receipt.InvalidatedApprovalIDs[0] != dependentApprovalID {
		t.Fatalf("PaperlessPilot.ImportSelection(policy V2) invalidated approvals = %+v, want only %q", v2Receipt.InvalidatedApprovalIDs, dependentApprovalID)
	}
	if policyV1.ExpectedSourceSHA256 == policyV2.ExpectedSourceSHA256 {
		t.Fatalf("Paperless V1/V2 source digests = %q/%q, want changed content and digest", policyV1.ExpectedSourceSHA256, policyV2.ExpectedSourceSHA256)
	}
	if len(v2Receipt.Snapshot.ImportedCopies) != 3 {
		t.Fatalf("PaperlessPilot.Snapshot() retained copies = %d, want policy V1, unrelated V1, and changed V2", len(v2Receipt.Snapshot.ImportedCopies))
	}
	if len(v2Receipt.Snapshot.ApprovalPreviews) != 2 {
		t.Fatalf("PaperlessPilot.Snapshot() approval fixtures = %d, want dependent and unrelated only", len(v2Receipt.Snapshot.ApprovalPreviews))
	}
	statuses := make(map[string]PaperlessApprovalPreview, len(v2Receipt.Snapshot.ApprovalPreviews))
	for _, approval := range v2Receipt.Snapshot.ApprovalPreviews {
		statuses[approval.ApprovalID] = approval
		if !approval.FixtureOnly {
			t.Errorf("Paperless approval preview %q fixture_only = false, want true", approval.ApprovalID)
		}
	}
	if statuses[dependentApprovalID].Status != "stale" || statuses[dependentApprovalID].InvalidatedByVersion != "v2" {
		t.Errorf("dependent approval after V2 change = %+v, want stale due to v2", statuses[dependentApprovalID])
	}
	unrelatedApprovalID := paperlessApprovalID(unrelatedV1.DocumentID, "v1")
	if statuses[unrelatedApprovalID].Status != "current" || statuses[unrelatedApprovalID].InvalidatedByVersion != "" {
		t.Errorf("unrelated approval after V2 change = %+v, want current and untouched", statuses[unrelatedApprovalID])
	}

	disconnected, err := pilot.Disconnect(ctx)
	if err != nil || disconnected.Connector.State != StateDisconnected || disconnected.Connector.CredentialsLoaded {
		t.Fatalf("PaperlessPilot.Disconnect() = (%+v, %v), want disconnected with no credentials", disconnected.Connector, err)
	}
	if len(disconnected.ImportedCopies) != 3 || disconnected.CopyRetention != PaperlessCopyRetention ||
		!strings.Contains(disconnected.CopyDisclosure, "retains imported synthetic document copies") ||
		!strings.Contains(disconnected.CopyDisclosure, "does not delete the Paperless-side fixture") ||
		disconnected.ProviderContacted || disconnected.ProviderWritesEnabled {
		t.Fatalf("PaperlessPilot.Snapshot() after disconnect = %+v, want three retained synthetic copies and explicit no-delete disclosure", disconnected)
	}
	for _, key := range []string{
		paperlessCopyKey("paperless-synthetic-cafe-policy", "v1"),
		paperlessCopyKey("paperless-synthetic-cafe-policy", "v2"),
		paperlessCopyKey("paperless-synthetic-mileage-policy", "v1"),
	} {
		retained, ok := pilot.copies[key]
		if !ok || len(retained.content) == 0 {
			t.Errorf("retained synthetic copy %q = present %v, bytes %d; want imported source bytes to survive disconnect", key, ok, len(retained.content))
			continue
		}
		digest := sha256.Sum256(retained.content)
		if hex.EncodeToString(digest[:]) != retained.SourceSHA256 {
			t.Errorf("retained synthetic copy %q digest = %q, want exact bytes bound to %q", key, hex.EncodeToString(digest[:]), retained.SourceSHA256)
		}
	}
	if _, err := pilot.PreviewSelection(ctx, policyV1.DocumentID, "v1"); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("PaperlessPilot.PreviewSelection(after disconnect) error = %v, want ErrNotConnected", err)
	}
}

func TestPaperlessPilotRejectsTamperedSelectionAndV2WithoutV1(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tests := []struct {
		name   string
		mutate func(*PaperlessImportRequest)
		want   error
	}{
		{name: "wrong digest", mutate: func(request *PaperlessImportRequest) { request.ExpectedSourceSHA256 = strings.Repeat("a", 64) }, want: ErrPaperlessSelectionMismatch},
		{name: "changed passage", mutate: func(request *PaperlessImportRequest) { request.PassageQuote = "[SYNTHETIC] changed passage" }, want: ErrPaperlessInvalidSelection},
		{name: "invalid byte range", mutate: func(request *PaperlessImportRequest) { request.PassageStartByte++ }, want: ErrPaperlessInvalidSelection},
		{name: "missing synthetic confirmation", mutate: func(request *PaperlessImportRequest) { request.ConfirmSyntheticOnly = false }, want: ErrPaperlessSyntheticConfirmation},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			pilot := newConnectedPaperlessPilot(t)
			request := paperlessImportForVersion(t, pilot, "paperless-synthetic-cafe-policy", "v1")
			testCase.mutate(&request)
			if _, err := pilot.ImportSelection(ctx, request); !errors.Is(err, testCase.want) {
				t.Fatalf("PaperlessPilot.ImportSelection(%s) error = %v, want %v", testCase.name, err, testCase.want)
			}
			if got := len(pilot.Snapshot().ImportedCopies); got != 0 {
				t.Errorf("PaperlessPilot.Snapshot().ImportedCopies after refused %s = %d, want 0", testCase.name, got)
			}
		})
	}
	pilot := newConnectedPaperlessPilot(t)
	v2 := paperlessImportForVersion(t, pilot, "paperless-synthetic-cafe-policy", "v2")
	if _, err := pilot.ImportSelection(ctx, v2); !errors.Is(err, ErrPaperlessPreviousVersionRequired) {
		t.Fatalf("PaperlessPilot.ImportSelection(V2 before V1) error = %v, want ErrPaperlessPreviousVersionRequired", err)
	}
}

func newConnectedPaperlessPilot(t *testing.T) *PaperlessPilot {
	t.Helper()
	pilot, err := NewSyntheticPaperlessPilot(agentcontext.NewWakeCoordinator())
	if err != nil {
		t.Fatalf("NewSyntheticPaperlessPilot() error = %v, want nil", err)
	}
	if _, err := pilot.Connect(context.Background(), true); err != nil {
		t.Fatalf("PaperlessPilot.Connect(confirmed) error = %v, want nil", err)
	}
	return pilot
}

func paperlessImportForVersion(t *testing.T, pilot *PaperlessPilot, documentID, versionID string) PaperlessImportRequest {
	t.Helper()
	preview, err := pilot.PreviewSelection(context.Background(), documentID, versionID)
	if err != nil {
		t.Fatalf("PaperlessPilot.PreviewSelection(%s,%s) error = %v, want nil", documentID, versionID, err)
	}
	return PaperlessImportRequest{
		DocumentID: preview.DocumentID, VersionID: preview.VersionID, ExpectedSourceSHA256: preview.SourceSHA256,
		PassageStartByte: preview.PassageStartByte, PassageEndByte: preview.PassageEndByte,
		PassageQuote: preview.PassageQuote, ConfirmSyntheticOnly: true,
	}
}

func TestPaperlessVersionChangedFlagTracksSourceDigest(t *testing.T) {
	t.Parallel()
	const firstSource = "[SYNTHETIC] Same policy bytes.\n"
	const changedSource = "[SYNTHETIC] Revised policy bytes.\n"
	const firstPassage = "[SYNTHETIC] Same policy bytes."
	const changedPassage = "[SYNTHETIC] Revised policy bytes."

	unchanged := newPaperlessDocument("synthetic-unchanged", "Synthetic unchanged versions",
		newPaperlessVersion("v1", "Version one", firstSource, firstPassage),
		newPaperlessVersion("v2", "Version two with same bytes", firstSource, firstPassage),
	)
	if unchanged.Versions[0].summary.Changed || unchanged.Versions[1].summary.Changed {
		t.Fatalf("same-byte version flags = %v/%v, want both false despite V2 label", unchanged.Versions[0].summary.Changed, unchanged.Versions[1].summary.Changed)
	}

	changed := newPaperlessDocument("synthetic-changed", "Synthetic changed versions",
		newPaperlessVersion("v1", "Version one", firstSource, firstPassage),
		newPaperlessVersion("v2", "Version two with changed bytes", changedSource, changedPassage),
	)
	if changed.Versions[0].summary.Changed || !changed.Versions[1].summary.Changed {
		t.Fatalf("changed-byte version flags = %v/%v, want only V2 true", changed.Versions[0].summary.Changed, changed.Versions[1].summary.Changed)
	}
}
