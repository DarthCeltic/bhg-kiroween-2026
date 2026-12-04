package privatepersonal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/dream"
)

func TestDreamProposalHistorySurvivesReopenInSyntheticPrivatePersonalStore(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "dream-proposals.db")
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	firstRepository, err := NewDreamProposalRepository(ctx, firstStore)
	if err != nil {
		t.Fatalf("NewDreamProposalRepository(first store): %v", err)
	}
	cycle, err := dream.NewCycleWithRepository(ctx, firstRepository)
	if err != nil {
		t.Fatalf("NewCycleWithRepository(first store): %v", err)
	}
	if cycle.PersistenceMode() != dream.PersistencePrivatePersonal {
		t.Fatalf("PersistenceMode() = %q, want unqualified privatepersonal candidate", cycle.PersistenceMode())
	}

	modelDigest := strings.Repeat("a", 64)
	proposals, err := cycle.RetainModelProposals("synthetic-run-1", "fake-local-model", modelDigest, syntheticDreamCandidatesForStoreTest())
	if err != nil || len(proposals) != 2 {
		t.Fatalf("RetainModelProposals() = %d proposals, %v; want two synthetic proposals", len(proposals), err)
	}
	originalReview := proposals[0].ReviewSHA256
	edited, err := cycle.EditModelProposal(proposals[0].ID, originalReview, "Owner-reviewed monthly cap", "USD 400 per billing month")
	if err != nil {
		t.Fatalf("EditModelProposal() = %+v, %v", edited, err)
	}
	if edited.ReviewSHA256 == originalReview || len(edited.EditHistory) != 1 || edited.EditHistory[0].PreviousReviewSHA256 != originalReview {
		t.Fatalf("edited proposal = %+v, want new review digest and one linked edit", edited)
	}
	accepted, err := cycle.DecideModelProposal(edited.ID, dream.StateAccepted, edited.ReviewSHA256)
	if err != nil {
		t.Fatalf("DecideModelProposal(accept) = %+v, %v", accepted, err)
	}
	rejected, err := cycle.DecideModelProposal(proposals[1].ID, dream.StateRejected, proposals[1].ReviewSHA256)
	if err != nil {
		t.Fatalf("DecideModelProposal(reject) = %+v, %v", rejected, err)
	}
	syntheticProposal, created, err := cycle.CreateSyntheticProposal()
	if err != nil || !created {
		t.Fatalf("CreateSyntheticProposal() = %+v, created %t, error %v", syntheticProposal, created, err)
	}
	if _, err := cycle.Decide(syntheticProposal.ID, dream.StateRejected, syntheticProposal.ReviewSHA256); err != nil {
		t.Fatalf("Decide(synthetic proposal reject): %v", err)
	}
	wantSnapshot := cycle.Snapshot()
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	status, err := reopenedStore.Status(ctx)
	if err != nil || status.RealDataImportAllowed {
		t.Fatalf("Status(after reopen) = %+v, %v; real-data import must remain disabled", status, err)
	}
	reopenedRepository, err := NewDreamProposalRepository(ctx, reopenedStore)
	if err != nil {
		t.Fatalf("NewDreamProposalRepository(reopened store): %v", err)
	}
	reopenedCycle, err := dream.NewCycleWithRepository(ctx, reopenedRepository)
	if err != nil {
		t.Fatalf("NewCycleWithRepository(reopened store): %v", err)
	}
	gotSnapshot := reopenedCycle.Snapshot()
	if !reflect.DeepEqual(gotSnapshot, wantSnapshot) {
		wantJSON, _ := json.MarshalIndent(wantSnapshot, "", "  ")
		gotJSON, _ := json.MarshalIndent(gotSnapshot, "", "  ")
		t.Fatalf("snapshot after reopen differs\nwant: %s\n got: %s", wantJSON, gotJSON)
	}
	if gotSnapshot.Persistence != dream.PersistencePrivatePersonal || gotSnapshot.Revision != wantSnapshot.Revision {
		t.Fatalf("reopened snapshot identity = %+v; want exact privatepersonal candidate revision", gotSnapshot)
	}
	if len(reopenedCycle.ListModelProposals()) != 2 || len(reopenedCycle.List()) != 1 {
		t.Fatalf("reopened proposal counts = model %d, synthetic %d; want 2 and 1", len(reopenedCycle.ListModelProposals()), len(reopenedCycle.List()))
	}
	for _, proposal := range reopenedCycle.ListModelProposals() {
		if proposal.SessionOnly || !proposal.ProposalOnly || proposal.ModelQualificationStatus != "not_qualified" {
			t.Errorf("reopened model proposal flags = session %t, proposal-only %t, qualification %q", proposal.SessionOnly, proposal.ProposalOnly, proposal.ModelQualificationStatus)
		}
		if proposal.State == dream.StateAccepted || proposal.State == dream.StateRejected {
			if len(proposal.DecisionHistory) != 1 || proposal.DecisionHistory[0].SessionOnly || !proposal.DecisionHistory[0].ProposalOnly {
				t.Errorf("reopened model decision history = %+v; want one non-session, proposal-only event", proposal.DecisionHistory)
			}
		}
	}
	encoded, err := json.Marshal(gotSnapshot)
	if err != nil {
		t.Fatalf("marshal reopened snapshot: %v", err)
	}
	if bytes.Contains(encoded, []byte("grant_id")) || bytes.Contains(encoded, []byte("credential")) {
		t.Fatalf("Dream snapshot unexpectedly contains grant or credential fields: %s", encoded)
	}
}

func TestDreamProposalRepositoryRejectsCorruptAndWrongStoreSnapshots(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		mutate func(*testing.T, *store)
	}{
		{
			name: "payload digest mismatch",
			mutate: func(t *testing.T, candidate *store) {
				if _, err := candidate.conn.ExecContext(context.Background(), `UPDATE bhg_private_personal_dream_proposals SET payload = CAST('corrupt-snapshot' AS BLOB) WHERE singleton = 1`); err != nil {
					t.Fatalf("corrupt Dream snapshot payload: %v", err)
				}
			},
		},
		{
			name: "snapshot copied from another store",
			mutate: func(t *testing.T, candidate *store) {
				wrongStoreID := "pp-" + strings.Repeat("f", 32)
				if _, err := candidate.conn.ExecContext(context.Background(), `UPDATE bhg_private_personal_dream_proposals SET store_id = ? WHERE singleton = 1`, wrongStoreID); err != nil {
					t.Fatalf("rebind Dream snapshot to another store: %v", err)
				}
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			candidate := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "dream-corrupt.db")))
			repository, err := NewDreamProposalRepository(context.Background(), candidate)
			if err != nil {
				t.Fatalf("NewDreamProposalRepository(): %v", err)
			}
			if _, err := repository.Snapshot(context.Background()); err != nil {
				t.Fatalf("initial Snapshot(): %v", err)
			}
			testCase.mutate(t, candidate)
			if _, err := repository.Snapshot(context.Background()); !errors.Is(err, ErrDreamRepositoryCorrupt) {
				t.Fatalf("Snapshot(corrupt state) error = %v, want ErrDreamRepositoryCorrupt", err)
			}
			if _, err := dream.NewCycleWithRepository(context.Background(), repository); !errors.Is(err, ErrDreamRepositoryCorrupt) {
				t.Fatalf("NewCycleWithRepository(corrupt state) error = %v, want ErrDreamRepositoryCorrupt", err)
			}
		})
	}
}

func TestDreamProposalRepositoryValidatesEditHistoryEvenWhenPayloadDigestMatches(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "dream-history-corrupt.db")))
	repository, err := NewDreamProposalRepository(ctx, store)
	if err != nil {
		t.Fatalf("NewDreamProposalRepository(): %v", err)
	}
	cycle, err := dream.NewCycleWithRepository(ctx, repository)
	if err != nil {
		t.Fatalf("NewCycleWithRepository(): %v", err)
	}
	proposal, err := cycle.RetainModelProposals("synthetic-run-edit-chain", "fake-local-model", strings.Repeat("a", 64), syntheticDreamCandidatesForStoreTest()[:1])
	if err != nil || len(proposal) != 1 {
		t.Fatalf("RetainModelProposals() = %d, %v; want one proposal", len(proposal), err)
	}
	if _, err := cycle.EditModelProposal(proposal[0].ID, proposal[0].ReviewSHA256, "Owner-reviewed cap", "USD 400 per billing month"); err != nil {
		t.Fatalf("EditModelProposal(): %v", err)
	}
	corrupt := cycle.Snapshot()
	corrupt.ModelProposals[0].EditHistory[0].PreviousValue = "tampered prior candidate"
	payload, err := json.Marshal(corrupt)
	if err != nil {
		t.Fatalf("marshal corrupt edit history: %v", err)
	}
	digest := sha256.Sum256(payload)
	if _, err := store.conn.ExecContext(ctx, `UPDATE bhg_private_personal_dream_proposals SET payload = ?, payload_sha256 = ? WHERE singleton = 1`, payload, hex.EncodeToString(digest[:])); err != nil {
		t.Fatalf("write digest-matching malformed history: %v", err)
	}
	if _, err := repository.Snapshot(ctx); !errors.Is(err, ErrDreamRepositoryCorrupt) {
		t.Fatalf("Snapshot(digest-matching broken history) error = %v, want ErrDreamRepositoryCorrupt", err)
	}
}

func TestDreamProposalRepositoryUsesExactRevisionAndLeavesStaleCycleUnchanged(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "dream-revision.db")))
	repository, err := NewDreamProposalRepository(ctx, store)
	if err != nil {
		t.Fatalf("NewDreamProposalRepository(): %v", err)
	}
	firstCycle, err := dream.NewCycleWithRepository(ctx, repository)
	if err != nil {
		t.Fatalf("NewCycleWithRepository(first): %v", err)
	}
	staleCycle, err := dream.NewCycleWithRepository(ctx, repository)
	if err != nil {
		t.Fatalf("NewCycleWithRepository(stale): %v", err)
	}
	if _, created, err := firstCycle.CreateSyntheticProposal(); err != nil || !created {
		t.Fatalf("first CreateSyntheticProposal() = created %t, error %v", created, err)
	}
	if _, created, err := staleCycle.CreateSyntheticProposal(); !errors.Is(err, ErrDreamRepositoryConflict) || created {
		t.Fatalf("stale CreateSyntheticProposal() = created %t, error %v; want conflict and no result", created, err)
	}
	if got := staleCycle.List(); len(got) != 0 {
		t.Fatalf("stale cycle changed after rejected write: %+v", got)
	}
	if got := firstCycle.List(); len(got) != 1 {
		t.Fatalf("current cycle lost committed state: %+v", got)
	}
}

func TestDreamProposalRepositoryRejectsUnsupportedSchemaAndClosedStore(t *testing.T) {
	db := openTestDatabase(t, filepath.Join(t.TempDir(), "dream-unsupported.db"))
	store := openSyntheticStore(t, db)
	if _, err := store.conn.ExecContext(context.Background(), `CREATE TABLE bhg_private_personal_dream_proposals (unexpected TEXT)`); err != nil {
		t.Fatalf("create unsupported extension schema: %v", err)
	}
	repository, err := NewDreamProposalRepository(context.Background(), store)
	if err != nil {
		t.Fatalf("NewDreamProposalRepository(): %v", err)
	}
	if _, err := repository.Snapshot(context.Background()); !errors.Is(err, ErrDreamRepositoryCorrupt) {
		t.Fatalf("Snapshot(unsupported schema) error = %v, want ErrDreamRepositoryCorrupt", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	if _, err := repository.Snapshot(context.Background()); !errors.Is(err, ErrDreamRepositoryUnavailable) {
		t.Fatalf("Snapshot(closed store) error = %v, want ErrDreamRepositoryUnavailable", err)
	}
}

func syntheticDreamCandidatesForStoreTest() []dream.ModelProposalCandidate {
	source := dream.SyntheticSource()
	quote := []byte("The monthly service cap is USD 400 per billing month.")
	start := bytes.Index(source, quote)
	evidence := dream.SyntheticAcceptedEvidence()
	return []dream.ModelProposalCandidate{
		{
			Predicate: "monthly service cap", Value: "USD 400 per billing month", ValueCheckStatus: "markers_match",
			Quote: string(quote), StartByte: start, EndByte: start + len(quote), SourceID: evidence.SourceID,
			SourceSHA256: evidence.SourceSHA256, ModelName: "fake-local-model", ModelDigest: strings.Repeat("a", 64), Status: "untrusted_proposal",
		},
		{
			Predicate: "monthly service cap", Value: "USD 500 per billing month", ValueCheckStatus: "markers_missing",
			Quote: string(quote), StartByte: start, EndByte: start + len(quote), SourceID: evidence.SourceID,
			SourceSHA256: evidence.SourceSHA256, ModelName: "fake-local-model", ModelDigest: strings.Repeat("a", 64), Status: "untrusted_proposal",
		},
	}
}
