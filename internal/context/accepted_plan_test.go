package context

import (
	"strings"
	"testing"
)

func TestAcceptedPlanDigestAndValidation(t *testing.T) {
	plan := syntheticAcceptedPlanFixture()
	first, err := AcceptedPlanDigest(plan)
	if err != nil {
		t.Fatalf("AcceptedPlanDigest(valid synthetic plan): %v", err)
	}
	second, err := AcceptedPlanDigest(plan)
	if err != nil || first != second {
		t.Fatalf("AcceptedPlanDigest(repeat) = %q, %v; want stable digest %q", second, err, first)
	}

	plan.Goal.SelectedSchedule = "reserve-first"
	changed, err := AcceptedPlanDigest(plan)
	if err != nil || changed == first {
		t.Fatalf("AcceptedPlanDigest(changed accepted decision) = %q, %v; want a different digest", changed, err)
	}

	plan.Origin = "provider-import"
	if err := ValidateAcceptedPlan(plan); err != ErrAcceptedPlanInvalid {
		t.Fatalf("ValidateAcceptedPlan(unapproved origin) = %v, want ErrAcceptedPlanInvalid", err)
	}
}

func TestAcceptedPlanRejectsInvalidMoneyAndDuplicateIDs(t *testing.T) {
	plan := syntheticAcceptedPlanFixture()
	plan.Goal.SavedCents = -1
	if err := ValidateAcceptedPlan(plan); err != ErrAcceptedPlanInvalid {
		t.Fatalf("ValidateAcceptedPlan(negative cents) = %v, want ErrAcceptedPlanInvalid", err)
	}

	plan = syntheticAcceptedPlanFixture()
	plan.Trips = append(plan.Trips, plan.Trips[0])
	if err := ValidateAcceptedPlan(plan); err != ErrAcceptedPlanInvalid {
		t.Fatalf("ValidateAcceptedPlan(duplicate trip ID) = %v, want ErrAcceptedPlanInvalid", err)
	}
}

func TestAcceptedPlanSourceReferencesRequireAssertionVersions(t *testing.T) {
	plan := syntheticAcceptedPlanFixture()
	plan.SourceRefs = []AcceptedPlanSourceReference{{
		SourceID: "synthetic-source-001", Version: 1, SHA256: strings.Repeat("a", 64),
		SpanID: "synthetic-span-001", AssertionID: "synthetic-assertion-001", AssertionVersion: 2,
	}}
	if err := ValidateAcceptedPlan(plan); err != nil {
		t.Fatalf("ValidateAcceptedPlan(valid source reference) = %v, want nil", err)
	}

	plan.SourceRefs[0].AssertionVersion = 0
	if err := ValidateAcceptedPlan(plan); err != ErrAcceptedPlanInvalid {
		t.Fatalf("ValidateAcceptedPlan(missing assertion version) = %v, want ErrAcceptedPlanInvalid", err)
	}

	plan.SourceRefs[0].AssertionID = ""
	plan.SourceRefs[0].AssertionVersion = 2
	if err := ValidateAcceptedPlan(plan); err != ErrAcceptedPlanInvalid {
		t.Fatalf("ValidateAcceptedPlan(version without assertion) = %v, want ErrAcceptedPlanInvalid", err)
	}
}

func TestAcceptedPlanRequiresConfirmedValidTimeZonesAndAcyclicMilestones(t *testing.T) {
	plan := syntheticAcceptedPlanFixture()
	plan.Trips[0].OriginTimeZone = ""
	plan.Trips[0].OriginTimeZoneConfirmed = false
	plan.Trips[0].DestinationTimeZone = ""
	plan.Trips[0].DestinationTimeZoneConfirmed = false
	if err := ValidateAcceptedPlan(plan); err != nil {
		t.Fatalf("ValidateAcceptedPlan(unconfirmed blank zones) = %v, want nil", err)
	}

	plan.Trips[0].OriginTimeZone = "Not/A-Time-Zone"
	if err := ValidateAcceptedPlan(plan); err != ErrAcceptedPlanInvalid {
		t.Fatalf("ValidateAcceptedPlan(invalid IANA zone) = %v, want ErrAcceptedPlanInvalid", err)
	}

	plan = syntheticAcceptedPlanFixture()
	plan.Trips[0].OriginTimeZone = ""
	plan.Trips[0].OriginTimeZoneConfirmed = true
	if err := ValidateAcceptedPlan(plan); err != ErrAcceptedPlanInvalid {
		t.Fatalf("ValidateAcceptedPlan(confirmed blank zone) = %v, want ErrAcceptedPlanInvalid", err)
	}

	plan = syntheticAcceptedPlanFixture()
	firstPrerequisite := "milestone-002"
	secondPrerequisite := "milestone-001"
	plan.LongTermGoals[0].Milestones = []AcceptedPlanGoalMilestone{
		{ID: "milestone-001", Title: "First", Date: "2026-12-01", PrerequisiteID: &firstPrerequisite},
		{ID: "milestone-002", Title: "Second", Date: "2026-12-02", PrerequisiteID: &secondPrerequisite},
	}
	if err := ValidateAcceptedPlan(plan); err != ErrAcceptedPlanInvalid {
		t.Fatalf("ValidateAcceptedPlan(cyclic milestones) = %v, want ErrAcceptedPlanInvalid", err)
	}
}

func syntheticAcceptedPlanFixture() AcceptedPlan {
	return AcceptedPlan{
		SchemaVersion: AcceptedPlanSchemaVersion,
		PlanID:        "today-plan-001",
		WorkDate:      "2026-11-16",
		Origin:        "owner-entered",
		Goal: AcceptedPlanGoal{
			Name:             "Emergency cushion",
			TargetCents:      100000,
			SavedCents:       10000,
			DueDate:          "2027-06-01",
			CadenceDays:      14,
			PayPeriods:       []AcceptedPlanPayPeriod{{ID: "pay-001", Date: "2026-11-20", NetPayCents: 250000, ProtectedBillsCents: 120000, ProtectedEssentialsCents: 50000, CushionCents: 10000}},
			SelectedSchedule: "earlier",
		},
		Trips: []AcceptedPlanTrip{{
			ID: "trip-001", Mode: "personal", Title: "Synthetic visit", Origin: "Sample City", OriginTimeZone: "America/New_York",
			OriginTimeZoneConfirmed: true, Destination: "Example City", DestinationTimeZone: "America/Los_Angeles", DestinationTimeZoneConfirmed: true,
			Flight:  AcceptedPlanTripFlight{ReservationStatus: "not-booked", PlannedDepartureDate: "2026-12-05", DurationMinutes: 90},
			Hotel:   AcceptedPlanTripHotel{ReservationStatus: "not-booked"},
			Meeting: AcceptedPlanTripMeeting{Status: "tentative", ScheduledFormat: "in-person", ProposedFormat: "remote"},
		}},
		LongTermGoals: []AcceptedPlanLongTermGoal{{ID: "goal-001", Kind: "training", Title: "Complete a course", TargetDate: "2027-01-15"}},
		Decisions:     []AcceptedPlanDecision{{At: "2026-11-15T12:00:00Z", Action: "accepted", Note: "Owner accepted the synthetic plan."}},
	}
}
