package api

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	planningSessionHandoffBodyLimit = 256 << 10
	planningSessionHandoffTTL       = 10 * time.Minute
	maxPlanningSessionHandoffs      = 32
)

var (
	planningSessionHandoffIDPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
	planningSessionDatePattern      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	planningSessionTimePattern      = regexp.MustCompile(`^\d{2}:\d{2}$`)
)

type planningSessionHandoffRequest struct {
	ConfirmedNonsensitive bool                           `json:"confirmed_nonsensitive"`
	WorkDate              string                         `json:"work_date"`
	HouseholdTasks        []planningSessionHouseholdTask `json:"household_tasks"`
	CalendarEvents        []planningSessionCalendarEvent `json:"calendar_events"`
	CalendarItems         []planningSessionCalendarItem  `json:"calendar_items"`
}

type planningSessionHouseholdTask struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Date  string `json:"date"`
	Done  bool   `json:"done"`
}

type planningSessionCalendarEvent struct {
	ID                    string `json:"id"`
	Title                 string `json:"title"`
	Location              string `json:"location"`
	StartsAt              string `json:"starts_at"`
	EndsAt                string `json:"ends_at"`
	SourceDigest          string `json:"source_digest"`
	UIDFingerprint        string `json:"uid_fingerprint"`
	Sequence              *int64 `json:"sequence"`
	Status                string `json:"status"`
	Recurring             bool   `json:"recurring"`
	Transparent           bool   `json:"transparent"`
	SourceProvider        string `json:"source_provider,omitempty"`
	StartDate             string `json:"start_date"`
	StartTime             string `json:"start_time"`
	TimeZone              string `json:"time_zone"`
	DurationMinutes       *int   `json:"duration_minutes"`
	EligibleForPlan       bool   `json:"eligible_for_plan"`
	PlanEligibilityReason string `json:"plan_eligibility_reason"`
}

type planningSessionCalendarItem struct {
	ID                       string `json:"id"`
	UIDFingerprint           string `json:"uid_fingerprint"`
	SourceDigest             string `json:"source_digest"`
	Sequence                 int    `json:"sequence"`
	Title                    string `json:"title"`
	Location                 string `json:"location"`
	Date                     string `json:"date"`
	Time                     string `json:"time"`
	TimeZone                 string `json:"time_zone"`
	ScheduledDate            string `json:"scheduled_date,omitempty"`
	ScheduledTime            string `json:"scheduled_time,omitempty"`
	DurationMinutes          *int   `json:"duration_minutes,omitempty"`
	EstimatedDurationMinutes *int   `json:"estimated_duration_minutes,omitempty"`
	PreviousPlanDate         string `json:"previous_plan_date,omitempty"`
	PreviousPlanTime         string `json:"previous_plan_time,omitempty"`
	SourceStatus             string `json:"source_status"`
	WithdrawalReason         string `json:"withdrawal_reason"`
	DateOnly                 bool   `json:"date_only,omitempty"`
	SourceProvider           string `json:"source_provider,omitempty"`
}

type planningSessionHandoffRecord struct {
	Payload   planningSessionHandoffRequest
	ExpiresAt time.Time
}

type planningSessionHandoffCreated struct {
	HandoffID string    `json:"handoff_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

type planningSessionHandoffConsumed struct {
	Handoff planningSessionHandoffRequest `json:"handoff"`
}

type planningSessionHandoffConsumeRequest struct {
	HandoffID string `json:"handoff_id"`
}

func (h *Handler) createPlanningSessionHandoff(w http.ResponseWriter, r *http.Request) {
	var request planningSessionHandoffRequest
	if !decodeStrictJSONLimit(w, r, &request, planningSessionHandoffBodyLimit) {
		return
	}
	if err := validatePlanningSessionHandoff(request); err != nil {
		writeError(w, http.StatusBadRequest, "review a bounded, nonsensitive session plan before sharing it with Continuity")
		return
	}
	identifier := make([]byte, 32)
	if _, err := rand.Read(identifier); err != nil {
		writeError(w, http.StatusServiceUnavailable, "the temporary session handoff could not be created")
		return
	}
	handoffID := hex.EncodeToString(identifier)
	for index := range identifier {
		identifier[index] = 0
	}
	expiresAt := time.Now().UTC().Add(planningSessionHandoffTTL)
	h.planningSessionHandoffMu.Lock()
	if h.planningSessionHandoffs == nil {
		h.planningSessionHandoffs = make(map[string]planningSessionHandoffRecord)
	}
	for key, record := range h.planningSessionHandoffs {
		if !time.Now().Before(record.ExpiresAt) {
			delete(h.planningSessionHandoffs, key)
		}
	}
	if len(h.planningSessionHandoffs) >= maxPlanningSessionHandoffs {
		h.planningSessionHandoffMu.Unlock()
		writeError(w, http.StatusTooManyRequests, "too many temporary plan shares are active; wait for one to expire or be received")
		return
	}
	h.planningSessionHandoffs[handoffID] = planningSessionHandoffRecord{Payload: request, ExpiresAt: expiresAt}
	h.planningSessionHandoffMu.Unlock()
	writeJSON(w, http.StatusCreated, planningSessionHandoffCreated{HandoffID: handoffID, ExpiresAt: expiresAt})
}

func (h *Handler) consumePlanningSessionHandoff(w http.ResponseWriter, r *http.Request) {
	var request planningSessionHandoffConsumeRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !planningSessionHandoffIDPattern.MatchString(request.HandoffID) {
		writeError(w, http.StatusBadRequest, "the temporary session plan reference is invalid")
		return
	}
	h.planningSessionHandoffMu.Lock()
	record, ok := h.planningSessionHandoffs[request.HandoffID]
	delete(h.planningSessionHandoffs, request.HandoffID)
	h.planningSessionHandoffMu.Unlock()
	if !ok || !time.Now().Before(record.ExpiresAt) {
		writeError(w, http.StatusNotFound, "the temporary session plan was already received or has expired")
		return
	}
	writeJSON(w, http.StatusOK, planningSessionHandoffConsumed{Handoff: record.Payload})
}

func validatePlanningSessionHandoff(request planningSessionHandoffRequest) error {
	if !request.ConfirmedNonsensitive || !validPlanningSessionDate(request.WorkDate) ||
		len(request.HouseholdTasks)+len(request.CalendarEvents) == 0 ||
		len(request.HouseholdTasks) > 100 || len(request.CalendarEvents) > 100 || len(request.CalendarItems) > 100 {
		return errors.New("planning session handoff is outside its explicit scope")
	}
	seenTasks := make(map[string]struct{}, len(request.HouseholdTasks))
	for _, task := range request.HouseholdTasks {
		if !validPlanningSessionID(task.ID, 128) || !validPlanningSessionText(task.Title, 140) || !validPlanningSessionDate(task.Date) {
			return errors.New("invalid household task")
		}
		if _, found := seenTasks[task.ID]; found {
			return errors.New("duplicate household task")
		}
		seenTasks[task.ID] = struct{}{}
	}
	seenEvents := make(map[string]struct{}, len(request.CalendarEvents))
	for _, event := range request.CalendarEvents {
		if !validPlanningSessionID(event.ID, 600) || !validPlanningSessionText(event.Title, 200) || !validPlanningSessionText(event.Location, 200) ||
			!validPlanningSessionText(event.StartsAt, 300) || !validPlanningSessionText(event.EndsAt, 300) || !isLowerDigest(event.SourceDigest) ||
			(event.UIDFingerprint != "" && !isLowerDigest(event.UIDFingerprint)) || !validCalendarSequence(event.Sequence) ||
			(event.Status != "confirmed" && event.Status != "tentative" && event.Status != "cancelled" && event.Status != "unknown") ||
			(event.SourceProvider != "" && event.SourceProvider != "google_calendar") ||
			(event.StartDate != "" && !validPlanningSessionDate(event.StartDate)) || !validPlanningSessionTime(event.StartTime) || !validPlanningSessionText(event.TimeZone, 100) ||
			!validPlanningSessionDuration(event.DurationMinutes) || !validPlanningSessionText(event.PlanEligibilityReason, 300) {
			return errors.New("invalid calendar event")
		}
		if _, found := seenEvents[event.ID]; found {
			return errors.New("duplicate calendar event")
		}
		seenEvents[event.ID] = struct{}{}
	}
	seenItems := make(map[string]struct{}, len(request.CalendarItems))
	for _, item := range request.CalendarItems {
		if !validPlanningSessionID(item.ID, 200) || !isLowerDigest(item.UIDFingerprint) || !isLowerDigest(item.SourceDigest) || item.Sequence < 0 || item.Sequence > 999_999_999 ||
			!validPlanningSessionText(item.Title, 200) || !validPlanningSessionText(item.Location, 200) || !validPlanningSessionDate(item.Date) || !validPlanningSessionTime(item.Time) ||
			!validPlanningSessionText(item.TimeZone, 100) || (item.ScheduledDate != "" && !validPlanningSessionDate(item.ScheduledDate)) || !validPlanningSessionTime(item.ScheduledTime) ||
			!validPlanningSessionDuration(item.DurationMinutes) || !validPlanningSessionDuration(item.EstimatedDurationMinutes) ||
			(item.PreviousPlanDate != "" && !validPlanningSessionDate(item.PreviousPlanDate)) || !validPlanningSessionTime(item.PreviousPlanTime) ||
			(item.DateOnly && (item.Time != "" || item.ScheduledTime != "")) ||
			(item.SourceStatus != "current" && item.SourceStatus != "withdrawn") || !validPlanningSessionText(item.WithdrawalReason, 300) ||
			(item.SourceProvider != "" && item.SourceProvider != "google_calendar") {
			return errors.New("invalid calendar plan item")
		}
		if _, found := seenItems[item.UIDFingerprint]; found {
			return errors.New("duplicate calendar plan item")
		}
		seenItems[item.UIDFingerprint] = struct{}{}
	}
	return nil
}

func validPlanningSessionDate(value string) bool {
	if !planningSessionDatePattern.MatchString(value) {
		return false
	}
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func validPlanningSessionTime(value string) bool {
	if value == "" {
		return true
	}
	if !planningSessionTimePattern.MatchString(value) {
		return false
	}
	parsed, err := time.Parse("15:04", value)
	return err == nil && parsed.Format("15:04") == value
}

func validPlanningSessionText(value string, maximum int) bool {
	if len(value) > maximum*4 || !utf8.ValidString(value) {
		return false
	}
	if len([]rune(value)) > maximum {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}

func validPlanningSessionID(value string, maximum int) bool {
	if value == "" || len(value) > maximum || strings.TrimSpace(value) != value || !utf8.ValidString(value) {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}

func validCalendarSequence(value *int64) bool {
	return value == nil || *value >= 0 && *value <= 999_999_999
}

func validPlanningSessionDuration(value *int) bool {
	return value == nil || *value >= 1 && *value <= 1440
}

func isLowerDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return false
		}
	}
	return true
}
