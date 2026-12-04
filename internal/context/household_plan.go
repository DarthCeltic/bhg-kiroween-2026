package context

import (
	stdcontext "context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const HouseholdPlanSchemaVersion = 1

var (
	ErrHouseholdPlanInvalid          = errors.New("household plan is invalid")
	ErrHouseholdPlanUnavailable      = errors.New("household plan repository is unavailable")
	ErrHouseholdPlanCorrupt          = errors.New("household plan repository is corrupt or unsupported")
	ErrHouseholdPlanStale            = errors.New("household plan store or plan revision changed")
	ErrHouseholdPlanStoreMismatch    = errors.New("household plan store identity changed")
	ErrHouseholdPlanOwnerMismatch    = errors.New("household plan owner binding changed")
	ErrHouseholdPlanReadbackMismatch = errors.New("household plan readback did not match the committed write")
	ErrHouseholdPlanUpgradeRequired  = errors.New("saved household tasks require a current client before this plan can be saved")
)

// HouseholdPlan stores only the typed household task, recurring shift, and
// date-scoped handoff needed by the weekly planning feature. It is not a
// generic Continuity note and contains no provider account data.
type HouseholdPlan struct {
	SchemaVersion    int                  `json:"schema_version"`
	WorkDate         string               `json:"work_date"`
	HouseholdTask    HouseholdPlanTask    `json:"household_task"`
	HouseholdTasks   *[]HouseholdPlanTask `json:"household_tasks,omitempty"`
	WeeklyShift      HouseholdPlanShift   `json:"weekly_shift"`
	HouseholdHandoff HouseholdPlanHandoff `json:"household_handoff"`
}

type HouseholdPlanTask struct {
	ID    string `json:"id,omitempty"`
	Title string `json:"title"`
	Date  string `json:"date"`
	Done  bool   `json:"done"`
}

type HouseholdPlanShift struct {
	Title      string `json:"title"`
	StartTime  string `json:"start_time"`
	EndTime    string `json:"end_time"`
	EndNextDay bool   `json:"end_next_day"`
	Source     string `json:"source"`
}

type HouseholdPlanHandoff struct {
	Title            string  `json:"title"`
	Time             string  `json:"time"`
	NextDay          bool    `json:"next_day"`
	Place            string  `json:"place"`
	TravelMinutes    int     `json:"travel_minutes"`
	Source           string  `json:"source"`
	Status           string  `json:"status"`
	Responsibility   string  `json:"responsibility"`
	ConfirmedForDate *string `json:"confirmed_for_date"`
	LastDecision     string  `json:"last_decision"`
	LastDecisionAt   *string `json:"last_decision_at"`
}

// HouseholdPlanSnapshot binds one typed plan read to its authenticated owner,
// store identity, store revision, plan revision, and canonical content digest.
// OwnerBinding is a one-way digest; the raw service owner ID is never returned.
type HouseholdPlanSnapshot struct {
	OwnerBinding      string         `json:"owner_binding"`
	StoreID           string         `json:"store_id"`
	StoreRevision     uint64         `json:"store_revision"`
	PlanStoreRevision uint64         `json:"plan_store_revision"`
	PlanRevision      uint64         `json:"plan_revision"`
	Digest            string         `json:"digest,omitempty"`
	Plan              *HouseholdPlan `json:"plan,omitempty"`
}

// HouseholdPlanReadbackReceipt is returned only after the repository re-reads
// the committed row and verifies every binding and the canonical plan digest.
type HouseholdPlanReadbackReceipt struct {
	OwnerBinding           string `json:"owner_binding"`
	StoreID                string `json:"store_id"`
	CommittedStoreRevision uint64 `json:"committed_store_revision"`
	PlanRevision           uint64 `json:"plan_revision"`
	Digest                 string `json:"digest"`
}

type HouseholdPlanWriteResult struct {
	Snapshot HouseholdPlanSnapshot        `json:"snapshot"`
	Receipt  HouseholdPlanReadbackReceipt `json:"receipt"`
}

// HouseholdPlanRepository exposes an owner-bound plan handle. Implementations
// derive that binding from a service-authenticated owner session, never from
// caller-controlled plan fields.
type HouseholdPlanRepository interface {
	Snapshot(stdcontext.Context) (HouseholdPlanSnapshot, error)
	Save(stdcontext.Context, string, uint64, uint64, HouseholdPlan) (HouseholdPlanWriteResult, error)
}

// HouseholdPlanOwnerBinding returns a one-way identifier suitable for a
// receipt. An empty service identity has no valid binding.
func HouseholdPlanOwnerBinding(ownerID string) string {
	if strings.TrimSpace(ownerID) == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(ownerID))
	return "owner:" + hex.EncodeToString(digest[:])
}

// HouseholdPlanDigest hashes the canonical JSON representation of a validated
// typed plan. Struct field order is fixed by this versioned contract.
func HouseholdPlanDigest(plan HouseholdPlan) (string, error) {
	if err := ValidateHouseholdPlan(plan); err != nil {
		return "", err
	}
	payload, err := json.Marshal(plan)
	if err != nil {
		return "", fmt.Errorf("%w: encode canonical household plan: %v", ErrHouseholdPlanInvalid, err)
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]), nil
}

// ValidateHouseholdPlan accepts only an owner-authored, meaningful household
// item. Partial fields may remain in the plan, but a partial handoff by itself
// cannot become an accepted plan or transfer responsibility.
func ValidateHouseholdPlan(plan HouseholdPlan) error {
	if plan.SchemaVersion != HouseholdPlanSchemaVersion || !validHouseholdPlanDate(plan.WorkDate) {
		return ErrHouseholdPlanInvalid
	}
	if !validHouseholdPlanText(plan.HouseholdTask.Title, 140) || !validOptionalHouseholdPlanDate(plan.HouseholdTask.Date) {
		return ErrHouseholdPlanInvalid
	}
	if plan.HouseholdTask.Done && strings.TrimSpace(plan.HouseholdTask.Title) == "" {
		return ErrHouseholdPlanInvalid
	}

	shift, err := validateHouseholdPlanShift(plan.WeeklyShift)
	if err != nil {
		return err
	}
	handoff, err := validateHouseholdPlanHandoff(plan.WorkDate, plan.HouseholdHandoff)
	if err != nil {
		return err
	}
	meaningfulTask := strings.TrimSpace(plan.HouseholdTask.Title) != "" && validHouseholdPlanDate(plan.HouseholdTask.Date)
	if plan.HouseholdTasks != nil {
		if len(*plan.HouseholdTasks) > 100 || plan.HouseholdTask.ID != "" {
			return ErrHouseholdPlanInvalid
		}
		meaningfulTask = false
		seenTaskIDs := make(map[string]struct{}, len(*plan.HouseholdTasks))
		for _, task := range *plan.HouseholdTasks {
			if !validHouseholdPlanTask(task, true) {
				return ErrHouseholdPlanInvalid
			}
			if _, exists := seenTaskIDs[task.ID]; exists {
				return ErrHouseholdPlanInvalid
			}
			seenTaskIDs[task.ID] = struct{}{}
			meaningfulTask = meaningfulTask || strings.TrimSpace(task.Title) != ""
		}
		if len(*plan.HouseholdTasks) == 0 {
			if plan.HouseholdTask.Title != "" || plan.HouseholdTask.Date != "" || plan.HouseholdTask.Done {
				return ErrHouseholdPlanInvalid
			}
		} else {
			first := (*plan.HouseholdTasks)[0]
			if first.Title != plan.HouseholdTask.Title || first.Date != plan.HouseholdTask.Date || first.Done != plan.HouseholdTask.Done {
				return ErrHouseholdPlanInvalid
			}
		}
	} else if !validHouseholdPlanTask(plan.HouseholdTask, false) {
		return ErrHouseholdPlanInvalid
	}
	if !meaningfulTask && !shift && !handoff {
		return ErrHouseholdPlanInvalid
	}
	return nil
}

func validHouseholdPlanTask(task HouseholdPlanTask, requireID bool) bool {
	validDate := validHouseholdPlanDate(task.Date)
	if !requireID && task.Date == "" {
		validDate = true
	}
	if !validHouseholdPlanText(task.Title, 140) || !validDate || task.Done && strings.TrimSpace(task.Title) == "" {
		return false
	}
	if requireID {
		if task.ID == "" || len(task.ID) > 120 || !validHouseholdPlanText(task.ID, 120) ||
			!(task.ID[0] >= 'a' && task.ID[0] <= 'z' || task.ID[0] >= 'A' && task.ID[0] <= 'Z' || task.ID[0] >= '0' && task.ID[0] <= '9') {
			return false
		}
		for _, character := range task.ID {
			if !(character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || character >= '0' && character <= '9' || strings.ContainsRune("._:-", character)) {
				return false
			}
		}
	} else if task.ID != "" {
		return false
	}
	return true
}

func validateHouseholdPlanShift(shift HouseholdPlanShift) (bool, error) {
	if !validHouseholdPlanText(shift.Title, 100) || !validOptionalHouseholdPlanTime(shift.StartTime) || !validOptionalHouseholdPlanTime(shift.EndTime) ||
		!oneOfHouseholdPlan(shift.Source, "not-set", "owner-entered") {
		return false, ErrHouseholdPlanInvalid
	}
	startSet := shift.StartTime != ""
	endSet := shift.EndTime != ""
	titleSet := strings.TrimSpace(shift.Title) != ""
	if shift.EndNextDay && !startSet {
		return false, ErrHouseholdPlanInvalid
	}
	if titleSet || startSet || endSet {
		if shift.Source != "owner-entered" {
			return false, ErrHouseholdPlanInvalid
		}
	}
	if startSet != endSet || (startSet && !titleSet) {
		return false, ErrHouseholdPlanInvalid
	}
	if !startSet {
		return false, nil
	}
	start, _ := time.Parse("15:04", shift.StartTime)
	end, _ := time.Parse("15:04", shift.EndTime)
	startMinutes := start.Hour()*60 + start.Minute()
	endMinutes := end.Hour()*60 + end.Minute()
	if shift.EndNextDay {
		endMinutes += 24 * 60
	}
	if endMinutes <= startMinutes || endMinutes-startMinutes >= 24*60 {
		return false, ErrHouseholdPlanInvalid
	}
	return true, nil
}

func validateHouseholdPlanHandoff(workDate string, handoff HouseholdPlanHandoff) (bool, error) {
	if !validHouseholdPlanText(handoff.Title, 100) || !validHouseholdPlanText(handoff.Place, 160) || handoff.TravelMinutes < 0 || handoff.TravelMinutes > 180 ||
		!validOptionalHouseholdPlanTime(handoff.Time) || !oneOfHouseholdPlan(handoff.Source, "not-set", "owner-entered") ||
		!oneOfHouseholdPlan(handoff.Status, "open", "closed") || !oneOfHouseholdPlan(handoff.Responsibility, "owner", "other-adult-confirmed") ||
		!validHouseholdPlanText(handoff.LastDecision, 250) {
		return false, ErrHouseholdPlanInvalid
	}
	if handoff.LastDecisionAt != nil {
		if _, err := time.Parse(time.RFC3339Nano, *handoff.LastDecisionAt); err != nil {
			return false, ErrHouseholdPlanInvalid
		}
	}
	if handoff.ConfirmedForDate != nil && !validHouseholdPlanDate(*handoff.ConfirmedForDate) {
		return false, ErrHouseholdPlanInvalid
	}
	fieldsSet := strings.TrimSpace(handoff.Title) != "" || handoff.Time != "" || strings.TrimSpace(handoff.Place) != ""
	if fieldsSet && handoff.Source != "owner-entered" {
		return false, ErrHouseholdPlanInvalid
	}
	complete := strings.TrimSpace(handoff.Title) != "" && handoff.Time != "" && strings.TrimSpace(handoff.Place) != ""
	if handoff.Responsibility == "owner" {
		if handoff.ConfirmedForDate != nil {
			return false, ErrHouseholdPlanInvalid
		}
	} else {
		if !complete || handoff.ConfirmedForDate == nil || handoff.LastDecision == "" || handoff.LastDecisionAt == nil {
			return false, ErrHouseholdPlanInvalid
		}
		wantDate, err := householdHandoffDate(workDate, handoff.NextDay)
		if err != nil || *handoff.ConfirmedForDate != wantDate {
			return false, ErrHouseholdPlanInvalid
		}
	}
	return complete, nil
}

func householdHandoffDate(workDate string, nextDay bool) (string, error) {
	date, err := time.Parse("2006-01-02", workDate)
	if err != nil {
		return "", err
	}
	if nextDay {
		date = date.AddDate(0, 0, 1)
	}
	return date.Format("2006-01-02"), nil
}

func validHouseholdPlanDate(value string) bool {
	if value == "" {
		return false
	}
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func validOptionalHouseholdPlanDate(value string) bool {
	return value == "" || validHouseholdPlanDate(value)
}

func validHouseholdPlanTime(value string) bool {
	if len(value) != 5 {
		return false
	}
	parsed, err := time.Parse("15:04", value)
	return err == nil && parsed.Format("15:04") == value
}

func validOptionalHouseholdPlanTime(value string) bool {
	return value == "" || validHouseholdPlanTime(value)
}

func validHouseholdPlanText(value string, maxRunes int) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > maxRunes {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}

func oneOfHouseholdPlan(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}
