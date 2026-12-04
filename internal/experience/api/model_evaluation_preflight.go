package api

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/DarthCeltic/brain-housing-group/internal/learning"
	"github.com/DarthCeltic/brain-housing-group/internal/modelqual"
)

const modelEvaluationPreflightScope = "read_only_metadata_only"

type modelEvaluationPreflightResponse struct {
	Scope                string                              `json:"scope"`
	InferenceAttempted   bool                                `json:"inference_attempted"`
	QualificationStatus  string                              `json:"qualification_status"`
	Dataset              modelqual.EvaluationDatasetIdentity `json:"dataset"`
	OracleSHA256         string                              `json:"oracle_sha256"`
	Runtime              string                              `json:"runtime,omitempty"`
	RuntimeAvailable     bool                                `json:"runtime_available"`
	RuntimeVersion       string                              `json:"runtime_version,omitempty"`
	ModelName            string                              `json:"model_name"`
	RequestedModelDigest string                              `json:"requested_model_digest"`
	Installed            bool                                `json:"installed"`
	InstalledModelDigest string                              `json:"installed_model_digest,omitempty"`
	ResidencyKnown       bool                                `json:"residency_known"`
	Resident             bool                                `json:"resident"`
	ObservedAt           time.Time                           `json:"observed_at"`
	Blockers             []string                            `json:"blockers"`
}

type modelEvaluationRuntimeVersion interface {
	RuntimeVersion(context.Context) (string, error)
}

// modelEvaluationPreflight reads fixed-loopback model metadata only. It does
// not start or unload a model, send a prompt, or qualify the selected model.
func (h *Handler) modelEvaluationPreflight(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	query := r.URL.Query()
	if len(query) != 2 || len(query["model_name"]) != 1 || len(query["model_digest"]) != 1 {
		writeError(w, http.StatusBadRequest, "supply exactly one model_name and model_digest for the installed local model")
		return
	}
	modelName := query.Get("model_name")
	modelDigest := query.Get("model_digest")
	if !validPreflightModelName(modelName) || !validPreflightDigest(modelDigest) {
		writeError(w, http.StatusBadRequest, "the selected model identity is malformed")
		return
	}
	if h.models == nil {
		writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "the fixed local model runtime is unavailable")
		return
	}
	policy, err := modelqual.CurrentEvaluationPolicy()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the fixed synthetic evaluation policy could not be loaded")
		return
	}
	catalog, err := h.models.Scan(r.Context())
	if err != nil {
		if errors.Is(err, context.Canceled) && r.Context().Err() != nil {
			return
		}
		writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "the fixed local model runtime is unavailable")
		return
	}
	response := modelEvaluationPreflightResponse{
		Scope:                modelEvaluationPreflightScope,
		InferenceAttempted:   false,
		QualificationStatus:  policy.QualificationStatus,
		Dataset:              policy.Dataset,
		OracleSHA256:         policy.OracleSHA256,
		Runtime:              catalog.Runtime,
		RuntimeAvailable:     catalog.Available,
		ModelName:            modelName,
		RequestedModelDigest: modelDigest,
		ObservedAt:           time.Now().UTC(),
		Blockers:             make([]string, 0, 3),
	}
	if versionProvider, ok := h.models.(modelEvaluationRuntimeVersion); ok {
		version, versionErr := versionProvider.RuntimeVersion(r.Context())
		if versionErr == nil {
			response.RuntimeVersion = strings.TrimSpace(version)
		} else if errors.Is(versionErr, context.Canceled) && r.Context().Err() != nil {
			return
		}
	}
	if !catalog.Available {
		response.Blockers = append(response.Blockers, "local_runtime_metadata_unavailable")
	}
	if response.RuntimeVersion == "" {
		response.Blockers = append(response.Blockers, "local_runtime_version_unavailable")
	}
	var selected learning.Model
	for _, candidate := range catalog.Models {
		if candidate.Name == modelName {
			selected = candidate
			break
		}
	}
	if selected.Name == "" {
		response.Blockers = append(response.Blockers, "selected_model_name_not_installed")
	} else {
		response.InstalledModelDigest = selected.Digest
		if selected.Digest != modelDigest {
			response.Blockers = append(response.Blockers, "selected_model_digest_changed")
		} else {
			response.Installed = true
			residency, ok := h.models.(modelqual.ResidencyController)
			if !ok {
				response.Blockers = append(response.Blockers, "model_residency_probe_unavailable")
			} else {
				resident, probeErr := residency.ModelResident(r.Context(), selected)
				if errors.Is(probeErr, context.Canceled) && r.Context().Err() != nil {
					return
				}
				if probeErr != nil {
					if errors.Is(probeErr, learning.ErrModelResidencyMismatch) {
						response.Blockers = append(response.Blockers, "resident_model_digest_changed")
					} else {
						response.Blockers = append(response.Blockers, "model_residency_unverified")
					}
				} else {
					response.ResidencyKnown = true
					response.Resident = resident
					if !resident {
						response.Blockers = append(response.Blockers, "selected_model_not_loaded")
					}
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, response)
}

func validPreflightModelName(name string) bool {
	if name == "" || len(name) > 256 || strings.TrimSpace(name) != name {
		return false
	}
	for _, character := range name {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}

func validPreflightDigest(digest string) bool {
	if len(digest) != 64 {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}
