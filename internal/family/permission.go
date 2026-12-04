package family

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Principal identifies an adult and that adult's private compartment.
// Values are opaque references supplied by a caller; this package does not
// authenticate or enroll them.
type Principal struct {
	AdultID       string
	CompartmentID string
}

// ItemReference binds a permission to one exact owner-controlled item version.
// The digest is metadata only; the evaluator never receives or returns content.
type ItemReference struct {
	ID                 string
	OwnerAdultID       string
	OwnerCompartmentID string
	Version            uint64
	ContentSHA256      string
}

// Operation is a narrowly named action supported by this logical contract.
type Operation string

const (
	OperationRead          Operation = "read"
	OperationProposeChange Operation = "propose-change"
)

// Scope describes one exact, recipient-bound permission for evaluation.
// It is not a persisted or issued grant.
type Scope struct {
	Owner     Principal
	Member    Principal
	Item      ItemReference
	Purpose   string
	Operation Operation
	Fields    []string
	ExpiresAt time.Time
}

// AccessRequest describes the caller's requested access to the current item.
type AccessRequest struct {
	Principal Principal
	Item      ItemReference
	Purpose   string
	Operation Operation
	Fields    []string
}

// DenialReason is a non-sensitive, stable reason for a denied evaluation.
type DenialReason string

const (
	DenyNone                DenialReason = ""
	DenyInvalidTime         DenialReason = "invalid-time"
	DenyInvalidScope        DenialReason = "invalid-scope"
	DenyOwnerMismatch       DenialReason = "owner-mismatch"
	DenyMemberMismatch      DenialReason = "member-mismatch"
	DenyCompartmentMismatch DenialReason = "compartment-mismatch"
	DenyItemMismatch        DenialReason = "item-mismatch"
	DenyPurposeMismatch     DenialReason = "purpose-mismatch"
	DenyOperationMismatch   DenialReason = "operation-mismatch"
	DenyFieldMismatch       DenialReason = "field-mismatch"
	DenyExpired             DenialReason = "expired"
)

// Decision reports whether the supplied recipient request is within Scope.
// An allowed decision is a pure comparison result; it is not proof of identity,
// current consent, trusted time, or permission to perform a storage operation.
type Decision struct {
	Allowed bool
	Reason  DenialReason
}

const (
	maxIdentifierRunes = 128
	maxPurposeRunes    = 160
	maxScopeFields     = 32
	maxFieldRunes      = 64
)

// Evaluate checks a recipient request against an exact owner/member/item scope.
// Callers must supply a current time from an independently trusted source and
// must recheck current identity, consent, authority, freshness, and revocation
// in the enforcing layer. Expiry is exclusive: ExpiresAt equal to now is denied.
func Evaluate(scope Scope, request AccessRequest, now time.Time) Decision {
	if now.IsZero() {
		return denied(DenyInvalidTime)
	}
	if reason := validateScope(scope); reason != DenyNone {
		return denied(reason)
	}
	if !scope.ExpiresAt.After(now) {
		return denied(DenyExpired)
	}

	if !validPrincipal(request.Principal) || request.Principal.AdultID != scope.Member.AdultID {
		return denied(DenyMemberMismatch)
	}
	if request.Principal.CompartmentID != scope.Member.CompartmentID {
		return denied(DenyCompartmentMismatch)
	}
	if request.Item.OwnerAdultID != scope.Owner.AdultID || request.Item.OwnerCompartmentID != scope.Owner.CompartmentID {
		return denied(DenyOwnerMismatch)
	}
	if request.Item != scope.Item {
		return denied(DenyItemMismatch)
	}
	if !validPurpose(request.Purpose) || request.Purpose != scope.Purpose {
		return denied(DenyPurposeMismatch)
	}
	if !validOperation(request.Operation) || request.Operation != scope.Operation {
		return denied(DenyOperationMismatch)
	}
	if !validRequestedFields(request.Fields) || !containsOnly(scope.Fields, request.Fields) {
		return denied(DenyFieldMismatch)
	}

	return Decision{Allowed: true, Reason: DenyNone}
}

func validateScope(scope Scope) DenialReason {
	if !validPrincipal(scope.Owner) || !validPrincipal(scope.Member) || !validItem(scope.Item) ||
		!validPurpose(scope.Purpose) || !validOperation(scope.Operation) ||
		!validScopeFields(scope.Fields) || scope.ExpiresAt.IsZero() {
		return DenyInvalidScope
	}
	if scope.Owner.AdultID == scope.Member.AdultID {
		return DenyMemberMismatch
	}
	if scope.Owner.CompartmentID == scope.Member.CompartmentID {
		return DenyCompartmentMismatch
	}
	if scope.Item.OwnerAdultID != scope.Owner.AdultID || scope.Item.OwnerCompartmentID != scope.Owner.CompartmentID {
		return DenyOwnerMismatch
	}
	return DenyNone
}

func validPrincipal(principal Principal) bool {
	return validIdentifier(principal.AdultID) && validIdentifier(principal.CompartmentID)
}

func validItem(item ItemReference) bool {
	return validIdentifier(item.ID) && validIdentifier(item.OwnerAdultID) &&
		validIdentifier(item.OwnerCompartmentID) && item.Version > 0 && validSHA256(item.ContentSHA256)
}

func validOperation(operation Operation) bool {
	return operation == OperationRead || operation == OperationProposeChange
}

func validPurpose(purpose string) bool {
	if !utf8.ValidString(purpose) || purpose == "" || strings.TrimSpace(purpose) != purpose || utf8.RuneCountInString(purpose) > maxPurposeRunes {
		return false
	}
	for _, r := range purpose {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func validScopeFields(fields []string) bool {
	if len(fields) == 0 || len(fields) > maxScopeFields {
		return false
	}
	seen := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		if !validField(field) {
			return false
		}
		if _, exists := seen[field]; exists {
			return false
		}
		seen[field] = struct{}{}
	}
	return true
}

func validRequestedFields(fields []string) bool {
	return validScopeFields(fields)
}

func containsOnly(allowed, requested []string) bool {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, field := range allowed {
		allowedSet[field] = struct{}{}
	}
	for _, field := range requested {
		if _, ok := allowedSet[field]; !ok {
			return false
		}
	}
	return true
}

func validIdentifier(value string) bool {
	if !utf8.ValidString(value) || value == "" || utf8.RuneCountInString(value) > maxIdentifierRunes {
		return false
	}
	for index, r := range value {
		if (index == 0 && !isASCIILetterOrDigit(r)) ||
			(index > 0 && !isASCIILetterOrDigit(r) && r != '.' && r != '_' && r != ':' && r != '-') {
			return false
		}
	}
	return true
}

func validField(field string) bool {
	if field == "" || utf8.RuneCountInString(field) > maxFieldRunes || field[0] < 'a' || field[0] > 'z' {
		return false
	}
	for index := 1; index < len(field); index++ {
		character := field[index]
		if !(character >= 'a' && character <= 'z') &&
			!(character >= '0' && character <= '9') && character != '_' && character != '.' && character != '-' {
			return false
		}
	}
	return true
}

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		if !(character >= '0' && character <= '9') && !(character >= 'a' && character <= 'f') {
			return false
		}
	}
	return true
}

func isASCIILetterOrDigit(value rune) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9'
}

func denied(reason DenialReason) Decision {
	return Decision{Allowed: false, Reason: reason}
}
