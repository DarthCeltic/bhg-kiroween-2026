package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

const (
	// PayPalTransactionReconciliationOperation names the local read-only comparison preview.
	PayPalTransactionReconciliationOperation = "paypal.transaction.reconciliation.preview"
	// PayPalTransactionReconciliationTimeout bounds the preview and nested search.
	PayPalTransactionReconciliationTimeout = 10 * time.Second
)

const (
	// PayPalTransactionReconciliationMatched means the synthetic row matches the fixed local fixture.
	PayPalTransactionReconciliationMatched = "MATCHED_SYNTHETIC_FIXTURE"
	// PayPalTransactionReconciliationMismatch means an observed synthetic row needs owner review.
	PayPalTransactionReconciliationMismatch = "MISMATCH_REVIEW"
	// PayPalTransactionReconciliationUnknown means the exact reference could not be verified.
	PayPalTransactionReconciliationUnknown = "UNKNOWN"
)

var (
	// ErrPayPalTransactionReconciliationPermission reports a missing exact local read grant.
	ErrPayPalTransactionReconciliationPermission = errors.New("PayPal transaction reconciliation permission is invalid")
	// ErrPayPalTransactionReconciliationProvider reports an unavailable local preview service.
	ErrPayPalTransactionReconciliationProvider = errors.New("PayPal transaction reconciliation read is unavailable")
)

// PayPalTransactionReconciliationPermission binds confirmation to the local
// preview operation and the exact reporting read scope.
type PayPalTransactionReconciliationPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

// PayPalTransactionReconciliationExpectation is the fixed local synthetic
// transaction used by the comparison preview.
type PayPalTransactionReconciliationExpectation struct {
	TransactionID string    `json:"transaction_id"`
	OccurredAt    time.Time `json:"occurred_at"`
	Status        string    `json:"status"`
	GrossAmount   string    `json:"gross_amount"`
	CurrencyCode  string    `json:"currency_code"`
}

// PayPalTransactionReconciliationPermissionReceipt records the operation and
// scope bound to this synthetic preview.
type PayPalTransactionReconciliationPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	ScopeDescription        string `json:"scope_description"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

// PayPalTransactionReconciliationReceipt is response-only evidence for the
// comparison. It is not persisted and cannot authorize a write.
type PayPalTransactionReconciliationReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	ReferenceSHA256           string    `json:"reference_sha256"`
	SearchReceiptSHA256       string    `json:"search_receipt_sha256,omitempty"`
	Outcome                   string    `json:"outcome"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
	Persisted                 bool      `json:"persisted"`
	AutomaticAction           string    `json:"automatic_action"`
}

// PayPalTransactionReconciliationPreviewResponse is advisory, response-only
// evidence. It never updates a record or authorizes a provider action.
type PayPalTransactionReconciliationPreviewResponse struct {
	SyntheticOnly bool                                             `json:"synthetic_only"`
	Permission    PayPalTransactionReconciliationPermissionReceipt `json:"permission"`
	State         string                                           `json:"state"`
	Reason        string                                           `json:"reason"`
	NextAction    string                                           `json:"next_action"`
	Expected      PayPalTransactionReconciliationExpectation       `json:"expected"`
	Observed      *PayPalTransactionSearchRow                      `json:"observed,omitempty"`
	SearchReceipt *PayPalTransactionSearchReceipt                  `json:"search_receipt,omitempty"`
	Receipt       PayPalTransactionReconciliationReceipt           `json:"receipt"`
}

// PayPalTransactionReconciliationPreviewService compares one fixed local
// expectation with the transaction-search read contract.
type PayPalTransactionReconciliationPreviewService struct {
	provider PayPalTransactionSearchProvider
	now      func() time.Time
}

// NewSyntheticPayPalTransactionReconciliationPreviewService compares one
// fixed local expectation with one deterministic fake search fixture. It does
// not read credentials, contact PayPal, persist outcomes, or write payments.
func NewSyntheticPayPalTransactionReconciliationPreviewService() *PayPalTransactionReconciliationPreviewService {
	return &PayPalTransactionReconciliationPreviewService{
		provider: syntheticPayPalTransactionSearchProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

// Preview performs one fixed, bounded read and returns an advisory comparison.
// Missing, ambiguous, truncated, or unavailable results remain UNKNOWN.
func (service *PayPalTransactionReconciliationPreviewService) Preview(
	ctx context.Context,
	permission PayPalTransactionReconciliationPermission,
) (PayPalTransactionReconciliationPreviewResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalTransactionReconciliationPreviewResponse{}, ErrPayPalTransactionReconciliationProvider
	}
	if permission.Operation != PayPalTransactionReconciliationOperation ||
		permission.ExactOAuthScope != PayPalTransactionSearchScope || !permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalTransactionReconciliationPreviewResponse{}, ErrPayPalTransactionReconciliationPermission
	}
	readCtx, cancel := context.WithTimeout(ctx, PayPalTransactionReconciliationTimeout)
	defer cancel()
	expectation := syntheticPayPalTransactionExpectation()
	query := PayPalTransactionSearchQuery{
		TransactionID: expectation.TransactionID,
		StartDate:     expectation.OccurredAt,
		EndDate:       expectation.OccurredAt.Add(time.Minute),
		Limit:         2,
	}
	searchPermission := PayPalTransactionSearchPermission{
		Operation: PayPalTransactionSearchOperation, ExactOAuthScope: PayPalTransactionSearchScope,
		ReadOnly: true, OwnerConfirmed: true,
	}
	search, err := NewPayPalTransactionSearchService(service.provider).Search(readCtx, query, searchPermission)
	state, reason, nextAction := PayPalTransactionReconciliationUnknown,
		"The synthetic read could not verify the reference. Keep the result UNKNOWN and retry only through a read-only search.",
		"refresh_read_only_search"
	var observed *PayPalTransactionSearchRow
	var searchReceipt *PayPalTransactionSearchReceipt
	if err == nil {
		searchReceipt = &search.Receipt
		switch {
		case search.Receipt.HasMore || search.Receipt.ResultCount > 1:
			reason = "Multiple or truncated rows match this transaction ID. Transaction IDs are not unique in PayPal reporting, so owner review is required."
		case search.Receipt.ResultCount == 0:
			reason = "No row matched the synthetic reference. A missing row does not prove that a payment did not occur; repeat only a read-only reconciliation after refreshing the source."
		case len(search.Transactions) != 1:
			reason = "The search result did not provide exactly one row. Keep the reference UNKNOWN and repeat only a read-only search."
		default:
			candidate := search.Transactions[0]
			observed = &candidate
			if candidate.OccurredAt.Equal(expectation.OccurredAt) && candidate.Status == expectation.Status &&
				candidate.GrossAmount == expectation.GrossAmount && candidate.CurrencyCode == expectation.CurrencyCode {
				state = PayPalTransactionReconciliationMatched
				reason = "One deterministic synthetic row matches the local synthetic expectation. This does not reconcile a merchant account or update a payment record."
				nextAction = "none_synthetic_evidence_only"
			} else {
				state = PayPalTransactionReconciliationMismatch
				reason = "The single synthetic row differs from the local expectation. Owner review is required; no record was changed."
				nextAction = "owner_review"
			}
		}
	}
	createdAt := service.now().UTC()
	response := PayPalTransactionReconciliationPreviewResponse{
		SyntheticOnly: true,
		Permission: PayPalTransactionReconciliationPermissionReceipt{
			Operation:         PayPalTransactionReconciliationOperation,
			ProviderOperation: PayPalTransactionSearchEndpoint,
			ExactOAuthScope:   PayPalTransactionSearchScope,
			ScopeDescription:  "Transactions Search",
			Access:            "read_only", OwnerConfirmed: true, LocalExecution: "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		State: state, Reason: reason, NextAction: nextAction, Expected: expectation,
		Observed: observed, SearchReceipt: searchReceipt,
	}
	referenceDigest := sha256.Sum256([]byte("bhg/paypal-transaction-reconciliation-reference/v1\n" + expectation.TransactionID))
	searchReceiptDigest := ""
	if searchReceipt != nil {
		searchReceiptDigest = searchReceipt.ReceiptSHA256
	}
	response.Receipt = newPayPalTransactionReconciliationReceipt(
		hex.EncodeToString(referenceDigest[:]), searchReceiptDigest, state, createdAt)
	return response, nil
}

// syntheticPayPalTransactionExpectation returns the fixture used for local
// tests and preview-only comparison; it represents no real payment.
func syntheticPayPalTransactionExpectation() PayPalTransactionReconciliationExpectation {
	return PayPalTransactionReconciliationExpectation{
		TransactionID: PayPalTransactionSearchSyntheticID,
		OccurredAt:    time.Date(2026, time.November, 3, 14, 0, 0, 0, time.UTC),
		Status:        "S", GrossAmount: "24.50", CurrencyCode: "USD",
	}
}

func newPayPalTransactionReconciliationReceipt(referenceHash, searchReceiptHash, state string, createdAt time.Time) PayPalTransactionReconciliationReceipt {
	canonical := fmt.Sprintf("bhg/paypal-transaction-reconciliation-preview/v1\n%s\n%s\n%s\n%s\n%s\n%s",
		PayPalTransactionReconciliationOperation, PayPalTransactionSearchEndpoint,
		PayPalTransactionSearchScope, referenceHash, searchReceiptHash, state+"\n"+createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalTransactionReconciliationReceipt{
		ReceiptID: "ptrc_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: createdAt.UTC(),
		Operation: PayPalTransactionReconciliationOperation, ProviderOperation: PayPalTransactionSearchEndpoint,
		ExactOAuthScope: PayPalTransactionSearchScope, ReferenceSHA256: referenceHash,
		SearchReceiptSHA256: searchReceiptHash, Outcome: state, Provider: "deterministic_synthetic_fake",
		SyntheticOnly: true, ReadOnly: true, ExternalProviderContacted: false,
		ProviderWritesAttempted: false, Persisted: false, AutomaticAction: "none",
	}
}
