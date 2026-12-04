package api

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	protectedarchive "github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/archive"
)

func TestSyntheticRestorePreviewRouteIsOwnerGatedAndPreviewOnly(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
	writeRoot := t.TempDir()
	before, err := os.ReadDir(writeRoot)
	if err != nil {
		t.Fatalf("os.ReadDir(preview side-effect root before request) error = %v, want nil", err)
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/storage/restore-preview", `{"synthetic_only_confirmed":true}`))
	if response.Code != http.StatusOK {
		t.Fatalf("POST synthetic restore preview = %d %s, want 200", response.Code, response.Body.String())
	}
	var result syntheticRestorePreviewResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("json.Unmarshal(synthetic restore preview) error = %v, want nil", err)
	}
	if !result.SyntheticOnly || result.Restored || result.ActivationAllowed ||
		result.AuthenticationStatus != "not_authenticated" || result.DeletionCheckpointStatus != "not_qualified" ||
		result.Preview == nil || result.Preview.State != protectedarchive.StateQuarantined ||
		!result.Preview.PayloadDigestsVerified || len(result.Preview.Entries) != 1 || len(result.RestoreBlockers) < 3 {
		t.Fatalf("POST synthetic restore preview response = %+v, want metadata-only quarantined fixture with activation and restore disabled", result)
	}
	if strings.Contains(response.Body.String(), syntheticRestorePayloadMarker) {
		t.Errorf("POST synthetic restore preview response exposed fixture payload content, want metadata only")
	}
	if sessions.calls != 1 {
		t.Errorf("POST synthetic restore preview owner resolver calls = %d, want 1", sessions.calls)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("POST synthetic restore preview Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
	}
	after, err := os.ReadDir(writeRoot)
	if err != nil || len(before) != 0 || len(after) != 0 {
		t.Errorf("POST synthetic restore preview filesystem entries = before %v, after %v, error %v; want no files created", before, after, err)
	}
}

func TestSyntheticRestorePreviewRouteRejectsUnauthorizedOwnerAndArchivePath(t *testing.T) {
	t.Run("unauthorized owner", func(t *testing.T) {
		sessions := &fakeGmailOwnerSessionResolver{err: errors.New("no active owner session")}
		handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/storage/restore-preview", `{"synthetic_only_confirmed":true}`))
		if response.Code != http.StatusUnauthorized || sessions.calls != 1 {
			t.Fatalf("POST synthetic restore preview without owner session = %d %s, resolver calls %d; want 401 and one resolver call", response.Code, response.Body.String(), sessions.calls)
		}
	})

	t.Run("caller supplied path is rejected", func(t *testing.T) {
		owner := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
		sessions := &fakeGmailOwnerSessionResolver{owner: owner}
		handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
		outside := filepath.Join(t.TempDir(), "do-not-read.zip")
		if err := os.WriteFile(outside, []byte("synthetic path sentinel"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(path sentinel) error = %v, want nil", err)
		}
		before, err := os.ReadFile(outside)
		if err != nil {
			t.Fatalf("os.ReadFile(path sentinel before request) error = %v, want nil", err)
		}

		body, err := json.Marshal(map[string]any{"synthetic_only_confirmed": true, "archive_path": outside})
		if err != nil {
			t.Fatalf("json.Marshal(path injection request) error = %v, want nil", err)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/storage/restore-preview", string(body)))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("POST synthetic restore preview with archive_path = %d %s, want strict-request rejection", response.Code, response.Body.String())
		}
		after, err := os.ReadFile(outside)
		if err != nil || !bytes.Equal(after, before) {
			t.Errorf("archive path sentinel after rejected request = %q, error %v; want unchanged bytes %q", after, err, before)
		}
	})
}

func TestSyntheticRestorePreviewRejectsDigestPathAndLimitFailures(t *testing.T) {
	payload := []byte("BHG-F13-SYNTHETIC:API preview test payload")
	badDigest := strings.Repeat("0", sha256.Size*2)
	tests := []struct {
		name    string
		archive []byte
		wantErr error
	}{
		{
			name:    "member digest mismatch",
			archive: makeRestorePreviewTestArchive(t, "payload/member.bin", payload, badDigest),
			wantErr: protectedarchive.ErrMemberMismatch,
		},
		{
			name:    "unsafe archive path",
			archive: makeRestorePreviewTestArchive(t, "payload/../escape.bin", payload, ""),
			wantErr: protectedarchive.ErrUnsafePath,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			result, err := buildSyntheticRestorePreviewResponse(bytes.NewReader(testCase.archive), int64(len(testCase.archive)))
			if result.Preview != nil || !errors.Is(err, testCase.wantErr) {
				t.Fatalf("buildSyntheticRestorePreviewResponse(%s) = (%+v, %v), want nil preview and %v", testCase.name, result, err, testCase.wantErr)
			}
			response := httptest.NewRecorder()
			writeSyntheticRestorePreview(response, bytes.NewReader(testCase.archive), int64(len(testCase.archive)))
			if response.Code != http.StatusBadRequest {
				t.Errorf("writeSyntheticRestorePreview(%s) = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}

	reader := &countingRestorePreviewReader{}
	result, err := buildSyntheticRestorePreviewResponse(reader, protectedarchive.MaxArchiveBytes+1)
	if result.Preview != nil || !errors.Is(err, protectedarchive.ErrArchiveTooLarge) || reader.calls != 0 {
		t.Fatalf("buildSyntheticRestorePreviewResponse(oversized archive) = (%+v, %v), reads %d; want ErrArchiveTooLarge before reading", result, err, reader.calls)
	}
}

func TestSyntheticRestorePreviewDoesNotExtractOrWriteArchiveMembers(t *testing.T) {
	archiveBytes, err := buildSyntheticRestoreArchive()
	if err != nil {
		t.Fatalf("buildSyntheticRestoreArchive() error = %v, want nil", err)
	}
	root := t.TempDir()
	archivePath := filepath.Join(root, "synthetic-backup.zip")
	if err := os.WriteFile(archivePath, archiveBytes, 0o600); err != nil {
		t.Fatalf("os.WriteFile(synthetic backup fixture) error = %v, want nil", err)
	}
	archiveFile, err := os.Open(archivePath)
	if err != nil {
		t.Fatalf("os.Open(synthetic backup fixture) error = %v, want nil", err)
	}

	beforeEntries, err := os.ReadDir(root)
	if err != nil {
		_ = archiveFile.Close()
		t.Fatalf("os.ReadDir(before preview) error = %v, want nil", err)
	}
	response := httptest.NewRecorder()
	writeSyntheticRestorePreview(response, archiveFile, int64(len(archiveBytes)))
	if err := archiveFile.Close(); err != nil {
		t.Fatalf("archiveFile.Close() after preview error = %v, want nil", err)
	}
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), syntheticRestorePayloadMarker) {
		t.Fatalf("writeSyntheticRestorePreview(file reader) = %d %s, want metadata-only 200 response", response.Code, response.Body.String())
	}
	afterEntries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("os.ReadDir(after preview) error = %v, want nil", err)
	}
	afterBytes, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("os.ReadFile(synthetic backup after preview) error = %v, want nil", err)
	}
	if len(beforeEntries) != 1 || len(afterEntries) != 1 ||
		beforeEntries[0].Name() != "synthetic-backup.zip" || afterEntries[0].Name() != "synthetic-backup.zip" ||
		!bytes.Equal(afterBytes, archiveBytes) {
		t.Errorf("writeSyntheticRestorePreview filesystem state = entries %v -> %v and input equal %t; want only the unchanged source archive", beforeEntries, afterEntries, bytes.Equal(afterBytes, archiveBytes))
	}
}

type countingRestorePreviewReader struct {
	calls int
}

func (r *countingRestorePreviewReader) ReadAt([]byte, int64) (int, error) {
	r.calls++
	return 0, io.EOF
}

func makeRestorePreviewTestArchive(t *testing.T, path string, payload []byte, declaredDigest string) []byte {
	t.Helper()
	if declaredDigest == "" {
		digest := sha256.Sum256(payload)
		declaredDigest = hex.EncodeToString(digest[:])
	}
	manifest, err := json.Marshal(protectedarchive.Manifest{
		SchemaVersion: protectedarchive.ProposedSchemaVersion,
		Entries: []protectedarchive.EntryDescriptor{{
			Path: path, Size: uint64(len(payload)), SHA256: declaredDigest,
		}},
	})
	if err != nil {
		t.Fatalf("json.Marshal(test archive manifest) error = %v, want nil", err)
	}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, member := range []struct {
		name string
		data []byte
	}{
		{name: protectedarchive.ManifestName, data: manifest},
		{name: path, data: payload},
	} {
		header := &zip.FileHeader{Name: member.name, Method: zip.Deflate}
		header.SetMode(0o600)
		file, err := writer.CreateHeader(header)
		if err != nil {
			_ = writer.Close()
			t.Fatalf("zip.Writer.CreateHeader(%q) error = %v, want nil", member.name, err)
		}
		if _, err := file.Write(member.data); err != nil {
			_ = writer.Close()
			t.Fatalf("write synthetic test member %q error = %v, want nil", member.name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("zip.Writer.Close(test archive) error = %v, want nil", err)
	}
	return buffer.Bytes()
}
