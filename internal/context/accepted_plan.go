package context

import (
	stdcontext "context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata"
)

const (
	AcceptedPlanSchemaVersion         = 1
	AcceptedPlanProposalSchemaVersion = 1
	maxAcceptedPlanCents              = int64(1<<53 - 1)
)

// AcceptedPlanHistoryLimit is the maximum number of owner-visible revisions
// retained in the local accepted-plan history.
const AcceptedPlanHistoryLimit = 20

var (
	ErrAcceptedPlanInvalid          = errors.New("accepted plan is invalid")
	ErrAcceptedPlanUnavailable      = errors.New("accepted plan repository is unavailable")
	ErrAcceptedPlanCorrupt          = errors.New("accepted plan repository is corrupt or unsupported")
	ErrAcceptedPlanStale            = errors.New("accepted plan store or revision changed")
	ErrAcceptedPlanStoreMismatch    = errors.New("accepted plan store identity changed")
	ErrAcceptedPlanOwnerMismatch    = errors.New("accepted plan owner binding changed")
	ErrAcceptedPlanReadbackMismatch = errors.New("accepted plan readback did not match the committed write")
	ErrAcceptedPlanProposalInvalid  = errors.New("accepted plan proposal is invalid")
)

var acceptedPlanTokenPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
var acceptedPlanDigestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

// AcceptedPlan contains the savings, trip, and long-term-goal slice of one
// owner-accepted Today plan. Household fields remain in the existing typed
// household contract. Source references contain identifiers and digests only;
// source text is stored by the separate source repository.
type AcceptedPlan struct {
	SchemaVersion int                           `json:"schema_version"`
	PlanID        string                        `json:"plan_id"`
	WorkDate      string                        `json:"work_date"`
	Origin        string                        `json:"origin"`
	Goal          AcceptedPlanGoal              `json:"goal"`
	Trips         []AcceptedPlanTrip            `json:"trips"`
	LongTermGoals []AcceptedPlanLongTermGoal    `json:"long_term_goals"`
	Progress      []AcceptedPlanProgressEvent   `json:"progress_events"`
	Decisions     []AcceptedPlanDecision        `json:"decisions"`
	SourceRefs    []AcceptedPlanSourceReference `json:"source_refs"`
}

type AcceptedPlanGoal struct {
	Name             string                  `json:"name"`
	TargetCents      int64                   `json:"target_cents"`
	SavedCents       int64                   `json:"saved_cents"`
	DueDate          string                  `json:"due_date"`
	CadenceDays      int                     `json:"cadence_days"`
	PayPeriods       []AcceptedPlanPayPeriod `json:"pay_periods"`
	SelectedSchedule string                  `json:"selected_schedule"`
}

type AcceptedPlanPayPeriod struct {
	ID                       string `json:"id"`
	Date                     string `json:"date"`
	NetPayCents              int64  `json:"net_pay_cents"`
	ProtectedBillsCents      int64  `json:"protected_bills_cents"`
	ProtectedEssentialsCents int64  `json:"protected_essentials_cents"`
	CushionCents             int64  `json:"cushion_cents"`
}

type AcceptedPlanTrip struct {
	ID                           string                   `json:"id"`
	Mode                         string                   `json:"mode"`
	Title                        string                   `json:"title"`
	Origin                       string                   `json:"origin"`
	OriginTimeZone               string                   `json:"origin_time_zone"`
	OriginTimeZoneConfirmed      bool                     `json:"origin_time_zone_confirmed"`
	Destination                  string                   `json:"destination"`
	DestinationTimeZone          string                   `json:"destination_time_zone"`
	DestinationTimeZoneConfirmed bool                     `json:"destination_time_zone_confirmed"`
	Flight                       AcceptedPlanTripFlight   `json:"flight"`
	Hotel                        AcceptedPlanTripHotel    `json:"hotel"`
	Meeting                      AcceptedPlanTripMeeting  `json:"meeting"`
	Funding                      AcceptedPlanTripFunding  `json:"funding"`
	FollowUp                     AcceptedPlanTripFollowUp `json:"follow_up"`
}

type AcceptedPlanTripFlight struct {
	ReservationStatus    string `json:"reservation_status"`
	BookedDepartureDate  string `json:"booked_departure_date"`
	BookedDepartureTime  string `json:"booked_departure_time"`
	PlannedDepartureDate string `json:"planned_departure_date"`
	PlannedDepartureTime string `json:"planned_departure_time"`
	DurationMinutes      int    `json:"duration_minutes"`
}

type AcceptedPlanTripHotel struct {
	ReservationStatus    string `json:"reservation_status"`
	Name                 string `json:"name"`
	ScheduledCheckInDate string `json:"scheduled_check_in_date"`
	ScheduledCheckInTime string `json:"scheduled_check_in_time"`
	ProposedCheckInDate  string `json:"proposed_check_in_date"`
	ProposedCheckInTime  string `json:"proposed_check_in_time"`
}

type AcceptedPlanTripMeeting struct {
	Status          string `json:"status"`
	Title           string `json:"title"`
	ScheduledDate   string `json:"scheduled_date"`
	ScheduledTime   string `json:"scheduled_time"`
	ProposedDate    string `json:"proposed_date"`
	ProposedTime    string `json:"proposed_time"`
	DurationMinutes int    `json:"duration_minutes"`
	ScheduledFormat string `json:"scheduled_format"`
	ProposedFormat  string `json:"proposed_format"`
}

type AcceptedPlanTripFunding struct {
	FareCents   int64  `json:"fare_cents"`
	HotelCents  int64  `json:"hotel_cents"`
	GroundCents int64  `json:"ground_cents"`
	SavedCents  int64  `json:"saved_cents"`
	DueDate     string `json:"due_date"`
}

type AcceptedPlanTripFollowUp struct {
	TaskAdded bool   `json:"task_added"`
	TaskTitle string `json:"task_title"`
}

type AcceptedPlanLongTermGoal struct {
	ID         string                      `json:"id"`
	Kind       string                      `json:"kind"`
	Title      string                      `json:"title"`
	TargetDate string                      `json:"target_date"`
	SourceNote string                      `json:"source_note"`
	Milestones []AcceptedPlanGoalMilestone `json:"milestones"`
}

type AcceptedPlanGoalMilestone struct {
	ID             string  `json:"id"`
	Title          string  `json:"title"`
	Date           string  `json:"date"`
	PrerequisiteID *string `json:"prerequisite_id"`
	Done           bool    `json:"done"`
}

type AcceptedPlanProgressEvent struct {
	EventID     string `json:"event_id"`
	AmountCents int64  `json:"amount_cents"`
	Date        string `json:"date"`
	Source      string `json:"source"`
}

type AcceptedPlanDecision struct {
	At     string `json:"at"`
	Action string `json:"action"`
	Note   string `json:"note"`
}

type AcceptedPlanSourceReference struct {
	SourceID         string `json:"source_id"`
	Version          uint64 `json:"version"`
	SHA256           string `json:"sha256"`
	SpanID           string `json:"span_id,omitempty"`
	AssertionID      string `json:"assertion_id,omitempty"`
	AssertionVersion uint64 `json:"assertion_version,omitempty"`
}

// AcceptedPlanRevision contains one immutable accepted-plan revision from the
// service store. History is ordered newest first and limited to the latest 20.
type AcceptedPlanRevision struct {
	PlanRevision  uint64       `json:"plan_revision"`
	StoreRevision uint64       `json:"store_revision"`
	RecordedAt    string       `json:"recorded_at"`
	Digest        string       `json:"digest"`
	Plan          AcceptedPlan `json:"plan"`
}

// AcceptedPlanProposal is the current owner-reviewed draft or proposal stored
// separately from accepted-plan history. Its base revision binds it to the
// accepted plan the owner reviewed.
type AcceptedPlanProposal struct {
	SchemaVersion    int          `json:"schema_version"`
	PlanID           string       `json:"plan_id"`
	BasePlanRevision uint64       `json:"base_plan_revision"`
	Reason           string       `json:"reason"`
	Plan             AcceptedPlan `json:"plan"`
}

type AcceptedPlanProposalRevision struct {
	Status           string               `json:"status"`
	ProposalRevision uint64               `json:"proposal_revision"`
	StoreRevision    uint64               `json:"store_revision"`
	BasePlanRevision uint64               `json:"base_plan_revision"`
	RecordedAt       string               `json:"recorded_at"`
	Digest           string               `json:"digest"`
	Proposal         AcceptedPlanProposal `json:"proposal"`
}

type AcceptedPlanProposalReadbackReceipt struct {
	OwnerBinding           string `json:"owner_binding"`
	StoreID                string `json:"store_id"`
	PlanID                 string `json:"plan_id"`
	CommittedStoreRevision uint64 `json:"committed_store_revision"`
	PlanRevision           uint64 `json:"plan_revision"`
	ProposalRevision       uint64 `json:"proposal_revision"`
	BasePlanRevision       uint64 `json:"base_plan_revision"`
	Digest                 string `json:"digest"`
	RecordedAt             string `json:"recorded_at"`
}

type AcceptedPlanProposalWriteResult struct {
	Snapshot AcceptedPlanSnapshot                `json:"snapshot"`
	Receipt  AcceptedPlanProposalReadbackReceipt `json:"receipt"`
}

type AcceptedPlanSnapshot struct {
	OwnerBinding      string                        `json:"owner_binding"`
	StoreID           string                        `json:"store_id"`
	StoreRevision     uint64                        `json:"store_revision"`
	PlanStoreRevision uint64                        `json:"plan_store_revision"`
	PlanRevision      uint64                        `json:"plan_revision"`
	Digest            string                        `json:"digest,omitempty"`
	Current           *AcceptedPlan                 `json:"current,omitempty"`
	Proposal          *AcceptedPlanProposalRevision `json:"proposal,omitempty"`
	History           []AcceptedPlanRevision        `json:"history"`
}

type AcceptedPlanReadbackReceipt struct {
	OwnerBinding           string `json:"owner_binding"`
	StoreID                string `json:"store_id"`
	PlanID                 string `json:"plan_id"`
	CommittedStoreRevision uint64 `json:"committed_store_revision"`
	PlanRevision           uint64 `json:"plan_revision"`
	Digest                 string `json:"digest"`
	RecordedAt             string `json:"recorded_at"`
}

type AcceptedPlanWriteResult struct {
	Snapshot AcceptedPlanSnapshot        `json:"snapshot"`
	Receipt  AcceptedPlanReadbackReceipt `json:"receipt"`
}

type AcceptedPlanForgetResult struct {
	OwnerBinding       string `json:"owner_binding"`
	StoreID            string `json:"store_id"`
	PlanID             string `json:"plan_id"`
	StoreRevision      uint64 `json:"store_revision"`
	RemovedRevisions   int    `json:"removed_revisions"`
	RemovedProposal    bool   `json:"removed_proposal"`
	RemovedFromCurrent bool   `json:"removed_from_current_store"`
	BackupsInspected   bool   `json:"backups_inspected"`
	Complete           bool   `json:"complete"`
}

// AcceptedPlanRepository binds revisions and scoped forget to one service
// authenticated owner and one private-store identity.
type AcceptedPlanRepository interface {
	Snapshot(stdcontext.Context) (AcceptedPlanSnapshot, error)
	Save(stdcontext.Context, string, uint64, uint64, AcceptedPlan) (AcceptedPlanWriteResult, error)
	SaveProposal(stdcontext.Context, string, uint64, uint64, uint64, AcceptedPlanProposal) (AcceptedPlanProposalWriteResult, error)
	Forget(stdcontext.Context, string, string, uint64, uint64) (AcceptedPlanForgetResult, error)
}

// AcceptedPlanProposalRepository stores the current owner draft/proposal
// without appending it to accepted-plan history. Writes use the same store,
// owner, and accepted-plan revision checks.
type AcceptedPlanProposalRepository interface {
	SaveProposal(stdcontext.Context, string, uint64, uint64, uint64, AcceptedPlanProposal) (AcceptedPlanProposalWriteResult, error)
}

func AcceptedPlanDigest(plan AcceptedPlan) (string, error) {
	if err := ValidateAcceptedPlan(plan); err != nil {
		return "", err
	}
	payload, err := json.Marshal(plan)
	if err != nil {
		return "", fmt.Errorf("%w: encode accepted plan: %v", ErrAcceptedPlanInvalid, err)
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]), nil
}

func AcceptedPlanProposalDigest(proposal AcceptedPlanProposal) (string, error) {
	if err := ValidateAcceptedPlanProposal(proposal); err != nil {
		return "", err
	}
	payload, err := json.Marshal(proposal)
	if err != nil {
		return "", fmt.Errorf("%w: encode accepted plan proposal: %v", ErrAcceptedPlanProposalInvalid, err)
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]), nil
}

func ValidateAcceptedPlanProposal(proposal AcceptedPlanProposal) error {
	if proposal.SchemaVersion != AcceptedPlanProposalSchemaVersion || !validAcceptedPlanID(proposal.PlanID) ||
		proposal.BasePlanRevision > uint64(^uint64(0)>>1) || !validAcceptedPlanText(proposal.Reason, 500) ||
		proposal.PlanID != proposal.Plan.PlanID || proposal.Plan.Origin != "owner-entered" {
		return ErrAcceptedPlanProposalInvalid
	}
	if err := ValidateAcceptedPlan(proposal.Plan); err != nil {
		return ErrAcceptedPlanProposalInvalid
	}
	return nil
}

// AcceptedPlanOwnerBinding returns the one-way owner identifier used in
// service receipts. The raw authenticated owner ID is never returned.
func AcceptedPlanOwnerBinding(ownerID string) string {
	if strings.TrimSpace(ownerID) == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(ownerID))
	return "owner:" + hex.EncodeToString(digest[:])
}

func ValidateAcceptedPlan(plan AcceptedPlan) error {
	if plan.SchemaVersion != AcceptedPlanSchemaVersion || !validAcceptedPlanID(plan.PlanID) ||
		!validHouseholdPlanDate(plan.WorkDate) || !oneOfHouseholdPlan(plan.Origin, "owner-entered", "synthetic-example", "legacy-unknown") {
		return ErrAcceptedPlanInvalid
	}
	if err := validateAcceptedPlanGoal(plan.Goal); err != nil {
		return err
	}
	if len(plan.Trips) > 32 || len(plan.LongTermGoals) > 32 || len(plan.Progress) > 500 || len(plan.Decisions) > 500 || len(plan.SourceRefs) > 128 {
		return ErrAcceptedPlanInvalid
	}
	tripIDs := make(map[string]struct{}, len(plan.Trips))
	for _, trip := range plan.Trips {
		if err := validateAcceptedPlanTrip(trip); err != nil {
			return err
		}
		if _, exists := tripIDs[trip.ID]; exists {
			return ErrAcceptedPlanInvalid
		}
		tripIDs[trip.ID] = struct{}{}
	}
	goalIDs := make(map[string]struct{}, len(plan.LongTermGoals))
	for _, goal := range plan.LongTermGoals {
		if err := validateAcceptedPlanLongTermGoal(goal); err != nil {
			return err
		}
		if _, exists := goalIDs[goal.ID]; exists {
			return ErrAcceptedPlanInvalid
		}
		goalIDs[goal.ID] = struct{}{}
	}
	progressIDs := make(map[string]struct{}, len(plan.Progress))
	for _, event := range plan.Progress {
		if !validAcceptedPlanID(event.EventID) || event.AmountCents <= 0 || event.AmountCents > maxAcceptedPlanCents ||
			!validHouseholdPlanDate(event.Date) || event.Source != "owner-entered" {
			return ErrAcceptedPlanInvalid
		}
		if _, exists := progressIDs[event.EventID]; exists {
			return ErrAcceptedPlanInvalid
		}
		progressIDs[event.EventID] = struct{}{}
	}
	for _, decision := range plan.Decisions {
		if !validAcceptedPlanText(decision.Note, 500) || !oneOfHouseholdPlan(decision.Action, "accepted", "rejected", "paused", "resumed", "progress-recorded", "undo") {
			return ErrAcceptedPlanInvalid
		}
		if _, err := time.Parse(time.RFC3339Nano, decision.At); err != nil {
			return ErrAcceptedPlanInvalid
		}
	}
	sourceRefs := make(map[string]struct{}, len(plan.SourceRefs))
	for _, source := range plan.SourceRefs {
		if !validAcceptedPlanID(source.SourceID) || source.Version == 0 || !acceptedPlanDigestPattern.MatchString(source.SHA256) ||
			!validOptionalAcceptedPlanToken(source.SpanID) || !validOptionalAcceptedPlanToken(source.AssertionID) {
			return ErrAcceptedPlanInvalid
		}
		if source.AssertionID == "" && source.AssertionVersion != 0 ||
			source.AssertionID != "" && (source.AssertionVersion == 0 || source.SpanID == "") {
			return ErrAcceptedPlanInvalid
		}
		key := fmt.Sprintf("%s:%d:%s:%s:%d", source.SourceID, source.Version, source.SpanID, source.AssertionID, source.AssertionVersion)
		if _, exists := sourceRefs[key]; exists {
			return ErrAcceptedPlanInvalid
		}
		sourceRefs[key] = struct{}{}
	}
	if !hasAcceptedPlanContent(plan) {
		return ErrAcceptedPlanInvalid
	}
	return nil
}

func validateAcceptedPlanGoal(goal AcceptedPlanGoal) error {
	if !validAcceptedPlanText(goal.Name, 80) || !validAcceptedPlanCents(goal.TargetCents) || !validAcceptedPlanCents(goal.SavedCents) ||
		goal.CadenceDays < 0 || goal.CadenceDays > 366 || (goal.DueDate != "" && !validHouseholdPlanDate(goal.DueDate)) ||
		!oneOfHouseholdPlan(goal.SelectedSchedule, "", "earlier", "reserve-first") || len(goal.PayPeriods) > 520 {
		return ErrAcceptedPlanInvalid
	}
	periodIDs := make(map[string]struct{}, len(goal.PayPeriods))
	for _, period := range goal.PayPeriods {
		if !validAcceptedPlanID(period.ID) || !validHouseholdPlanDate(period.Date) || !validAcceptedPlanCents(period.NetPayCents) ||
			!validAcceptedPlanCents(period.ProtectedBillsCents) || !validAcceptedPlanCents(period.ProtectedEssentialsCents) ||
			!validAcceptedPlanCents(period.CushionCents) {
			return ErrAcceptedPlanInvalid
		}
		if _, exists := periodIDs[period.ID]; exists {
			return ErrAcceptedPlanInvalid
		}
		periodIDs[period.ID] = struct{}{}
	}
	return nil
}

func validateAcceptedPlanTrip(trip AcceptedPlanTrip) error {
	if !validAcceptedPlanID(trip.ID) || !oneOfHouseholdPlan(trip.Mode, "personal", "business") || !validAcceptedPlanText(trip.Title, 120) ||
		!validAcceptedPlanText(trip.Origin, 160) || !validAcceptedPlanTimeZone(trip.OriginTimeZone) ||
		trip.OriginTimeZoneConfirmed && trip.OriginTimeZone == "" ||
		!validAcceptedPlanText(trip.Destination, 160) || !validAcceptedPlanTimeZone(trip.DestinationTimeZone) ||
		trip.DestinationTimeZoneConfirmed && trip.DestinationTimeZone == "" ||
		!validateAcceptedPlanTripFlight(trip.Flight) || !validateAcceptedPlanTripHotel(trip.Hotel) ||
		!validateAcceptedPlanTripMeeting(trip.Meeting) || !validateAcceptedPlanTripFunding(trip.Funding) ||
		!validAcceptedPlanText(trip.FollowUp.TaskTitle, 160) {
		return ErrAcceptedPlanInvalid
	}
	return nil
}

func validateAcceptedPlanTripFlight(flight AcceptedPlanTripFlight) bool {
	return oneOfHouseholdPlan(flight.ReservationStatus, "booked", "not-booked") &&
		validOptionalAcceptedPlanDate(flight.BookedDepartureDate) && validOptionalAcceptedPlanTimeValue(flight.BookedDepartureTime) &&
		validHouseholdPlanDate(flight.PlannedDepartureDate) && validOptionalAcceptedPlanTimeValue(flight.PlannedDepartureTime) &&
		flight.DurationMinutes >= 0 && flight.DurationMinutes <= 2880
}

func validateAcceptedPlanTripHotel(hotel AcceptedPlanTripHotel) bool {
	return oneOfHouseholdPlan(hotel.ReservationStatus, "booked", "not-booked") && validAcceptedPlanText(hotel.Name, 160) &&
		validOptionalAcceptedPlanDate(hotel.ScheduledCheckInDate) && validOptionalAcceptedPlanTimeValue(hotel.ScheduledCheckInTime) &&
		validOptionalAcceptedPlanDate(hotel.ProposedCheckInDate) && validOptionalAcceptedPlanTimeValue(hotel.ProposedCheckInTime)
}

func validateAcceptedPlanTripMeeting(meeting AcceptedPlanTripMeeting) bool {
	return oneOfHouseholdPlan(meeting.Status, "scheduled", "tentative") && validAcceptedPlanText(meeting.Title, 160) &&
		validOptionalAcceptedPlanDate(meeting.ScheduledDate) && validOptionalAcceptedPlanTimeValue(meeting.ScheduledTime) &&
		validOptionalAcceptedPlanDate(meeting.ProposedDate) && validOptionalAcceptedPlanTimeValue(meeting.ProposedTime) &&
		meeting.DurationMinutes >= 0 && meeting.DurationMinutes <= 1440 &&
		oneOfHouseholdPlan(meeting.ScheduledFormat, "in-person", "remote") && oneOfHouseholdPlan(meeting.ProposedFormat, "in-person", "remote")
}

func validateAcceptedPlanTripFunding(funding AcceptedPlanTripFunding) bool {
	return validAcceptedPlanCents(funding.FareCents) && validAcceptedPlanCents(funding.HotelCents) &&
		validAcceptedPlanCents(funding.GroundCents) && validAcceptedPlanCents(funding.SavedCents) &&
		validOptionalAcceptedPlanDate(funding.DueDate)
}

func validateAcceptedPlanLongTermGoal(goal AcceptedPlanLongTermGoal) error {
	if !validAcceptedPlanID(goal.ID) || !oneOfHouseholdPlan(goal.Kind, "annual", "job", "training") ||
		!validAcceptedPlanText(goal.Title, 160) || !validHouseholdPlanDate(goal.TargetDate) || !validAcceptedPlanText(goal.SourceNote, 1000) ||
		len(goal.Milestones) > 64 {
		return ErrAcceptedPlanInvalid
	}
	milestoneIDs := make(map[string]struct{}, len(goal.Milestones))
	for _, milestone := range goal.Milestones {
		if !validAcceptedPlanID(milestone.ID) || !validAcceptedPlanText(milestone.Title, 160) || !validHouseholdPlanDate(milestone.Date) {
			return ErrAcceptedPlanInvalid
		}
		if milestone.PrerequisiteID != nil && !validAcceptedPlanID(*milestone.PrerequisiteID) {
			return ErrAcceptedPlanInvalid
		}
		if _, exists := milestoneIDs[milestone.ID]; exists {
			return ErrAcceptedPlanInvalid
		}
		milestoneIDs[milestone.ID] = struct{}{}
	}
	for _, milestone := range goal.Milestones {
		if milestone.PrerequisiteID != nil {
			if _, exists := milestoneIDs[*milestone.PrerequisiteID]; !exists || *milestone.PrerequisiteID == milestone.ID {
				return ErrAcceptedPlanInvalid
			}
		}
	}
	state := make(map[string]uint8, len(goal.Milestones))
	prerequisites := make(map[string]string, len(goal.Milestones))
	for _, milestone := range goal.Milestones {
		if milestone.PrerequisiteID != nil {
			prerequisites[milestone.ID] = *milestone.PrerequisiteID
		}
	}
	var visit func(string) bool
	visit = func(id string) bool {
		switch state[id] {
		case 1:
			return false
		case 2:
			return true
		}
		state[id] = 1
		if prerequisite := prerequisites[id]; prerequisite != "" && !visit(prerequisite) {
			return false
		}
		state[id] = 2
		return true
	}
	for id := range milestoneIDs {
		if !visit(id) {
			return ErrAcceptedPlanInvalid
		}
	}
	return nil
}

func hasAcceptedPlanContent(plan AcceptedPlan) bool {
	if strings.TrimSpace(plan.Goal.Name) != "" && plan.Goal.TargetCents > 0 {
		return true
	}
	return len(plan.Trips) > 0 || len(plan.LongTermGoals) > 0
}

func validAcceptedPlanID(value string) bool {
	return acceptedPlanTokenPattern.MatchString(value)
}

func validOptionalAcceptedPlanToken(value string) bool {
	return value == "" || validAcceptedPlanID(value)
}

func validAcceptedPlanText(value string, limit int) bool {
	return validHouseholdPlanText(value, limit)
}

func validAcceptedPlanCents(value int64) bool {
	return value >= 0 && value <= maxAcceptedPlanCents
}

func validAcceptedPlanTimeZone(value string) bool {
	if value == "" {
		return true
	}
	if value == "Local" || len(value) > 128 || strings.Contains(value, "..") || strings.ContainsAny(value, "\\ \t\r\n") {
		return false
	}
	_, err := time.LoadLocation(value)
	return err == nil
}

func validOptionalAcceptedPlanDate(value string) bool {
	return value == "" || validHouseholdPlanDate(value)
}

func validOptionalAcceptedPlanTimeValue(value string) bool {
	return value == "" || validHouseholdPlanTime(value)
}
