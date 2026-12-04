package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const (
	PayPalInvoiceReminderConfigurationDetailReadOperation = "paypal.invoice.reminder.configuration.detail.read"
	PayPalInvoiceReminderConfigurationDetailReadEndpoint  = "GET /v2/invoicing/reminders/{id}"
	PayPalInvoiceReminderConfigurationDetailReadID        = "RC-SYNTHREMINDER0001"
	PayPalInvoiceReminderConfigurationDetailReadTimeout   = 5 * time.Second
)

var (
	ErrPayPalInvoiceReminderConfigurationDetailPermission = errors.New("PayPal invoice reminder detail permission is invalid")
	ErrPayPalInvoiceReminderConfigurationDetailProvider   = errors.New("PayPal invoice reminder detail reader is unavailable")
	ErrPayPalInvoiceReminderConfigurationDetailResult     = errors.New("PayPal invoice reminder detail is invalid")
)

type PayPalInvoiceReminderConfigurationDetailReadPermission struct {
	Operation        string
	ConfigurationID  string
	DocumentedScopes []string
	ReadOnly         bool
	OwnerConfirmed   bool
}

type PayPalInvoiceReminderConfigurationDetailReadProvider interface {
	GetInvoiceReminderConfiguration(context.Context, string) (PayPalInvoiceReminderConfigurationRaw, error)
}

type PayPalInvoiceReminderConfigurationDetailProjection struct {
	Type           string `json:"type"`
	Status         string `json:"status"`
	IntervalUnit   string `json:"interval_unit"`
	IntervalValue  int    `json:"interval_value"`
	Repetition     int    `json:"repetition"`
	SendToInvoicer bool   `json:"send_to_invoicer"`
	CreatedTime    string `json:"created_time"`
	UpdatedTime    string `json:"updated_time"`
}

type PayPalInvoiceReminderConfigurationDetailPermissionReceipt struct {
	Operation               string   `json:"operation"`
	ProviderOperation       string   `json:"provider_operation"`
	DocumentedOAuthScopes   []string `json:"documented_oauth_scopes"`
	Access                  string   `json:"access"`
	OwnerConfirmed          bool     `json:"owner_confirmed"`
	LocalExecution          string   `json:"local_execution"`
	ProviderPermissionState string   `json:"provider_permission_state"`
}

type PayPalInvoiceReminderConfigurationDetailReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	DocumentedOAuthScopes     []string  `json:"documented_oauth_scopes"`
	ConfigurationID           string    `json:"configuration_id"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalInvoiceReminderConfigurationDetailReadResult struct {
	State           string                                                    `json:"state"`
	SyntheticOnly   bool                                                      `json:"synthetic_only"`
	ConfigurationID string                                                    `json:"configuration_id"`
	Permission      PayPalInvoiceReminderConfigurationDetailPermissionReceipt `json:"permission"`
	Configuration   PayPalInvoiceReminderConfigurationDetailProjection        `json:"configuration"`
	Receipt         PayPalInvoiceReminderConfigurationDetailReadReceipt       `json:"receipt"`
}

type PayPalInvoiceReminderConfigurationDetailReadService struct {
	provider PayPalInvoiceReminderConfigurationDetailReadProvider
	now      func() time.Time
}

func NewPayPalInvoiceReminderConfigurationDetailReadService(provider PayPalInvoiceReminderConfigurationDetailReadProvider) *PayPalInvoiceReminderConfigurationDetailReadService {
	return &PayPalInvoiceReminderConfigurationDetailReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

func NewSyntheticPayPalInvoiceReminderConfigurationDetailReadService() *PayPalInvoiceReminderConfigurationDetailReadService {
	return NewPayPalInvoiceReminderConfigurationDetailReadService(syntheticPayPalInvoiceReminderConfigurationDetailProvider{})
}

func (service *PayPalInvoiceReminderConfigurationDetailReadService) Read(
	ctx context.Context,
	permission PayPalInvoiceReminderConfigurationDetailReadPermission,
) (PayPalInvoiceReminderConfigurationDetailReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalInvoiceReminderConfigurationDetailReadResult{}, ErrPayPalInvoiceReminderConfigurationDetailProvider
	}
	if permission.Operation != PayPalInvoiceReminderConfigurationDetailReadOperation ||
		permission.ConfigurationID != PayPalInvoiceReminderConfigurationDetailReadID ||
		!payPalInvoiceReminderConfigIDPattern.MatchString(permission.ConfigurationID) ||
		!equalPayPalInvoiceReminderScopes(permission.DocumentedScopes, PayPalInvoiceReminderConfigurationReadScopes()) ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalInvoiceReminderConfigurationDetailReadResult{}, ErrPayPalInvoiceReminderConfigurationDetailPermission
	}
	if ctx == nil {
		return PayPalInvoiceReminderConfigurationDetailReadResult{}, ErrPayPalInvoiceReminderConfigurationDetailProvider
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalInvoiceReminderConfigurationDetailReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalInvoiceReminderConfigurationDetailReadResult{}, ErrPayPalInvoiceReminderConfigurationDetailProvider
	}
	raw, err := service.provider.GetInvoiceReminderConfiguration(readContext, PayPalInvoiceReminderConfigurationDetailReadID)
	if err != nil || readContext.Err() != nil {
		return PayPalInvoiceReminderConfigurationDetailReadResult{}, ErrPayPalInvoiceReminderConfigurationDetailProvider
	}
	if raw.ID != PayPalInvoiceReminderConfigurationDetailReadID {
		return PayPalInvoiceReminderConfigurationDetailReadResult{}, ErrPayPalInvoiceReminderConfigurationDetailResult
	}
	row, ok := redactPayPalInvoiceReminderConfiguration(raw)
	if !ok || raw.Metadata == nil {
		return PayPalInvoiceReminderConfigurationDetailReadResult{}, ErrPayPalInvoiceReminderConfigurationDetailResult
	}
	created, createdErr := time.Parse(time.RFC3339, raw.Metadata.CreatedTime)
	updated, updatedErr := time.Parse(time.RFC3339, raw.Metadata.UpdatedTime)
	if createdErr != nil || updatedErr != nil || updated.Before(created) {
		return PayPalInvoiceReminderConfigurationDetailReadResult{}, ErrPayPalInvoiceReminderConfigurationDetailResult
	}
	now := service.now().UTC()
	if now.IsZero() {
		return PayPalInvoiceReminderConfigurationDetailReadResult{}, ErrPayPalInvoiceReminderConfigurationDetailProvider
	}
	projection := PayPalInvoiceReminderConfigurationDetailProjection{
		Type: row.Type, Status: row.Status, IntervalUnit: row.IntervalUnit, IntervalValue: row.IntervalValue,
		Repetition: row.Repetition, SendToInvoicer: row.SendToInvoicer,
		CreatedTime: created.UTC().Format(time.RFC3339), UpdatedTime: updated.UTC().Format(time.RFC3339),
	}
	resultBytes, err := json.Marshal(struct {
		ConfigurationID string                                             `json:"configuration_id"`
		Configuration   PayPalInvoiceReminderConfigurationDetailProjection `json:"configuration"`
	}{PayPalInvoiceReminderConfigurationDetailReadID, projection})
	if err != nil {
		return PayPalInvoiceReminderConfigurationDetailReadResult{}, ErrPayPalInvoiceReminderConfigurationDetailResult
	}
	resultHash := sha256.Sum256(resultBytes)
	resultDigest := hex.EncodeToString(resultHash[:])
	queryDigest := payPalInvoiceReminderConfigurationDetailQueryDigest(PayPalInvoiceReminderConfigurationDetailReadID)
	receipt := newPayPalInvoiceReminderConfigurationDetailReadReceipt(queryDigest, resultDigest, now)
	scopes := PayPalInvoiceReminderConfigurationReadScopes()
	return PayPalInvoiceReminderConfigurationDetailReadResult{
		State: "known", SyntheticOnly: true, ConfigurationID: PayPalInvoiceReminderConfigurationDetailReadID,
		Permission: PayPalInvoiceReminderConfigurationDetailPermissionReceipt{
			Operation: PayPalInvoiceReminderConfigurationDetailReadOperation, ProviderOperation: PayPalInvoiceReminderConfigurationDetailReadEndpoint,
			DocumentedOAuthScopes: append([]string(nil), scopes...), Access: "read_only", OwnerConfirmed: true,
			LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		Configuration: projection, Receipt: receipt,
	}, nil
}

func payPalInvoiceReminderConfigurationDetailQueryDigest(configurationID string) string {
	idHash := sha256.Sum256([]byte(configurationID))
	canonical := fmt.Sprintf("bhg/paypal-invoice-reminder-configuration-detail-query/v1\n%s\n%s", PayPalInvoiceReminderConfigurationDetailReadEndpoint, hex.EncodeToString(idHash[:]))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalInvoiceReminderConfigurationDetailReadReceipt(queryDigest, resultDigest string, createdAt time.Time) PayPalInvoiceReminderConfigurationDetailReadReceipt {
	scopes := PayPalInvoiceReminderConfigurationReadScopes()
	canonical, _ := json.Marshal(struct {
		Operation       string    `json:"operation"`
		ConfigurationID string    `json:"configuration_id"`
		QueryDigest     string    `json:"query_sha256"`
		ResultDigest    string    `json:"result_sha256"`
		CreatedAt       time.Time `json:"created_at"`
	}{PayPalInvoiceReminderConfigurationDetailReadOperation, PayPalInvoiceReminderConfigurationDetailReadID, queryDigest, resultDigest, createdAt})
	digest := sha256.Sum256(canonical)
	encoded := hex.EncodeToString(digest[:])
	return PayPalInvoiceReminderConfigurationDetailReadReceipt{
		ReceiptID: "prcd_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: createdAt.UTC(),
		Operation: PayPalInvoiceReminderConfigurationDetailReadOperation, ProviderOperation: PayPalInvoiceReminderConfigurationDetailReadEndpoint,
		DocumentedOAuthScopes: append([]string(nil), scopes...), ConfigurationID: PayPalInvoiceReminderConfigurationDetailReadID,
		QuerySHA256: queryDigest, ResultSHA256: resultDigest, Provider: "deterministic_synthetic_fake",
		SyntheticOnly: true, ReadOnly: true, ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalInvoiceReminderConfigurationDetailProvider struct{}

func (syntheticPayPalInvoiceReminderConfigurationDetailProvider) GetInvoiceReminderConfiguration(_ context.Context, configurationID string) (PayPalInvoiceReminderConfigurationRaw, error) {
	if configurationID != PayPalInvoiceReminderConfigurationDetailReadID {
		return PayPalInvoiceReminderConfigurationRaw{}, ErrPayPalInvoiceReminderConfigurationDetailProvider
	}
	return PayPalInvoiceReminderConfigurationRaw{
		ID: PayPalInvoiceReminderConfigurationDetailReadID, Type: "BEFORE_DUE", Status: "ACTIVE",
		Interval: PayPalInvoiceReminderConfigurationRawInterval{Unit: "DAY", Value: 2}, Repetition: 1,
		Notification: &PayPalInvoiceReminderConfigurationRawNotification{SendToInvoicer: false},
		Metadata:     &PayPalInvoiceReminderConfigurationRawMetadata{CreatedTime: "2026-11-01T10:00:00Z", UpdatedTime: "2026-11-02T10:00:00Z"},
		Links: []PayPalInvoiceReminderConfigurationRawLink{
			{Href: "https://api-m.sandbox.paypal.com/v2/invoicing/reminders/RC-SYNTHREMINDER0001", Rel: "self", Method: "GET"},
			{Href: "https://api-m.sandbox.paypal.com/v2/invoicing/reminders/RC-SYNTHREMINDER0001", Rel: "replace", Method: "PUT"},
			{Href: "https://api-m.sandbox.paypal.com/v2/invoicing/reminders/RC-SYNTHREMINDER0001/suspend", Rel: "suspend", Method: "POST"},
			{Href: "https://api-m.sandbox.paypal.com/v2/invoicing/reminders/RC-SYNTHREMINDER0001/resume", Rel: "resume", Method: "POST"},
		},
	}, nil
}
