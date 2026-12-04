package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
)

const maxProtectorTwinHistoryEvents = 100_000

var (
	errProtectorTwinHistoryInvalid = errors.New("Protector Twin history is invalid")
	errProtectorTwinHistoryLarge   = errors.New("Protector Twin history exceeds its bounded read limit")
)

type protectorTwinHistoryAssertion struct {
	ID                    string `json:"assertion_id"`
	Version               int    `json:"assertion_version"`
	SHA256                string `json:"assertion_sha256"`
	SupersedesAssertionID string `json:"supersedes_assertion_id,omitempty"`
}

type protectorTwinHistorySource struct {
	ID         string `json:"source_id"`
	VersionSHA string `json:"version_sha256"`
	ByteLength int    `json:"byte_length"`
}

type protectorTwinHistorySpan struct {
	ID          string `json:"span_id"`
	SourceID    string `json:"source_id"`
	StartByte   int    `json:"start_byte"`
	EndByte     int    `json:"end_byte"`
	QuoteSHA256 string `json:"quote_sha256"`
}

type protectorTwinHistoryEvent struct {
	Sequence     uint64    `json:"sequence"`
	Kind         string    `json:"kind"`
	EntityType   string    `json:"entity_type"`
	EntityID     string    `json:"entity_id"`
	OccurredAt   time.Time `json:"occurred_at"`
	DetailSHA256 string    `json:"detail_sha256"`
	PreviousHash string    `json:"previous_event_sha256,omitempty"`
	Hash         string    `json:"event_sha256"`
}

type protectorTwinHistoryResponse struct {
	SchemaVersion    string                        `json:"schema_version"`
	Assertion        protectorTwinHistoryAssertion `json:"assertion"`
	Source           protectorTwinHistorySource    `json:"source"`
	EvidenceSpan     protectorTwinHistorySpan      `json:"evidence_span"`
	HistoryEvents    []protectorTwinHistoryEvent   `json:"history_events"`
	HistoryIntegrity string                        `json:"history_integrity"`
	DataBoundary     string                        `json:"data_boundary"`
	Retention        string                        `json:"retention"`
	Recovery         string                        `json:"recovery"`
	Vault            string                        `json:"vault_qualification"`
	Erasure          string                        `json:"erasure_guarantee"`
	IntegrityNote    string                        `json:"integrity_note"`
	NoExternalSend   bool                          `json:"no_external_send"`
}

type protectorTwinExpectedHistoryEvent struct {
	detailSHA256 string
	occurredAt   time.Time
}

// registerProtectorTwinHistoryRoutes exposes an owner-gated, read-only view of
// one assertion's source-linked session history. It does not read a durable
// Twin store or claim restart recovery.
func (h *Handler) registerProtectorTwinHistoryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/twin/assertions/{assertionID}/history", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h.requireSensitiveAuthorizationFor(h.readProtectorTwinHistory)(w, r)
	})
}

func (h *Handler) readProtectorTwinHistory(w http.ResponseWriter, r *http.Request) {
	if h.evidence == nil {
		writeError(w, http.StatusServiceUnavailable, "session evidence is unavailable")
		return
	}
	if len(r.URL.Query()) != 0 {
		writeError(w, http.StatusBadRequest, "the exact assertion ID is the only history selector")
		return
	}
	assertionID := r.PathValue("assertionID")
	if assertionID == "" || len(assertionID) > 128 || strings.TrimSpace(assertionID) != assertionID {
		writeError(w, http.StatusBadRequest, "choose one exact assertion ID")
		return
	}

	initial := h.evidence.Overview()
	if len(initial.History) > maxProtectorTwinHistoryEvents {
		writeError(w, http.StatusRequestEntityTooLarge, "session history exceeds the bounded Twin history read limit")
		return
	}
	assertion, ok := uniqueTwinHistoryAssertion(initial.Assertions, assertionID)
	if !ok {
		writeError(w, http.StatusNotFound, "assertion ID was not found in this session")
		return
	}
	source, sourceExists := findSourceInOverview(initial.Sources, assertion.SourceID)
	if !sourceExists {
		writeError(w, http.StatusConflict, "the exact source reference is missing or ambiguous in session history")
		return
	}
	detail, err := h.evidence.Detail(source.ID)
	if err != nil {
		writeError(w, http.StatusConflict, "the exact source bytes are unavailable in session history")
		return
	}
	response, err := buildProtectorTwinHistoryResponse(initial, detail.Text, assertionID)
	if err != nil {
		writeProtectorTwinHistoryError(w, err)
		return
	}

	latest := h.evidence.Overview()
	latestResponse, err := buildProtectorTwinHistoryResponse(latest, detail.Text, assertionID)
	if err != nil || !sameProtectorTwinHistorySnapshot(response, latestResponse) {
		writeError(w, http.StatusConflict, "the exact assertion history changed during lookup; refresh and review again")
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func buildProtectorTwinHistoryResponse(overview evidence.Overview, sourceText, assertionID string) (protectorTwinHistoryResponse, error) {
	if len(overview.History) > maxProtectorTwinHistoryEvents {
		return protectorTwinHistoryResponse{}, errProtectorTwinHistoryLarge
	}
	if !validProtectorTwinHistoryChain(overview.History) {
		return protectorTwinHistoryResponse{}, errProtectorTwinHistoryInvalid
	}
	assertion, ok := uniqueTwinHistoryAssertion(overview.Assertions, assertionID)
	if !ok || assertion.Version < 1 || assertion.OwnerValidation != "accepted_by_owner" {
		return protectorTwinHistoryResponse{}, errProtectorTwinHistoryInvalid
	}
	source, sourceExists := findSourceInOverview(overview.Sources, assertion.SourceID)
	if !sourceExists || source.ExtractionState != "extracted" || source.SHA256 != assertion.SourceSHA256 ||
		source.ByteLength != len(sourceText) {
		return protectorTwinHistoryResponse{}, errProtectorTwinHistoryInvalid
	}
	span, spanExists := findSpanInOverview(overview.Spans, assertion.EvidenceSpanID)
	if !spanExists || span.SourceID != source.ID || !assertionLookupSpanMatchesSource(source, sourceText, span) {
		return protectorTwinHistoryResponse{}, errProtectorTwinHistoryInvalid
	}
	assertionSHA, err := digestAssertion(assertion)
	if err != nil {
		return protectorTwinHistoryResponse{}, errProtectorTwinHistoryInvalid
	}
	quoteDigest := sha256.Sum256([]byte(span.Quote))
	sourceKind, sourceDetailSHA, err := protectorTwinSourceHistoryDigest(source)
	if err != nil {
		return protectorTwinHistoryResponse{}, errProtectorTwinHistoryInvalid
	}
	spanMaterial := fmt.Sprintf("%s:%d:%d:%s", source.SHA256, span.StartByte, span.EndByte, span.Quote)
	spanDigest := sha256.Sum256([]byte(spanMaterial))
	spanDetailSHA := hex.EncodeToString(spanDigest[:])
	required := map[string]map[string]bool{
		source.ID:    {sourceKind: true},
		span.ID:      {"evidence.span.recorded": true},
		assertion.ID: {"assertion.accepted_by_owner": true},
	}
	expected := map[string]map[string]protectorTwinExpectedHistoryEvent{
		source.ID: {sourceKind: {detailSHA256: sourceDetailSHA, occurredAt: source.CreatedAt}},
		span.ID:   {"evidence.span.recorded": {detailSHA256: spanDetailSHA, occurredAt: span.CreatedAt}},
		assertion.ID: {
			"assertion.accepted_by_owner": {detailSHA256: assertionSHA, occurredAt: assertion.RecordedAt},
		},
	}
	for _, retraction := range overview.AssertionRetractions {
		if retraction.AssertionID != assertion.ID {
			continue
		}
		if retraction.AssertionVersion != assertion.Version {
			return protectorTwinHistoryResponse{}, errProtectorTwinHistoryInvalid
		}
		encoded, marshalErr := json.Marshal(retraction)
		if marshalErr != nil {
			return protectorTwinHistoryResponse{}, errProtectorTwinHistoryInvalid
		}
		digest := sha256.Sum256(encoded)
		expected[assertion.ID]["assertion.retracted"] = protectorTwinExpectedHistoryEvent{
			detailSHA256: hex.EncodeToString(digest[:]), occurredAt: retraction.RetractedAt,
		}
		required[assertion.ID]["assertion.retracted"] = true
	}

	counts := make(map[string]map[string]int)
	events := make([]protectorTwinHistoryEvent, 0, 4)
	for _, event := range overview.History {
		byKind, related := expected[event.EntityID]
		if !related {
			continue
		}
		wantEvent, knownKind := byKind[event.Kind]
		if !knownKind || event.DetailDigest != wantEvent.detailSHA256 || !event.OccurredAt.Equal(wantEvent.occurredAt) {
			return protectorTwinHistoryResponse{}, errProtectorTwinHistoryInvalid
		}
		if counts[event.EntityID] == nil {
			counts[event.EntityID] = make(map[string]int)
		}
		counts[event.EntityID][event.Kind]++
		entityType := "source"
		if event.EntityID == span.ID {
			entityType = "evidence_span"
		}
		if event.EntityID == assertion.ID {
			entityType = "assertion"
		}
		events = append(events, protectorTwinHistoryEvent{
			Sequence: event.Sequence, Kind: event.Kind, EntityType: entityType, EntityID: event.EntityID,
			OccurredAt: event.OccurredAt, DetailSHA256: event.DetailDigest,
			PreviousHash: event.PreviousHash, Hash: event.Hash,
		})
	}
	for entityID, kinds := range required {
		for kind := range kinds {
			if counts[entityID][kind] != 1 {
				return protectorTwinHistoryResponse{}, errProtectorTwinHistoryInvalid
			}
		}
	}
	if len(events) > 8 {
		return protectorTwinHistoryResponse{}, errProtectorTwinHistoryLarge
	}
	return protectorTwinHistoryResponse{
		SchemaVersion: "bhg.protector-twin-history.v1",
		Assertion: protectorTwinHistoryAssertion{
			ID: assertion.ID, Version: assertion.Version, SHA256: assertionSHA,
			SupersedesAssertionID: assertion.SupersedesAssertion,
		},
		Source: protectorTwinHistorySource{ID: source.ID, VersionSHA: source.SHA256, ByteLength: source.ByteLength},
		EvidenceSpan: protectorTwinHistorySpan{
			ID: span.ID, SourceID: span.SourceID, StartByte: span.StartByte, EndByte: span.EndByte,
			QuoteSHA256: hex.EncodeToString(quoteDigest[:]),
		},
		HistoryEvents: events, HistoryIntegrity: "verified_in_current_process_snapshot",
		DataBoundary: "process_session_only", Retention: "process_session_only",
		Recovery: "not_recovered_after_restart", Vault: "not_qualified", Erasure: "not_securely_erased",
		IntegrityNote:  "The local hash chain is an integrity aid, not independently authenticated proof or durable storage.",
		NoExternalSend: true,
	}, nil
}

func uniqueTwinHistoryAssertion(assertions []evidence.Assertion, assertionID string) (evidence.Assertion, bool) {
	var found evidence.Assertion
	matches := 0
	for _, assertion := range assertions {
		if assertion.ID == assertionID {
			found = assertion
			matches++
		}
	}
	return found, matches == 1
}

func protectorTwinSourceHistoryDigest(source evidence.Source) (string, string, error) {
	if source.Origin == nil {
		return "source.imported", source.SHA256, nil
	}
	originBytes, err := json.Marshal(source.Origin)
	if err != nil {
		return "", "", err
	}
	combined := sha256.Sum256(append([]byte(source.SHA256+"\n"), originBytes...))
	return "source.imported_from_event", hex.EncodeToString(combined[:]), nil
}

func validProtectorTwinHistoryChain(events []evidence.HistoryEvent) bool {
	previousHash := ""
	for index, event := range events {
		if event.Sequence != uint64(index+1) || event.Kind == "" || event.EntityID == "" || event.OccurredAt.IsZero() ||
			!canonicalProtectorTwinSHA256(event.DetailDigest) || !canonicalProtectorTwinSHA256(event.Hash) ||
			event.PreviousHash != previousHash {
			return false
		}
		material := fmt.Sprintf("%d\n%s\n%s\n%s\n%s\n%s", event.Sequence, event.Kind, event.EntityID,
			event.DetailDigest, event.OccurredAt.UTC().Format(time.RFC3339Nano), event.PreviousHash)
		digest := sha256.Sum256([]byte(material))
		if event.Hash != hex.EncodeToString(digest[:]) {
			return false
		}
		previousHash = event.Hash
	}
	return len(events) > 0
}

func canonicalProtectorTwinSHA256(value string) bool {
	if len(value) != sha256.Size*2 || value != strings.ToLower(value) {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func sameProtectorTwinHistorySnapshot(left, right protectorTwinHistoryResponse) bool {
	leftBytes, leftErr := json.Marshal(left)
	rightBytes, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && string(leftBytes) == string(rightBytes)
}

func writeProtectorTwinHistoryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errProtectorTwinHistoryLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "session history exceeds the bounded Twin history read limit")
	default:
		writeError(w, http.StatusConflict, "source-linked Twin history is incomplete or failed its in-session digest checks")
	}
}
