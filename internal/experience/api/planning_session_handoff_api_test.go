package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlanningSessionHandoffRequiresExplicitReviewAndIsOneUse(t *testing.T) {
	handler := newUnqualifiedTestHandler()
	payload := planningSessionHandoffRequest{
		ConfirmedNonsensitive: true,
		WorkDate:              "2026-11-26",
		HouseholdTasks:        []planningSessionHouseholdTask{{ID: "task-1", Title: "Recycle", Date: "2026-11-26"}},
		CalendarEvents: []planningSessionCalendarEvent{{
			ID: "event-1", Title: "Thanksgiving Day", StartsAt: "2026-11-26", EndsAt: "2026-11-27",
			SourceDigest: strings.Repeat("a", 64), UIDFingerprint: strings.Repeat("b", 64), Sequence: ptrInt64(0),
			Status: "confirmed", StartDate: "2026-11-26", TimeZone: "All day", PlanEligibilityReason: "All-day calendar entries are date notes.",
		}},
		CalendarItems: []planningSessionCalendarItem{{
			ID: strings.Repeat("b", 64), UIDFingerprint: strings.Repeat("b", 64), SourceDigest: strings.Repeat("a", 64),
			Sequence: 0, Title: "Synthetic public holiday", Date: "2026-11-26", Time: "", TimeZone: "All day",
			ScheduledDate: "2026-11-26", ScheduledTime: "", DateOnly: true, SourceStatus: "current",
		}},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	request := localWriteRequest(http.MethodPost, "/api/v1/planning-handoffs/session", string(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("create without owner-started confirmation = %d, want 403: %s", response.Code, response.Body.String())
	}

	request = localWriteRequest(http.MethodPost, "/api/v1/planning-handoffs/session", string(body))
	request.Header.Set("X-BHG-Owner-Started", "true")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create = %d, want 201: %s", response.Code, response.Body.String())
	}
	var created planningSessionHandoffCreated
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil || !planningSessionHandoffIDPattern.MatchString(created.HandoffID) || created.ExpiresAt.IsZero() {
		t.Fatalf("created handoff = %#v, err=%v", created, err)
	}

	consumeBody, _ := json.Marshal(planningSessionHandoffConsumeRequest{HandoffID: created.HandoffID})
	consume := func() *httptest.ResponseRecorder {
		req := localWriteRequest(http.MethodPost, "/api/v1/planning-handoffs/session/consume", string(consumeBody))
		req.Header.Set("X-BHG-Owner-Started", "true")
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, req)
		return result
	}
	first := consume()
	if first.Code != http.StatusOK {
		t.Fatalf("first consume = %d, want 200: %s", first.Code, first.Body.String())
	}
	var consumed planningSessionHandoffConsumed
	if err := json.Unmarshal(first.Body.Bytes(), &consumed); err != nil || len(consumed.Handoff.HouseholdTasks) != 1 || len(consumed.Handoff.CalendarEvents) != 1 || consumed.Handoff.CalendarEvents[0].EndsAt != "2026-11-27" || len(consumed.Handoff.CalendarItems) != 1 || !consumed.Handoff.CalendarItems[0].DateOnly {
		t.Fatalf("consumed handoff = %#v, err=%v", consumed, err)
	}
	second := consume()
	if second.Code != http.StatusNotFound {
		t.Fatalf("second consume = %d, want 404: %s", second.Code, second.Body.String())
	}
}

func TestPlanningSessionHandoffRejectsUnreviewedAndInvalidText(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*planningSessionHandoffRequest)
	}{
		{name: "no nonsensitive confirmation", mutate: func(request *planningSessionHandoffRequest) { request.ConfirmedNonsensitive = false }},
		{name: "empty selection", mutate: func(request *planningSessionHandoffRequest) { request.HouseholdTasks = nil }},
		{name: "control text", mutate: func(request *planningSessionHandoffRequest) { request.HouseholdTasks[0].Title = "School form\n" }},
		{name: "invalid date", mutate: func(request *planningSessionHandoffRequest) { request.HouseholdTasks[0].Date = "2026-02-30" }},
		{name: "date-only note cannot have a time", mutate: func(request *planningSessionHandoffRequest) {
			request.CalendarItems = []planningSessionCalendarItem{{
				ID: strings.Repeat("b", 64), UIDFingerprint: strings.Repeat("b", 64), SourceDigest: strings.Repeat("a", 64),
				Sequence: 0, Title: "Synthetic public holiday", Date: "2026-11-26", Time: "09:00", TimeZone: "All day",
				ScheduledDate: "2026-11-26", DateOnly: true, SourceStatus: "current",
			}}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := planningSessionHandoffRequest{
				ConfirmedNonsensitive: true,
				WorkDate:              "2026-11-26",
				HouseholdTasks:        []planningSessionHouseholdTask{{ID: "task-1", Title: "Recycle", Date: "2026-11-26"}},
			}
			test.mutate(&request)
			if err := validatePlanningSessionHandoff(request); err == nil {
				t.Fatal("validatePlanningSessionHandoff() returned nil")
			}
		})
	}
}

func ptrInt64(value int64) *int64 { return &value }
