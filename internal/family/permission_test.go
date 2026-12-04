package family

import (
	"testing"
	"time"
)

func TestEvaluate(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.November, 7, 12, 0, 0, 0, time.UTC)
	validScope := Scope{
		Owner:     Principal{AdultID: "adult-a", CompartmentID: "comp-a"},
		Member:    Principal{AdultID: "adult-b", CompartmentID: "comp-b"},
		Item:      ItemReference{ID: "item-notes-1", OwnerAdultID: "adult-a", OwnerCompartmentID: "comp-a", Version: 3, ContentSHA256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"},
		Purpose:   "Review this synthetic note",
		Operation: OperationRead,
		Fields:    []string{"title", "source.date"},
		ExpiresAt: now.Add(time.Hour),
	}
	validRequest := AccessRequest{
		Principal: validScope.Member,
		Item:      validScope.Item,
		Purpose:   validScope.Purpose,
		Operation: validScope.Operation,
		Fields:    []string{"title", "source.date"},
	}

	tests := []struct {
		name          string
		changeScope   func(*Scope)
		changeRequest func(*AccessRequest)
		now           time.Time
		useTestTime   bool
		want          Decision
	}{
		{
			name: "exact recipient request is allowed",
			want: Decision{Allowed: true},
		},
		{
			name:          "request may select a subset of explicitly scoped fields",
			changeRequest: func(request *AccessRequest) { request.Fields = []string{"title"} },
			want:          Decision{Allowed: true},
		},
		{
			name:        "scope owner adult does not own exact item",
			changeScope: func(scope *Scope) { scope.Owner.AdultID = "adult-other" },
			want:        Decision{Reason: DenyOwnerMismatch},
		},
		{
			name:        "scope owner compartment does not own exact item",
			changeScope: func(scope *Scope) { scope.Owner.CompartmentID = "comp-other" },
			want:        Decision{Reason: DenyOwnerMismatch},
		},
		{
			name:          "request comes from a different member",
			changeRequest: func(request *AccessRequest) { request.Principal.AdultID = "adult-other" },
			want:          Decision{Reason: DenyMemberMismatch},
		},
		{
			name:          "request member compartment does not match scope",
			changeRequest: func(request *AccessRequest) { request.Principal.CompartmentID = "comp-other" },
			want:          Decision{Reason: DenyCompartmentMismatch},
		},
		{
			name:        "owner and member compartments cannot be shared",
			changeScope: func(scope *Scope) { scope.Member.CompartmentID = scope.Owner.CompartmentID },
			want:        Decision{Reason: DenyCompartmentMismatch},
		},
		{
			name:        "same adult cannot be both owner and member",
			changeScope: func(scope *Scope) { scope.Member.AdultID = scope.Owner.AdultID },
			want:        Decision{Reason: DenyMemberMismatch},
		},
		{
			name:          "request item owner mismatch is denied",
			changeRequest: func(request *AccessRequest) { request.Item.OwnerAdultID = "adult-other" },
			want:          Decision{Reason: DenyOwnerMismatch},
		},
		{
			name:          "changed item version is denied",
			changeRequest: func(request *AccessRequest) { request.Item.Version++ },
			want:          Decision{Reason: DenyItemMismatch},
		},
		{
			name: "changed item digest is denied",
			changeRequest: func(request *AccessRequest) {
				request.Item.ContentSHA256 = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
			},
			want: Decision{Reason: DenyItemMismatch},
		},
		{
			name:          "changed item id is denied",
			changeRequest: func(request *AccessRequest) { request.Item.ID = "item-other" },
			want:          Decision{Reason: DenyItemMismatch},
		},
		{
			name:          "purpose mismatch is denied",
			changeRequest: func(request *AccessRequest) { request.Purpose = "Different synthetic purpose" },
			want:          Decision{Reason: DenyPurposeMismatch},
		},
		{
			name:          "missing purpose is denied",
			changeRequest: func(request *AccessRequest) { request.Purpose = " " },
			want:          Decision{Reason: DenyPurposeMismatch},
		},
		{
			name:          "operation mismatch is denied",
			changeRequest: func(request *AccessRequest) { request.Operation = OperationProposeChange },
			want:          Decision{Reason: DenyOperationMismatch},
		},
		{
			name:          "unscoped field is denied",
			changeRequest: func(request *AccessRequest) { request.Fields = []string{"title", "body"} },
			want:          Decision{Reason: DenyFieldMismatch},
		},
		{
			name:          "wildcard field is denied",
			changeRequest: func(request *AccessRequest) { request.Fields = []string{"*"} },
			want:          Decision{Reason: DenyFieldMismatch},
		},
		{
			name:          "duplicate requested fields are denied",
			changeRequest: func(request *AccessRequest) { request.Fields = []string{"title", "title"} },
			want:          Decision{Reason: DenyFieldMismatch},
		},
		{
			name:        "malformed field in scope is denied",
			changeScope: func(scope *Scope) { scope.Fields = []string{"title", "*"} },
			want:        Decision{Reason: DenyInvalidScope},
		},
		{
			name:        "duplicate fields in scope are denied",
			changeScope: func(scope *Scope) { scope.Fields = []string{"title", "title"} },
			want:        Decision{Reason: DenyInvalidScope},
		},
		{
			name:        "empty field scope is denied",
			changeScope: func(scope *Scope) { scope.Fields = nil },
			want:        Decision{Reason: DenyInvalidScope},
		},
		{
			name:        "unknown operation in scope is denied",
			changeScope: func(scope *Scope) { scope.Operation = Operation("export") },
			want:        Decision{Reason: DenyInvalidScope},
		},
		{
			name:        "missing expiry is denied",
			changeScope: func(scope *Scope) { scope.ExpiresAt = time.Time{} },
			want:        Decision{Reason: DenyInvalidScope},
		},
		{
			name:        "past expiry is denied",
			changeScope: func(scope *Scope) { scope.ExpiresAt = now.Add(-time.Nanosecond) },
			want:        Decision{Reason: DenyExpired},
		},
		{
			name:        "expiry exactly at now is denied",
			changeScope: func(scope *Scope) { scope.ExpiresAt = now },
			want:        Decision{Reason: DenyExpired},
		},
		{
			name:        "zero evaluation time is denied",
			useTestTime: true,
			want:        Decision{Reason: DenyInvalidTime},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			scope := validScope
			scope.Fields = append([]string(nil), validScope.Fields...)
			request := validRequest
			request.Fields = append([]string(nil), validRequest.Fields...)
			if test.changeScope != nil {
				test.changeScope(&scope)
			}
			if test.changeRequest != nil {
				test.changeRequest(&request)
			}
			currentTime := now
			if test.useTestTime {
				currentTime = test.now
			}

			got := Evaluate(scope, request, currentTime)
			if got != test.want {
				t.Errorf("Evaluate(scope, request, %s) = %+v, want %+v", currentTime.Format(time.RFC3339Nano), got, test.want)
			}
		})
	}
}
