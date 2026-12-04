package privatepersonal

import (
	"context"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

// FamilySharingHouseholdExitRepository is an optional capability for the
// adult-initiated synthetic household-exit flow. Keeping it separate from the
// existing sharing contract lets consumers discover exit support explicitly.
// The implementation uses the same already-open privatepersonal candidate and
// does not qualify identity, SQLCipher, restart recovery, or secure erasure.
type FamilySharingHouseholdExitRepository interface {
	PreviewHouseholdExit(context.Context, string) (agentcontext.FamilySharingHouseholdExitImpact, error)
	ExitAdult(context.Context, string, uint64, bool) (agentcontext.FamilySharingHouseholdExitReceipt, error)
	ReadHouseholdExitReceipt(context.Context, string) (agentcontext.FamilySharingHouseholdExitReceipt, error)
}
