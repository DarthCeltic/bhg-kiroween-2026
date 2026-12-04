package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"sort"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

var (
	errAcceptedPlanSourceReferenceInvalid     = errors.New("accepted-plan citation does not match persisted synthetic evidence")
	errAcceptedPlanSourceReferenceUnavailable = errors.New("persisted synthetic evidence is unavailable")
)

type acceptedPlanSourceOption struct {
	SourceID   string                            `json:"source_id"`
	Version    uint64                            `json:"version"`
	Filename   string                            `json:"filename"`
	SHA256     string                            `json:"sha256"`
	ByteLength int                               `json:"byte_length"`
	Passages   []acceptedPlanSourceOptionPassage `json:"passages"`
}

type acceptedPlanSourceOptionPassage struct {
	AssertionID      string `json:"assertion_id"`
	AssertionVersion uint64 `json:"assertion_version"`
	SpanID           string `json:"span_id"`
	Quote            string `json:"quote"`
	Predicate        string `json:"predicate"`
	Value            string `json:"value"`
}

type acceptedPlanSourceOptionsResponse struct {
	DataBoundary string                     `json:"data_boundary"`
	Sources      []acceptedPlanSourceOption `json:"sources"`
}

func (h *Handler) listAcceptedPlanSourceOptions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	reader, ok := h.activity.(ExecutionSyntheticEvidenceReader)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "persisted synthetic source evidence is unavailable in this runtime")
		return
	}
	snapshots, err := reader.LoadSyntheticSessionEvidence(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "persisted synthetic source evidence could not be read")
		return
	}
	sources := make([]acceptedPlanSourceOption, 0, len(snapshots))
	for _, snapshot := range snapshots {
		if !validAcceptedPlanSourceSnapshot(snapshot) {
			writeError(w, http.StatusServiceUnavailable, "persisted synthetic source evidence is inconsistent")
			return
		}
		if snapshot.ExtractionState != "extracted" {
			continue
		}
		option := acceptedPlanSourceOption{
			SourceID: snapshot.Source.SourceID, Version: 1, Filename: snapshot.Source.Filename,
			SHA256: snapshot.Source.SHA256, ByteLength: snapshot.Source.ByteLength,
			Passages: make([]acceptedPlanSourceOptionPassage, 0, len(snapshot.Assertions)),
		}
		for _, assertion := range snapshot.Assertions {
			if !validAcceptedPlanSourcePassage(snapshot, assertion) {
				writeError(w, http.StatusServiceUnavailable, "persisted synthetic source passage is inconsistent")
				return
			}
			option.Passages = append(option.Passages, acceptedPlanSourceOptionPassage{
				AssertionID: assertion.AssertionID, AssertionVersion: uint64(assertion.Version),
				SpanID: assertion.EvidenceSpanID, Quote: assertion.SpanQuote,
				Predicate: assertion.Predicate, Value: assertion.Value,
			})
		}
		sort.Slice(option.Passages, func(i, j int) bool {
			if option.Passages[i].AssertionID == option.Passages[j].AssertionID {
				return option.Passages[i].AssertionVersion < option.Passages[j].AssertionVersion
			}
			return option.Passages[i].AssertionID < option.Passages[j].AssertionID
		})
		sources = append(sources, option)
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].SourceID < sources[j].SourceID })
	writeJSON(w, http.StatusOK, acceptedPlanSourceOptionsResponse{DataBoundary: "synthetic-only-unqualified", Sources: sources})
}

func (h *Handler) validateAcceptedPlanSourceReferences(ctx context.Context, ownerID string, refs []agentcontext.AcceptedPlanSourceReference) error {
	if len(refs) == 0 {
		return nil
	}
	if h == nil || ctx == nil || ownerID == "" {
		return errAcceptedPlanSourceReferenceUnavailable
	}
	reader, ok := h.activity.(ExecutionSyntheticEvidenceReader)
	if !ok {
		return errAcceptedPlanSourceReferenceUnavailable
	}
	snapshots, err := reader.LoadSyntheticSessionEvidence(ctx)
	if err != nil {
		return errors.Join(errAcceptedPlanSourceReferenceUnavailable, err)
	}
	bySource := make(map[string]execution.SyntheticSessionEvidenceSnapshot, len(snapshots))
	for _, snapshot := range snapshots {
		bySource[snapshot.Source.SourceID] = snapshot
	}
	for _, ref := range refs {
		if ref.Version != 1 {
			return errAcceptedPlanSourceReferenceInvalid
		}
		snapshot, found := bySource[ref.SourceID]
		if !found || snapshot.ExtractionState != "extracted" || !validAcceptedPlanSourceSnapshot(snapshot) || snapshot.Source.SHA256 != ref.SHA256 {
			return errAcceptedPlanSourceReferenceInvalid
		}
		if ref.AssertionID == "" {
			if ref.AssertionVersion != 0 {
				return errAcceptedPlanSourceReferenceInvalid
			}
			if ref.SpanID != "" && !syntheticEvidenceContainsSpan(snapshot, ref.SpanID) {
				return errAcceptedPlanSourceReferenceInvalid
			}
			continue
		}
		if ref.AssertionVersion == 0 || ref.SpanID == "" || !syntheticEvidenceContainsAssertion(snapshot, ref) {
			return errAcceptedPlanSourceReferenceInvalid
		}
	}
	return nil
}

func syntheticEvidenceContainsSpan(snapshot execution.SyntheticSessionEvidenceSnapshot, spanID string) bool {
	for _, assertion := range snapshot.Assertions {
		if assertion.EvidenceSpanID == spanID && validAcceptedPlanSourcePassage(snapshot, assertion) {
			return true
		}
	}
	return false
}

func syntheticEvidenceContainsAssertion(snapshot execution.SyntheticSessionEvidenceSnapshot, ref agentcontext.AcceptedPlanSourceReference) bool {
	for _, assertion := range snapshot.Assertions {
		if assertion.AssertionID == ref.AssertionID && uint64(assertion.Version) == ref.AssertionVersion &&
			assertion.EvidenceSpanID == ref.SpanID && assertion.SourceID == ref.SourceID && assertion.SourceSHA256 == ref.SHA256 &&
			validAcceptedPlanSourcePassage(snapshot, assertion) {
			return true
		}
	}
	return false
}

func validAcceptedPlanSourceSnapshot(snapshot execution.SyntheticSessionEvidenceSnapshot) bool {
	if snapshot.Source.SourceID == "" || len(snapshot.Source.Content) == 0 || snapshot.Source.ByteLength != len(snapshot.Source.Content) || snapshot.Source.SHA256 == "" {
		return false
	}
	digest := sha256.Sum256(snapshot.Source.Content)
	return snapshot.Source.SHA256 == hex.EncodeToString(digest[:])
}

func validAcceptedPlanSourcePassage(snapshot execution.SyntheticSessionEvidenceSnapshot, assertion execution.SyntheticSessionAssertion) bool {
	return assertion.AssertionID != "" && assertion.Version > 0 && assertion.OwnerValidation == "accepted_by_owner" &&
		assertion.SourceID == snapshot.Source.SourceID && assertion.SourceSHA256 == snapshot.Source.SHA256 &&
		assertion.EvidenceSpanID != "" && assertion.Predicate != "" && assertion.Value != "" &&
		assertion.SpanStartByte >= 0 && assertion.SpanEndByte > assertion.SpanStartByte && assertion.SpanEndByte <= len(snapshot.Source.Content) &&
		string(snapshot.Source.Content[assertion.SpanStartByte:assertion.SpanEndByte]) == assertion.SpanQuote
}

func writeAcceptedPlanSourceReferenceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errAcceptedPlanSourceReferenceInvalid):
		writeError(w, http.StatusBadRequest, "accepted-plan citation must match a current persisted synthetic source, exact hash, passage, and assertion version")
	case errors.Is(err, errAcceptedPlanSourceReferenceUnavailable):
		writeError(w, http.StatusServiceUnavailable, "persisted synthetic source evidence is unavailable; no citation was saved")
	default:
		writeError(w, http.StatusServiceUnavailable, "persisted synthetic source evidence could not be verified; no citation was saved")
	}
}
