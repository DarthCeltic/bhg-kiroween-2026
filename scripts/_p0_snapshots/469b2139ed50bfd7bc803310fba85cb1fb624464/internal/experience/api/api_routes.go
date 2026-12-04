package api

import "net/http"

type apiRoutePolicy uint8

const (
	apiRouteOwnerVerified apiRoutePolicy = iota + 1
	apiRouteExactOwnerAction
	apiRoutePublicMetadata
	apiRouteOwnerBootstrap
)

type apiRoute struct {
	pattern string
	policy  apiRoutePolicy
	handler http.HandlerFunc
}

// apiRoutes is the core API route inventory. Feature registrars may add routes
// that need typed runtime dependencies, but each registrar must still apply an
// explicit access policy before the route is mounted.
func (h *Handler) apiRoutes() []apiRoute {
	return []apiRoute{
		{pattern: "GET /api/v1/security-boundary", policy: apiRoutePublicMetadata, handler: h.readSecurityBoundary},
		{pattern: "GET /api/v1/models/evaluations/policy", policy: apiRoutePublicMetadata, handler: h.modelEvaluationPolicy},
		{pattern: "GET /api/v1/models/evaluations/preflight", policy: apiRouteOwnerVerified, handler: h.modelEvaluationPreflight},
		{pattern: "GET /api/v1/owner-verification/status", policy: apiRoutePublicMetadata, handler: h.ownerVerificationStatus},
		{pattern: "GET /api/v1/owner-session/status", policy: apiRouteOwnerBootstrap, handler: h.ownerSessionStatus},
		{pattern: "POST /api/v1/owner-session/options", policy: apiRouteOwnerBootstrap, handler: h.ownerSessionOptions},
		{pattern: "POST /api/v1/owner-session/complete", policy: apiRouteOwnerBootstrap, handler: h.completeOwnerSession},
		{pattern: "POST /api/v1/owner-session/revoke", policy: apiRouteOwnerBootstrap, handler: h.revokeOwnerSession},
		{pattern: "POST /api/v1/owner-verification/enrollment/options", policy: apiRouteOwnerBootstrap, handler: h.ownerRegistrationOptions},
		{pattern: "POST /api/v1/owner-verification/enrollment/complete", policy: apiRouteOwnerBootstrap, handler: h.completeOwnerRegistration},
		{pattern: "POST /api/v1/owner-verification/synthetic-action/options", policy: apiRouteOwnerBootstrap, handler: h.protectedSyntheticActionOptions},
		{pattern: "POST /api/v1/owner-verification/synthetic-action/complete", policy: apiRouteOwnerBootstrap, handler: h.completeProtectedSyntheticAction},
		{pattern: "POST /api/v1/owner-verification/synthetic-action/cancel", policy: apiRouteOwnerBootstrap, handler: h.cancelProtectedSyntheticAction},
		{pattern: "POST /api/v1/owner-verification/credentials/recovery/options", policy: apiRouteOwnerBootstrap, handler: h.ownerCredentialRecoveryOptions},
		{pattern: "POST /api/v1/owner-verification/credentials/recovery/complete", policy: apiRouteOwnerBootstrap, handler: h.completeOwnerCredentialRecovery},
		{pattern: "POST /api/v1/owner-verification/credentials/recovery/cancel", policy: apiRouteOwnerBootstrap, handler: h.cancelOwnerCredentialRecovery},
		{pattern: "GET /api/v1/workbench", policy: apiRouteOwnerVerified, handler: h.workbench},
		{pattern: "GET /api/v1/research/status", policy: apiRouteOwnerVerified, handler: h.scrollResearchStatus},
		{pattern: "POST /api/v1/research/tools/{toolName}", policy: apiRouteOwnerVerified, handler: h.callScrollResearchTool},
		{pattern: "GET /api/v1/gmail/account", policy: apiRouteOwnerVerified, handler: h.gmailAccount},
		{pattern: "POST /api/v1/gmail/connect", policy: apiRouteOwnerVerified, handler: h.gmailStartConnect},
		{pattern: "GET /api/v1/gmail/connect/{flowID}", policy: apiRouteOwnerVerified, handler: h.gmailWaitConnect},
		{pattern: "POST /api/v1/gmail/connect/{flowID}/cancel", policy: apiRouteOwnerVerified, handler: h.gmailCancelConnect},
		{pattern: "DELETE /api/v1/gmail/account", policy: apiRouteOwnerVerified, handler: h.gmailDisconnect},
		{pattern: "POST /api/v1/gmail/threads", policy: apiRouteOwnerVerified, handler: h.gmailListThreads},
		{pattern: "GET /api/v1/gmail/pages/{pageHandle}", policy: apiRouteOwnerVerified, handler: h.gmailNextThreadPage},
		{pattern: "POST /api/v1/gmail/threads/{threadHandle}/capture", policy: apiRouteOwnerVerified, handler: h.gmailCaptureThread},
		{pattern: "POST /api/v1/gmail/sync", policy: apiRouteOwnerVerified, handler: h.gmailSyncHistory},
		{pattern: "GET /api/v1/gmail/sources", policy: apiRouteOwnerVerified, handler: h.gmailListSources},
		{pattern: "GET /api/v1/gmail/sources/{sourceRef}", policy: apiRouteOwnerVerified, handler: h.gmailReadSource},
		{pattern: "POST /api/v1/gmail/sources/{sourceRef}/wake", policy: apiRouteOwnerVerified, handler: h.gmailWakeSource},
		{pattern: "POST /api/v1/gmail/sources/{sourceRef}/model-preview", policy: apiRouteOwnerVerified, handler: h.previewGmailModelInput},
		{pattern: "POST /api/v1/gmail/sources/{sourceRef}/model-grants", policy: apiRouteOwnerVerified, handler: h.grantGmailModel},
		{pattern: "POST /api/v1/gmail/model-proposals", policy: apiRouteOwnerVerified, handler: h.proposeGmailTerms},
		{pattern: "GET /api/v1/passport/data/status", policy: apiRouteOwnerVerified, handler: h.passportPersonalStatus},
		{pattern: "GET /api/v1/passport/context/items", policy: apiRouteOwnerVerified, handler: h.listPassportPersonalItems},
		{pattern: "POST /api/v1/passport/context/import-preview", policy: apiRouteOwnerVerified, handler: h.inspectPassportContextExport},
		{pattern: "POST /api/v1/storage/restore-preview", policy: apiRouteOwnerVerified, handler: h.syntheticRestorePreview},
		{pattern: "GET /api/v1/storage/managed-backups", policy: apiRouteOwnerVerified, handler: h.listManagedLocalBackups},
		{pattern: "POST /api/v1/storage/managed-backups/{backupID}/restore-preview", policy: apiRouteOwnerVerified, handler: h.previewManagedLocalBackupRestore},
		{pattern: "POST /api/v1/passport/context/gmail/{sourceRef}/{messageRef}", policy: apiRouteOwnerVerified, handler: h.saveGmailContextToPassport},
		{pattern: "PUT /api/v1/passport/context/items/{itemID}", policy: apiRouteOwnerVerified, handler: h.correctPassportContext},
		{pattern: "POST /api/v1/passport/context/items/{itemID}/forget", policy: apiRouteOwnerVerified, handler: h.forgetPassportContext},
		{pattern: "GET /api/v1/passport/gmail-sources/{sourceRef}/forget-preview", policy: apiRouteOwnerVerified, handler: h.previewPassportGmailSourceForget},
		{pattern: "POST /api/v1/passport/gmail-sources/{sourceRef}/forget", policy: apiRouteOwnerVerified, handler: h.forgetPassportGmailSource},
		{pattern: "GET /api/v1/continuity/items", policy: apiRouteOwnerVerified, handler: h.listContinuityItems},
		{pattern: "POST /api/v1/context/preview", policy: apiRouteOwnerVerified, handler: h.previewContextPacket},
		{pattern: "GET /api/v1/mcp/access-requests", policy: apiRouteOwnerVerified, handler: h.listMCPAccessRequests},
		{pattern: "POST /api/v1/mcp/access-requests", policy: apiRouteOwnerVerified, handler: h.requestMCPAccess},
		{pattern: "POST /api/v1/mcp/access-requests/{requestID}/decision", policy: apiRouteOwnerVerified, handler: h.decideMCPAccess},
		{pattern: "POST /api/v1/mcp/access-requests/{requestID}/read", policy: apiRouteOwnerVerified, handler: h.readMCPContinuityItem},
		{pattern: "POST /api/v1/continuity/items", policy: apiRouteOwnerVerified, handler: h.createContinuityItem},
		{pattern: "PUT /api/v1/continuity/items/{itemID}", policy: apiRouteOwnerVerified, handler: h.reviseContinuityItem},
		{pattern: "DELETE /api/v1/continuity/items/{itemID}", policy: apiRouteOwnerVerified, handler: h.deleteContinuityItem},
		{pattern: "DELETE /api/v1/continuity/items", policy: apiRouteOwnerVerified, handler: h.clearContinuityItems},
		{pattern: "POST /api/v1/sources", policy: apiRouteOwnerVerified, handler: h.importSource},
		{pattern: "GET /api/v1/sources/{sourceID}", policy: apiRouteOwnerVerified, handler: h.sourceDetail},
		{pattern: "GET /api/v1/sources/{sourceID}/compare/{comparisonID}", policy: apiRouteOwnerVerified, handler: h.compareSources},
		{pattern: "GET /api/v1/sources/{sourceID}/compare/{comparisonID}/impact", policy: apiRouteOwnerVerified, handler: h.previewSourceImpact},
		{pattern: "POST /api/v1/sources/{sourceID}/compare/{comparisonID}/event", policy: apiRouteOwnerVerified, handler: h.receiveSourceComparisonEvent},
		{pattern: "POST /api/v1/sources/{sourceID}/compare/{comparisonID}/assertions/{assertionID}/review-hold", policy: apiRouteOwnerVerified, handler: h.placeAssertionReviewHold},
		{pattern: "GET /api/v1/sources/{sourceID}/impact-preview", policy: apiRouteOwnerVerified, handler: h.previewSourceLineage},
		{pattern: "PUT /api/v1/sources/{sourceID}/lineage", policy: apiRouteOwnerVerified, handler: h.declareSourcePredecessor},
		{pattern: "DELETE /api/v1/sources/{sourceID}/lineage", policy: apiRouteOwnerVerified, handler: h.retractSourcePredecessor},
		{pattern: "POST /api/v1/sources/{sourceID}/spans", policy: apiRouteOwnerVerified, handler: h.createSpan},
		{pattern: "POST /api/v1/assertions/history/query", policy: apiRouteOwnerVerified, handler: h.queryAssertionHistory},
		{pattern: "POST /api/v1/assertions/resolutions", policy: apiRouteExactOwnerAction, handler: h.recordAssertionResolution},
		{pattern: "POST /api/v1/assertions", policy: apiRouteOwnerVerified, handler: h.acceptAssertion},
		{pattern: "POST /api/v1/assertions/{assertionID}/retraction", policy: apiRouteOwnerVerified, handler: h.retractAssertion},
		{pattern: "POST /api/v1/assertions/{assertionID}/review-holds/{holdID}/release", policy: apiRouteOwnerVerified, handler: h.releaseAssertionReviewHold},
		{pattern: "POST /api/v1/events/preview", policy: apiRouteOwnerVerified, handler: h.previewEventRecipients},
		{pattern: "POST /api/v1/events", policy: apiRouteOwnerVerified, handler: h.receiveEvent},
		{pattern: "GET /api/v1/events/{eventID}/evidence-preview", policy: apiRouteOwnerVerified, handler: h.previewEventAsEvidence},
		{pattern: "POST /api/v1/events/{eventID}/evidence-source", policy: apiRouteOwnerVerified, handler: h.importEventAsEvidence},
		{pattern: "PUT /api/v1/agents/{agentID}/subscriptions", policy: apiRouteOwnerVerified, handler: h.updateAgentSubscriptions},
		{pattern: "DELETE /api/v1/wake-requests/{wakeID}", policy: apiRouteOwnerVerified, handler: h.cancelWakeRequest},
		{pattern: "GET /api/v1/wake-requests/{wakeID}/analysis-preview", policy: apiRouteOwnerVerified, handler: h.previewWakeAnalysis},
		{pattern: "POST /api/v1/wake-requests/{wakeID}/analysis-grants", policy: apiRouteOwnerVerified, handler: h.grantWakeAnalysis},
		{pattern: "POST /api/v1/wake-requests/{wakeID}/analysis", policy: apiRouteOwnerVerified, handler: h.analyzeWake},
		{pattern: "GET /api/v1/models", policy: apiRouteOwnerVerified, handler: h.scanModels},
		{pattern: "GET /api/v1/models/evaluations", policy: apiRouteOwnerVerified, handler: h.listModelEvaluations},
		{pattern: "POST /api/v1/models/evaluations", policy: apiRouteOwnerVerified, handler: h.startModelEvaluation},
		{pattern: "GET /api/v1/models/evaluations/{jobID}", policy: apiRouteOwnerVerified, handler: h.getModelEvaluation},
		{pattern: "DELETE /api/v1/models/evaluations/{jobID}", policy: apiRouteOwnerVerified, handler: h.cancelModelEvaluation},
		{pattern: "POST /api/v1/permissions/model-grants", policy: apiRouteOwnerVerified, handler: h.grantModel},
		{pattern: "DELETE /api/v1/permissions/model-grants/{grantID}", policy: apiRouteOwnerVerified, handler: h.revokeModelGrant},
		{pattern: "POST /api/v1/models/proposals", policy: apiRouteOwnerVerified, handler: h.proposeTerms},
		{pattern: "POST /api/v1/execution/drafts/preview", policy: apiRouteOwnerVerified, handler: h.previewInvoiceDraft},
		{pattern: "POST /api/v1/execution/drafts/reserve", policy: apiRouteOwnerVerified, handler: h.reserveInvoiceDraft},
		{pattern: "GET /api/v1/execution/gates", policy: apiRouteOwnerVerified, handler: h.dispatchReadiness},
		{pattern: "GET /api/v1/execution/operations", policy: apiRouteOwnerVerified, handler: h.listExecutionActivity},
		{pattern: "GET /api/v1/execution/operations/{operationID}/approval-readiness", policy: apiRouteOwnerVerified, handler: h.readExactActionApprovalReadiness},
		{pattern: "POST /api/v1/execution/operations/{operationID}/draft-review", policy: apiRouteOwnerVerified, handler: h.reviewSyntheticPayPalDraft},
		{pattern: "POST /api/v1/execution/operations/{operationID}/approval/options", policy: apiRouteExactOwnerAction, handler: h.beginSyntheticPayPalDraftApproval},
		{pattern: "POST /api/v1/execution/operations/{operationID}/approval/complete", policy: apiRouteExactOwnerAction, handler: h.completeSyntheticPayPalDraftApproval},
		{pattern: "POST /api/v1/execution/operations/{operationID}/approval/cancel", policy: apiRouteExactOwnerAction, handler: h.cancelSyntheticPayPalDraftApproval},
		{pattern: "POST /api/v1/execution/operations/{operationID}/result-review", policy: apiRouteOwnerVerified, handler: h.reviewSyntheticPayPalVerifiedResult},
		{pattern: "POST /api/v1/execution/operations/{operationID}/reconcile", policy: apiRouteOwnerVerified, handler: h.reconcileExecutionOperation},
		{pattern: "GET /api/v1/execution/source-frontier", policy: apiRouteOwnerVerified, handler: h.listExecutionSourceFrontier},
		{pattern: "POST /api/v1/execution/source-frontier/import", policy: apiRouteOwnerVerified, handler: h.importSyntheticExecutionSource},
		{pattern: "POST /api/v1/execution/source-frontier/{sourceID}/classification", policy: apiRouteOwnerVerified, handler: h.classifyExecutionSourceScope},
		{pattern: "POST /api/v1/execution/source-frontier/{sourceID}/extraction", policy: apiRouteOwnerVerified, handler: h.completeSyntheticExecutionSourceExtraction},
		{pattern: "GET /api/v1/execution/receipts/verify", policy: apiRouteOwnerVerified, handler: h.verifyExecutionReceipts},
		{pattern: "GET /api/v1/execution/paypal/sandbox-scopes", policy: apiRouteOwnerVerified, handler: h.latestPayPalSandboxScopes},
		{pattern: "POST /api/v1/execution/paypal/sandbox-scopes", policy: apiRouteOwnerVerified, handler: h.checkPayPalSandboxScopes},
		{pattern: "GET /api/v1/execution/paypal/invoice-read-check", policy: apiRouteOwnerVerified, handler: h.latestPayPalInvoiceReadCheck},
		{pattern: "POST /api/v1/execution/paypal/invoice-read-check", policy: apiRouteOwnerVerified, handler: h.checkPayPalInvoiceReadEndpoint},
		{pattern: "GET /api/v1/execution/paypal/sandbox-account-identity", policy: apiRouteOwnerVerified, handler: h.latestPayPalSandboxIdentity},
		{pattern: "POST /api/v1/execution/paypal/sandbox-account-identity/start", policy: apiRouteOwnerVerified, handler: h.startPayPalSandboxIdentity},
		{pattern: "GET /api/v1/execution/paypal/sandbox-account-identity/callback", policy: apiRouteOwnerVerified, handler: h.completePayPalSandboxIdentity},
		{pattern: "GET /api/v1/execution/paypal/draft-capability", policy: apiRouteOwnerVerified, handler: h.currentPayPalDraftCapability},
		{pattern: "POST /api/v1/execution/paypal/draft-capability", policy: apiRouteOwnerVerified, handler: h.grantPayPalDraftCapability},
		{pattern: "POST /api/v1/execution/paypal/draft-capability/{grantID}/revoke", policy: apiRouteOwnerVerified, handler: h.revokePayPalDraftCapability},
		{pattern: "GET /api/v1/execution/paypal/qualification", policy: apiRouteOwnerVerified, handler: h.payPalQualificationReadiness},
		{pattern: "GET /api/v1/execution/paypal/qualification/runs", policy: apiRouteOwnerVerified, handler: h.listPayPalQualificationRuns},
		{pattern: "POST /api/v1/execution/paypal/qualification/plans", policy: apiRouteOwnerVerified, handler: h.preparePayPalQualification},
		{pattern: "DELETE /api/v1/execution/paypal/qualification/plans/{runID}", policy: apiRouteOwnerVerified, handler: h.cancelPayPalQualification},
		{pattern: "POST /api/v1/execution/paypal/qualification/runs/{runID}", policy: apiRouteOwnerVerified, handler: h.runPayPalQualification},
	}
}

func registerAPIRoutes(mux *http.ServeMux, handler *Handler) {
	for _, route := range handler.apiRoutes() {
		switch route.policy {
		case apiRouteOwnerVerified:
			mux.HandleFunc(route.pattern, handler.requireSensitiveAuthorizationFor(route.handler))
		case apiRouteExactOwnerAction:
			mux.HandleFunc(route.pattern, handler.requireSensitiveAuthorizationAvailabilityFor(route.handler))
		case apiRoutePublicMetadata:
			mux.HandleFunc(route.pattern, route.handler)
		case apiRouteOwnerBootstrap:
			mux.HandleFunc(route.pattern, handler.requireOwnerVerificationManagerFor(route.handler))
		default:
			panic("API route has no recognized access policy: " + route.pattern)
		}
	}
	handler.registerAssertionLookupRoutes(mux)
	handler.registerProtectorTwinHistoryRoutes(mux)
	handler.registerConfiguredProtectorTwinHistoryPersistenceRoutes(mux)
	handler.registerContextDiscoveryRoutes(mux)
	handler.registerAgentRuntimeRoutes(mux)
	handler.registerPayPalPermissionAssessmentRoutes(mux)
	handler.registerPayPalMerchantAuthorityReceiptRoutes(mux)
	handler.registerConnectorLifecycleRoutes(mux)
	handler.registerPaperlessSyntheticPilotRoutes(mux)
	handler.registerContinuityLifecycleRoutes(mux)
	handler.registerWatchSessionRegistryRoutes(mux)
	handler.registerTaskContextEgressRoutes(mux)
	handler.RegisterVerifiedSourceScopeClassificationRoutes(mux)
	handler.registerDreamSyntheticRoutes(mux)
	handler.registerPayPalPartnerReferralReadRoutes(mux)
	handler.RegisterPayPalPartnerProfileReadRoutes(mux)
	handler.registerPayPalMerchantIntegrationStatusReadRoutes(mux)
	handler.registerPayPalMerchantTrackingLookupRoutes(mux)
	handler.registerSourceCorrectionDraftRoutes(mux)
	handler.registerPayPalTransactionSearchRoutes(mux)
	handler.registerPayPalPaymentExperienceProfilesReadRoutes(mux)
	handler.registerPayPalPaymentExperienceProfileDetailReadRoutes(mux)
	handler.registerPayPalBalanceReadRoutes(mux)
	handler.registerPayPalInvoiceTemplateReadRoutes(mux)
	handler.registerPayPalInvoiceReadRoutes(mux)
	handler.registerPayPalOrderReadRoutes(mux)
	handler.registerPayPalCatalogProductsReadRoutes(mux)
	handler.registerPayPalDisputesReadRoutes(mux)
	handler.registerPayPalSubscriptionReadRoutes(mux)
	handler.registerPayPalSubscriptionTransactionsReadRoutes(mux)
	handler.registerPayPalBillingPlanReadRoutes(mux)
	handler.registerPayPalPayoutBatchReadRoutes(mux)
	handler.registerPayPalPayoutItemReadRoutes(mux)
	handler.registerPayPalPayoutItemsListReadRoutes(mux)
	handler.registerPayPalReferencedPayoutReadRoutes(mux)
	handler.registerPayPalCaptureReadRoutes(mux)
	handler.registerPayPalRefundReadRoutes(mux)
	handler.registerPayPalTransactionReconciliationPreviewRoutes(mux)
	handler.registerPayPalTrackingReadRoutes(mux)
	handler.registerPayPalDailySummaryReadRoutes(mux)
	handler.registerPayPalBalanceNetSummaryReadRoutes(mux)
	handler.registerPayPalWebhookSubscriptionReadRoutes(mux)
	handler.registerPayPalWebhookEventTypeReadRoutes(mux)
	handler.registerPayPalWebhookEventReadRoutes(mux)
	handler.registerPayPalWebhookEventDetailReadRoutes(mux)
	handler.registerPayPalWebhookSubscriptionDetailReadRoutes(mux)
	handler.registerPayPalWebhookVerifySyntheticRoutes(mux)
	handler.registerPayPalInvoiceReminderConfigurationReadRoutes(mux)
	handler.registerPayPalInvoiceReminderConfigurationDetailReadRoutes(mux)
	handler.registerPayPalInvoiceTemplateDetailReadRoutes(mux)
	handler.registerPayPalRecurringInvoiceSeriesSearchRoutes(mux)
	handler.registerPayPalInvoiceConditionalRulesReadRoutes(mux)
	handler.registerPayPalRecurringInvoiceSeriesReadRoutes(mux)
	handler.registerPayPalRecurringInvoiceConditionalRulesReadRoutes(mux)
	handler.registerPayPalRecurringInvoiceConditionalRuleDetailReadRoutes(mux)
	handler.registerPayPalInvoiceConditionalRuleDetailReadRoutes(mux)
	handler.registerMCPResearchProposalRoutes(mux)
}

func (h *Handler) requireOwnerVerificationManagerFor(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.ownerVerification == nil {
			writeError(w, http.StatusConflict, "service-owned owner verification is unavailable in this runtime")
			return
		}
		next(w, r)
	}
}

func (h *Handler) requireSensitiveAuthorizationAvailabilityFor(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.requireSensitiveAuthorizationAvailable(w) {
			return
		}
		next(w, r)
	}
}

func (h *Handler) requireSensitiveAuthorizationFor(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.requireSensitiveAuthorization(w, r) {
			return
		}
		next(w, r)
	}
}
