package context

import "testing"

const familyDualAdultApprovalDigestGolden = "9555b6537c71110e1a74144117f1bd4d990b785774d530e2a4ace5f75b620006"

func TestFamilyDualAdultApprovalDigestGoldenVector(t *testing.T) {
	approval := FamilyDualAdultApproval{
		RequesterAdultID: "adult-synth-requester", ApproverAdultID: "adult-synth-owner",
		RequesterDeviceID:      "fdevice_11111111111111111111111111111111",
		ApproverDeviceID:       "fdevice_22222222222222222222222222222222",
		RequesterCompartmentID: "fcomp_33333333333333333333333333333333",
		ApproverCompartmentID:  "fcomp_44444444444444444444444444444444",
		Purpose:                "Review <&>\u2028", OperationID: "fsyncop_55555555555555555555555555555555",
		ItemID: "fitem_66666666666666666666666666666666", BaseVersion: 4,
		ExpectedContentSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ProposedTitle:         "TITLE<&>", ProposedBody: "Body\nline\tend\u2029",
	}
	if got := familyDualAdultApprovalDigest(approval); got != familyDualAdultApprovalDigestGolden {
		t.Fatalf("familyDualAdultApprovalDigest(golden) = %q, want %q", got, familyDualAdultApprovalDigestGolden)
	}
}
