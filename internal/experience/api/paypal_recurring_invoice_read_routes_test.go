package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestNormalAPIRouterRegistersOwnerGatedSyntheticInvoiceReads(t *testing.T) {
	detailBody, err := json.Marshal(paypalRecurringInvoiceSeriesReadRequest{
		SeriesID: "RI-BHG1SYNTHETIC0001", ConfirmSyntheticRead: true,
		AcknowledgeScopes: execution.PayPalRecurringInvoiceSeriesReadScopes(),
	})
	if err != nil {
		t.Fatal(err)
	}
	rulesBody, err := json.Marshal(paypalRecurringInvoiceConditionalRulesReadRequest{
		ConfirmSyntheticRead: true,
		AcknowledgeScopes:    execution.PayPalRecurringInvoiceConditionalRulesReadScopes(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ruleDetailBody, err := json.Marshal(paypalRecurringInvoiceConditionalRuleDetailReadRequest{
		ConfirmSyntheticRead: true,
		ConditionalRuleID:    execution.PayPalRecurringInvoiceConditionalRuleDetailReadRuleID,
		AcknowledgeScopes:    execution.PayPalRecurringInvoiceConditionalRulesReadScopes(),
	})
	if err != nil {
		t.Fatal(err)
	}
	invoiceRuleDetailBody, err := json.Marshal(paypalInvoiceConditionalRuleDetailReadRequest{
		InvoiceID:            execution.PayPalInvoiceConditionalRuleDetailReadInvoiceID,
		ConditionalRuleID:    execution.PayPalInvoiceConditionalRuleDetailReadRuleID,
		ConfirmSyntheticRead: true,
		AcknowledgeScopes:    execution.PayPalInvoiceConditionalRuleDetailReadScopes(),
	})
	if err != nil {
		t.Fatal(err)
	}
	reminderDetailBody, err := json.Marshal(paypalInvoiceReminderConfigurationDetailReadRequest{
		ConfigurationID: "RC-SYNTHREMINDER0001", ConfirmExactRead: true,
		AcknowledgeScopes: execution.PayPalInvoiceReminderConfigurationReadScopes(),
	})
	if err != nil {
		t.Fatal(err)
	}
	templateDetailBody := `{"template_id":"TEMP-BHG2026SYNTH00001","confirm_exact_read":true,"acknowledge_exact_scope":true}`
	cases := []struct {
		name string
		path string
		body string
	}{
		{
			name: "series detail",
			path: "/api/v1/execution/paypal/recurring-invoices/show",
			body: string(detailBody),
		},
		{
			name: "series conditional rules",
			path: "/api/v1/execution/paypal/recurring-invoices/conditional-rules/read",
			body: string(rulesBody),
		},
		{
			name: "one recurring conditional rule detail",
			path: "/api/v1/execution/paypal/recurring-invoices/conditional-rules/detail/read",
			body: string(ruleDetailBody),
		},
		{
			name: "one invoice conditional rule detail",
			path: "/api/v1/execution/paypal/invoices/conditional-rules/detail/read",
			body: string(invoiceRuleDetailBody),
		},
		{
			name: "invoice reminder configuration detail",
			path: "/api/v1/execution/paypal/invoice-reminder-configurations/detail/read",
			body: string(reminderDetailBody),
		},
		{
			name: "invoice template detail",
			path: "/api/v1/execution/paypal/invoice-templates/detail/read",
			body: templateDetailBody,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Run("unqualified owner is denied", func(t *testing.T) {
				authorizer := &fakeSensitiveOwnerActionAuthorizer{status: unpackagedDevelopmentSecurityBoundary()}
				mux := http.NewServeMux()
				registerAPIRoutes(mux, &Handler{ownerActionAuthorizer: authorizer})

				response := httptest.NewRecorder()
				mux.ServeHTTP(response, localWriteRequest(http.MethodPost, testCase.path, testCase.body))
				if response.Code != http.StatusConflict || authorizer.calls != 0 {
					t.Fatalf("unqualified read = %d/%d %s; want fail-closed 409 before owner authorization", response.Code, authorizer.calls, response.Body.String())
				}
			})

			t.Run("qualified synthetic owner reaches mounted route", func(t *testing.T) {
				authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
				mux := http.NewServeMux()
				registerAPIRoutes(mux, &Handler{ownerActionAuthorizer: authorizer})

				response := httptest.NewRecorder()
				mux.ServeHTTP(response, localWriteRequest(http.MethodPost, testCase.path, testCase.body))
				if response.Code != http.StatusOK || authorizer.calls != 1 || !strings.Contains(response.Body.String(), `"synthetic_only":true`) {
					t.Fatalf("qualified synthetic read = %d/%d %s; want owner-authorized synthetic response", response.Code, authorizer.calls, response.Body.String())
				}
			})
		})
	}
}
