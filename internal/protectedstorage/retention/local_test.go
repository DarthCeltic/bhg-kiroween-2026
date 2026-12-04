package retention

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestPlanLocalBackupsKeepsDailyWeeklyAndMonthlyRestorePoints(t *testing.T) {
	t.Parallel()
	backups := make([]Backup, 0, 60)
	start := time.Date(2026, time.September, 21, 12, 0, 0, 0, time.UTC)
	for age := 59; age >= 0; age-- {
		createdAt := start.AddDate(0, 0, age)
		backups = append(backups, Backup{ID: createdAt.Format("20060102"), CreatedAt: createdAt, Verified: true})
	}

	plan, err := PlanLocalBackups(backups)
	if err != nil {
		t.Fatalf("PlanLocalBackups(60 verified daily snapshots) error = %v, want nil", err)
	}
	if got, wantMaximum := len(plan.KeepIDs), DailyRestorePoints+WeeklyRestorePoints+MonthlyRestorePoints; got > wantMaximum {
		t.Errorf("PlanLocalBackups(60 verified daily snapshots) retained %d backups, want at most %d", got, wantMaximum)
	}
	if len(plan.KeepIDs)+len(plan.DeleteIDs) != len(backups) {
		t.Errorf("PlanLocalBackups(60 verified daily snapshots) accounted for %d backups, want %d", len(plan.KeepIDs)+len(plan.DeleteIDs), len(backups))
	}
	if len(plan.KeepIDs) == 0 || plan.KeepIDs[0] != backups[0].ID {
		t.Errorf("PlanLocalBackups(60 verified daily snapshots) newest restore point = %v, want %q retained", plan.KeepIDs, backups[0].ID)
	}
	for _, id := range plan.KeepIDs {
		if id == backups[len(backups)-1].ID {
			t.Errorf("PlanLocalBackups(60 verified daily snapshots) retained oldest restore point %q, want it expired", id)
		}
	}
}

func TestPlanLocalBackupsKeepsNewestCopyInEachPeriod(t *testing.T) {
	t.Parallel()
	first := time.Date(2026, time.November, 19, 8, 0, 0, 0, time.UTC)
	backups := []Backup{
		{ID: "same-day-old", CreatedAt: first.Add(-time.Hour), Verified: true},
		{ID: "same-day-new", CreatedAt: first, Verified: true},
		{ID: "prior-day", CreatedAt: first.AddDate(0, 0, -1), Verified: true},
	}
	plan, err := PlanLocalBackups(backups)
	if err != nil {
		t.Fatalf("PlanLocalBackups(same-day snapshots) error = %v, want nil", err)
	}
	if len(plan.KeepIDs) != 2 || plan.KeepIDs[0] != "same-day-new" || plan.KeepIDs[1] != "prior-day" {
		t.Errorf("PlanLocalBackups(same-day snapshots) keep IDs = %v, want [same-day-new prior-day]", plan.KeepIDs)
	}
	if len(plan.DeleteIDs) != 1 || plan.DeleteIDs[0] != "same-day-old" {
		t.Errorf("PlanLocalBackups(same-day snapshots) delete IDs = %v, want [same-day-old]", plan.DeleteIDs)
	}
}

func TestPlanLocalBackupsRefusesUnverifiedOrInvalidInventory(t *testing.T) {
	t.Parallel()
	createdAt := time.Date(2026, time.November, 19, 8, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name    string
		backups []Backup
		want    error
	}{
		{name: "unverified", backups: []Backup{{ID: "b1", CreatedAt: createdAt, Verified: true}, {ID: "b2", CreatedAt: createdAt.AddDate(0, 0, -1)}}, want: ErrInventoryUnverified},
		{name: "empty id", backups: []Backup{{CreatedAt: createdAt, Verified: true}}, want: ErrInventoryInvalid},
		{name: "zero timestamp", backups: []Backup{{ID: "b1", Verified: true}}, want: ErrInventoryInvalid},
		{name: "duplicate id", backups: []Backup{{ID: "b1", CreatedAt: createdAt, Verified: true}, {ID: "b1", CreatedAt: createdAt.AddDate(0, 0, -1), Verified: true}}, want: ErrInventoryInvalid},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := PlanLocalBackups(test.backups)
			if !errors.Is(err, test.want) {
				t.Fatalf("PlanLocalBackups(%s inventory) error = %v, want %v", test.name, err, test.want)
			}
			if len(got.KeepIDs) != 0 || len(got.DeleteIDs) != 0 {
				t.Errorf("PlanLocalBackups(%s inventory) plan = %+v, want no partial keep/delete plan", test.name, got)
			}
		})
	}
}

func TestPlanLocalBackupsUsesUTCPeriodsAndDeterministicTieBreak(t *testing.T) {
	t.Parallel()
	first := time.Date(2026, time.November, 1, 0, 30, 0, 0, time.FixedZone("west", -1*60*60))
	second := time.Date(2026, time.November, 2, 0, 30, 0, 0, time.FixedZone("east", 1*60*60))
	plan, err := PlanLocalBackups([]Backup{
		{ID: "utc-latest", CreatedAt: second, Verified: true},
		{ID: "utc-earlier", CreatedAt: first, Verified: true},
	})
	if err != nil {
		t.Fatalf("PlanLocalBackups(UTC boundary snapshots) error = %v, want nil", err)
	}
	if len(plan.KeepIDs) != 1 || plan.KeepIDs[0] != "utc-latest" || len(plan.DeleteIDs) != 1 || plan.DeleteIDs[0] != "utc-earlier" {
		t.Errorf("PlanLocalBackups(UTC boundary snapshots) = {keep:%v delete:%v}, want {keep:[utc-latest] delete:[utc-earlier]}", plan.KeepIDs, plan.DeleteIDs)
	}
}

func ExamplePlanLocalBackups() {
	createdAt := time.Date(2026, time.November, 19, 12, 0, 0, 0, time.UTC)
	plan, _ := PlanLocalBackups([]Backup{{ID: "latest", CreatedAt: createdAt, Verified: true}})
	fmt.Println(plan.KeepIDs)
	// Output: [latest]
}
