package api

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	protectedarchive "github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/archive"
)

const syntheticRestorePayloadMarker = "BHG-F13-SYNTHETIC-RESTORE-PREVIEW-PAYLOAD-v1"

type syntheticRestorePreviewRequest struct {
	SyntheticOnlyConfirmed bool `json:"synthetic_only_confirmed"`
}

type syntheticRestorePreviewResponse struct {
	SyntheticOnly            bool                                      `json:"synthetic_only"`
	Restored                 bool                                      `json:"restored"`
	ActivationAllowed        bool                                      `json:"activation_allowed"`
	AuthenticationStatus     string                                    `json:"authentication_status"`
	DeletionCheckpointStatus string                                    `json:"deletion_checkpoint_status"`
	Preview                  *protectedarchive.SyntheticRestorePreview `json:"preview"`
	RestoreBlockers          []string                                  `json:"restore_blockers"`
}

// syntheticRestorePreview exposes only an owner-gated, built-in synthetic
// archive. It accepts no archive bytes or filesystem path and has no restore
// activation or storage side effect.
func (h *Handler) syntheticRestorePreview(w http.ResponseWriter, r *http.Request) {
	h.withPassportOwner(w, r, func(_ gmail.OwnerSession) {
		var request syntheticRestorePreviewRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if !request.SyntheticOnlyConfirmed {
			writeError(w, http.StatusBadRequest, "confirm that this request uses only the built-in synthetic restore fixture")
			return
		}

		archiveBytes, err := buildSyntheticRestoreArchive()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "the built-in synthetic restore fixture could not be prepared")
			return
		}
		writeSyntheticRestorePreview(w, bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	})
}

func writeSyntheticRestorePreview(w http.ResponseWriter, reader io.ReaderAt, archiveSize int64) {
	preview, err := buildSyntheticRestorePreviewResponse(reader, archiveSize)
	if err != nil {
		writeError(w, http.StatusBadRequest, "the synthetic archive failed bounded quarantine preview validation")
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func buildSyntheticRestorePreviewResponse(reader io.ReaderAt, archiveSize int64) (syntheticRestorePreviewResponse, error) {
	preview, err := protectedarchive.BuildSyntheticRestorePreview(reader, archiveSize)
	if err != nil {
		return syntheticRestorePreviewResponse{}, err
	}
	return syntheticRestorePreviewResponse{
		SyntheticOnly:            true,
		Restored:                 false,
		ActivationAllowed:        false,
		AuthenticationStatus:     "not_authenticated",
		DeletionCheckpointStatus: "not_qualified",
		Preview:                  preview,
		RestoreBlockers: []string{
			"This is a generated synthetic fixture, not a selected owner backup.",
			"Member digests check byte consistency only; archive origin is not authenticated.",
			"This preview does not open or verify an encrypted database, recovery key, or history chain.",
			"An independent rollback-resistant deletion checkpoint and crash-safe product activation are not qualified.",
		},
	}, nil
}

func buildSyntheticRestoreArchive() ([]byte, error) {
	payload := []byte(syntheticRestorePayloadMarker)
	digest := sha256.Sum256(payload)
	manifest, err := json.Marshal(protectedarchive.Manifest{
		SchemaVersion: protectedarchive.ProposedSchemaVersion,
		Entries: []protectedarchive.EntryDescriptor{{
			Path:   "payload/synthetic-state.bin",
			Size:   uint64(len(payload)),
			SHA256: hex.EncodeToString(digest[:]),
		}},
	})
	if err != nil {
		return nil, fmt.Errorf("marshal synthetic restore manifest: %w", err)
	}

	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, member := range []struct {
		name string
		data []byte
	}{
		{name: protectedarchive.ManifestName, data: manifest},
		{name: "payload/synthetic-state.bin", data: payload},
	} {
		header := &zip.FileHeader{Name: member.name, Method: zip.Deflate}
		header.SetMode(0o600)
		file, err := writer.CreateHeader(header)
		if err != nil {
			_ = writer.Close()
			return nil, fmt.Errorf("create synthetic restore member: %w", err)
		}
		if _, err := file.Write(member.data); err != nil {
			_ = writer.Close()
			return nil, fmt.Errorf("write synthetic restore member: %w", err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("close synthetic restore archive: %w", err)
	}
	return buffer.Bytes(), nil
}
