package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectDocumentsReturnsOnlyAllowlistedUTF8Files(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module "+bhgModulePath+"\n"), 0o600); err != nil {
		t.Fatalf("os.WriteFile(go.mod) error = %v, want temporary BHG module", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o700); err != nil {
		t.Fatalf("os.MkdirAll(docs) error = %v, want temporary docs directory", err)
	}
	content := []byte("# Synthetic backlog\nUntrusted fixture text.\n")
	if err := os.WriteFile(filepath.Join(root, "docs", "BACKLOG.md"), content, 0o600); err != nil {
		t.Fatalf("os.WriteFile(BACKLOG.md) error = %v, want allowlisted fixture", err)
	}
	reader, err := NewProjectDocuments(root)
	if err != nil {
		t.Fatalf("NewProjectDocuments(%q) error = %v, want valid BHG project root", root, err)
	}
	got, err := reader.ReadDocument(context.Background(), "backlog")
	if err != nil {
		t.Fatalf("ProjectDocuments.ReadDocument(%q) error = %v, want allowlisted file", "backlog", err)
	}
	digest := sha256.Sum256(content)
	if got.Text != string(content) || got.Path != "docs/BACKLOG.md" || got.SHA256 != hex.EncodeToString(digest[:]) || got.Bytes != len(content) {
		t.Errorf("ProjectDocuments.ReadDocument(backlog) = %#v, want exact text, bounded path, size, and SHA-256", got)
	}
	if got.Trust == "" {
		t.Error("ProjectDocuments.ReadDocument(backlog).Trust is empty, want untrusted-content label")
	}
	if _, err := reader.ReadDocument(context.Background(), "../../.env"); err == nil {
		t.Error("ProjectDocuments.ReadDocument(../../.env) error = nil, want allowlist rejection")
	}
}

func TestProjectDocumentsRejectsHardlinkedAllowlistedFile(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module "+bhgModulePath+"\n"), 0o600); err != nil {
		t.Fatalf("os.WriteFile(go.mod) error = %v, want temporary BHG module", err)
	}
	docsPath := filepath.Join(root, "docs")
	if err := os.MkdirAll(docsPath, 0o700); err != nil {
		t.Fatalf("os.MkdirAll(docs) error = %v, want temporary docs directory", err)
	}
	sourcePath := filepath.Join(root, "outside-allowlist.txt")
	if err := os.WriteFile(sourcePath, []byte("synthetic data outside the MCP allowlist"), 0o600); err != nil {
		t.Fatalf("os.WriteFile(outside-allowlist.txt) error = %v, want synthetic non-allowlisted file", err)
	}
	allowlistedPath := filepath.Join(docsPath, "BACKLOG.md")
	if err := os.Link(sourcePath, allowlistedPath); err != nil {
		t.Fatalf("os.Link(outside-allowlist.txt, BACKLOG.md) error = %v, want supported same-volume hard-link fixture", err)
	}
	reader, err := NewProjectDocuments(root)
	if err != nil {
		t.Fatalf("NewProjectDocuments(%q) error = %v, want valid temporary BHG root", root, err)
	}
	if got, err := reader.ReadDocument(context.Background(), "backlog"); err == nil {
		t.Fatalf("ProjectDocuments.ReadDocument(backlog) = %q, want hard-linked file rejected", got.Text)
	}
}

func TestProjectDocumentsReadsFullBuildStatusAndRejectsOversizedFile(t *testing.T) {
	t.Parallel()
	const currentBuildStatusBytes = 167_225
	if maxProjectDocumentBytes < currentBuildStatusBytes {
		t.Fatalf("maxProjectDocumentBytes = %d, want at least the current %d-byte BUILD-STATUS.md", maxProjectDocumentBytes, currentBuildStatusBytes)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module "+bhgModulePath+"\n"), 0o600); err != nil {
		t.Fatalf("os.WriteFile(go.mod) error = %v, want temporary BHG module", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o700); err != nil {
		t.Fatalf("os.MkdirAll(docs) error = %v, want temporary docs directory", err)
	}
	status := bytes.Repeat([]byte("x"), currentBuildStatusBytes)
	path := filepath.Join(root, "docs", "BUILD-STATUS.md")
	if err := os.WriteFile(path, status, 0o600); err != nil {
		t.Fatalf("os.WriteFile(BUILD-STATUS.md) error = %v, want synthetic status fixture", err)
	}
	reader, err := NewProjectDocuments(root)
	if err != nil {
		t.Fatalf("NewProjectDocuments(%q) error = %v, want valid BHG project root", root, err)
	}
	got, err := reader.ReadDocument(context.Background(), "build_status")
	if err != nil {
		t.Fatalf("ProjectDocuments.ReadDocument(build_status) error = %v, want current full status size accepted", err)
	}
	digest := sha256.Sum256(status)
	if got.Bytes != currentBuildStatusBytes || got.Text != string(status) || got.SHA256 != hex.EncodeToString(digest[:]) {
		t.Errorf("ProjectDocuments.ReadDocument(build_status) returned bytes=%d, digest=%q, want exact %d-byte text and digest", got.Bytes, got.SHA256, currentBuildStatusBytes)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), maxProjectDocumentBytes+1), 0o600); err != nil {
		t.Fatalf("os.WriteFile(oversized BUILD-STATUS.md) error = %v, want oversized synthetic fixture", err)
	}
	if _, err := reader.ReadDocument(context.Background(), "build_status"); err == nil {
		t.Errorf("ProjectDocuments.ReadDocument(build_status) error = nil, want document larger than %d bytes rejected", maxProjectDocumentBytes)
	}
}

func TestProjectDocumentsRejectsInvalidUTF8AndNonBHGRoots(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if _, err := NewProjectDocuments(root); err == nil {
		t.Errorf("NewProjectDocuments(%q) error = nil, want non-BHG root rejected", root)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module "+bhgModulePath+"\n"), 0o600); err != nil {
		t.Fatalf("os.WriteFile(go.mod) error = %v, want temporary BHG module", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o700); err != nil {
		t.Fatalf("os.MkdirAll(docs) error = %v, want temporary docs directory", err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "BACKLOG.md"), []byte{0xff}, 0o600); err != nil {
		t.Fatalf("os.WriteFile(BACKLOG.md) error = %v, want invalid UTF-8 fixture", err)
	}
	reader, err := NewProjectDocuments(root)
	if err != nil {
		t.Fatalf("NewProjectDocuments(%q) error = %v, want valid BHG project root", root, err)
	}
	if _, err := reader.ReadDocument(context.Background(), "backlog"); err == nil {
		t.Error("ProjectDocuments.ReadDocument(backlog) error = nil, want invalid UTF-8 rejected")
	}
}
