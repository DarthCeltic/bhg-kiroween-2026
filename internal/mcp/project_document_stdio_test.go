package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type frameBoundDocuments struct {
	document ProjectDocument
	calls    int
}

func (d *frameBoundDocuments) ReadDocument(_ context.Context, name string) (ProjectDocument, error) {
	d.calls++
	if name != "build_status" {
		return ProjectDocument{}, errors.New("synthetic test document is not in the selected allowlist entry")
	}
	return d.document, nil
}

func TestProjectDocumentStdioReportsOutputBoundRejectsMutationAndFitsFrame(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("\x01", maxProjectDocumentBytes)
	documents := &frameBoundDocuments{document: ProjectDocument{
		Document: "build_status",
		Path:     "docs/BUILD-STATUS.md",
		SHA256:   strings.Repeat("a", 64),
		Bytes:    len(text),
		Text:     text,
		Trust:    "untrusted synthetic text",
	}}
	serverInput, clientOutput := io.Pipe()
	clientInput, serverOutput := io.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- Serve(ctx, fakeCore{}, documents, serverInput, serverOutput)
	}()
	t.Cleanup(func() {
		cancel()
		_ = serverInput.Close()
		_ = clientOutput.Close()
		_ = clientInput.Close()
		_ = serverOutput.Close()
	})
	client := sdk.NewClient(&sdk.Implementation{Name: "bhg-stdio-bound-test", Version: "synthetic"}, nil)
	clientSession, err := client.Connect(ctx, &sdk.IOTransport{Reader: clientInput, Writer: clientOutput}, nil)
	if err != nil {
		t.Fatalf("Client.Connect(stdio) error = %v, want BHG host transport", err)
	}

	listed, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ClientSession.ListTools(stdio) = %v, want BHG tool catalog", err)
	}
	var documentTool *sdk.Tool
	for _, tool := range listed.Tools {
		if tool.Name == "bhg_project_document" {
			documentTool = tool
			break
		}
	}
	if documentTool == nil || documentTool.Annotations == nil || !documentTool.Annotations.ReadOnlyHint ||
		documentTool.Annotations.DestructiveHint == nil || *documentTool.Annotations.DestructiveHint {
		t.Fatalf("tools/list bhg_project_document = %#v, want exact fixed read-only, non-destructive document tool", documentTool)
	}
	result, err := clientSession.CallTool(ctx, &sdk.CallToolParams{
		Name:      "bhg_project_document",
		Arguments: map[string]any{"document": "build_status"},
	})
	if err != nil {
		t.Fatalf("CallTool(bhg_project_document) error = %v, want bounded document result", err)
	}
	if result.IsError {
		t.Fatal("CallTool(bhg_project_document).IsError = true, want document result")
	}
	if len(result.Content) != 1 {
		t.Fatalf("CallTool(bhg_project_document).Content has %d entries, want one text entry", len(result.Content))
	}
	content, ok := result.Content[0].(*sdk.TextContent)
	if !ok || content.Text != text {
		t.Fatalf("CallTool(bhg_project_document).Content[0] = %#v, want exact document text", result.Content[0])
	}
	metadata, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("CallTool(bhg_project_document).StructuredContent type = %T, want metadata object", result.StructuredContent)
	}
	if _, duplicated := metadata["text"]; duplicated {
		t.Fatal("CallTool(bhg_project_document).StructuredContent duplicates document text")
	}
	if metadata["document"] != "build_status" || metadata["path"] != "docs/BUILD-STATUS.md" ||
		metadata["sha256"] != strings.Repeat("a", 64) || metadata["bytes"] != float64(len(text)) ||
		metadata["max_bytes"] != float64(maxProjectDocumentBytes) ||
		metadata["trust"] != "untrusted synthetic text" {
		t.Errorf("CallTool(bhg_project_document).StructuredContent = %#v, want exact actual/max bytes, bounded metadata, and digest", metadata)
	}
	frame, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("json.Marshal(project document result) error = %v, want MCP result frame", err)
	}
	if len(frame)+512 >= maxStdioFrameBytes {
		t.Fatalf("serialized result is %d bytes plus at least 512 bytes framing, want less than %d-byte MCP frame", len(frame), maxStdioFrameBytes)
	}
	for _, forbiddenTool := range []string{"bhg_execute_action", "bhg_approve_continuity_item_access", "bhg_auto_approve", "bhg_paypal_invoice_send"} {
		_, callErr := clientSession.CallTool(ctx, &sdk.CallToolParams{Name: forbiddenTool, Arguments: map[string]any{"confirm": true}})
		var protocolErr *jsonrpc.Error
		if !errors.As(callErr, &protocolErr) || protocolErr.Code != jsonrpc.CodeInvalidParams || !strings.Contains(protocolErr.Message, "unknown tool") {
			t.Errorf("tools/call(%q) error = %v, want MCP unknown-tool refusal without approval or mutation dispatch", forbiddenTool, callErr)
		}
	}
	if documents.calls != 1 {
		t.Errorf("synthetic project-document reads after denied tool calls = %d, want exactly the one allowlisted read", documents.calls)
	}

	if err := clientSession.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("ClientSession.Close(stdio) = %v, want clean shutdown", err)
	}
	cancel()
	_ = serverInput.Close()
	_ = clientOutput.Close()
	_ = clientInput.Close()
	_ = serverOutput.Close()
	select {
	case serveErr := <-serveDone:
		if serveErr != nil && !errors.Is(serveErr, context.Canceled) && !errors.Is(serveErr, io.ErrClosedPipe) {
			t.Errorf("Serve(stdio) = %v, want clean or cancelled shutdown", serveErr)
		}
	case <-time.After(time.Second):
		t.Error("Serve(stdio) did not stop after synthetic host flow")
	}
}
