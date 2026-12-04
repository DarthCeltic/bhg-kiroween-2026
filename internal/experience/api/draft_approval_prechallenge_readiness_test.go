package api

import (
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestSyntheticDraftPreChallengeReadinessRequiresFourIndependentReceiptsAndNoOwnerReceipts(t *testing.T) {
	readiness := execution.ReadDispatchReadiness()
	readiness.ProviderWritesEnabled = false
	for index := range readiness.Gates {
		gate := &readiness.Gates[index]
		if gate.Code == "approver_authority" || gate.Code == "exact_action_approved" {
			continue
		}
		gate.Status = "qualified"
		gate.Evidence = []execution.DispatchGateEvidence{{
			GateCode: gate.Code, Type: "synthetic_test", Label: "synthetic prerequisite",
			Summary: "Test fixture only.", ReceiptID: "synthetic-receipt-" + gate.Code,
			EvidenceSHA256: strings.Repeat("a", 64),
		}}
	}
	if !syntheticDraftPreChallengeReady(readiness) {
		t.Fatal("four pre-challenge synthetic prerequisites should admit the exact owner-verification challenge")
	}

	for _, code := range []string{"adapter_qualified", "provider_permission", "user_capability", "durable_reconciliation_ready"} {
		blocked := readiness
		blocked.Gates = append([]execution.DispatchGate(nil), readiness.Gates...)
		for index := range blocked.Gates {
			if blocked.Gates[index].Code == code {
				blocked.Gates[index].Status = "not_qualified"
				blocked.Gates[index].Evidence = nil
			}
		}
		if syntheticDraftPreChallengeReady(blocked) {
			t.Errorf("missing exact-draft %s receipt must block the owner challenge", code)
		}
	}
	for index := range readiness.Gates {
		gate := &readiness.Gates[index]
		if gate.Code == "provider_permission" {
			gate.Status = "qualified"
			gate.Evidence = []execution.DispatchGateEvidence{{
				GateCode: gate.Code, Type: "synthetic_test", ReceiptID: "synthetic-provider-permission",
				EvidenceSHA256: strings.Repeat("a", 64),
			}}
		}
		if gate.Code == "approver_authority" {
			gate.Status = "qualified"
			gate.Evidence = []execution.DispatchGateEvidence{{
				GateCode: gate.Code, Type: "synthetic_test", ReceiptID: "unexpected-owner-receipt",
				EvidenceSHA256: strings.Repeat("a", 64),
			}}
		}
	}
	if syntheticDraftPreChallengeReady(readiness) {
		t.Fatal("an owner-authority receipt cannot predate the challenge that creates it")
	}
}

func TestSyntheticDraftPreChallengeReadinessRejectsMalformedOrWriteEnabledSnapshot(t *testing.T) {
	readiness := execution.ReadDispatchReadiness()
	for index := range readiness.Gates {
		gate := &readiness.Gates[index]
		if gate.Code == "approver_authority" || gate.Code == "exact_action_approved" {
			continue
		}
		gate.Status = "qualified"
		gate.Evidence = []execution.DispatchGateEvidence{{
			GateCode: gate.Code, Type: "synthetic_test", ReceiptID: "synthetic-" + gate.Code,
			EvidenceSHA256: strings.Repeat("b", 64),
		}}
	}
	if syntheticDraftPreChallengeReady(readiness) == false {
		t.Fatal("valid four-gate fixture should pass the prechallenge policy")
	}
	readiness.ProviderWritesEnabled = true
	if syntheticDraftPreChallengeReady(readiness) {
		t.Fatal("pre-challenge policy must reject a write-enabled snapshot")
	}
	readiness.ProviderWritesEnabled = false
	readiness.Gates[0].Evidence[0].GateCode = "provider_permission"
	if syntheticDraftPreChallengeReady(readiness) {
		t.Fatal("evidence bound to another gate must be rejected")
	}
}
