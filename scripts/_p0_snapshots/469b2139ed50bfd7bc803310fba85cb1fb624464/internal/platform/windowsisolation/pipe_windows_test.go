//go:build windows

package windowsisolation

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	experienceapi "github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"golang.org/x/sys/windows"
)

const testPackageSID = "S-1-15-2-123456-789012"

func TestParseAppContainerSID(t *testing.T) {
	tests := []struct {
		name        string
		sid         string
		wantSuccess bool
		wantErrText string
	}{
		{name: "package SID", sid: testPackageSID, wantSuccess: true},
		{name: "ordinary user SID", sid: "S-1-5-21-100-200-300-1001", wantErrText: ErrInvalidAppContainerSID.Error()},
		{name: "malformed", sid: "not-a-sid", wantErrText: "parse AppContainer SID"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := parseAppContainerSID(test.sid)
			if !test.wantSuccess {
				if err == nil || !strings.Contains(err.Error(), test.wantErrText) {
					t.Fatalf("parseAppContainerSID(%q) error = %v, want text %q", test.sid, err, test.wantErrText)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseAppContainerSID(%q): %v", test.sid, err)
			}
		})
	}
}

func TestNewPackagePipeUsesMinimalLogonAndPackageACL(t *testing.T) {
	pipe, err := NewPackagePipe(testPackageSID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pipe.Close(); err != nil {
			t.Errorf("close package pipe: %v", err)
		}
	})
	if !strings.HasPrefix(pipe.Name(), `\\.\pipe\BHG-`) {
		t.Fatalf("pipe name is not a local named-pipe endpoint: %q", pipe.Name())
	}

	descriptor, err := windows.GetSecurityInfo(pipe.handle, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("read effective named-pipe DACL: %v", err)
	}
	sddl := descriptor.String()
	logonSID, err := currentTokenLogonSID()
	if err != nil {
		t.Fatalf("resolve current token logon SID: %v", err)
	}
	wantDACL := fmt.Sprintf("D:P(A;;0x%x;;;%s)(A;;0x%x;;;%s)", pipeClientAccessMask, logonSID, pipeClientAccessMask, testPackageSID)
	if !strings.Contains(sddl, wantDACL) {
		t.Fatalf("effective DACL %q does not contain the exact logon+package client ACL %q", sddl, wantDACL)
	}
	acl, _, err := descriptor.DACL()
	if err != nil {
		t.Fatalf("read effective named-pipe ACL: %v", err)
	}
	if acl == nil || acl.AceCount != 2 {
		t.Fatalf("effective DACL ACE count = %v, want exactly the logon and package ACEs", acl)
	}
	getHandleInformation := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetHandleInformation")
	if err := getHandleInformation.Find(); err != nil {
		t.Fatalf("resolve GetHandleInformation: %v", err)
	}
	var handleFlags uint32
	result, _, callErr := getHandleInformation.Call(uintptr(pipe.handle), uintptr(unsafe.Pointer(&handleFlags)))
	if result == 0 {
		t.Fatalf("query named-pipe handle inheritance: %v", callErr)
	}
	if handleFlags&windows.HANDLE_FLAG_INHERIT != 0 {
		t.Fatal("named-pipe server handle is inheritable")
	}

	var flags, outSize, inSize, maxInstances uint32
	if err := windows.GetNamedPipeInfo(pipe.handle, &flags, &outSize, &inSize, &maxInstances); err != nil {
		t.Fatalf("read effective named-pipe settings: %v", err)
	}
	if flags&windows.PIPE_SERVER_END == 0 || flags&windows.PIPE_TYPE_MESSAGE != 0 {
		t.Fatalf("named-pipe flags %#x do not describe the byte-type server endpoint", flags)
	}
	var state uint32
	if err := windows.GetNamedPipeHandleState(pipe.handle, &state, nil, nil, nil, nil, 0); err != nil {
		t.Fatalf("read initial named-pipe handle state: %v", err)
	}
	if state&windows.PIPE_READMODE_MESSAGE != 0 {
		t.Fatalf("initial named-pipe read state %#x is message mode, want byte mode before client connection", state)
	}
	if outSize != pipeBufferBytes || inSize != pipeBufferBytes || maxInstances != 1 {
		t.Fatalf("named-pipe limits = out %d, in %d, instances %d; want %d, %d, 1", outSize, inSize, maxInstances, pipeBufferBytes, pipeBufferBytes)
	}
}

func TestPackagePipeRejectsSameUserPeerBeforeDataAccess(t *testing.T) {
	pipe, err := NewPackagePipe(testPackageSID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pipe.Close(); err != nil {
			t.Errorf("close package pipe: %v", err)
		}
	})
	bound := currentProcessBinding(t, testPackageSID)
	t.Cleanup(func() {
		if err := bound.Close(); err != nil {
			t.Errorf("close expected process binding: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNamedPipeClientHelper$")
	child.Env = append(testChildEnvironment(pipe.Name()), "BHG_TEST_PIPE_UNAUTHORIZED=1")
	if err := child.Start(); err != nil {
		t.Fatalf("start unauthorized same-user pipe client: %v", err)
	}

	type acceptResult struct {
		pipe *VerifiedPipe
		err  error
	}
	acceptedResult := make(chan acceptResult, 1)
	go func() {
		accepted, err := pipe.Accept(ctx, bound)
		acceptedResult <- acceptResult{pipe: accepted, err: err}
	}()
	if err := child.Wait(); err != nil {
		t.Fatalf("same-user pipe client observed data or failed to complete its denial probe: %v", err)
	}

	client, err := windows.CreateFile(windows.StringToUTF16Ptr(pipe.Name()), pipeClientAccessMask, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatalf("connect the broker process after rejecting the same-user peer: %v", err)
	}
	t.Cleanup(func() { closeTestHandle(t, client) })

	var result acceptResult
	select {
	case result = <-acceptedResult:
	case <-ctx.Done():
		t.Fatalf("PackagePipe.Accept did not continue after rejecting an unrelated same-user PID: %v", ctx.Err())
	}
	if result.err != nil || result.pipe == nil {
		t.Fatalf("PackagePipe.Accept(broker process after same-user peer) = (%v, %v), want verified broker connection", result.pipe, result.err)
	}
	t.Cleanup(func() {
		if err := result.pipe.Close(); err != nil {
			t.Errorf("close verified broker connection: %v", err)
		}
	})
	if result.pipe.Handle() == 0 || result.pipe.Handle() == windows.InvalidHandle {
		t.Fatal("PackagePipe.Accept did not expose a valid handle for the verified broker process")
	}
}

func TestPackagePipeServesHTTPOnlyAfterVerifiedAccept(t *testing.T) {
	pipe, err := NewPackagePipe(testPackageSID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pipe.Close(); err != nil {
			t.Errorf("close package pipe: %v", err)
		}
	})
	bound := currentProcessBinding(t, testPackageSID)
	t.Cleanup(func() {
		if err := bound.Close(); err != nil {
			t.Errorf("close process binding: %v", err)
		}
	})

	requestBody := strings.Repeat("x", 70*1024)
	handled := make(chan struct{}, 1)
	server := &http.Server{
		ReadHeaderTimeout: time.Second,
		ReadTimeout:       3 * time.Second,
		WriteTimeout:      time.Second,
		IdleTimeout:       time.Second,
		MaxHeaderBytes:    16 * 1024,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/api/probe" {
				http.Error(w, "unexpected route", http.StatusBadRequest)
				return
			}
			body, err := io.ReadAll(r.Body)
			if err != nil || len(body) != len(requestBody) || len(bytes.Trim(body, "x")) != 0 {
				http.Error(w, "unexpected request body", http.StatusBadRequest)
				return
			}
			handled <- struct{}{}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("verified"))
		}),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	serveResult := make(chan error, 1)
	go func() { serveResult <- pipe.ServeHTTP(ctx, bound, server) }()

	unauthorized := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNamedPipeClientHelper$")
	unauthorized.Env = append(testChildEnvironment(pipe.Name()), "BHG_TEST_PIPE_UNAUTHORIZED=1")
	if err := unauthorized.Start(); err != nil {
		t.Fatalf("start same-user peer before verified HTTP client: %v", err)
	}
	if err := unauthorized.Wait(); err != nil {
		t.Fatalf("same-user peer received a response before HTTP identity verification: %v", err)
	}
	select {
	case <-handled:
		t.Fatal("same-user peer reached the HTTP handler before process verification")
	default:
	}

	client, err := windows.CreateFile(windows.StringToUTF16Ptr(pipe.Name()), pipeClientAccessMask, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatalf("open package pipe client: %v", err)
	}
	t.Cleanup(func() { closeTestHandle(t, client) })
	requestHeader := []byte(fmt.Sprintf("POST /api/probe HTTP/1.1\r\nHost: bhg.local\r\nContent-Length: %d\r\nConnection: keep-alive\r\n\r\n", len(requestBody)))
	for _, chunk := range [][]byte{requestHeader, []byte(requestBody[:32*1024]), []byte(requestBody[32*1024:])} {
		var written uint32
		if err := windows.WriteFile(client, chunk, &written, nil); err != nil || written != uint32(len(chunk)) {
			t.Fatalf("write HTTP probe request chunk = (%d, %v), want %d bytes", written, err, len(chunk))
		}
	}

	responseResult := make(chan string, 1)
	go func() {
		response, err := http.ReadResponse(bufio.NewReader(windowsPipeReader{handle: client}), &http.Request{Method: http.MethodPost})
		if err != nil {
			responseResult <- fmt.Sprintf("read response headers: %v", err)
			return
		}
		body, err := io.ReadAll(response.Body)
		if err != nil {
			responseResult <- fmt.Sprintf("read response body: %v", err)
			return
		}
		responseResult <- fmt.Sprintf("%s %s", response.Status, body)
	}()
	select {
	case response := <-responseResult:
		if !strings.Contains(response, "200 OK") || !strings.Contains(response, "verified") {
			t.Fatalf("package pipe HTTP response = %q, want 200 OK and verified body", response)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for HTTP response through verified pipe: %v", ctx.Err())
	}
	select {
	case <-handled:
	default:
		t.Fatal("verified AppContainer HTTP request did not reach the API handler")
	}
	cancel()
	select {
	case err := <-serveResult:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("PackagePipe.ServeHTTP() = %v, want clean shutdown or context cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("PackagePipe.ServeHTTP() did not stop after context cancellation")
	}
}

func TestPackagePipeServesProductionAPIOnlyAfterVerifiedAccept(t *testing.T) {
	pipe, err := NewPackagePipe(testPackageSID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pipe.Close(); err != nil {
			t.Errorf("close package pipe: %v", err)
		}
	})
	bound := currentProcessBinding(t, testPackageSID)
	t.Cleanup(func() {
		if err := bound.Close(); err != nil {
			t.Errorf("close process binding: %v", err)
		}
	})

	handler := experienceapi.NewHandler(nil, nil, nil, nil, nil)
	if closer, ok := handler.(interface{ Close() }); ok {
		t.Cleanup(closer.Close)
	}
	server := &http.Server{
		ReadHeaderTimeout: time.Second,
		ReadTimeout:       3 * time.Second,
		WriteTimeout:      time.Second,
		IdleTimeout:       time.Second,
		MaxHeaderBytes:    16 * 1024,
		Handler:           handler,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	serveResult := make(chan error, 1)
	go func() { serveResult <- pipe.ServeHTTP(ctx, bound, server) }()

	unauthorized := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNamedPipeClientHelper$")
	unauthorized.Env = append(testChildEnvironment(pipe.Name()), "BHG_TEST_PIPE_UNAUTHORIZED=1")
	if err := unauthorized.Start(); err != nil {
		t.Fatalf("start same-user peer before production API request: %v", err)
	}
	if err := unauthorized.Wait(); err != nil {
		t.Fatalf("same-user peer received a production API response: %v", err)
	}

	client, err := windows.CreateFile(windows.StringToUTF16Ptr(pipe.Name()), pipeClientAccessMask, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatalf("open verified production API pipe client: %v", err)
	}
	t.Cleanup(func() { closeTestHandle(t, client) })
	request := []byte("GET /api/v1/workbench HTTP/1.1\r\nHost: 127.0.0.1:8787\r\nConnection: keep-alive\r\n\r\n")
	var written uint32
	if err := windows.WriteFile(client, request, &written, nil); err != nil || written != uint32(len(request)) {
		t.Fatalf("write production API request = (%d, %v), want %d bytes", written, err, len(request))
	}

	type apiResponseResult struct {
		status int
		body   []byte
		err    error
	}
	responseResult := make(chan apiResponseResult, 1)
	go func() {
		response, err := http.ReadResponse(bufio.NewReader(windowsPipeReader{handle: client}), &http.Request{Method: http.MethodGet})
		if err != nil {
			responseResult <- apiResponseResult{err: fmt.Errorf("read production API response headers: %w", err)}
			return
		}
		body, err := io.ReadAll(response.Body)
		responseResult <- apiResponseResult{status: response.StatusCode, body: body, err: err}
	}()

	var response apiResponseResult
	select {
	case response = <-responseResult:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for production API response through verified pipe: %v", ctx.Err())
	}
	if response.err != nil {
		t.Fatalf("read production API response through verified pipe: %v", response.err)
	}
	if response.status != http.StatusConflict || !strings.Contains(string(response.body), "same-user process isolation") {
		t.Fatalf("unqualified production API response = %d %s, want 409 with the sensitive-boundary explanation", response.status, response.body)
	}

	cancel()
	select {
	case err := <-serveResult:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("PackagePipe.ServeHTTP() = %v, want clean shutdown or context cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("PackagePipe.ServeHTTP() did not stop after context cancellation")
	}
}

func TestVerifiedPipeReadHonorsDeadline(t *testing.T) {
	pipe, err := NewPackagePipe(testPackageSID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pipe.Close(); err != nil {
			t.Errorf("close package pipe: %v", err)
		}
	})
	bound := currentProcessBinding(t, testPackageSID)
	t.Cleanup(func() {
		if err := bound.Close(); err != nil {
			t.Errorf("close process binding: %v", err)
		}
	})
	client, err := windows.CreateFile(windows.StringToUTF16Ptr(pipe.Name()), pipeClientAccessMask, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatalf("open package pipe client: %v", err)
	}
	t.Cleanup(func() { closeTestHandle(t, client) })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	verified, err := pipe.Accept(ctx, bound)
	if err != nil {
		t.Fatalf("accept verified test client: %v", err)
	}
	t.Cleanup(func() {
		if err := verified.Close(); err != nil {
			t.Errorf("close verified pipe: %v", err)
		}
	})
	if err := verified.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatalf("set verified pipe read deadline: %v", err)
	}
	if _, err := verified.Read(make([]byte, 16)); err == nil {
		t.Fatal("VerifiedPipe.Read() succeeded without data after its deadline")
	} else {
		var timeout interface{ Timeout() bool }
		if !errors.As(err, &timeout) || !timeout.Timeout() {
			t.Fatalf("VerifiedPipe.Read() error = %v, want timeout", err)
		}
	}
}

func TestPackagePipeClosesAfterRejectedClientLimit(t *testing.T) {
	pipe, err := NewPackagePipe(testPackageSID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pipe.Close(); err != nil {
			t.Errorf("close package pipe: %v", err)
		}
	})
	bound := currentProcessBinding(t, testPackageSID)
	t.Cleanup(func() {
		if err := bound.Close(); err != nil {
			t.Errorf("close expected process binding: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	type acceptResult struct {
		pipe *VerifiedPipe
		err  error
	}
	acceptedResult := make(chan acceptResult, 1)
	go func() {
		accepted, err := pipe.Accept(ctx, bound)
		acceptedResult <- acceptResult{pipe: accepted, err: err}
	}()

	for attempt := range maxRejectedPipeClients {
		child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNamedPipeClientHelper$")
		child.Env = append(testChildEnvironment(pipe.Name()), "BHG_TEST_PIPE_UNAUTHORIZED=1")
		if err := child.Start(); err != nil {
			t.Fatalf("start unexpected pipe client %d: %v", attempt+1, err)
		}
		if err := child.Wait(); err != nil {
			t.Fatalf("unexpected pipe client %d received data or failed to complete its denial probe: %v", attempt+1, err)
		}
	}

	select {
	case result := <-acceptedResult:
		if result.pipe != nil || !errors.Is(result.err, ErrPipeRejectedClientLimit) {
			t.Fatalf("PackagePipe.Accept after %d unexpected clients = (%v, %v), want bounded rejection", maxRejectedPipeClients, result.pipe, result.err)
		}
	case <-ctx.Done():
		t.Fatalf("PackagePipe.Accept did not stop after %d unexpected clients: %v", maxRejectedPipeClients, ctx.Err())
	}
	if pipe.handle != 0 || pipe.state != packagePipeClosed {
		t.Fatal("package pipe remained available after reaching the unexpected-client limit")
	}
}

func TestBindAppContainerProcessRejectsOrdinaryProcess(t *testing.T) {
	pid, err := windows.GetProcessId(windows.CurrentProcess())
	if err != nil {
		t.Fatal(err)
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := windows.CloseHandle(process); err != nil {
			t.Errorf("close test process handle: %v", err)
		}
	})

	bound, err := BindAppContainerProcess(process, testPackageSID)
	if bound != nil {
		if closeErr := bound.Close(); closeErr != nil {
			t.Errorf("close unexpected process binding: %v", closeErr)
		}
	}
	if err == nil || !strings.Contains(err.Error(), ErrNotAppContainer.Error()) {
		t.Fatalf("BindAppContainerProcess ordinary test process error = %v, want %v", err, ErrNotAppContainer)
	}
}

func TestAcceptVerifiesOSReportedPIDBeforeExposingHandle(t *testing.T) {
	t.Run("matching client", func(t *testing.T) {
		server, client, pipeName := connectedCurrentProcessPipe(t)
		t.Cleanup(func() { closeTestHandle(t, client) })
		bound := currentProcessBinding(t, testPackageSID)
		t.Cleanup(func() {
			if err := bound.Close(); err != nil {
				t.Errorf("close process binding: %v", err)
			}
		})
		pipe := &PackagePipe{handle: server, name: pipeName, packageSID: testPackageSID}

		accepted, err := pipe.Accept(context.Background(), bound)
		if err != nil {
			t.Fatalf("accept current process pipe client: %v", err)
		}
		t.Cleanup(func() {
			if err := accepted.Close(); err != nil {
				t.Errorf("close verified connection: %v", err)
			}
		})
		if accepted.Handle() == 0 || accepted.Handle() == windows.InvalidHandle {
			t.Fatal("verified connection did not expose a valid pipe handle")
		}
		if pipe.handle != 0 || pipe.state != packagePipeAccepted {
			t.Fatal("listener retained the accepted handle")
		}
	})

}

func TestNamedPipeClientHelper(t *testing.T) {
	name := os.Getenv("BHG_TEST_PIPE_NAME")
	if name == "" {
		return
	}
	desiredAccess := uint32(windows.GENERIC_READ | windows.GENERIC_WRITE)
	if os.Getenv("BHG_TEST_PIPE_UNAUTHORIZED") == "1" {
		desiredAccess = pipeClientAccessMask
	}
	client, err := windows.CreateFile(windows.StringToUTF16Ptr(name), desiredAccess, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatalf("open test named pipe as separate process: %v", err)
	}
	t.Cleanup(func() {
		if err := windows.CloseHandle(client); err != nil {
			t.Errorf("close child pipe client: %v", err)
		}
	})
	if os.Getenv("BHG_TEST_PIPE_UNAUTHORIZED") == "1" {
		_ = windows.WriteFile(client, []byte("UNAUTHORIZED-REQUEST"), new(uint32), nil)
		var response [32]byte
		var read uint32
		if err := windows.ReadFile(client, response[:], &read, nil); read > 0 {
			t.Fatalf("unauthorized pipe peer received %d response bytes before process identity approval (read error %v)", read, err)
		}
		return
	}
	time.Sleep(250 * time.Millisecond)
}

func TestAcceptCancellationClosesUnusedEndpoint(t *testing.T) {
	pipe, err := NewPackagePipe(testPackageSID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pipe.Close(); err != nil {
			t.Errorf("close package pipe: %v", err)
		}
	})
	bound := currentProcessBinding(t, testPackageSID)
	t.Cleanup(func() {
		if err := bound.Close(); err != nil {
			t.Errorf("close process binding: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	accepted, err := pipe.Accept(ctx, bound)
	if accepted != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("canceled accept result = (%v, %v), want deadline exceeded", accepted, err)
	}
	if pipe.handle != 0 || pipe.state != packagePipeClosed {
		t.Fatal("canceled accept left a reusable pipe endpoint")
	}
}

func currentProcessBinding(t *testing.T, packageSID string) *AppContainerProcess {
	t.Helper()
	pid, err := windows.GetProcessId(windows.CurrentProcess())
	if err != nil {
		t.Fatal(err)
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		t.Fatal(err)
	}
	return &AppContainerProcess{process: process, pid: pid, packageSID: packageSID}
}

func testChildEnvironment(pipeName string) []string {
	env := []string{"BHG_TEST_PIPE_NAME=" + pipeName}
	for _, key := range []string{"SystemRoot", "WINDIR", "TEMP", "TMP"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	return env
}

func closeTestHandle(t *testing.T, handle windows.Handle) {
	t.Helper()
	if err := windows.CloseHandle(handle); err != nil {
		t.Errorf("close test handle: %v", err)
	}
}

type windowsPipeReader struct {
	handle windows.Handle
}

func (reader windowsPipeReader) Read(buffer []byte) (int, error) {
	var read uint32
	err := windows.ReadFile(reader.handle, buffer, &read, nil)
	if err == windows.ERROR_BROKEN_PIPE || err == windows.ERROR_PIPE_NOT_CONNECTED {
		return int(read), io.EOF
	}
	return int(read), err
}

func connectedCurrentProcessPipe(t *testing.T) (server, client windows.Handle, name string) {
	t.Helper()
	server, name = currentUserPipe(t)
	client, err := windows.CreateFile(windows.StringToUTF16Ptr(name), windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		closeTestHandle(t, server)
		t.Fatal(err)
	}
	err = windows.ConnectNamedPipe(server, nil)
	if err != nil && err != windows.ERROR_PIPE_CONNECTED {
		closeTestHandle(t, client)
		closeTestHandle(t, server)
		t.Fatalf("connect test named pipe: %v", err)
	}
	return server, client, name
}

func currentUserPipe(t *testing.T) (server windows.Handle, name string) {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	name = fmt.Sprintf(`\\.\pipe\LOCAL\BHG-test-%s`, hex.EncodeToString(nonce[:]))
	descriptor, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		t.Fatal(err)
	}
	attributes := windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: descriptor,
	}
	server, err = windows.CreateNamedPipe(
		windows.StringToUTF16Ptr(name),
		windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_FIRST_PIPE_INSTANCE|windows.FILE_FLAG_OVERLAPPED,
		windows.PIPE_TYPE_MESSAGE|windows.PIPE_READMODE_MESSAGE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
		1,
		4096,
		4096,
		0,
		&attributes,
	)
	runtime.KeepAlive(descriptor)
	if err != nil {
		t.Fatal(err)
	}
	return server, name
}
