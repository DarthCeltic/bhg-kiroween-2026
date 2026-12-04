package context

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestValidateHouseholdPlanRequiresMeaningfulTypedOwnerItem(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*HouseholdPlan)
		wantErr bool
	}{
		{name: "valid task and shift", mutate: func(*HouseholdPlan) {}},
		{name: "unsupported schema", mutate: func(plan *HouseholdPlan) { plan.SchemaVersion++ }, wantErr: true},
		{name: "invalid work date", mutate: func(plan *HouseholdPlan) { plan.WorkDate = "2026-02-30" }, wantErr: true},
		{name: "control characters are rejected", mutate: func(plan *HouseholdPlan) {
			plan.HouseholdTask.Title = "Recycling\n"
		}, wantErr: true},
		{name: "invalid UTF-8 is rejected", mutate: func(plan *HouseholdPlan) {
			plan.HouseholdTask.Title = string([]byte{0xff})
		}, wantErr: true},
		{name: "no complete meaningful item", mutate: func(plan *HouseholdPlan) {
			plan.HouseholdTask = HouseholdPlanTask{}
			plan.WeeklyShift = HouseholdPlanShift{Source: "not-set"}
			plan.HouseholdHandoff = HouseholdPlanHandoff{Title: "Pickup", Source: "owner-entered", Status: "open", Responsibility: "owner"}
		}, wantErr: true},
		{name: "bad shift duration", mutate: func(plan *HouseholdPlan) {
			plan.WeeklyShift.EndTime = plan.WeeklyShift.StartTime
		}, wantErr: true},
		{name: "synthetic example cannot become owner plan", mutate: func(plan *HouseholdPlan) {
			plan.WeeklyShift.Source = "synthetic-example"
		}, wantErr: true},
		{name: "agreement date must match handoff occurrence", mutate: func(plan *HouseholdPlan) {
			plan.HouseholdHandoff = confirmedHouseholdPlanHandoff("2026-11-18")
		}, wantErr: true},
		{name: "duplicate household task ids are rejected", mutate: func(plan *HouseholdPlan) {
			tasks := []HouseholdPlanTask{{ID: "same-task", Title: "Put recycling out", Date: "2026-11-16"}, {ID: "same-task", Title: "Return school form", Date: "2026-11-17"}}
			plan.HouseholdTasks = &tasks
		}, wantErr: true},
		{name: "legacy task projection must match the first stable task", mutate: func(plan *HouseholdPlan) {
			tasks := []HouseholdPlanTask{{ID: "recycling", Title: "Put recycling out", Date: "2026-11-16"}, {ID: "school-form", Title: "Return school form", Date: "2026-11-17"}}
			plan.HouseholdTasks = &tasks
			plan.HouseholdTask.Title = "Different task"
		}, wantErr: true},
		{name: "confirmed agreement matches next day", mutate: func(plan *HouseholdPlan) {
			plan.HouseholdHandoff = confirmedHouseholdPlanHandoff("2026-11-17")
		}},
		{name: "owner-confirmed agreement stays distinct from handoff record status", mutate: func(plan *HouseholdPlan) {
			handoff := confirmedHouseholdPlanHandoff("2026-11-17")
			handoff.Status = "open"
			plan.HouseholdHandoff = handoff
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			plan := validHouseholdPlanFixture()
			test.mutate(&plan)
			err := ValidateHouseholdPlan(plan)
			if test.wantErr && !errors.Is(err, ErrHouseholdPlanInvalid) {
				t.Fatalf("ValidateHouseholdPlan() error = %v, want ErrHouseholdPlanInvalid", err)
			}
			if !test.wantErr && err != nil {
				t.Fatalf("ValidateHouseholdPlan() error = %v, want nil", err)
			}
		})
	}
}

func TestHouseholdPlanDigestAndOwnerBindingAreStableAndOpaque(t *testing.T) {
	plan := validHouseholdPlanFixture()
	first, err := HouseholdPlanDigest(plan)
	if err != nil {
		t.Fatalf("HouseholdPlanDigest() error = %v", err)
	}
	second, err := HouseholdPlanDigest(plan)
	if err != nil || first != second || len(first) != 64 {
		t.Fatalf("HouseholdPlanDigest() = %q then %q, error %v; want stable SHA-256", first, second, err)
	}
	ownerID := "bhg-owner:synthetic-owner-id"
	binding := HouseholdPlanOwnerBinding(ownerID)
	if binding == "" || strings.Contains(binding, ownerID) || binding == HouseholdPlanOwnerBinding("bhg-owner:another-synthetic-owner") {
		t.Fatalf("HouseholdPlanOwnerBinding() = %q; want stable opaque owner-scoped digest", binding)
	}
	if HouseholdPlanOwnerBinding("") != "" {
		t.Fatal("HouseholdPlanOwnerBinding(empty) returned a binding")
	}
}

func TestLegacyHouseholdPlanWithoutTaskArrayRemainsReadable(t *testing.T) {
	plan := validHouseholdPlanFixture()
	plan.HouseholdTasks = nil
	encoded, err := json.Marshal(plan)
	if err != nil {
		t.Fatalf("json.Marshal(legacy plan): %v", err)
	}
	var restored HouseholdPlan
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatalf("json.Unmarshal(legacy plan): %v", err)
	}
	if err := ValidateHouseholdPlan(restored); err != nil {
		t.Fatalf("ValidateHouseholdPlan(legacy): %v", err)
	}
	if restored.HouseholdTasks != nil || restored.HouseholdTask.Title != plan.HouseholdTask.Title {
		t.Fatalf("legacy task was not preserved: %#v", restored)
	}
}

func validHouseholdPlanFixture() HouseholdPlan {
	tasks := []HouseholdPlanTask{
		{ID: "household-recycling", Title: "Put the recycling out", Date: "2026-11-16"},
		{ID: "household-school-form", Title: "Return school form", Date: "2026-11-17"},
	}
	return HouseholdPlan{
		SchemaVersion:  HouseholdPlanSchemaVersion,
		WorkDate:       "2026-11-16",
		HouseholdTask:  HouseholdPlanTask{Title: "Put the recycling out", Date: "2026-11-16"},
		HouseholdTasks: &tasks,
		WeeklyShift:    HouseholdPlanShift{Title: "Afternoon shift", StartTime: "15:00", EndTime: "16:00", Source: "owner-entered"},
		HouseholdHandoff: HouseholdPlanHandoff{
			Title: "Pickup", Time: "16:00", Place: "Community school", TravelMinutes: 15,
			Source: "owner-entered", Status: "open", Responsibility: "owner",
		},
	}
}

func confirmedHouseholdPlanHandoff(date string) HouseholdPlanHandoff {
	confirmed := date
	decisionAt := "2026-11-15T18:30:00Z"
	return HouseholdPlanHandoff{
		Title: "Pickup", Time: "16:00", NextDay: true, Place: "Community school", TravelMinutes: 15,
		Source: "owner-entered", Status: "closed", Responsibility: "other-adult-confirmed",
		ConfirmedForDate: &confirmed, LastDecision: "Owner recorded an agreement", LastDecisionAt: &decisionAt,
	}
}
