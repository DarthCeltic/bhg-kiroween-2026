//go:build windows

package windowsisolation

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	winio "github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func TestProductServicePipeConnectionExposesAndUsesVerifiedHandle(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("read test user SID: %v", err)
	}
	pipeName := fmt.Sprintf(`\\.\pipe\BHG.ProductService.Test.%d`, os.Getpid())
	listener, err := winio.ListenPipe(pipeName, &winio.PipeConfig{
		SecurityDescriptor: fmt.Sprintf("D:P(A;;GA;;;%s)", user.User.Sid.String()),
	})
	if err != nil {
		t.Fatalf("create synthetic service pipe: %v", err)
	}
	t.Cleanup(func() {
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.Errorf("close synthetic service pipe: %v", err)
		}
	})

	serverResult := make(chan error, 1)
	go func() {
		connection, err := listener.Accept()
		if err != nil {
			serverResult <- err
			return
		}
		defer connection.Close()
		var request [1]byte
		if _, err := connection.Read(request[:]); err != nil {
			serverResult <- err
			return
		}
		if request[0] != 'B' {
			serverResult <- fmt.Errorf("request byte = %q, want B", request[0])
			return
		}
		_, err = connection.Write([]byte{'H'})
		serverResult <- err
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	file, err := openNamedPipeFile(ctx, pipeName)
	if err != nil {
		t.Fatalf("open synthetic service pipe with overlapped I/O: %v", err)
	}
	connection := productServicePipeConn{File: file, name: pipeName}
	t.Cleanup(func() {
		if err := connection.Close(); err != nil {
			t.Errorf("close synthetic service pipe client: %v", err)
		}
	})
	var serverPID uint32
	if err := windows.GetNamedPipeServerProcessId(windows.Handle(file.Fd()), &serverPID); err != nil {
		t.Fatalf("read synthetic service pipe server PID: %v", err)
	}
	if serverPID != uint32(os.Getpid()) {
		t.Fatalf("pipe server PID = %d, want current process %d", serverPID, os.Getpid())
	}
	if err := requireMatchingProductServicePipePID(serverPID, uint32(os.Getpid()), uint32(os.Getpid())); err != nil {
		t.Fatalf("accept matching pipe server PID: %v", err)
	}
	if err := requireMatchingProductServicePipePID(serverPID+1, uint32(os.Getpid()), uint32(os.Getpid())); err == nil {
		t.Fatal("accepted a pipe server PID that differs from the SCM service PID")
	}
	if err := connection.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("set synthetic pipe deadline: %v", err)
	}
	if _, err := connection.Write([]byte{'B'}); err != nil {
		t.Fatalf("write request through overlapped service pipe connection: %v", err)
	}
	var response [1]byte
	if _, err := connection.Read(response[:]); err != nil {
		t.Fatalf("read response through overlapped service pipe connection: %v", err)
	}
	if response[0] != 'H' {
		t.Fatalf("service pipe response = %q, want H", response[0])
	}
	if err := <-serverResult; err != nil {
		t.Fatalf("synthetic service pipe server exchange: %v", err)
	}
}

func TestProductServicePipeContextCarriesAcceptedBrokerIdentity(t *testing.T) {
	want := verifiedtransport.PackagedBrokerPipeClient{PID: 1234, PackageFamily: "DarthCeltic.BHG_testpublisher"}
	connection := &verifiedProductServicePipeConn{client: want}
	got, ok := verifiedtransport.PackagedBrokerPipeClientFromContext(ProductServicePipeConnContext(context.Background(), connection))
	if !ok || got != want {
		t.Fatalf("service pipe client context = %#v, %t; want %#v, true", got, ok, want)
	}
}

func TestVerifiedProductServicePipeConnReplaysImpersonationPrefix(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	connection := &verifiedProductServicePipeConn{Conn: server, firstByte: 'G', firstBytePending: true}
	writeResult := make(chan error, 1)
	go func() {
		_, err := client.Write([]byte("ET"))
		writeResult <- err
	}()

	got := make([]byte, 3)
	if _, err := io.ReadFull(connection, got); err != nil {
		t.Fatalf("read replayed and remaining request bytes: %v", err)
	}
	if string(got) != "GET" {
		t.Fatalf("request bytes = %q, want GET", got)
	}
	if err := <-writeResult; err != nil {
		t.Fatalf("write remaining request bytes: %v", err)
	}
}

func TestProductServicePipeImpersonatesClientForPeerProcessQuery(t *testing.T) {
	if pipeName := os.Getenv("BHG_PRODUCT_SERVICE_PIPE_IMPERSONATION_TEST"); pipeName != "" {
		file, err := openNamedPipeFile(context.Background(), pipeName)
		if err != nil {
			t.Fatalf("open parent test pipe: %v", err)
		}
		defer file.Close()
		if _, err := file.Write([]byte{'G'}); err != nil {
			t.Fatalf("send pipe request prefix: %v", err)
		}
		var acknowledgement [1]byte
		if _, err := io.ReadFull(file, acknowledgement[:]); err != nil {
			t.Fatalf("read parent test acknowledgement: %v", err)
		}
		if acknowledgement[0] != 'A' {
			t.Fatalf("parent test acknowledgement = %q, want A", acknowledgement[0])
		}
		return
	}

	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("read test owner SID: %v", err)
	}
	pipeName := fmt.Sprintf(`\\.\pipe\BHG.ProductService.ImpersonationTest.%d`, os.Getpid())
	listener, err := winio.ListenPipe(pipeName, &winio.PipeConfig{
		SecurityDescriptor: fmt.Sprintf("D:P(A;;GA;;;%s)", user.User.Sid.String()),
	})
	if err != nil {
		t.Fatalf("create client-impersonation test pipe: %v", err)
	}
	defer listener.Close()

	command := exec.Command(os.Args[0], "-test.run=^TestProductServicePipeImpersonatesClientForPeerProcessQuery$")
	command.Env = append(os.Environ(), "BHG_PRODUCT_SERVICE_PIPE_IMPERSONATION_TEST="+pipeName)
	if err := command.Start(); err != nil {
		t.Fatalf("start client-impersonation helper process: %v", err)
	}
	childFinished := false
	defer func() {
		if !childFinished {
			_ = command.Process.Kill()
			_ = command.Wait()
		}
	}()

	connection, err := listener.Accept()
	if err != nil {
		t.Fatalf("accept client-impersonation helper: %v", err)
	}
	defer connection.Close()
	firstByte, err := readProductServicePipeFirstByte(connection)
	if err != nil {
		t.Fatalf("read client request prefix: %v", err)
	}
	if firstByte != 'G' {
		t.Fatalf("client request prefix = %q, want G", firstByte)
	}
	clientPID, err := productServicePipeClientPID(connection)
	if err != nil {
		t.Fatalf("read client PID: %v", err)
	}
	imagePath, err := processImagePath(windows.CurrentProcess())
	if err != nil {
		t.Fatalf("read test executable path: %v", err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	_, err = verifyProductServicePipeClientConnection(connection, clientPID, "DarthCeltic.BHG_testpublisher", user.User.Sid.String(), imagePath)
	var verificationErr *productServicePipeClientVerificationError
	if !errors.As(err, &verificationErr) || verificationErr.stage != "package_family" {
		t.Fatalf("client identity verification = %v, want package_family after impersonation and process access", err)
	}
	threadToken, tokenErr := openCurrentThreadToken(windows.TOKEN_QUERY)
	if tokenErr == nil {
		_ = threadToken.Close()
		t.Fatal("named-pipe client impersonation remained active after a verifier error")
	}
	if !errors.Is(tokenErr, windows.ERROR_NO_TOKEN) {
		t.Fatalf("current OS thread token after verifier error = %v, want ERROR_NO_TOKEN", tokenErr)
	}
	if _, err := connection.Write([]byte{'A'}); err != nil {
		t.Fatalf("acknowledge client helper: %v", err)
	}
	if err := command.Wait(); err != nil {
		t.Fatalf("client-impersonation helper failed: %v", err)
	}
	childFinished = true
}

func TestProductServicePipeRejectsUnpackagedSameUserProcess(t *testing.T) {
	imagePath, err := processImagePath(windows.CurrentProcess())
	if err != nil {
		t.Fatalf("read current test executable path: %v", err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("read current test owner SID: %v", err)
	}
	if client, err := verifyProductServicePipeClientPID(windows.GetCurrentProcessId(), "DarthCeltic.BHG_testpublisher", user.User.Sid.String(), imagePath); err == nil {
		t.Fatalf("unpackaged same-user test process was accepted as broker: %#v", client)
	}
}

func TestProductServicePipeRejectionCodeIsSanitizedAndStable(t *testing.T) {
	for _, stage := range []string{
		"pipe_request",
		"pipe_handle",
		"impersonate_client",
		"client_token",
		"client_owner_mismatch",
		"impersonation_level",
	} {
		t.Run(stage, func(t *testing.T) {
			err := &productServicePipeClientVerificationError{stage: stage, err: errors.New("private diagnostic detail")}
			if got := productServicePipeRejectionCode(err); got != stage {
				t.Fatalf("productServicePipeRejectionCode() = %q, want %q", got, stage)
			}
		})
	}

	err := &productServicePipeClientVerificationError{
		stage: "package_mismatch",
		err:   errors.New(`BHG service pipe client package family "private-family" does not match installed family "expected-family"`),
	}
	if got := productServicePipeRejectionCode(err); got != "package_mismatch" {
		t.Fatalf("productServicePipeRejectionCode() = %q, want package_mismatch", got)
	}
	if got := productServicePipeRejectionCode(errors.New("unclassified failure with user data")); got != "pipe_client_pid" {
		t.Fatalf("productServicePipeRejectionCode() for an unclassified error = %q, want pipe_client_pid", got)
	}
	if got := productServicePipeRejectionCode(&productServicePipeClientVerificationError{stage: "private-data", err: errors.New("ignored")}); got != "pipe_client_pid" {
		t.Fatalf("productServicePipeRejectionCode() for an unknown stage = %q, want pipe_client_pid", got)
	}
}

func TestProductServicePipeDiagnosticsRetainWindowsCodeAndAccessMask(t *testing.T) {
	wrapped := fmt.Errorf("open synthetic client process: %w", syscall.Errno(windows.ERROR_ACCESS_DENIED))
	if got := productServicePipeWindowsErrorCode(wrapped); got != uint32(windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("productServicePipeWindowsErrorCode() = %d, want %d", got, windows.ERROR_ACCESS_DENIED)
	}
	if got := productServicePipeWindowsErrorCode(errors.New("synthetic non-Windows failure")); got != 0 {
		t.Fatalf("productServicePipeWindowsErrorCode() for a non-Windows error = %d, want 0", got)
	}
	operation, accessMask := productServicePipeDiagnosticAccess("process_open")
	if operation != "OpenProcess" || accessMask != productServiceProcessOpenAccess {
		t.Fatalf("process_open diagnostic access = (%q, 0x%08x), want OpenProcess and 0x%08x", operation, accessMask, productServiceProcessOpenAccess)
	}
	if productServiceProcessOpenAccess != windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE {
		t.Fatalf("process-open access = 0x%08x, want PROCESS_QUERY_LIMITED_INFORMATION|SYNCHRONIZE", productServiceProcessOpenAccess)
	}
}

func TestProductServiceLedgerDiagnosticRetainsCodesAndRedactsPaths(t *testing.T) {
	pathErr := fmt.Errorf("create runtime marker: %w", &os.PathError{
		Op:   "mkdir",
		Path: `C:\private-user\AppData\execution-runtime`,
		Err:  syscall.Errno(windows.ERROR_ACCESS_DENIED),
	})
	got := productServiceLedgerDiagnosticMessage("ledger_open", pathErr)
	for _, want := range []string{
		"stage=ledger_open",
		"win32_error=5",
		"file_operation=mkdir",
		"error_class=win32",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("productServiceLedgerDiagnosticMessage(%q) = %q, want it to contain %q", pathErr, got, want)
		}
	}
	if strings.Contains(got, "private-user") || strings.Contains(got, "execution-runtime") {
		t.Errorf("productServiceLedgerDiagnosticMessage(%q) = %q, want filesystem paths redacted", pathErr, got)
	}
}

func TestProductServiceLedgerDiagnosticRetainsSQLiteCode(t *testing.T) {
	err := fmt.Errorf("read restore state: %w", syntheticSQLiteDiagnosticError{code: 14})
	got := productServiceLedgerDiagnosticMessage("ledger_health", err)
	for _, want := range []string{
		"stage=ledger_health",
		"sqlite_code=14",
		"error_class=sqlite",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("productServiceLedgerDiagnosticMessage(%q) = %q, want it to contain %q", err, got, want)
		}
	}
	if strings.Contains(got, "read restore state") {
		t.Errorf("productServiceLedgerDiagnosticMessage(%q) = %q, want raw error text redacted", err, got)
	}
}

type syntheticSQLiteDiagnosticError struct {
	code int
}

func (err syntheticSQLiteDiagnosticError) Error() string { return "synthetic SQLite error text" }

func (err syntheticSQLiteDiagnosticError) Code() int { return err.code }

func TestTokenGroupsContainEnabledSID(t *testing.T) {
	expected, err := windows.StringToSid("S-1-5-80-123-456-789-1011-1213")
	if err != nil {
		t.Fatalf("parse expected service SID: %v", err)
	}
	other, err := windows.StringToSid("S-1-5-80-123-456-789-1011-1214")
	if err != nil {
		t.Fatalf("parse unrelated service SID: %v", err)
	}
	tests := []struct {
		name   string
		groups []windows.SIDAndAttributes
		want   bool
	}{
		{
			name:   "enabled service SID",
			groups: []windows.SIDAndAttributes{{Sid: expected, Attributes: windows.SE_GROUP_ENABLED}},
			want:   true,
		},
		{
			name:   "disabled service SID",
			groups: []windows.SIDAndAttributes{{Sid: expected, Attributes: windows.SE_GROUP_ENABLED_BY_DEFAULT}},
			want:   false,
		},
		{
			name:   "deny-only service SID",
			groups: []windows.SIDAndAttributes{{Sid: expected, Attributes: windows.SE_GROUP_USE_FOR_DENY_ONLY}},
			want:   false,
		},
		{
			name:   "unrelated enabled SID",
			groups: []windows.SIDAndAttributes{{Sid: other, Attributes: windows.SE_GROUP_ENABLED}},
			want:   false,
		},
		{
			name:   "nil group SID",
			groups: []windows.SIDAndAttributes{{Attributes: windows.SE_GROUP_ENABLED}},
			want:   false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := tokenGroupsContainEnabledSID(test.groups, expected); got != test.want {
				t.Fatalf("tokenGroupsContainEnabledSID() = %t, want %t", got, test.want)
			}
		})
	}
}

func TestProcessPackageFamilyNameUsesLiveProcessHandle(t *testing.T) {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, windows.GetCurrentProcessId())
	if err != nil {
		t.Fatalf("open current process with package-query access: %v", err)
	}
	defer windows.CloseHandle(process)
	family, err := processPackageFamilyName(process)
	if err == nil {
		if family == "" {
			t.Fatal("processPackageFamilyName() returned an empty family without error")
		}
		return
	}
	if !strings.Contains(err.Error(), "no package identity") {
		t.Fatalf("processPackageFamilyName() error = %v, want an OS-reported package family or the documented no-package result", err)
	}
}
