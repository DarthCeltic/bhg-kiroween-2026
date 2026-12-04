//go:build windows

package windowsisolation

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	winio "github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/eventlog"
)

const (
	// ProductServiceName is the stable SCM identity registered by the privileged BHG service installer.
	ProductServiceName                 = "BHGProtectedState"
	productServicePipeName             = `\\.\pipe\BHG.ProductService.v1`
	productServicePipeFirstByteTimeout = time.Second
	productServiceProcessOpenAccess    = windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.SYNCHRONIZE
	productServiceProcessStillActive   = 259 // Windows STILL_ACTIVE.
)

const productServiceDirectoryFullAccessMask windows.ACCESS_MASK = 0x001F01FF // FILE_ALL_ACCESS.

// PrepareProductServiceDataRoot opens the pre-provisioned LocalService profile
// directory used by the BHG service and restricts it to the service SID and
// SYSTEM. The elevated setup path creates the directory before the restricted
// service starts; the service never creates an unprotected root.
func PrepareProductServiceDataRoot(serviceName string) (string, error) {
	serviceSID, err := requireRestrictedLocalService(serviceName)
	if err != nil {
		return "", err
	}
	token := windows.GetCurrentProcessToken()
	profile, err := serviceProfileDirectory(token)
	if err != nil {
		return "", fmt.Errorf("resolve LocalService profile directory: %w", err)
	}
	root := filepath.Join(profile, "AppData", "Roaming", "BrainHousingGroup", "BHGProtectedService")
	attributes, err := windows.GetFileAttributes(windows.StringToUTF16Ptr(root))
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return "", errors.New("protected service data root is not provisioned; run the elevated BHG service setup first")
		}
		return "", fmt.Errorf("inspect protected service data directory: %w", err)
	}
	if attributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return "", errors.New("protected service data directory is not a normal directory")
	}
	if err := applyProductServiceDirectoryACL(root, serviceSID); err != nil {
		return "", err
	}
	return root, nil
}

// PrepareProductServiceRuntimeMarkerRoot returns the separately provisioned
// LocalService directory that stores the execution ledger's rollback marker.
// It stays outside the SQLite directory and is protected by the same
// restricted service SID and SYSTEM ACL.
func PrepareProductServiceRuntimeMarkerRoot(serviceName string) (string, error) {
	serviceSID, err := requireRestrictedLocalService(serviceName)
	if err != nil {
		return "", err
	}
	token := windows.GetCurrentProcessToken()
	profile, err := serviceProfileDirectory(token)
	if err != nil {
		return "", fmt.Errorf("resolve LocalService profile directory: %w", err)
	}
	root := filepath.Join(profile, "AppData", "Roaming", "BrainHousingGroup", "BHGProtectedServiceRuntime")
	attributes, err := windows.GetFileAttributes(windows.StringToUTF16Ptr(root))
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return "", errors.New("protected service runtime marker root is not provisioned; run the elevated BHG service setup first")
		}
		return "", fmt.Errorf("inspect protected service runtime marker directory: %w", err)
	}
	if attributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return "", errors.New("protected service runtime marker root is not a normal directory")
	}
	if err := applyProductServiceDirectoryACL(root, serviceSID); err != nil {
		return "", fmt.Errorf("protect service runtime marker root: %w", err)
	}
	return root, nil
}

// ProtectProductServiceDataRoot applies the production ACL to an existing
// synthetic directory from the registered restricted LocalService process.
// It is also used by the disposable Windows service probe to exercise the
// same ACL implementation that protects the product data root.
func ProtectProductServiceDataRoot(serviceName, root string) error {
	serviceSID, err := requireRestrictedLocalService(serviceName)
	if err != nil {
		return err
	}
	if strings.TrimSpace(root) == "" || !filepath.IsAbs(root) {
		return errors.New("protected service data root must be an absolute path")
	}
	attributes, err := windows.GetFileAttributes(windows.StringToUTF16Ptr(root))
	if err != nil {
		return fmt.Errorf("inspect protected service data directory: %w", err)
	}
	if attributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errors.New("protected service data directory is not a normal directory")
	}
	return applyProductServiceDirectoryACL(root, serviceSID)
}

// ListenProductServicePipe creates the user-scoped HTTP transport used by the
// installed broker. The owner SID grants the current Windows user access to
// connect; Accept then verifies the exact broker image, package family, and
// configured owner before any request reaches the HTTP handler. Remote pipe
// clients are rejected by go-winio.
func ListenProductServicePipe(serviceName, packageFamily, ownerSID, brokerImagePath string) (net.Listener, error) {
	brokerImagePath = filepath.Clean(strings.TrimSpace(brokerImagePath))
	if !filepath.IsAbs(brokerImagePath) || !strings.EqualFold(filepath.Base(brokerImagePath), "bhg.exe") {
		return nil, errors.New("installed BHG broker executable path must be absolute and name bhg.exe")
	}
	packageFamily = strings.TrimSpace(packageFamily)
	if packageFamily == "" || strings.ContainsAny(packageFamily, "\x00/\\") {
		return nil, errors.New("installed BHG package family is required")
	}
	owner, err := windows.StringToSid(strings.TrimSpace(ownerSID))
	if err != nil || owner == nil || !owner.IsValid() {
		return nil, errors.New("configured BHG owner SID is invalid")
	}
	ownerSID = owner.String()
	serviceSID, err := requireRestrictedLocalService(serviceName)
	if err != nil {
		return nil, err
	}
	securityDescriptor := fmt.Sprintf(
		"D:P(A;;GA;;;SY)(A;;GA;;;%s)(A;;0x0012019b;;;%s)",
		serviceSID,
		ownerSID,
	)
	listener, err := winio.ListenPipe(productServicePipeName, &winio.PipeConfig{
		SecurityDescriptor: securityDescriptor,
		InputBufferSize:    pipeBufferBytes,
		OutputBufferSize:   pipeBufferBytes,
	})
	if err != nil {
		return nil, fmt.Errorf("listen on owner-scoped BHG service pipe: %w", err)
	}
	diagnosticLog, diagnosticErr := eventlog.Open(serviceName)
	if diagnosticErr != nil {
		log.Printf("open BHG service diagnostic event source: %v", diagnosticErr)
	}
	return &productServicePipeListener{
		Listener:        listener,
		packageFamily:   packageFamily,
		ownerSID:        ownerSID,
		brokerImagePath: brokerImagePath,
		diagnosticLog:   diagnosticLog,
	}, nil
}

// RecordProductServiceLedgerDiagnostic retains a sanitized startup or health
// failure in the disposable packaged-product acceptance event log. It omits
// filesystem paths and error text, which may contain machine-specific data.
func RecordProductServiceLedgerDiagnostic(listener net.Listener, stage string, err error) {
	if !productServiceAcceptanceDiagnosticsEnabled || err == nil {
		return
	}
	productListener, ok := listener.(*productServicePipeListener)
	if !ok {
		return
	}
	productListener.recordLedgerDiagnostic(stage, err)
}

const maxRejectedProductServicePipeClients = 8

var productServicePipeClientDiagnosticOnce sync.Once

type productServicePipeDialError struct {
	stage      string
	operation  string
	accessMask uint32
	err        error
}

func (err *productServicePipeDialError) Error() string {
	return fmt.Sprintf("BHG protected-service pipe dial failed at %s: %v", err.stage, err.err)
}

func (err *productServicePipeDialError) Unwrap() error { return err.err }

func productServicePipeDialFailure(stage string, err error) error {
	operation, accessMask := productServicePipeDialDiagnosticAccess(stage)
	return productServicePipeDialFailureForOperation(stage, operation, accessMask, err)
}

func productServicePipeDialFailureForOperation(stage, operation string, accessMask uint32, err error) error {
	return &productServicePipeDialError{stage: stage, operation: operation, accessMask: accessMask, err: err}
}

func productServicePipeDialDiagnosticStage(err error) string {
	var dialErr *productServicePipeDialError
	if !errors.As(err, &dialErr) {
		return ""
	}
	switch dialErr.stage {
	case "inputs", "package_identity", "package_mismatch", "service_pid_before", "service_process_open", "pipe_open", "pipe_server_pid", "service_pid_match", "service_process_state":
		return dialErr.stage
	default:
		return "preflight_unknown"
	}
}

func productServicePipeDialDiagnosticMessage(err error) string {
	stage := productServicePipeDialDiagnosticStage(err)
	if stage == "" {
		return ""
	}
	var dialErr *productServicePipeDialError
	if !errors.As(err, &dialErr) {
		return ""
	}
	return fmt.Sprintf("BHG packaged broker could not qualify the protected-service connection; client_stage=%s client_operation=%s client_win32_error=%d client_access_mask=0x%08x", stage, dialErr.operation, productServicePipeWindowsErrorCode(dialErr.err), dialErr.accessMask)
}

func productServicePipeDialDiagnosticAccess(stage string) (string, uint32) {
	switch stage {
	case "service_pid_before":
		return "QueryServiceStatusEx", windows.SERVICE_QUERY_STATUS
	case "service_process_open":
		return "OpenProcess", windows.PROCESS_QUERY_LIMITED_INFORMATION
	case "pipe_open":
		return "CreateFile", windows.GENERIC_READ | windows.GENERIC_WRITE
	case "pipe_server_pid":
		return "GetNamedPipeServerProcessId", 0
	case "service_pid_match":
		return "compare_service_and_pipe_pid", 0
	case "service_process_state":
		return "GetExitCodeProcess", windows.PROCESS_QUERY_LIMITED_INFORMATION
	case "package_identity":
		return "GetCurrentPackageFamilyName", 0
	case "package_mismatch":
		return "compare_package_family", 0
	case "inputs":
		return "validate_inputs", 0
	default:
		return "unknown", 0
	}
}

// RecordProductServicePipeDialDiagnostic stores bounded client-side operation
// and numeric error details. It omits wrapped error text, which may contain
// machine-specific details, and writes at most once per packaged process.
func RecordProductServicePipeDialDiagnostic(err error) {
	stage := productServicePipeDialDiagnosticStage(err)
	if stage == "" {
		return
	}
	productServicePipeClientDiagnosticOnce.Do(func() {
		message := productServicePipeDialDiagnosticMessage(err)
		diagnosticLog, openErr := eventlog.Open(ProductServiceName)
		if openErr != nil {
			log.Print(message)
			return
		}
		defer func() {
			if closeErr := diagnosticLog.Close(); closeErr != nil {
				log.Printf("close BHG packaged broker diagnostic event source: %v", closeErr)
			}
		}()
		if writeErr := diagnosticLog.Warning(204, message); writeErr != nil {
			log.Print(message)
		}
	})
}

type rejectedProductServicePipeClientsError int

func (err rejectedProductServicePipeClientsError) Error() string {
	return fmt.Sprintf("BHG service pipe rejected %d clients that did not match the packaged broker", int(err))
}

func (rejectedProductServicePipeClientsError) Timeout() bool   { return false }
func (rejectedProductServicePipeClientsError) Temporary() bool { return true }

type productServicePipeListener struct {
	net.Listener
	packageFamily          string
	ownerSID               string
	brokerImagePath        string
	diagnosticLog          *eventlog.Log
	diagnosticMu           sync.Mutex
	lastDiagnostic         time.Time
	baselineProbed         bool
	acceptanceClientLogged bool
}

var _ net.Listener = (*productServicePipeListener)(nil)

func (listener *productServicePipeListener) Accept() (net.Conn, error) {
	for rejected := 0; rejected < maxRejectedProductServicePipeClients; rejected++ {
		connection, err := listener.Listener.Accept()
		if err != nil {
			return nil, err
		}
		clientPID, err := productServicePipeClientPID(connection)
		var firstByte byte
		if err == nil {
			firstByte, err = readProductServicePipeFirstByte(connection)
		}
		if err == nil {
			var client verifiedtransport.PackagedBrokerPipeClient
			client, err = verifyProductServicePipeClientConnection(connection, clientPID, listener.packageFamily, listener.ownerSID, listener.brokerImagePath)
			if err == nil {
				if productServiceAcceptanceDiagnosticsEnabled {
					listener.recordAcceptedProductServicePipeClient(clientPID)
					listener.recordProductServicePipeProcessAccessBaseline(clientPID)
				}
				return &verifiedProductServicePipeConn{Conn: connection, client: client, firstByte: firstByte, firstBytePending: true}, nil
			}
		}
		listener.recordRejectedProductServicePipeClient(err)
		if closeErr := connection.Close(); closeErr != nil {
			return nil, errors.Join(err, fmt.Errorf("close rejected BHG service-pipe client: %w", closeErr))
		}
	}
	return nil, rejectedProductServicePipeClientsError(maxRejectedProductServicePipeClients)
}

func (listener *productServicePipeListener) Close() error {
	var closeErr error
	if listener.Listener != nil {
		closeErr = listener.Listener.Close()
	}
	listener.diagnosticMu.Lock()
	defer listener.diagnosticMu.Unlock()
	if listener.diagnosticLog != nil {
		if err := listener.diagnosticLog.Close(); err != nil {
			log.Printf("close BHG service diagnostic event source: %v", err)
		}
		listener.diagnosticLog = nil
	}
	return closeErr
}

func (listener *productServicePipeListener) recordRejectedProductServicePipeClient(err error) {
	listener.diagnosticMu.Lock()
	defer listener.diagnosticMu.Unlock()
	if listener.diagnosticLog == nil || (!productServiceAcceptanceDiagnosticsEnabled && time.Since(listener.lastDiagnostic) < time.Second) {
		return
	}
	listener.lastDiagnostic = time.Now()
	stage := productServicePipeRejectionCode(err)
	operation, accessMask := productServicePipeDiagnosticAccess(stage)
	message := fmt.Sprintf("BHG product service rejected a pipe client; reason=%s win32_error=%d access_operation=%s access_mask=0x%08x", stage, productServicePipeWindowsErrorCode(err), operation, accessMask)
	if logErr := listener.diagnosticLog.Warning(200, message); logErr != nil {
		log.Printf("write BHG service pipe rejection event: %v", logErr)
	}
}

func (listener *productServicePipeListener) recordProductServicePipeProcessAccessBaseline(clientPID uint32) {
	listener.diagnosticMu.Lock()
	defer listener.diagnosticMu.Unlock()
	if listener.baselineProbed || listener.diagnosticLog == nil {
		return
	}

	process, err := windows.OpenProcess(productServiceProcessOpenAccess, false, clientPID)
	result := "allowed"
	win32Code := uint32(0)
	if err != nil {
		result = "denied"
		win32Code = productServicePipeWindowsErrorCode(err)
	} else if closeErr := windows.CloseHandle(process); closeErr != nil {
		result = "close_failed"
		win32Code = productServicePipeWindowsErrorCode(closeErr)
	}
	message := fmt.Sprintf("BHG product-service acceptance baseline; phase=service_token stage=process_open result=%s scope=after_impersonation_revert purpose=least_privilege_diagnostic classification=diagnostic_only client_pid=%d win32_error=%d access_operation=OpenProcess access_rights=PROCESS_QUERY_LIMITED_INFORMATION|SYNCHRONIZE access_mask=0x%08x", result, clientPID, win32Code, productServiceProcessOpenAccess)
	var logErr error
	if result == "allowed" {
		logErr = listener.diagnosticLog.Info(201, message)
	} else {
		logErr = listener.diagnosticLog.Warning(201, message)
	}
	if logErr != nil {
		log.Printf("write BHG service process-access baseline event: %v", logErr)
		return
	}
	listener.baselineProbed = true
}

func (listener *productServicePipeListener) recordLedgerDiagnostic(stage string, err error) {
	if listener == nil || err == nil {
		return
	}
	if stage != "ledger_open" && stage != "ledger_health" {
		stage = "ledger_unknown"
	}
	listener.diagnosticMu.Lock()
	defer listener.diagnosticMu.Unlock()
	if listener.diagnosticLog == nil {
		return
	}
	message := productServiceLedgerDiagnosticMessage(stage, err)
	if logErr := listener.diagnosticLog.Warning(203, message); logErr != nil {
		log.Printf("write BHG service ledger diagnostic event: %v", logErr)
	}
}

func productServiceLedgerDiagnosticMessage(stage string, err error) string {
	var win32Code syscall.Errno
	if !errors.As(err, &win32Code) {
		win32Code = 0
	}
	var sqliteError interface {
		error
		Code() int
	}
	sqliteCode := 0
	if errors.As(err, &sqliteError) {
		sqliteCode = sqliteError.Code()
	}
	fileOperation := "none"
	var pathError *os.PathError
	if errors.As(err, &pathError) {
		fileOperation = pathError.Op
	}
	errorClass := "other"
	switch {
	case sqliteCode != 0:
		errorClass = "sqlite"
	case win32Code != 0:
		errorClass = "win32"
	case errors.Is(err, os.ErrPermission):
		errorClass = "permission"
	case errors.Is(err, os.ErrNotExist):
		errorClass = "not_found"
	}
	return fmt.Sprintf("BHG product-service acceptance ledger; phase=storage stage=%s result=unavailable win32_error=%d sqlite_code=%d file_operation=%s error_class=%s", stage, uint32(win32Code), sqliteCode, fileOperation, errorClass)
}

func (listener *productServicePipeListener) recordAcceptedProductServicePipeClient(clientPID uint32) {
	listener.diagnosticMu.Lock()
	defer listener.diagnosticMu.Unlock()
	if listener.acceptanceClientLogged || listener.diagnosticLog == nil {
		return
	}
	message := fmt.Sprintf("BHG product-service acceptance identity; stage=identity_verified result=allowed client_pid=%d checks=client_impersonation,owner_sid,full_trust,process_state,image_path,package_family impersonation_reverted=true", clientPID)
	if err := listener.diagnosticLog.Info(202, message); err != nil {
		log.Printf("write BHG service authenticated-client event: %v", err)
		return
	}
	listener.acceptanceClientLogged = true
}

func productServicePipeWindowsErrorCode(err error) uint32 {
	var code syscall.Errno
	if errors.As(err, &code) {
		return uint32(code)
	}
	return 0
}

func productServicePipeDiagnosticAccess(stage string) (string, uint32) {
	switch stage {
	case "process_open":
		return "OpenProcess", productServiceProcessOpenAccess
	case "process_state":
		return "WaitForSingleObject", windows.SYNCHRONIZE
	case "image_path", "image_mismatch":
		return "process_handle", productServiceProcessOpenAccess
	case "token_open":
		return "OpenProcessToken", windows.TOKEN_QUERY
	case "appcontainer_state", "not_full_trust", "owner_sid", "owner_mismatch":
		return "process_token", windows.TOKEN_QUERY
	case "package_family", "package_mismatch":
		return "process_handle", productServiceProcessOpenAccess
	case "client_token", "client_owner_mismatch", "impersonation_level":
		return "OpenThreadToken", windows.TOKEN_QUERY
	default:
		return "none", 0
	}
}

func productServicePipeRejectionCode(err error) string {
	var verificationErr *productServicePipeClientVerificationError
	if errors.As(err, &verificationErr) {
		switch verificationErr.stage {
		case "inputs", "pipe_request", "pipe_request_connection", "pipe_request_deadline_set", "pipe_request_first_byte", "pipe_request_deadline_clear", "pipe_handle", "impersonate_client", "client_token", "client_owner_mismatch", "impersonation_level", "process_open", "process_state", "image_path", "image_mismatch", "token_open", "appcontainer_state", "not_full_trust", "owner_sid", "owner_mismatch", "package_family", "package_mismatch":
			return verificationErr.stage
		}
	}
	return "pipe_client_pid"
}

type productServicePipeClientVerificationError struct {
	stage string
	err   error
}

func (err *productServicePipeClientVerificationError) Error() string { return err.err.Error() }
func (err *productServicePipeClientVerificationError) Unwrap() error { return err.err }

type verifiedProductServicePipeConn struct {
	net.Conn
	client           verifiedtransport.PackagedBrokerPipeClient
	firstByte        byte
	firstBytePending bool
	firstByteMu      sync.Mutex
}

var _ net.Conn = (*verifiedProductServicePipeConn)(nil)

func (connection *verifiedProductServicePipeConn) Read(buffer []byte) (int, error) {
	if len(buffer) == 0 {
		return 0, nil
	}
	connection.firstByteMu.Lock()
	if connection.firstBytePending {
		buffer[0] = connection.firstByte
		connection.firstBytePending = false
		connection.firstByteMu.Unlock()
		return 1, nil
	}
	connection.firstByteMu.Unlock()
	return connection.Conn.Read(buffer)
}

func (connection *verifiedProductServicePipeConn) packagedBrokerPipeClient() verifiedtransport.PackagedBrokerPipeClient {
	return connection.client
}

func readProductServicePipeFirstByte(connection net.Conn) (byte, error) {
	if connection == nil {
		return 0, &productServicePipeClientVerificationError{stage: "pipe_request_connection", err: errors.New("BHG service pipe connection is required")}
	}
	if err := connection.SetReadDeadline(time.Now().Add(productServicePipeFirstByteTimeout)); err != nil {
		return 0, &productServicePipeClientVerificationError{stage: "pipe_request_deadline_set", err: fmt.Errorf("set BHG service pipe request deadline: %w", err)}
	}
	var firstByte [1]byte
	_, readErr := io.ReadFull(connection, firstByte[:])
	deadlineErr := connection.SetReadDeadline(time.Time{})
	if readErr != nil {
		return 0, &productServicePipeClientVerificationError{stage: "pipe_request_first_byte", err: fmt.Errorf("read initial BHG service pipe request byte: %w", readErr)}
	}
	if deadlineErr != nil {
		return 0, &productServicePipeClientVerificationError{stage: "pipe_request_deadline_clear", err: fmt.Errorf("clear BHG service pipe request deadline: %w", deadlineErr)}
	}
	return firstByte[0], nil
}

// ProductServicePipeConnContext transfers the authenticated service-pipe
// peer identity to each HTTP request accepted on that connection.
func ProductServicePipeConnContext(ctx context.Context, connection net.Conn) context.Context {
	verified, ok := connection.(interface {
		packagedBrokerPipeClient() verifiedtransport.PackagedBrokerPipeClient
	})
	if !ok {
		return ctx
	}
	return verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(ctx, verified.packagedBrokerPipeClient())
}

func verifyProductServicePipeClientConnection(connection net.Conn, clientPID uint32, packageFamily, ownerSID, expectedImagePath string) (verifiedtransport.PackagedBrokerPipeClient, error) {
	fileHandle, ok := connection.(interface{ Fd() uintptr })
	if !ok || fileHandle.Fd() == uintptr(windows.InvalidHandle) {
		return verifiedtransport.PackagedBrokerPipeClient{}, &productServicePipeClientVerificationError{stage: "pipe_handle", err: errors.New("BHG service pipe connection does not expose its operating-system handle")}
	}
	runtime.LockOSThread()
	impersonating := false
	defer func() {
		if impersonating {
			if err := windows.RevertToSelf(); err != nil {
				// Microsoft requires the process to stop if impersonation cannot be
				// reverted; a request-handler panic could be recovered by net/http.
				windows.ExitProcess(1)
			}
		}
		runtime.UnlockOSThread()
	}()
	advapi32 := windows.NewLazySystemDLL("advapi32.dll")
	if err := advapi32.Load(); err != nil {
		return verifiedtransport.PackagedBrokerPipeClient{}, &productServicePipeClientVerificationError{stage: "impersonate_client", err: fmt.Errorf("load named-pipe impersonation API: %w", err)}
	}
	impersonate := advapi32.NewProc("ImpersonateNamedPipeClient")
	if err := impersonate.Find(); err != nil {
		return verifiedtransport.PackagedBrokerPipeClient{}, &productServicePipeClientVerificationError{stage: "impersonate_client", err: fmt.Errorf("resolve named-pipe impersonation API: %w", err)}
	}
	result, _, callErr := impersonate.Call(uintptr(fileHandle.Fd()))
	if result == 0 {
		if productServicePipeWindowsErrorCode(callErr) == 0 {
			callErr = windows.GetLastError()
		}
		if productServicePipeWindowsErrorCode(callErr) == 0 {
			callErr = errors.New("Windows did not provide an error code")
		}
		return verifiedtransport.PackagedBrokerPipeClient{}, &productServicePipeClientVerificationError{stage: "impersonate_client", err: fmt.Errorf("impersonate BHG service pipe client: %w", callErr)}
	}
	impersonating = true
	threadToken, err := openCurrentThreadToken(windows.TOKEN_QUERY)
	if err != nil {
		return verifiedtransport.PackagedBrokerPipeClient{}, &productServicePipeClientVerificationError{stage: "client_token", err: fmt.Errorf("open impersonated BHG service pipe client token: %w", err)}
	}
	defer threadToken.Close()
	level, err := tokenInformation(threadToken, windows.TokenImpersonationLevel)
	if err != nil {
		return verifiedtransport.PackagedBrokerPipeClient{}, &productServicePipeClientVerificationError{stage: "impersonation_level", err: fmt.Errorf("read BHG service pipe client impersonation level: %w", err)}
	}
	if len(level) < 4 || binary.LittleEndian.Uint32(level[:4]) < windows.SecurityImpersonation {
		return verifiedtransport.PackagedBrokerPipeClient{}, &productServicePipeClientVerificationError{stage: "impersonation_level", err: errors.New("BHG service pipe client token does not allow security impersonation")}
	}
	threadUser, err := threadToken.GetTokenUser()
	if err != nil {
		return verifiedtransport.PackagedBrokerPipeClient{}, &productServicePipeClientVerificationError{stage: "client_token", err: fmt.Errorf("read impersonated BHG service pipe client owner SID: %w", err)}
	}
	expectedOwner, err := windows.StringToSid(strings.TrimSpace(ownerSID))
	if err != nil || expectedOwner == nil || !expectedOwner.IsValid() {
		return verifiedtransport.PackagedBrokerPipeClient{}, &productServicePipeClientVerificationError{stage: "owner_sid", err: errors.New("configured BHG owner SID is invalid")}
	}
	if threadUser.User.Sid == nil || !threadUser.User.Sid.Equals(expectedOwner) {
		return verifiedtransport.PackagedBrokerPipeClient{}, &productServicePipeClientVerificationError{stage: "client_owner_mismatch", err: errors.New("BHG service pipe impersonated client is not the configured Windows owner")}
	}
	return verifyProductServicePipeClientPID(clientPID, packageFamily, ownerSID, expectedImagePath)
}

func openCurrentThreadToken(access uint32) (windows.Token, error) {
	var token windows.Token
	if err := windows.OpenThreadToken(windows.CurrentThread(), access, true, &token); err != nil {
		return 0, err
	}
	return token, nil
}

func productServicePipeClientPID(connection net.Conn) (uint32, error) {
	fileHandle, ok := connection.(interface{ Fd() uintptr })
	if !ok || fileHandle.Fd() == uintptr(windows.InvalidHandle) {
		return 0, errors.New("BHG service pipe connection does not expose its operating-system handle")
	}
	var clientPID uint32
	if err := windows.GetNamedPipeClientProcessId(windows.Handle(fileHandle.Fd()), &clientPID); err != nil {
		return 0, fmt.Errorf("read BHG service pipe client PID: %w", err)
	}
	if clientPID == 0 || clientPID == windows.GetCurrentProcessId() {
		return 0, errors.New("BHG service pipe client PID is invalid")
	}
	return clientPID, nil
}

func verifyProductServicePipeClientPID(clientPID uint32, packageFamily, ownerSID, expectedImagePath string) (client verifiedtransport.PackagedBrokerPipeClient, retErr error) {
	stage := "inputs"
	defer func() {
		if retErr != nil {
			retErr = &productServicePipeClientVerificationError{stage: stage, err: retErr}
		}
	}()
	if clientPID == 0 || strings.TrimSpace(packageFamily) == "" || strings.TrimSpace(ownerSID) == "" || strings.TrimSpace(expectedImagePath) == "" {
		return verifiedtransport.PackagedBrokerPipeClient{}, errors.New("BHG packaged broker identity is incomplete")
	}
	stage = "process_open"
	process, err := windows.OpenProcess(productServiceProcessOpenAccess, false, clientPID)
	if err != nil {
		return verifiedtransport.PackagedBrokerPipeClient{}, fmt.Errorf("open BHG service pipe client process: %w", err)
	}
	defer func() {
		if closeErr := windows.CloseHandle(process); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close BHG service pipe client process handle: %w", closeErr))
		}
	}()
	stage = "process_state"
	state, err := windows.WaitForSingleObject(process, 0)
	if err != nil {
		return verifiedtransport.PackagedBrokerPipeClient{}, fmt.Errorf("check BHG service pipe client process: %w", err)
	}
	if state != uint32(windows.WAIT_TIMEOUT) {
		return verifiedtransport.PackagedBrokerPipeClient{}, errors.New("BHG service pipe client process is not running")
	}
	stage = "image_path"
	imagePath, err := processImagePath(process)
	if err != nil {
		return verifiedtransport.PackagedBrokerPipeClient{}, fmt.Errorf("read BHG service pipe client executable path: %w", err)
	}
	if !strings.EqualFold(filepath.Clean(imagePath), filepath.Clean(expectedImagePath)) {
		stage = "image_mismatch"
		return verifiedtransport.PackagedBrokerPipeClient{}, errors.New("BHG service pipe client is not the installed broker executable")
	}
	stage = "token_open"
	token, err := openProcessToken(process)
	if err != nil {
		return verifiedtransport.PackagedBrokerPipeClient{}, fmt.Errorf("open BHG service pipe client token: %w", err)
	}
	defer func() {
		if closeErr := token.Close(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close BHG service pipe client token: %w", closeErr))
		}
	}()
	stage = "appcontainer_state"
	appContainer, err := tokenInformation(token, tokenIsAppContainer)
	if err != nil {
		return verifiedtransport.PackagedBrokerPipeClient{}, fmt.Errorf("query BHG service pipe client AppContainer state: %w", err)
	}
	if len(appContainer) < 4 || binary.LittleEndian.Uint32(appContainer[:4]) != 0 {
		stage = "not_full_trust"
		return verifiedtransport.PackagedBrokerPipeClient{}, errors.New("BHG service pipe client must be the full-trust packaged broker")
	}
	stage = "owner_sid"
	user, err := token.GetTokenUser()
	if err != nil {
		return verifiedtransport.PackagedBrokerPipeClient{}, fmt.Errorf("read BHG service pipe client owner SID: %w", err)
	}
	expectedOwner, err := windows.StringToSid(strings.TrimSpace(ownerSID))
	if err != nil || expectedOwner == nil || !expectedOwner.IsValid() {
		return verifiedtransport.PackagedBrokerPipeClient{}, errors.New("configured BHG owner SID is invalid")
	}
	if !user.User.Sid.Equals(expectedOwner) {
		stage = "owner_mismatch"
		return verifiedtransport.PackagedBrokerPipeClient{}, errors.New("BHG service pipe client does not run as the configured Windows owner")
	}
	stage = "package_family"
	actualPackageFamily, err := processPackageFamilyName(process)
	if err != nil {
		return verifiedtransport.PackagedBrokerPipeClient{}, fmt.Errorf("read BHG service pipe client package family: %w", err)
	}
	if !strings.EqualFold(actualPackageFamily, packageFamily) {
		stage = "package_mismatch"
		return verifiedtransport.PackagedBrokerPipeClient{}, fmt.Errorf("BHG service pipe client package family %q does not match installed family %q", actualPackageFamily, packageFamily)
	}
	return verifiedtransport.PackagedBrokerPipeClient{PID: clientPID, PackageFamily: actualPackageFamily}, nil
}

func processPackageFamilyName(process windows.Handle) (string, error) {
	if process == 0 || process == windows.InvalidHandle {
		return "", errors.New("a live Windows process handle is required")
	}
	kernel32 := windows.NewLazySystemDLL("kernel32.dll")
	if err := kernel32.Load(); err != nil {
		return "", fmt.Errorf("load package identity API: %w", err)
	}
	getFamilyName := kernel32.NewProc("GetPackageFamilyName")
	if err := getFamilyName.Find(); err != nil {
		return "", fmt.Errorf("resolve GetPackageFamilyName: %w", err)
	}
	query := func(length *uint32, family []uint16) uint32 {
		var familyPointer uintptr
		if len(family) > 0 {
			familyPointer = uintptr(unsafe.Pointer(&family[0]))
		}
		result, _, _ := getFamilyName.Call(uintptr(process), uintptr(unsafe.Pointer(length)), familyPointer)
		runtime.KeepAlive(family)
		return uint32(result)
	}
	return packageFamilyNameFromQuery(query)
}

func processImagePath(process windows.Handle) (string, error) {
	buffer := make([]uint16, 32_768)
	length := uint32(len(buffer))
	if err := windows.QueryFullProcessImageName(process, 0, &buffer[0], &length); err != nil {
		return "", err
	}
	if length == 0 || int(length) > len(buffer) {
		return "", errors.New("process image path length is invalid")
	}
	imagePath := windows.UTF16ToString(buffer[:length])
	if !filepath.IsAbs(imagePath) {
		return "", errors.New("process image path is not absolute")
	}
	return filepath.Clean(imagePath), nil
}

// DialProductServicePipe connects the packaged broker to the Windows service.
// Windows enforces the service-created DACL before returning the connection.
func DialProductServicePipe(ctx context.Context, packageFamily string) (net.Conn, error) {
	if ctx == nil {
		return nil, productServicePipeDialFailure("inputs", errors.New("BHG service pipe requires a context"))
	}
	if strings.TrimSpace(packageFamily) == "" {
		return nil, productServicePipeDialFailure("inputs", errors.New("BHG package family is required for service IPC"))
	}
	actualPackageFamily, err := currentPackageFamilyName()
	if err != nil {
		return nil, productServicePipeDialFailure("package_identity", fmt.Errorf("verify current packaged broker identity before connecting to the protected service: %w", err))
	}
	if !strings.EqualFold(actualPackageFamily, packageFamily) {
		return nil, productServicePipeDialFailure("package_mismatch", fmt.Errorf("current packaged broker family %q does not match installed family %q", actualPackageFamily, packageFamily))
	}
	expectedPID, err := queryRunningProductServicePID(ProductServiceName)
	if err != nil {
		return nil, err
	}
	serviceProcess, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, expectedPID)
	if err != nil {
		return nil, productServicePipeDialFailure("service_process_open", fmt.Errorf("open BHG protected service process before connecting: %w", err))
	}
	defer windows.CloseHandle(serviceProcess)
	// Keep the owner process ACL query-only; do not make the broker depend on
	// OpenProcessToken(TOKEN_QUERY) from the interactive owner session. The
	// service validates its own LocalService, service-SID, and restricted-token
	// identity before it creates this pipe. This client binds the pipe server to
	// the SCM PID below while retaining the query-only process handle.
	file, err := openNamedPipeFile(ctx, productServicePipeName)
	if err != nil {
		return nil, productServicePipeDialFailure("pipe_open", fmt.Errorf("connect to the BHG protected service: %w", err))
	}
	closeOnError := true
	defer func() {
		if closeOnError {
			_ = file.Close()
		}
	}()
	var serverPID uint32
	if err := windows.GetNamedPipeServerProcessId(windows.Handle(file.Fd()), &serverPID); err != nil {
		return nil, productServicePipeDialFailure("pipe_server_pid", fmt.Errorf("read BHG service pipe server PID: %w", err))
	}
	if err := requireMatchingProductServicePipePID(serverPID, expectedPID); err != nil {
		return nil, productServicePipeDialFailure("service_pid_match", err)
	}
	var processExitCode uint32
	if err := windows.GetExitCodeProcess(serviceProcess, &processExitCode); err != nil {
		return nil, productServicePipeDialFailure("service_process_state", fmt.Errorf("read BHG protected service process state after connecting: %w", err))
	}
	if err := requireRunningProductServiceProcessExitCode(processExitCode); err != nil {
		return nil, productServicePipeDialFailure("service_process_state", err)
	}
	closeOnError = false
	return productServicePipeConn{File: file, name: productServicePipeName}, nil
}

func requireRunningProductServiceProcessExitCode(exitCode uint32) error {
	if exitCode != productServiceProcessStillActive {
		return errors.New("BHG protected service process stopped during pipe connection")
	}
	return nil
}

func requireMatchingProductServicePipePID(serverPID, expectedPID uint32) error {
	if serverPID == 0 || expectedPID == 0 || serverPID != expectedPID {
		return fmt.Errorf("BHG service pipe server PID %d does not match verified service PID %d", serverPID, expectedPID)
	}
	return nil
}

// openNamedPipeFile retries only the transient "not listening yet" cases and
// uses overlapped I/O so the returned os.File supports network deadlines.
func openNamedPipeFile(ctx context.Context, pipeName string) (*os.File, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		file, err := os.OpenFile(pipeName, os.O_RDWR|windows.O_FILE_FLAG_OVERLAPPED, 0)
		if err == nil {
			return file, nil
		}
		if !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) &&
			!errors.Is(err, windows.ERROR_PIPE_BUSY) &&
			!errors.Is(err, windows.ERROR_SEM_TIMEOUT) {
			return nil, err
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

type productServicePipeConn struct {
	*os.File
	name string
}

type productServicePipeAddr string

func (productServicePipeAddr) Network() string { return "windows-named-pipe" }

func (address productServicePipeAddr) String() string { return string(address) }

func (connection productServicePipeConn) LocalAddr() net.Addr {
	return productServicePipeAddr(connection.name)
}

func (connection productServicePipeConn) RemoteAddr() net.Addr {
	return productServicePipeAddr(connection.name)
}

// ProductServiceAppContainerSID reads the AppContainer SID provisioned by the
// elevated owner setup from the identity-verified LocalService pipe. The SID
// is a process-launch binding, not a credential; LaunchPackagedAppContainer
// still verifies the activated process token against it.
func ProductServiceAppContainerSID(ctx context.Context, packageFamily string) (string, error) {
	if ctx == nil {
		return "", errors.New("BHG packaged identity lookup requires a context")
	}
	packageFamily = strings.TrimSpace(packageFamily)
	if packageFamily == "" {
		return "", errors.New("BHG package family is required for packaged identity lookup")
	}
	transport := &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return DialProductServicePipe(ctx, packageFamily)
		},
	}
	defer transport.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:8787/internal/packaged-identity", nil)
	if err != nil {
		return "", fmt.Errorf("create BHG packaged identity request: %w", err)
	}
	response, err := (&http.Client{Transport: transport}).Do(request)
	if err != nil {
		return "", fmt.Errorf("read packaged identity from the protected service: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("protected service packaged identity returned HTTP %d", response.StatusCode)
	}
	var identity struct {
		PackageFamily string `json:"package_family"`
		PackageSID    string `json:"appcontainer_sid"`
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 2048))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&identity); err != nil {
		return "", fmt.Errorf("decode protected service packaged identity: %w", err)
	}
	if !strings.EqualFold(identity.PackageFamily, packageFamily) {
		return "", fmt.Errorf("protected service package family %q does not match current family %q", identity.PackageFamily, packageFamily)
	}
	sid, err := parseAppContainerSID(identity.PackageSID)
	if err != nil {
		return "", fmt.Errorf("protected service returned an invalid AppContainer SID: %w", err)
	}
	return sid.String(), nil
}

// GrantProductServiceOwnerProcessQuery lets only the configured interactive
// owner perform the read-only process checks that bind the packaged broker to
// this restricted LocalService process. It preserves the existing process
// DACL and grants no process write, memory-read, or terminate access.
func GrantProductServiceOwnerProcessQuery(serviceName, ownerSID string) error {
	if _, err := requireRestrictedLocalService(serviceName); err != nil {
		return fmt.Errorf("verify restricted LocalService context before configuring BHG process access: %w", err)
	}
	ownerSID = strings.TrimSpace(ownerSID)
	owner, err := windows.StringToSid(ownerSID)
	if err != nil || owner == nil || !owner.IsValid() {
		return errors.New("configured BHG owner SID is invalid for service-process access")
	}
	ownerSID = owner.String()
	if ownerSID == "S-1-5-18" || ownerSID == "S-1-5-19" || ownerSID == "S-1-5-20" {
		return errors.New("configured BHG owner SID must identify an interactive user account")
	}

	process, err := windows.GetCurrentProcess()
	if err != nil {
		return fmt.Errorf("open current BHG LocalService process for access-control configuration: %w", err)
	}
	descriptor, err := windows.GetSecurityInfo(process, windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("read BHG LocalService process DACL: %w", err)
	}
	currentDACL, _, err := descriptor.DACL()
	if err != nil || currentDACL == nil {
		if err != nil {
			return fmt.Errorf("read BHG LocalService process access-control list: %w", err)
		}
		return errors.New("BHG LocalService process has no explicit access-control list to preserve")
	}

	var sidPinner runtime.Pinner
	sidPinner.Pin(owner)
	defer sidPinner.Unpin()
	queryAccess := windows.ACCESS_MASK(windows.PROCESS_QUERY_LIMITED_INFORMATION)
	accessEntry := windows.EXPLICIT_ACCESS{
		AccessPermissions: queryAccess,
		AccessMode:        windows.SET_ACCESS,
		Inheritance:       windows.NO_INHERITANCE,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(owner),
		},
	}
	updatedDACL, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{accessEntry}, currentDACL)
	if err != nil {
		return fmt.Errorf("add query-only owner access to BHG LocalService process DACL: %w", err)
	}
	if err := windows.SetSecurityInfo(process, windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, updatedDACL, nil); err != nil {
		return fmt.Errorf("apply query-only owner access to BHG LocalService process DACL: %w", err)
	}

	readback, err := windows.GetSecurityInfo(process, windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("read back BHG LocalService process DACL: %w", err)
	}
	readbackDACL, _, err := readback.DACL()
	if err != nil || readbackDACL == nil {
		if err != nil {
			return fmt.Errorf("read back BHG LocalService process access-control list: %w", err)
		}
		return errors.New("BHG LocalService process access-control list disappeared after update")
	}
	for index := uint32(0); index < uint32(readbackDACL.AceCount); index++ {
		var accessControlEntry *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(readbackDACL, index, &accessControlEntry); err != nil {
			return fmt.Errorf("inspect BHG LocalService process DACL ACE %d: %w", index, err)
		}
		if accessControlEntry.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || accessControlEntry.Mask != queryAccess {
			continue
		}
		aceSIDPointer := unsafe.Add(unsafe.Pointer(accessControlEntry), unsafe.Offsetof(accessControlEntry.SidStart))
		if owner.Equals((*windows.SID)(aceSIDPointer)) {
			return nil
		}
	}
	return errors.New("BHG LocalService process DACL did not retain the exact query-only owner ACE")
}

func queryRunningProductServicePID(serviceName string) (uint32, error) {
	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return 0, productServicePipeDialFailureForOperation("service_pid_before", "OpenSCManager", windows.SC_MANAGER_CONNECT, fmt.Errorf("open Service Control Manager for BHG identity check: %w", err))
	}
	defer windows.CloseServiceHandle(manager)
	name, err := windows.UTF16PtrFromString(serviceName)
	if err != nil {
		return 0, fmt.Errorf("encode BHG service name: %w", err)
	}
	service, err := windows.OpenService(manager, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return 0, productServicePipeDialFailureForOperation("service_pid_before", "OpenService", windows.SERVICE_QUERY_STATUS, fmt.Errorf("open BHG protected service for identity check: %w", err))
	}
	defer windows.CloseServiceHandle(service)
	var status windows.SERVICE_STATUS_PROCESS
	var needed uint32
	if err := windows.QueryServiceStatusEx(service, windows.SC_STATUS_PROCESS_INFO, (*byte)(unsafe.Pointer(&status)), uint32(unsafe.Sizeof(status)), &needed); err != nil {
		return 0, productServicePipeDialFailureForOperation("service_pid_before", "QueryServiceStatusEx", windows.SERVICE_QUERY_STATUS, fmt.Errorf("query BHG protected service process: %w", err))
	}
	if status.CurrentState != windows.SERVICE_RUNNING || status.ProcessId == 0 {
		return 0, productServicePipeDialFailureForOperation("service_pid_before", "validate_service_state", 0, errors.New("BHG protected service is not running"))
	}
	return status.ProcessId, nil
}

func tokenGroupsContainEnabledSID(groups []windows.SIDAndAttributes, expected *windows.SID) bool {
	if expected == nil || !expected.IsValid() {
		return false
	}
	for _, group := range groups {
		if group.Sid != nil && group.Sid.IsValid() && group.Sid.Equals(expected) &&
			group.Attributes&windows.SE_GROUP_ENABLED != 0 &&
			group.Attributes&windows.SE_GROUP_USE_FOR_DENY_ONLY == 0 {
			return true
		}
	}
	return false
}

func requireRestrictedLocalService(serviceName string) (string, error) {
	if strings.TrimSpace(serviceName) == "" || strings.ContainsAny(serviceName, "\\/\x00") {
		return "", errors.New("a valid Windows service name is required")
	}
	serviceSID, _, _, err := windows.LookupSID("", `NT SERVICE\`+serviceName)
	if err != nil {
		return "", fmt.Errorf("resolve BHG service SID: %w", err)
	}
	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil {
		return "", fmt.Errorf("read BHG service account SID: %w", err)
	}
	if user.User.Sid.String() != "S-1-5-19" {
		return "", errors.New("BHG protected service must run as LocalService")
	}
	groups, err := token.GetTokenGroups()
	if err != nil {
		return "", fmt.Errorf("read BHG service token groups: %w", err)
	}
	if !tokenGroupsContainEnabledSID(groups.AllGroups(), serviceSID) {
		return "", errors.New("BHG service token is missing its service SID")
	}
	restricted, err := token.IsRestricted()
	if err != nil {
		return "", fmt.Errorf("check BHG service token restrictions: %w", err)
	}
	if !restricted {
		return "", errors.New("BHG protected service requires a restricted service token")
	}
	return serviceSID.String(), nil
}

func serviceProfileDirectory(token windows.Token) (string, error) {
	buffer := make([]uint16, 32768)
	length := uint32(len(buffer))
	if err := windows.GetUserProfileDirectory(token, &buffer[0], &length); err != nil {
		return "", err
	}
	if length < 2 || int(length) > len(buffer) {
		return "", errors.New("LocalService profile path length is invalid")
	}
	profile := windows.UTF16ToString(buffer[:length])
	if strings.TrimSpace(profile) == "" || !filepath.IsAbs(profile) {
		return "", errors.New("LocalService profile path is not absolute")
	}
	return filepath.Clean(profile), nil
}

func applyProductServiceDirectoryACL(path, serviceSID string) error {
	service, err := windows.StringToSid(strings.TrimSpace(serviceSID))
	if err != nil || service == nil || !service.IsValid() {
		return errors.New("protected service data directory service SID is invalid")
	}
	localServiceSID, err := windows.StringToSid("S-1-5-19")
	if err != nil {
		return fmt.Errorf("resolve LocalService data owner SID: %w", err)
	}
	descriptor, err := windows.SecurityDescriptorFromString(fmt.Sprintf(
		"O:%sD:P(A;OICI;FA;;;%s)(A;OICI;FA;;;SY)", localServiceSID.String(), service.String(),
	))
	if err != nil {
		return fmt.Errorf("build protected service data directory security descriptor: %w", err)
	}
	if err := validateProductServiceDirectorySecurityDescriptor(descriptor, service.String()); err != nil {
		return fmt.Errorf("validate protected service data directory security descriptor before applying: %w", err)
	}
	owner, _, err := descriptor.Owner()
	if err != nil {
		return fmt.Errorf("read protected service data owner from descriptor: %w", err)
	}
	dacl, _, err := descriptor.DACL()
	if err != nil {
		return fmt.Errorf("read protected service data DACL from descriptor: %w", err)
	}
	securityInformation := windows.SECURITY_INFORMATION(
		windows.OWNER_SECURITY_INFORMATION |
			windows.DACL_SECURITY_INFORMATION |
			windows.PROTECTED_DACL_SECURITY_INFORMATION,
	)
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, securityInformation, owner, nil, dacl, nil); err != nil {
		return fmt.Errorf("apply protected service data directory ACL: %w", err)
	}
	readback, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("read back protected service data directory security descriptor: %w", err)
	}
	if err := validateProductServiceDirectorySecurityDescriptor(readback, service.String()); err != nil {
		return fmt.Errorf("protected service data directory security descriptor failed readback verification: %w", err)
	}
	return nil
}

func validateProductServiceDirectorySecurityDescriptor(descriptor *windows.SECURITY_DESCRIPTOR, serviceSID string) error {
	if descriptor == nil {
		return errors.New("security descriptor is missing")
	}
	service, err := windows.StringToSid(strings.TrimSpace(serviceSID))
	if err != nil || service == nil || !service.IsValid() {
		return errors.New("service SID is invalid")
	}
	localService, err := windows.StringToSid("S-1-5-19")
	if err != nil {
		return fmt.Errorf("resolve LocalService SID: %w", err)
	}
	system, err := windows.StringToSid("S-1-5-18")
	if err != nil {
		return fmt.Errorf("resolve SYSTEM SID: %w", err)
	}
	if service.Equals(localService) || service.Equals(system) {
		return errors.New("service SID must be distinct from LocalService and SYSTEM")
	}

	owner, ownerDefaulted, err := descriptor.Owner()
	if err != nil {
		return fmt.Errorf("read security descriptor owner: %w", err)
	}
	if owner == nil || !owner.IsValid() || !owner.Equals(localService) || ownerDefaulted {
		return errors.New("owner is not the explicit LocalService SID")
	}
	dacl, daclDefaulted, err := descriptor.DACL()
	if err != nil {
		return fmt.Errorf("read security descriptor DACL: %w", err)
	}
	if dacl == nil || daclDefaulted {
		return errors.New("DACL is missing, null, or defaulted")
	}
	control, _, err := descriptor.Control()
	if err != nil {
		return fmt.Errorf("read security descriptor control bits: %w", err)
	}
	if control&windows.SE_DACL_PROTECTED == 0 {
		return errors.New("DACL inheritance is not protected")
	}
	if dacl.AceCount != 2 {
		return fmt.Errorf("DACL has %d ACEs, want exactly the service SID and SYSTEM", dacl.AceCount)
	}

	const expectedACEFlags = uint8(windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE)
	const minimumSIDSize = uintptr(8)
	sidOffset := unsafe.Offsetof(windows.ACCESS_ALLOWED_ACE{}.SidStart)
	serviceACEFound := false
	systemACEFound := false
	for index := uint32(0); index < uint32(dacl.AceCount); index++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, index, &ace); err != nil {
			return fmt.Errorf("read DACL ACE %d: %w", index, err)
		}
		if ace == nil || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return fmt.Errorf("DACL ACE %d is not a basic allow ACE", index)
		}
		if ace.Header.AceFlags != expectedACEFlags {
			return fmt.Errorf("DACL ACE %d has unexpected inheritance flags %#x", index, ace.Header.AceFlags)
		}
		if uintptr(ace.Header.AceSize) < sidOffset+minimumSIDSize {
			return fmt.Errorf("DACL ACE %d is too short to contain a SID", index)
		}
		if ace.Mask != productServiceDirectoryFullAccessMask {
			return fmt.Errorf("DACL ACE %d does not grant the exact directory full-access mask", index)
		}
		aceSID := (*windows.SID)(unsafe.Add(unsafe.Pointer(ace), sidOffset))
		sidSize := minimumSIDSize + uintptr(aceSID.SubAuthorityCount())*4
		if uintptr(ace.Header.AceSize) < sidOffset+sidSize || !aceSID.IsValid() {
			return fmt.Errorf("DACL ACE %d contains an invalid or truncated SID", index)
		}
		switch {
		case aceSID.Equals(service):
			if serviceACEFound {
				return errors.New("DACL contains duplicate service SID ACEs")
			}
			serviceACEFound = true
		case aceSID.Equals(system):
			if systemACEFound {
				return errors.New("DACL contains duplicate SYSTEM ACEs")
			}
			systemACEFound = true
		default:
			return fmt.Errorf("DACL ACE %d grants access to an unexpected SID", index)
		}
	}
	if !serviceACEFound || !systemACEFound {
		return errors.New("DACL does not contain exactly one service SID ACE and one SYSTEM ACE")
	}
	return nil
}
