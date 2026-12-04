package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestListOperationActivityReturnsRedactedReadOnlySummary(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); err != nil {
		t.Fatalf("dispatchDraft(synthetic activity fixture): %v", err)
	}

	before := executionActivityRowCounts(t, ledger)
	activity, err := ledger.ListOperationActivity(context.Background(), OperationActivityLimit)
	if err != nil {
		t.Fatalf("ListOperationActivity(): %v", err)
	}
	if len(activity) != 1 {
		t.Fatalf("activity count = %d, want 1", len(activity))
	}
	item := activity[0]
	if item.OperationID != reserved.OperationID || item.OperationType != "invoice.draft.create" || item.Environment != "sandbox" {
		t.Errorf("operation summary identity = %#v, want the synthetic sandbox invoice draft", item)
	}
	if item.CurrencyCode != "USD" || item.CurrencyExponent != 2 || item.TotalMinor != "15000" {
		t.Errorf("operation summary amount = %s %d/%s, want USD 2/15000", item.CurrencyCode, item.CurrencyExponent, item.TotalMinor)
	}
	if item.AuthorizationStatus != "consumed" || item.ExecutionStatus != "verified" || item.AttemptStatus != "verified" {
		t.Errorf("operation summary states = authorization %q, execution %q, attempt %q", item.AuthorizationStatus, item.ExecutionStatus, item.AttemptStatus)
	}
	if item.ApprovalAt == "" || item.AttemptStartedAt == "" || item.ObservationKind != "readback" || item.ObservationAt == "" {
		t.Errorf("activity omitted safe lifecycle timestamps/observation: %#v", item)
	}
	encoded, err := json.Marshal(activity)
	if err != nil {
		t.Fatalf("marshal activity: %v", err)
	}
	response := string(encoded)
	for _, forbidden := range []string{
		"jamie@example.test", "alex@example.test", "paypal-sandbox:synthetic-merchant",
		"BHG-aaaaaaaaaaaaaaaaaaaa", "INV2-SYNTHETIC-001", "canonical_payload",
		"provider_invoice_id", "nonce_sha256", "approval_nonce", "access_token",
	} {
		if strings.Contains(response, forbidden) {
			t.Errorf("redacted activity contains forbidden value %q: %s", forbidden, response)
		}
	}
	if after := executionActivityRowCounts(t, ledger); before != after {
		t.Errorf("read-only activity query changed row counts: before %v, after %v", before, after)
	}
}

func TestListOperationActivityUsesHistoryOrderWhenObservationTimestampsTie(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); err != nil {
		t.Fatalf("dispatchDraft(synthetic activity fixture): %v", err)
	}
	var attemptID string
	if err := ledger.db.QueryRow(`SELECT attempt_id FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attemptID); err != nil {
		t.Fatalf("read synthetic activity attempt: %v", err)
	}
	const tiedAt = "2099-01-01T00:00:00Z"
	for _, observation := range []struct {
		id       string
		kind     string
		event    string
		response string
	}{
		{id: "obs_synthetic_tied_create", kind: "create_response", event: "provider.create_response_observed", response: strings.Repeat("a", 64)},
		{id: "obs_synthetic_tied_readback", kind: "readback", event: "provider.readback_verified", response: strings.Repeat("b", 64)},
	} {
		tx, err := ledger.db.BeginTx(context.Background(), nil)
		if err != nil {
			t.Fatalf("begin tied observation fixture: %v", err)
		}
		if _, err := appendLedgerHistory(context.Background(), tx, observation.event, attemptID, observation.response, tiedAt); err != nil {
			_ = tx.Rollback()
			t.Fatalf("append tied observation history: %v", err)
		}
		if _, err := tx.Exec(`INSERT INTO provider_observations(
			observation_id, attempt_id, observation_kind, provider_status, response_sha256, observed_at
		) VALUES (?, ?, ?, 'DRAFT', ?, ?)`, observation.id, attemptID, observation.kind, observation.response, tiedAt); err != nil {
			_ = tx.Rollback()
			t.Fatalf("insert tied observation fixture: %v", err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatalf("commit tied observation fixture: %v", err)
		}
	}
	activity, err := ledger.ListOperationActivity(context.Background(), OperationActivityLimit)
	if err != nil || len(activity) != 1 {
		t.Fatalf("ListOperationActivity(tied observations) = %#v, %v; want one summary", activity, err)
	}
	if activity[0].ObservationKind != "readback" || activity[0].ObservationAt != tiedAt {
		t.Fatalf("latest activity observation = %q at %q, want readback at %q", activity[0].ObservationKind, activity[0].ObservationAt, tiedAt)
	}
}

func TestListOperationActivityReturnsEmptyArrayAndCapsLimit(t *testing.T) {
	emptyLedger, err := openSyntheticLedger(t.TempDir() + "/empty-execution.db")
	if err != nil {
		t.Fatalf("open empty synthetic ledger: %v", err)
	}
	t.Cleanup(func() { _ = emptyLedger.Close() })
	activity, err := emptyLedger.ListOperationActivity(context.Background(), 0)
	if err != nil || activity == nil || len(activity) != 0 {
		t.Fatalf("ListOperationActivity(empty) = %#v, %v; want empty non-nil slice", activity, err)
	}

	ledger, _, _ := prepareApprovedSyntheticDraft(t)
	var baseID string
	if err := ledger.db.QueryRow("SELECT operation_id FROM operations LIMIT 1").Scan(&baseID); err != nil {
		t.Fatalf("read synthetic base operation: %v", err)
	}
	for index := 0; index < OperationActivityLimit+5; index++ {
		operationID := fmt.Sprintf("op_%032x", index+1)
		if operationID == baseID {
			continue
		}
		if _, err := ledger.db.Exec(`INSERT INTO operations (
			operation_id, operation_type, canonical_payload, payload_sha256, policy_id, policy_version,
			environment, account_identity, currency_code, currency_exponent, total_minor,
			authorization_status, execution_status, created_at, updated_at)
			SELECT ?, operation_type, canonical_payload, payload_sha256, policy_id, policy_version,
			environment, account_identity, currency_code, currency_exponent, total_minor,
			authorization_status, execution_status, created_at, updated_at
			FROM operations WHERE operation_id=?`, operationID, baseID); err != nil {
			t.Fatalf("insert synthetic activity row %d: %v", index, err)
		}
	}
	activity, err = ledger.ListOperationActivity(context.Background(), 500)
	if err != nil {
		t.Fatalf("ListOperationActivity(over-limit): %v", err)
	}
	if len(activity) != OperationActivityLimit {
		t.Fatalf("over-limit activity count = %d, want capped at %d", len(activity), OperationActivityLimit)
	}
}

func TestListOperationActivityRefusesQuarantinedOrUnavailableLedger(t *testing.T) {
	ledger, err := openSyntheticLedger(t.TempDir() + "/execution.db")
	if err != nil {
		t.Fatalf("open synthetic ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	if _, err := ledger.db.Exec("UPDATE runtime_state SET restore_quarantined=1 WHERE id=1"); err != nil {
		t.Fatalf("quarantine synthetic ledger: %v", err)
	}
	if _, err := ledger.ListOperationActivity(context.Background(), 1); !errors.Is(err, ErrLedgerQuarantined) {
		t.Fatalf("ListOperationActivity(quarantined) error = %v, want ErrLedgerQuarantined", err)
	}
	var unavailable *Ledger
	if _, err := unavailable.ListOperationActivity(context.Background(), 1); !errors.Is(err, ErrLedgerUnavailable) {
		t.Fatalf("ListOperationActivity(nil) error = %v, want ErrLedgerUnavailable", err)
	}
}

func executionActivityRowCounts(t *testing.T, ledger *Ledger) [5]int {
	t.Helper()
	tables := [...]string{"operations", "approvals", "execution_attempts", "provider_observations", "receipts"}
	var counts [5]int
	for index, table := range tables {
		if err := ledger.db.QueryRow("SELECT count(*) FROM " + table).Scan(&counts[index]); err != nil {
			t.Fatalf("count %s before/after activity read: %v", table, err)
		}
	}
	return counts
}
