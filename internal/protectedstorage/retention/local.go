// Package retention selects verified local restore points without accessing
// the filesystem. Callers must validate the complete managed inventory before
// applying the returned deletion plan.
package retention

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

const (
	DailyRestorePoints   = 7
	WeeklyRestorePoints  = 4
	MonthlyRestorePoints = 3
)

var (
	ErrInventoryInvalid    = errors.New("local backup inventory is invalid")
	ErrInventoryUnverified = errors.New("local backup inventory contains an unavailable or unverified copy")
)

// Backup is the minimum metadata needed to select restore points. A backup is
// eligible for pruning only after its encrypted bytes and database readback
// have been verified by the storage owner.
type Backup struct {
	ID        string
	CreatedAt time.Time
	Verified  bool
}

// Plan contains deterministic newest-first IDs. Every backup must be verified
// before PlanLocalBackups returns a deletion candidate.
type Plan struct {
	KeepIDs   []string
	DeleteIDs []string
}

// PlanLocalBackups keeps the newest snapshot from each of the seven most
// recent UTC dates, four most recent ISO weeks, and three most recent months.
// Duplicate restore points are retained only once. An invalid or unverified
// inventory returns no partial deletion plan.
func PlanLocalBackups(backups []Backup) (Plan, error) {
	ordered := append([]Backup(nil), backups...)
	seen := make(map[string]struct{}, len(ordered))
	for _, backup := range ordered {
		if backup.ID == "" || backup.CreatedAt.IsZero() {
			return Plan{}, ErrInventoryInvalid
		}
		if _, exists := seen[backup.ID]; exists {
			return Plan{}, fmt.Errorf("%w: duplicate backup id", ErrInventoryInvalid)
		}
		seen[backup.ID] = struct{}{}
		if !backup.Verified {
			return Plan{}, ErrInventoryUnverified
		}
	}
	sort.Slice(ordered, func(left, right int) bool {
		if ordered[left].CreatedAt.Equal(ordered[right].CreatedAt) {
			return ordered[left].ID < ordered[right].ID
		}
		return ordered[left].CreatedAt.After(ordered[right].CreatedAt)
	})

	keep := make(map[string]struct{}, DailyRestorePoints+WeeklyRestorePoints+MonthlyRestorePoints)
	selectPeriods(ordered, keep, DailyRestorePoints, func(createdAt time.Time) string {
		return createdAt.UTC().Format("2006-01-02")
	})
	selectPeriods(ordered, keep, WeeklyRestorePoints, func(createdAt time.Time) string {
		year, week := createdAt.UTC().ISOWeek()
		return fmt.Sprintf("%04d-W%02d", year, week)
	})
	selectPeriods(ordered, keep, MonthlyRestorePoints, func(createdAt time.Time) string {
		return createdAt.UTC().Format("2006-01")
	})

	plan := Plan{KeepIDs: make([]string, 0, len(keep)), DeleteIDs: make([]string, 0, len(ordered)-len(keep))}
	for _, backup := range ordered {
		if _, retain := keep[backup.ID]; retain {
			plan.KeepIDs = append(plan.KeepIDs, backup.ID)
		} else {
			plan.DeleteIDs = append(plan.DeleteIDs, backup.ID)
		}
	}
	return plan, nil
}

func selectPeriods(backups []Backup, keep map[string]struct{}, limit int, period func(time.Time) string) {
	seenPeriods := make(map[string]struct{}, limit)
	for _, backup := range backups {
		key := period(backup.CreatedAt)
		if _, exists := seenPeriods[key]; exists {
			continue
		}
		if len(seenPeriods) == limit {
			return
		}
		seenPeriods[key] = struct{}{}
		keep[backup.ID] = struct{}{}
	}
}
