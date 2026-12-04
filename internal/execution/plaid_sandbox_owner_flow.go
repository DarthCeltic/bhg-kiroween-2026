package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"

	"github.com/DarthCeltic/brain-housing-group/internal/finance"
)

var (
	ErrPlaidSandboxOwnerFlowUnavailable = errors.New("Plaid Sandbox owner flow is unavailable")
	plaidSandboxOwnerPattern            = regexp.MustCompile(`^bhg-owner:[a-f0-9]{64}$`)
)

type PlaidSandboxOwnerStore interface {
	PlaidSandboxItemTokenStore
	finance.PlaidTransactionSyncStore
	Transactions(context.Context, string) ([]finance.PlaidTransaction, error)
	ForgetItem(context.Context, string) error
}

// PlaidSandboxOwnerFlow binds Link, token custody and sync operations to one
// authenticated owner service instance. The UI never supplies owner identity.
type PlaidSandboxOwnerFlow struct {
	ownerID string
	client  *PlaidSandboxClient
	store   PlaidSandboxOwnerStore
}

var _ fmt.Stringer = (*PlaidSandboxOwnerFlow)(nil)

func NewPlaidSandboxOwnerFlow(ownerID string, client *PlaidSandboxClient, store PlaidSandboxOwnerStore) (*PlaidSandboxOwnerFlow, error) {
	if !plaidSandboxOwnerPattern.MatchString(ownerID) || client == nil || store == nil {
		return nil, ErrPlaidSandboxOwnerFlowUnavailable
	}
	return &PlaidSandboxOwnerFlow{ownerID: ownerID, client: client, store: store}, nil
}

func (flow *PlaidSandboxOwnerFlow) String() string {
	return fmt.Sprintf("PlaidSandboxOwnerFlow{owner:[redacted], configured:%t}", flow != nil && flow.client != nil && flow.store != nil)
}

func (flow *PlaidSandboxOwnerFlow) LinkToken(ctx context.Context) (PlaidSandboxLinkToken, error) {
	if flow == nil || flow.client == nil || ctx == nil || !plaidSandboxOwnerPattern.MatchString(flow.ownerID) {
		return PlaidSandboxLinkToken{}, ErrPlaidSandboxOwnerFlowUnavailable
	}
	digest := sha256.Sum256([]byte(flow.ownerID))
	request := PlaidSandboxLinkTokenRequest{
		ClientUserID: "usr_" + hex.EncodeToString(digest[:16]), DaysRequested: 30,
	}
	return flow.client.CreateLinkToken(ctx, request)
}

func (flow *PlaidSandboxOwnerFlow) ExchangePublicToken(ctx context.Context, publicToken string) (PlaidSandboxLinkedItem, error) {
	if flow == nil || flow.client == nil || flow.store == nil || ctx == nil {
		return PlaidSandboxLinkedItem{}, ErrPlaidSandboxOwnerFlowUnavailable
	}
	return flow.client.ExchangePublicToken(ctx, publicToken)
}

func (flow *PlaidSandboxOwnerFlow) Items(ctx context.Context) ([]finance.PlaidItemSummary, error) {
	if flow == nil || flow.store == nil || ctx == nil {
		return nil, ErrPlaidSandboxOwnerFlowUnavailable
	}
	items, err := flow.store.ListPlaidSandboxItems(ctx)
	if err != nil || len(items) > 100 {
		return nil, ErrPlaidSandboxUnavailable
	}
	return items, nil
}

func (flow *PlaidSandboxOwnerFlow) SyncTransactions(ctx context.Context, itemID string) (PlaidSandboxTransactionSyncResult, error) {
	if flow == nil || flow.client == nil || flow.store == nil || ctx == nil {
		return PlaidSandboxTransactionSyncResult{}, ErrPlaidSandboxOwnerFlowUnavailable
	}
	coordinator, err := NewPlaidSandboxTransactionSyncCoordinator(flow.client, flow.store)
	if err != nil {
		return PlaidSandboxTransactionSyncResult{}, err
	}
	return coordinator.SyncTransactions(ctx, itemID)
}

func (flow *PlaidSandboxOwnerFlow) Transactions(ctx context.Context, itemID string) ([]finance.PlaidTransaction, error) {
	if flow == nil || flow.store == nil || ctx == nil {
		return nil, ErrPlaidSandboxOwnerFlowUnavailable
	}
	rows, err := flow.store.Transactions(ctx, itemID)
	if err != nil || len(rows) > plaidSandboxSyncMaximumRecords {
		return nil, ErrPlaidSandboxUnavailable
	}
	return rows, nil
}

func (flow *PlaidSandboxOwnerFlow) ForgetItem(ctx context.Context, itemID string) error {
	if flow == nil || flow.store == nil || ctx == nil {
		return ErrPlaidSandboxOwnerFlowUnavailable
	}
	return flow.store.ForgetItem(ctx, itemID)
}
