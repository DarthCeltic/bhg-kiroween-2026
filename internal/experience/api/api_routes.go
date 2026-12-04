package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"github.com/DarthCeltic/brain-housing-group/internal/watch"
)

var ErrWatchRepositoryRoutesUnavailable = errors.New("qualified Watch repository routes are unavailable")

// ConfigureWatchRepositoryRegistryRoutes mounts the repository subhandler only
// after product storage has been selected. It preserves the original local
// host/origin check and leaves the unpackaged session Watch routes untouched.
// A nil registry/qualifier deliberately mounts a fail-closed 503 surface.
func ConfigureWatchRepositoryRegistryRoutes(
	candidate http.Handler,
	coreAddress string,
	uiOrigins []string,
	ownerID string,
	registry *watch.RepositoryRegistry,
	qualifier WatchRepositoryPersistenceQualifier,
) error {
	handler, ok := candidate.(*closeableHandler)
	if !ok || handler == nil || handler.api == nil || handler.Handler == nil ||
		handler.api.uiReturnURL != "http://"+coreAddress+"/commitments/?view=workbench" || ownerID == "" {
		return ErrWatchRepositoryRoutesUnavailable
	}
	if _, already := handler.Handler.(*watchRepositoryRouting); already {
		return ErrWatchRepositoryRoutesUnavailable
	}
	for _, origin := range uiOrigins {
		if !validLocalOrigin(origin) {
			return ErrWatchRepositoryRoutesUnavailable
		}
	}
	repositoryMux := http.NewServeMux()
	var impactReader WatchRepositoryImpactReader
	if registry != nil && qualifier != nil {
		impactReader = currentWatchRepositoryImpactReader{handler: handler.api}
	}
	handler.api.registerWatchRepositoryRegistryRoutes(repositoryMux, registry, qualifier, impactReader)
	handler.Handler = &watchRepositoryRouting{
		current:    handler.Handler,
		repository: handler.api.localOnly(handler.api.currentWatchRepositoryOwnerSession(repositoryMux, ownerID), coreAddress, uiOrigins...),
	}
	return nil
}

// The repository path has a separate current-session boundary even when a
// synthetic test authorizer accepts generic sensitive actions. Reopen loses
// process-local sessions, so an old cookie cannot read retained references.
func (h *Handler) currentWatchRepositoryOwnerSession(next http.Handler, ownerID string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		workflow, ok := h.ownerSessions.(ownerSessionWorkflow)
		if !ok || workflow == nil {
			writeError(w, http.StatusServiceUnavailable, "service-owned Watch owner sessions are unavailable")
			return
		}
		cookie, err := r.Cookie(ownerSessionCookieName)
		if err != nil || cookie.Value == "" {
			writeError(w, http.StatusUnauthorized, "a current owner session is required for Watch repository review")
			return
		}
		session, err := workflow.ResolveOwnerSession(r.Context(), cookie.Value)
		if err != nil || session.OwnerID() != ownerID {
			writeError(w, http.StatusUnauthorized, "a current owner session is required for Watch repository review")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type watchRepositoryRouting struct {
	current    http.Handler
	repository http.Handler
}

func (routing *watchRepositoryRouting) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/v1/watch/repository-registry" ||
		strings.HasPrefix(r.URL.Path, "/api/v1/watch/repository-registry/") {
		routing.repository.ServeHTTP(w, r)
		return
	}
	routing.current.ServeHTTP(w, r)
}

type apiRoutePolicy uint8

const (
	apiRouteOwnerVerified apiRoutePolicy = iota + 1
	apiRouteExactOwnerAction
	apiRoutePublicMetadata
	apiRouteOwnerBootstrap
	apiRoutePackagedBrokerCallback
	apiRoutePackagedOwnerSessionRead
	apiRoutePackagedOwnerSessionWrite
	apiRoutePackagedExactOwnerAction
	apiRoutePublicFixedSampleRead
	apiRouteLocalExplicitRead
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
		{pattern: "GET /api/v1/models/evaluations/oracle-adoption", policy: apiRouteOwnerVerified, handler: h.modelOracleAdoptionStatus},
		{pattern: "POST /api/v1/models/evaluations/oracle-adoption/options", policy: apiRouteOwnerVerified, handler: h.beginModelOracleAdoption},
		{pattern: "POST /api/v1/models/evaluations/oracle-adoption/complete", policy: apiRouteOwnerVerified, handler: h.completeModelOracleAdoption},
		{pattern: "POST /api/v1/models/evaluations/oracle-adoption/cancel", policy: apiRouteOwnerVerified, handler: h.cancelModelOracleAdoption},
		{pattern: "POST /api/v1/models/evaluations/{jobID}/qualification/options", policy: apiRouteOwnerBootstrap, handler: h.beginModelQualification},
		{pattern: "GET /api/v1/models/evaluations/{jobID}/qualification/readiness", policy: apiRouteOwnerBootstrap, handler: h.readModelQualificationReadiness},
		{pattern: "POST /api/v1/models/evaluations/{jobID}/qualification/complete", policy: apiRouteOwnerBootstrap, handler: h.completeModelQualification},
		{pattern: "POST /api/v1/models/evaluations/{jobID}/qualification/cancel", policy: apiRouteOwnerBootstrap, handler: h.cancelModelQualification},
		{pattern: "GET /api/v1/models/evaluations/preflight", policy: apiRouteOwnerVerified, handler: h.modelEvaluationPreflight},
		{pattern: "GET /api/v1/models/decision-classifier/synthetic-conformance", policy: apiRouteOwnerVerified, handler: h.syntheticDecisionClassifierConformance},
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
		{pattern: "POST /api/v1/owner-verification/synthetic-passport/options", policy: apiRouteOwnerBootstrap, handler: h.syntheticPassportSaveOptions},
		{pattern: "POST /api/v1/owner-verification/synthetic-passport/complete", policy: apiRouteOwnerBootstrap, handler: h.completeSyntheticPassportSave},
		{pattern: "POST /api/v1/owner-verification/synthetic-passport/cancel", policy: apiRouteOwnerBootstrap, handler: h.cancelSyntheticPassportSave},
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
		{pattern: "GET /api/v1/google-calendar/account", policy: apiRouteOwnerVerified, handler: h.googleCalendarAccount},
		{pattern: "GET /api/v1/google-calendar/readiness", policy: apiRoutePublicMetadata, handler: h.googleCalendarReadinessStatus},
		{pattern: "POST /api/v1/google-calendar/connect", policy: apiRouteOwnerVerified, handler: h.googleCalendarStartConnect},
		{pattern: "GET /api/v1/google-calendar/connect/{flowID}", policy: apiRouteOwnerVerified, handler: h.googleCalendarWaitConnect},
		{pattern: "POST /api/v1/google-calendar/connect/{flowID}/cancel", policy: apiRouteOwnerVerified, handler: h.googleCalendarCancelConnect},
		{pattern: "DELETE /api/v1/google-calendar/account", policy: apiRouteOwnerVerified, handler: h.googleCalendarDisconnect},
		{pattern: "GET /api/v1/google-calendar/calendars", policy: apiRouteOwnerVerified, handler: h.googleCalendarListCalendars},
		{pattern: "PUT /api/v1/google-calendar/calendar", policy: apiRouteOwnerVerified, handler: h.googleCalendarSelectCalendar},
		{pattern: "GET /api/v1/google-calendar/events", policy: apiRouteOwnerVerified, handler: h.googleCalendarEvents},
		{pattern: "POST /api/v1/catalyst/inventory-read", policy: apiRouteOwnerVerified, handler: h.readCatalystCenterInventory},
		{pattern: "GET /api/v1/weather/washington-monument/hourly", policy: apiRoutePublicFixedSampleRead, handler: h.readNWSHourlyForecast},
		{pattern: "POST /api/v1/weather/hourly", policy: apiRouteLocalExplicitRead, handler: h.readNWSLocationHourlyForecast},
		{pattern: "GET /api/v1/traffic/nyc/sample-segment", policy: apiRoutePublicFixedSampleRead, handler: h.readNYCTrafficSample},
		{pattern: "POST /api/v1/life-pulse/search", policy: apiRouteLocalExplicitRead, handler: h.searchLifePulseNews},
		{pattern: "POST /api/v1/life-pulse/legislation", policy: apiRouteLocalExplicitRead, handler: h.searchLifePulseLegislation},
		{pattern: "POST /api/v1/life-pulse/sports/schedule", policy: apiRouteLocalExplicitRead, handler: h.searchLifePulseSportsSchedule},
		{pattern: "POST /api/v1/life-pulse/sports/results", policy: apiRouteLocalExplicitRead, handler: h.searchLifePulseSportsResults},
		{pattern: "POST /api/v1/life-pulse/events", policy: apiRouteLocalExplicitRead, handler: h.searchLifePulseEvents},
		{pattern: "POST /api/v1/life-pulse/releases", policy: apiRouteLocalExplicitRead, handler: h.searchLifePulseReleases},
		{pattern: "POST /api/v1/life-pulse/weather-alerts", policy: apiRouteLocalExplicitRead, handler: h.readLifePulseNWSAlerts},
		{pattern: "POST /api/v1/planning-handoffs/session", policy: apiRouteLocalExplicitRead, handler: h.createPlanningSessionHandoff},
		{pattern: "POST /api/v1/planning-handoffs/session/consume", policy: apiRouteLocalExplicitRead, handler: h.consumePlanningSessionHandoff},
		{pattern: "GET /api/v1/life-pulse/preferences", policy: apiRoutePackagedOwnerSessionRead, handler: h.readLifePulsePreferences},
		{pattern: "PUT /api/v1/life-pulse/preferences", policy: apiRoutePackagedOwnerSessionWrite, handler: h.saveLifePulsePreferences},
		{pattern: "DELETE /api/v1/life-pulse/preferences", policy: apiRoutePackagedOwnerSessionWrite, handler: h.forgetLifePulsePreferences},
		{pattern: "GET /api/v1/passport/data/status", policy: apiRouteOwnerVerified, handler: h.passportPersonalStatus},
		{pattern: "GET /api/v1/passport/context/items", policy: apiRouteOwnerVerified, handler: h.listPassportPersonalItems},
		{pattern: "POST /api/v1/passport/context/import-preview", policy: apiRouteOwnerVerified, handler: h.inspectPassportContextExport},
		{pattern: "POST /api/v1/storage/restore-preview", policy: apiRouteOwnerVerified, handler: h.syntheticRestorePreview},
		{pattern: "GET /api/v1/storage/managed-backups", policy: apiRouteOwnerVerified, handler: h.listManagedLocalBackups},
		{pattern: "POST /api/v1/storage/managed-backups", policy: apiRouteOwnerVerified, handler: h.createManagedLocalBackup},
		{pattern: "POST /api/v1/storage/managed-backups/stages/{backupID}/discard", policy: apiRouteOwnerVerified, handler: h.discardManagedLocalBackupStage},
		{pattern: "POST /api/v1/storage/managed-backups/{backupID}/restore-preview", policy: apiRouteOwnerVerified, handler: h.previewManagedLocalBackupRestore},
		{pattern: "GET /api/v1/storage/full-forget/status", policy: apiRoutePackagedOwnerSessionRead, handler: h.fullForgetStatus},
		{pattern: "POST /api/v1/storage/full-forget/review", policy: apiRoutePackagedOwnerSessionRead, handler: h.reviewFullForget},
		{pattern: "POST /api/v1/storage/full-forget/options", policy: apiRoutePackagedExactOwnerAction, handler: h.beginFullForget},
		{pattern: "POST /api/v1/storage/full-forget/complete", policy: apiRoutePackagedExactOwnerAction, handler: h.completeFullForget},
		{pattern: "POST /api/v1/storage/full-forget/cancel", policy: apiRoutePackagedExactOwnerAction, handler: h.cancelFullForget},
		{pattern: "GET /api/v1/storage/full-forget/operation", policy: apiRoutePackagedOwnerSessionRead, handler: h.fullForgetOperationStatus},
		{pattern: "POST /api/v1/storage/full-forget/reconcile/options", policy: apiRoutePackagedExactOwnerAction, handler: h.beginFullForgetReconciliation},
		{pattern: "POST /api/v1/storage/full-forget/reconcile/complete", policy: apiRoutePackagedExactOwnerAction, handler: h.completeFullForget},
		{pattern: "POST /api/v1/storage/portable-exports", policy: apiRouteOwnerVerified, handler: h.retireLegacyPortableZIPRecovery},
		{pattern: "POST /api/v1/storage/portable-import-preview", policy: apiRouteOwnerVerified, handler: h.retireLegacyPortableZIPRecovery},
		{pattern: "POST /api/v1/storage/legacy-zip/preview", policy: apiRouteOwnerVerified, handler: h.previewManagedPortableImport},
		{pattern: "POST /api/v1/storage/portable-archives", policy: apiRouteOwnerVerified, handler: h.createPortableRecoveryArchive},
		{pattern: "POST /api/v1/storage/portable-archives/{archiveID}/release", policy: apiRouteOwnerVerified, handler: h.releasePortableRecoveryArchive},
		{pattern: "POST /api/v1/storage/portable-archives/{archiveID}/verify-delivery", policy: apiRouteOwnerVerified, handler: h.verifyPortableRecoveryArchiveDelivery},
		{pattern: "POST /api/v1/storage/portable-archives/{archiveID}/confirm-delivery", policy: apiRouteOwnerVerified, handler: h.confirmPortableRecoveryArchiveDelivery},
		{pattern: "POST /api/v1/storage/portable-restore/preview", policy: apiRouteOwnerVerified, handler: h.previewPortableRecoveryArchive},
		{pattern: "GET /api/v1/storage/portable-restore/candidates", policy: apiRouteOwnerVerified, handler: h.listPortableRestoreCandidates},
		{pattern: "POST /api/v1/storage/portable-restore/{candidateID}/discard", policy: apiRouteOwnerVerified, handler: h.discardPortableRestoreCandidate},
		{pattern: "POST /api/v1/storage/portable-restore/{candidateID}/review", policy: apiRouteOwnerVerified, handler: h.reviewPortableRestoreOwnerAction},
		{pattern: "POST /api/v1/storage/portable-restore/{candidateID}/activate", policy: apiRouteOwnerVerified, handler: h.activatePortableRestoreOwnerAction},
		{pattern: "POST /api/v1/storage/portable-restore/status", policy: apiRouteOwnerVerified, handler: h.readPortableRestoreOwnerActionStatus},
		{pattern: "POST /api/v1/storage/portable-restore/reconcile", policy: apiRouteOwnerVerified, handler: h.reconcilePortableRestoreOwnerAction},
		{pattern: "POST /api/v1/passport/context/gmail/{sourceRef}/{messageRef}", policy: apiRouteOwnerVerified, handler: h.saveGmailContextToPassport},
		{pattern: "PUT /api/v1/passport/context/items/{itemID}", policy: apiRouteOwnerVerified, handler: h.correctPassportContext},
		{pattern: "POST /api/v1/passport/context/items/{itemID}/forget", policy: apiRouteOwnerVerified, handler: h.forgetPassportContext},
		{pattern: "GET /api/v1/passport/gmail-sources/{sourceRef}/forget-preview", policy: apiRouteOwnerVerified, handler: h.previewPassportGmailSourceForget},
		{pattern: "POST /api/v1/passport/gmail-sources/{sourceRef}/forget", policy: apiRouteOwnerVerified, handler: h.forgetPassportGmailSource},
		{pattern: "GET /api/v1/continuity/items", policy: apiRouteOwnerVerified, handler: h.listContinuityItems},
		{pattern: "GET /api/v1/life-pulse/continuity-index", policy: apiRouteOwnerVerified, handler: h.lifePulseContinuityIndex},
		{pattern: "GET /api/v1/life-pulse/continuity-items/{itemID}", policy: apiRouteOwnerVerified, handler: h.readLifePulseContinuityContextItem},
		{pattern: "GET /api/v1/accepted-plan", policy: apiRoutePackagedOwnerSessionRead, handler: h.readAcceptedPlan},
		{pattern: "GET /api/v1/accepted-plan/source-options", policy: apiRoutePackagedOwnerSessionRead, handler: h.listAcceptedPlanSourceOptions},
		{pattern: "PUT /api/v1/accepted-plan", policy: apiRoutePackagedOwnerSessionWrite, handler: h.saveAcceptedPlan},
		{pattern: "PUT /api/v1/accepted-plan/proposal", policy: apiRoutePackagedOwnerSessionWrite, handler: h.saveAcceptedPlanProposal},
		{pattern: "POST /api/v1/accepted-plan/forget", policy: apiRoutePackagedOwnerSessionWrite, handler: h.forgetAcceptedPlan},
		{pattern: "GET /api/v1/household-plan", policy: apiRoutePackagedOwnerSessionRead, handler: h.readHouseholdPlan},
		{pattern: "PUT /api/v1/household-plan", policy: apiRoutePackagedOwnerSessionWrite, handler: h.saveHouseholdPlan},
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
		{pattern: "GET /api/v1/execution/approvals/{approvalID}/readiness", policy: apiRouteOwnerVerified, handler: h.readExactActionApprovalReadinessByID},
		{pattern: "POST /api/v1/execution/operations/{operationID}/draft-review", policy: apiRouteOwnerVerified, handler: h.reviewSyntheticPayPalDraft},
		{pattern: "POST /api/v1/execution/operations/{operationID}/approval/options", policy: apiRouteExactOwnerAction, handler: h.beginSyntheticPayPalDraftApproval},
		{pattern: "POST /api/v1/execution/operations/{operationID}/approval/complete", policy: apiRouteExactOwnerAction, handler: h.completeSyntheticPayPalDraftApproval},
		{pattern: "POST /api/v1/execution/operations/{operationID}/create/complete", policy: apiRouteExactOwnerAction, handler: h.completeSyntheticPayPalDraftCreate},
		{pattern: "POST /api/v1/execution/operations/{operationID}/approval/cancel", policy: apiRouteExactOwnerAction, handler: h.cancelSyntheticPayPalDraftApproval},
		{pattern: "POST /api/v1/execution/operations/{operationID}/result-review", policy: apiRouteOwnerVerified, handler: h.reviewSyntheticPayPalVerifiedResult},
		{pattern: "POST /api/v1/execution/operations/{operationID}/reconcile", policy: apiRouteOwnerVerified, handler: h.reconcileExecutionOperation},
		{pattern: "GET /api/v1/execution/source-frontier", policy: apiRouteOwnerVerified, handler: h.listExecutionSourceFrontier},
		{pattern: "POST /api/v1/execution/source-frontier/import", policy: apiRouteOwnerVerified, handler: h.importSyntheticExecutionSource},
		{pattern: "POST /api/v1/execution/source-frontier/{sourceID}/classification", policy: apiRouteOwnerVerified, handler: h.classifyExecutionSourceScope},
		{pattern: "POST /api/v1/execution/source-frontier/{sourceID}/extraction", policy: apiRouteOwnerVerified, handler: h.completeSyntheticExecutionSourceExtraction},
		{pattern: "GET /api/v1/execution/receipts/verify", policy: apiRouteOwnerVerified, handler: h.verifyExecutionReceipts},
		{pattern: "GET /api/v1/execution/paypal/sandbox-scopes", policy: apiRouteOwnerVerified, handler: h.latestPayPalSandboxScopes},
		{pattern: "GET /api/v1/execution/paypal/sandbox-credentials/status", policy: apiRoutePackagedOwnerSessionRead, handler: h.paypalSandboxCredentialSlotStatus},
		{pattern: "POST /api/v1/execution/paypal/sandbox-credentials/save/options", policy: apiRoutePackagedExactOwnerAction, handler: h.beginPayPalSandboxCredentialSave},
		{pattern: "POST /api/v1/execution/paypal/sandbox-credentials/save/complete", policy: apiRoutePackagedExactOwnerAction, handler: h.completePayPalSandboxCredentialSave},
		{pattern: "POST /api/v1/execution/paypal/sandbox-credentials/delete/options", policy: apiRoutePackagedExactOwnerAction, handler: h.beginPayPalSandboxCredentialDelete},
		{pattern: "POST /api/v1/execution/paypal/sandbox-credentials/delete/complete", policy: apiRoutePackagedExactOwnerAction, handler: h.completePayPalSandboxCredentialDelete},
		{pattern: "GET /api/v1/execution/paypal/read-capability", policy: apiRoutePackagedOwnerSessionRead, handler: h.payPalProtectedReadCapabilityStatus},
		{pattern: "POST /api/v1/execution/paypal/sandbox-scopes", policy: apiRoutePackagedOwnerSessionRead, handler: h.checkPayPalSandboxScopes},
		{pattern: "POST /api/v1/execution/paypal/first-party/dashboard-review/options", policy: apiRouteExactOwnerAction, handler: h.beginPayPalDashboardSellerAppReview},
		{pattern: "POST /api/v1/execution/paypal/first-party/dashboard-review/complete", policy: apiRouteExactOwnerAction, handler: h.completePayPalDashboardSellerAppReview},
		{pattern: "POST /api/v1/execution/paypal/first-party/invoices/{invoiceID}/read/options", policy: apiRoutePackagedExactOwnerAction, handler: h.beginPayPalExactInvoiceRead},
		{pattern: "POST /api/v1/execution/paypal/first-party/invoices/{invoiceID}/read/complete", policy: apiRoutePackagedExactOwnerAction, handler: h.completePayPalExactInvoiceRead},
		{pattern: "GET /api/v1/execution/paypal/invoice-read-check", policy: apiRouteOwnerVerified, handler: h.latestPayPalInvoiceReadCheck},
		{pattern: "POST /api/v1/execution/paypal/invoice-read-check", policy: apiRouteOwnerVerified, handler: h.checkPayPalInvoiceReadEndpoint},
		{pattern: "GET /api/v1/execution/paypal/sandbox-account-identity", policy: apiRouteOwnerVerified, handler: h.latestPayPalSandboxIdentity},
		{pattern: "POST /api/v1/execution/paypal/sandbox-account-identity/start", policy: apiRoutePackagedBrokerCallback, handler: h.rejectWebPayPalSandboxIdentityStart},
		{pattern: "GET /api/v1/execution/paypal/sandbox-account-identity/callback", policy: apiRoutePackagedBrokerCallback, handler: h.rejectWebPayPalSandboxIdentityCallback},
		{pattern: "POST /internal/paypal/sandbox-account-identity/start", policy: apiRoutePackagedBrokerCallback, handler: h.startPayPalSandboxIdentity},
		{pattern: "POST /internal/paypal/sandbox-account-identity/broker-ready", policy: apiRoutePackagedBrokerCallback, handler: h.verifyPayPalSandboxIdentityBrokerReady},
		{pattern: "POST /internal/paypal/sandbox-account-identity/callback", policy: apiRoutePackagedBrokerCallback, handler: h.completePayPalSandboxIdentityBrokerForward},
		{pattern: "GET /api/v1/execution/paypal/draft-capability", policy: apiRouteOwnerVerified, handler: h.currentPayPalDraftCapability},
		{pattern: "POST /api/v1/execution/paypal/draft-capability", policy: apiRouteOwnerVerified, handler: h.grantPayPalDraftCapability},
		{pattern: "POST /api/v1/execution/paypal/draft-capability/{grantID}/revoke", policy: apiRouteOwnerVerified, handler: h.revokePayPalDraftCapability},
		{pattern: "GET /api/v1/execution/paypal/qualification", policy: apiRouteOwnerVerified, handler: h.payPalQualificationReadiness},
		{pattern: "GET /api/v1/execution/paypal/qualification/runs", policy: apiRouteOwnerVerified, handler: h.listPayPalQualificationRuns},
		{pattern: "POST /api/v1/execution/paypal/qualification/plans", policy: apiRouteOwnerVerified, handler: h.preparePayPalQualification},
		{pattern: "DELETE /api/v1/execution/paypal/qualification/plans/{runID}", policy: apiRouteOwnerVerified, handler: h.cancelPayPalQualification},
		{pattern: "POST /api/v1/execution/paypal/qualification/runs/{runID}", policy: apiRouteOwnerVerified, handler: h.runPayPalQualification},
		{pattern: "POST /api/v1/execution/paypal/operation-proofs/plans", policy: apiRoutePackagedOwnerSessionRead, handler: h.preparePayPalOperationProof},
		{pattern: "POST /api/v1/execution/paypal/operation-proofs/runs/{runID}/owner/options", policy: apiRoutePackagedExactOwnerAction, handler: h.beginPayPalOperationProof},
		{pattern: "POST /api/v1/execution/paypal/operation-proofs/runs/{runID}/owner/complete", policy: apiRoutePackagedExactOwnerAction, handler: h.completePayPalOperationProof},
		{pattern: "GET /api/v1/execution/paypal/operation-proofs/runs", policy: apiRouteOwnerVerified, handler: h.listPayPalOperationProofs},
		{pattern: "GET /api/v1/execution/paypal/operation-proofs/runs/{runID}", policy: apiRouteOwnerVerified, handler: h.readPayPalOperationProof},
		{pattern: "GET /api/v1/finance/plaid/items", policy: apiRoutePackagedOwnerSessionRead, handler: h.plaidSandboxItems},
		{pattern: "GET /api/v1/finance/plaid/sandbox-credentials/status", policy: apiRoutePackagedOwnerSessionRead, handler: h.plaidSandboxCredentialStatus},
		{pattern: "POST /api/v1/finance/plaid/sandbox-credentials/save/options", policy: apiRoutePackagedExactOwnerAction, handler: h.beginPlaidSandboxCredentialSave},
		{pattern: "POST /api/v1/finance/plaid/sandbox-credentials/save/complete", policy: apiRoutePackagedExactOwnerAction, handler: h.completePlaidSandboxCredentialSave},
		{pattern: "POST /api/v1/finance/plaid/sandbox-credentials/delete/options", policy: apiRoutePackagedExactOwnerAction, handler: h.beginPlaidSandboxCredentialDelete},
		{pattern: "POST /api/v1/finance/plaid/sandbox-credentials/delete/complete", policy: apiRoutePackagedExactOwnerAction, handler: h.completePlaidSandboxCredentialDelete},
		{pattern: "POST /api/v1/finance/plaid/link-token", policy: apiRoutePackagedOwnerSessionWrite, handler: h.createPlaidSandboxLinkToken},
		{pattern: "POST /api/v1/finance/plaid/public-token/exchange", policy: apiRoutePackagedOwnerSessionWrite, handler: h.exchangePlaidSandboxPublicToken},
		{pattern: "POST /api/v1/finance/plaid/items/{itemID}/sync", policy: apiRoutePackagedOwnerSessionWrite, handler: h.syncPlaidSandboxItem},
		{pattern: "GET /api/v1/finance/plaid/items/{itemID}/transactions", policy: apiRoutePackagedOwnerSessionRead, handler: h.plaidSandboxTransactions},
		{pattern: "POST /api/v1/finance/plaid/items/{itemID}/forget", policy: apiRoutePackagedOwnerSessionWrite, handler: h.forgetPlaidSandboxItem},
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
		case apiRoutePublicFixedSampleRead:
			mux.HandleFunc(route.pattern, route.handler)
		case apiRouteLocalExplicitRead:
			mux.HandleFunc(route.pattern, requireLocalExplicitRead(route.handler))
		case apiRouteOwnerBootstrap:
			mux.HandleFunc(route.pattern, handler.requireOwnerVerificationManagerFor(route.handler))
		case apiRoutePackagedBrokerCallback:
			mux.HandleFunc(route.pattern, handler.requireVerifiedPackagedBrokerFor(route.handler))
		case apiRoutePackagedOwnerSessionRead:
			mux.HandleFunc(route.pattern, handler.requirePackagedOwnerSessionReadFor(route.handler))
		case apiRoutePackagedOwnerSessionWrite:
			mux.HandleFunc(route.pattern, handler.requirePackagedOwnerSessionWriteFor(route.handler))
		case apiRoutePackagedExactOwnerAction:
			mux.HandleFunc(route.pattern, handler.requirePackagedOwnerSessionReadFor(
				handler.requireSensitiveAuthorizationAvailabilityFor(route.handler)))
		default:
			panic("API route has no recognized access policy: " + route.pattern)
		}
	}
	handler.registerAssertionLookupRoutes(mux)
	handler.registerProtectorTwinHistoryRoutes(mux)
	handler.registerConfiguredProtectorTwinHistoryPersistenceRoutes(mux)
	handler.registerConfiguredProtectorTwinHistoryForgetRoutes(mux)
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

// requireVerifiedPackagedBrokerFor protects the broker-only PayPal handoff and
// callback routes. The interactive system browser has no BHG WebView owner
// cookie; only the broker process authenticated by the protected service pipe
// may start or forward the current one-use flow. Ordinary API routes keep
// their normal owner session/authorization middleware.
func (h *Handler) requireVerifiedPackagedBrokerFor(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		peer, ok := verifiedtransport.PackagedBrokerPipeClientFromContext(r.Context())
		if !ok || peer.PackageFamily == "" {
			writeError(w, http.StatusForbidden, "the PayPal callback is accepted only from the verified packaged broker pipe")
			return
		}
		next(w, r)
	}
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
