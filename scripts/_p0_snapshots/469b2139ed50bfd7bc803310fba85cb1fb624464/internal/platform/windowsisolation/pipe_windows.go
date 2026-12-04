//go:build windows

package windowsisolation

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"golang.org/x/sys/windows"
)

const (
	tokenIsAppContainer           = 29 // TOKEN_INFORMATION_CLASS.TokenIsAppContainer
	tokenAppContainerSIDInfoClass = 31 // TOKEN_INFORMATION_CLASS.TokenAppContainerSid
	pipeBufferBytes               = 64 * 1024
	maxBrokerHTTPHeaderBytes      = 1 << 20
	maxTokenInfoBytes             = 64 * 1024
	pipeClientAccessMask          = 0x12019b // read/write, read security, and synchronize; excludes pipe-instance creation
	maxRejectedPipeClients        = 8
)

var (
	// ErrNotAppContainer reports that a process token does not match the expected AppContainer.
	ErrNotAppContainer = errors.New("process is not in the expected AppContainer")
	// ErrUnexpectedPipeClient reports that the pipe client is not the retained broker-launched process.
	ErrUnexpectedPipeClient = errors.New("named-pipe client is not the exact broker-launched process")
	// ErrBrokerProcessExited reports that the retained AppContainer process is no longer live.
	ErrBrokerProcessExited = errors.New("broker-launched AppContainer process has exited")
	// ErrPipeClosed reports that a package named-pipe endpoint is unavailable.
	ErrPipeClosed = errors.New("package named pipe is closed")
	// ErrPipeInUse reports that a pipe is in its connection-accept operation.
	ErrPipeInUse = errors.New("package named pipe is being accepted")
	// ErrPipeRejectedClientLimit reports that a pipe received too many clients
	// that did not match the broker-launched process.
	ErrPipeRejectedClientLimit = errors.New("package named pipe rejected too many unexpected clients")
	// ErrInvalidAppContainerSID reports an SID that is not in the AppContainer namespace.
	ErrInvalidAppContainerSID = errors.New("SID is not an AppContainer SID")
)

// AppContainerProcess retains an OS process handle for the exact process the
// broker launched. Callers must pass the handle returned by their launch
// operation, not reopen a process by PID. The retained handle prevents PID
// reuse from substituting another process while the binding is active.
type AppContainerProcess struct {
	mu         sync.RWMutex
	process    windows.Handle
	pid        uint32
	packageSID string
}

// BindAppContainerProcess duplicates and validates a broker-held process
// handle. packageSID must equal the process token's AppContainer SID.
func BindAppContainerProcess(process windows.Handle, packageSID string) (bound *AppContainerProcess, retErr error) {
	expectedSID, err := parseAppContainerSID(packageSID)
	if err != nil {
		return nil, err
	}
	if process == 0 || process == windows.InvalidHandle {
		return nil, errors.New("a live broker-held process handle is required")
	}

	var retained windows.Handle
	if err := windows.DuplicateHandle(windows.CurrentProcess(), process, windows.CurrentProcess(), &retained, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		return nil, fmt.Errorf("retain broker-launched process handle: %w", err)
	}
	closeOnError := true
	defer func() {
		if closeOnError {
			if err := windows.CloseHandle(retained); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf("close unbound process handle: %w", err))
			}
		}
	}()

	pid, err := windows.GetProcessId(retained)
	if err != nil || pid == 0 {
		if err == nil {
			err = errors.New("process handle returned an empty PID")
		}
		return nil, fmt.Errorf("identify broker-launched process: %w", err)
	}
	if err := requireLiveProcess(retained); err != nil {
		return nil, err
	}

	token, err := openProcessToken(retained)
	if err != nil {
		return nil, fmt.Errorf("open AppContainer process token: %w", err)
	}

	actualSID, err := tokenAppContainerSID(token)
	closeTokenErr := token.Close()
	if err != nil {
		if closeTokenErr != nil {
			err = errors.Join(err, fmt.Errorf("close AppContainer process token: %w", closeTokenErr))
		}
		return nil, err
	}
	if closeTokenErr != nil {
		return nil, fmt.Errorf("close AppContainer process token: %w", closeTokenErr)
	}
	if !strings.EqualFold(actualSID, expectedSID.String()) {
		return nil, fmt.Errorf("%w: process SID %s does not match configured SID %s", ErrNotAppContainer, actualSID, expectedSID.String())
	}

	closeOnError = false
	return &AppContainerProcess{process: retained, pid: pid, packageSID: expectedSID.String()}, nil
}

// PID returns the PID observed from the retained process handle.
func (p *AppContainerProcess) PID() uint32 {
	if p == nil {
		return 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.process == 0 || p.process == windows.InvalidHandle {
		return 0
	}
	return p.pid
}

// Close releases the retained process handle. A closed binding cannot verify
// a named-pipe client.
func (p *AppContainerProcess) Close() error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.process == 0 || p.process == windows.InvalidHandle {
		return nil
	}
	err := windows.CloseHandle(p.process)
	if err == nil {
		p.process = 0
	}
	return err
}

// Terminate stops the exact process retained by this broker binding. The
// caller still needs to wait for exit and close the binding separately.
func (p *AppContainerProcess) Terminate(exitCode uint32) error {
	if p == nil {
		return errors.New("AppContainer process binding is required")
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.process == 0 || p.process == windows.InvalidHandle {
		return errors.New("AppContainer process binding is closed")
	}
	state, err := windows.WaitForSingleObject(p.process, 0)
	if err != nil {
		return fmt.Errorf("check AppContainer process before termination: %w", err)
	}
	if state == windows.WAIT_OBJECT_0 {
		return nil
	}
	if state != uint32(windows.WAIT_TIMEOUT) {
		return fmt.Errorf("unexpected AppContainer process state %#x before termination", state)
	}
	if err := windows.TerminateProcess(p.process, exitCode); err != nil {
		state, waitErr := windows.WaitForSingleObject(p.process, 0)
		if waitErr != nil || state != windows.WAIT_OBJECT_0 {
			return errors.Join(fmt.Errorf("terminate exact AppContainer process %d: %w", p.pid, err), waitErr)
		}
	}
	return nil
}

// PackagePipe is a single-instance, byte-stream named-pipe server endpoint.
// Its DACL contains only the current logon SID and the selected AppContainer
// SID, with minimum client rights. The logon SID scopes the endpoint to this
// logon session; the package SID satisfies the AppContainer restricted-token
// access check. A same-session peer may open a connection, so callers must
// verify the client PID before reading data or dispatching any operation.
type PackagePipe struct {
	mu         sync.Mutex
	handle     windows.Handle
	name       string
	packageSID string
	state      packagePipeState
}

type packagePipeState uint8

const (
	packagePipeReady packagePipeState = iota
	packagePipeAccepting
	packagePipeAccepted
	packagePipeClosed
)

// NewPackagePipe creates a random per-launch endpoint. Pass only the returned
// name to the broker-launched client. The name is not treated as a secret or
// as proof of client identity.
func NewPackagePipe(packageSID string) (*PackagePipe, error) {
	sid, err := parseAppContainerSID(packageSID)
	if err != nil {
		return nil, err
	}

	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, fmt.Errorf("create one-time pipe name: %w", err)
	}
	// A temporary registered-AppContainer probe could not resolve a LOCAL\\
	// endpoint created by this unpackaged broker, but connected to this
	// unqualified endpoint. The DACL scopes it to the logon and exact package.
	name := `\\.\pipe\BHG-` + hex.EncodeToString(nonce[:])

	logonSID, err := currentTokenLogonSID()
	if err != nil {
		return nil, fmt.Errorf("resolve broker token logon SID for package pipe: %w", err)
	}
	// A package must be granted its exact package SID for its restricted-token
	// access check. The logon SID makes the normal-token access check explicit
	// while scoping the unqualified pipe to this Windows logon session. Other
	// same-session processes may still connect, so Accept must reject them by
	// OS-reported PID before exposing the handle or reading/writing app data.
	acl := "D:P(A;;" + fmt.Sprintf("0x%08x", pipeClientAccessMask) + ";;;" + logonSID + ")(A;;" + fmt.Sprintf("0x%08x", pipeClientAccessMask) + ";;;" + sid.String() + ")"
	descriptor, err := windows.SecurityDescriptorFromString(acl)
	if err != nil {
		return nil, fmt.Errorf("build logon- and package-scoped named-pipe DACL: %w", err)
	}
	attributes := windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: descriptor,
		InheritHandle:      0,
	}
	// HTTP consumes a byte stream. Use byte-type writes and byte-read mode so
	// each endpoint observes one continuous stream independent of WriteFile
	// call boundaries.
	mode := uint32(windows.PIPE_TYPE_BYTE | windows.PIPE_READMODE_BYTE | windows.PIPE_WAIT | windows.PIPE_REJECT_REMOTE_CLIENTS)
	openMode := uint32(windows.PIPE_ACCESS_DUPLEX | windows.FILE_FLAG_FIRST_PIPE_INSTANCE | windows.FILE_FLAG_OVERLAPPED)
	handle, err := windows.CreateNamedPipe(
		windows.StringToUTF16Ptr(name),
		openMode,
		mode,
		1,
		pipeBufferBytes,
		pipeBufferBytes,
		0,
		&attributes,
	)
	runtime.KeepAlive(descriptor)
	if err != nil {
		return nil, fmt.Errorf("create restricted local named pipe: %w", err)
	}
	if err := windows.SetHandleInformation(handle, windows.HANDLE_FLAG_INHERIT, 0); err != nil {
		closeErr := windows.CloseHandle(handle)
		if closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close pipe after clearing inheritance failed: %w", closeErr))
		}
		return nil, fmt.Errorf("clear named-pipe handle inheritance: %w", err)
	}
	return &PackagePipe{handle: handle, name: name, packageSID: sid.String(), state: packagePipeReady}, nil
}

func currentTokenLogonSID() (string, error) {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return "", fmt.Errorf("open broker process token: %w", err)
	}
	defer token.Close()
	groups, err := token.GetTokenGroups()
	if err != nil {
		return "", fmt.Errorf("read broker token groups: %w", err)
	}
	for _, group := range groups.AllGroups() {
		if group.Attributes&windows.SE_GROUP_LOGON_ID == windows.SE_GROUP_LOGON_ID && group.Sid != nil && group.Sid.IsValid() {
			return group.Sid.String(), nil
		}
	}
	return "", errors.New("broker token has no valid logon SID")
}

// Name returns the one-time local endpoint name for the authorized client.
func (p *PackagePipe) Name() string {
	if p == nil {
		return ""
	}
	return p.name
}

// Accept waits for the broker-launched client, with context cancellation, and
// returns a server handle only after Windows reports the exact live PID retained
// by the broker and the retained process token's AppContainer SID matches this
// pipe. Unexpected clients are disconnected before another accept is started;
// no client bytes are read before identity verification. The endpoint closes
// after other errors or too many unexpected clients.
func (p *PackagePipe) Accept(ctx context.Context, expected *AppContainerProcess) (*VerifiedPipe, error) {
	if p == nil || expected == nil || ctx == nil {
		return nil, ErrUnexpectedPipeClient
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	process, expectedPID, expectedSID, err := expected.duplicateForAccept()
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(p.packageSID, expectedSID) {
		if closeErr := windows.CloseHandle(process); closeErr != nil {
			err = errors.Join(ErrUnexpectedPipeClient, fmt.Errorf("close process handle after SID mismatch: %w", closeErr))
			return nil, err
		}
		return nil, fmt.Errorf("%w: pipe and retained process have different AppContainer SIDs", ErrUnexpectedPipeClient)
	}

	p.mu.Lock()
	if p.state != packagePipeReady || p.handle == 0 || p.handle == windows.InvalidHandle {
		p.mu.Unlock()
		if closeErr := windows.CloseHandle(process); closeErr != nil {
			return nil, errors.Join(ErrPipeClosed, fmt.Errorf("close process handle after unavailable pipe: %w", closeErr))
		}
		return nil, ErrPipeClosed
	}
	p.state = packagePipeAccepting
	handle := p.handle
	p.mu.Unlock()

	rejectedClients := 0
	for {
		err = connectNamedPipe(ctx, handle, process)
		if err == nil {
			err = ctx.Err()
			if err == nil {
				err = verifyConnectedClient(handle, p.packageSID, process, expectedPID, expectedSID)
			}
		}
		if !errors.Is(err, ErrUnexpectedPipeClient) {
			break
		}
		if disconnectErr := windows.DisconnectNamedPipe(handle); disconnectErr != nil {
			err = errors.Join(err, fmt.Errorf("disconnect rejected named-pipe client: %w", disconnectErr))
			break
		}
		rejectedClients++
		if rejectedClients >= maxRejectedPipeClients {
			err = fmt.Errorf("%w: %d connections", ErrPipeRejectedClientLimit, rejectedClients)
			break
		}
		err = nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		closeErr := windows.CloseHandle(handle)
		if closeErr == nil {
			p.handle = 0
		} else {
			err = errors.Join(err, fmt.Errorf("close rejected named-pipe endpoint: %w", closeErr))
		}
		processCloseErr := windows.CloseHandle(process)
		if processCloseErr != nil {
			err = errors.Join(err, fmt.Errorf("close process handle after rejected pipe client: %w", processCloseErr))
		}
		p.state = packagePipeClosed
		return nil, err
	}
	p.handle = 0
	p.state = packagePipeAccepted
	return &VerifiedPipe{
		handle:           handle,
		process:          process,
		clientPID:        expectedPID,
		clientPackageSID: expectedSID,
	}, nil
}

// Close releases the named-pipe server handle.
func (p *PackagePipe) Close() error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state == packagePipeAccepting {
		return ErrPipeInUse
	}
	if p.handle == 0 || p.handle == windows.InvalidHandle {
		return nil
	}
	err := windows.CloseHandle(p.handle)
	if err == nil {
		p.handle = 0
		p.state = packagePipeClosed
	}
	return err
}

// VerifiedPipe contains the server handle after the exact client PID check.
// Its caller must still validate and bound the IPC protocol before dispatch.
type VerifiedPipe struct {
	reconnectMu      sync.Mutex
	mu               sync.Mutex
	readMu           sync.Mutex
	writeMu          sync.Mutex
	deadlineMu       sync.RWMutex
	readDeadline     time.Time
	writeDeadline    time.Time
	lastReadTimedOut bool
	handle           windows.Handle
	process          windows.Handle
	clientPID        uint32
	clientPackageSID string
}

// PackageClient returns the identity verified before the pipe became
// available to HTTP handlers.
func (p *VerifiedPipe) PackageClient() verifiedtransport.PackagePipeClient {
	if p == nil {
		return verifiedtransport.PackagePipeClient{}
	}
	return verifiedtransport.PackagePipeClient{PID: p.clientPID, AppContainerSID: p.clientPackageSID}
}

// Handle returns the already-verified server handle. Callers must serialize
// reads, writes, and Close for this connection.
func (p *VerifiedPipe) Handle() windows.Handle {
	if p == nil {
		return windows.InvalidHandle
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.handle
}

// Close releases the accepted server-side pipe handle.
func (p *VerifiedPipe) Close() error {
	if p == nil {
		return nil
	}
	p.reconnectMu.Lock()
	defer p.reconnectMu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	var pipeErr error
	if p.handle != 0 && p.handle != windows.InvalidHandle {
		cancelErr := windows.CancelIoEx(p.handle, nil)
		if cancelErr == windows.ERROR_NOT_FOUND {
			cancelErr = nil
		}
		closeErr := windows.CloseHandle(p.handle)
		pipeErr = errors.Join(cancelErr, closeErr)
		if closeErr == nil {
			p.handle = 0
		}
	}
	if p.process != 0 && p.process != windows.InvalidHandle {
		processErr := windows.CloseHandle(p.process)
		if processErr == nil {
			p.process = 0
		} else {
			return errors.Join(pipeErr, processErr)
		}
	}
	return pipeErr
}

// Reconnect reuses the already-created pipe instance when its verified HTTP
// stream ends or idles out. It keeps the protected pipe name reserved, then
// checks the OS-reported client PID again before allowing another HTTP
// connection from the same retained process.
func (p *VerifiedPipe) Reconnect(ctx context.Context) error {
	if p == nil || ctx == nil {
		return errors.New("verified pipe and reconnect context are required")
	}
	p.reconnectMu.Lock()
	defer p.reconnectMu.Unlock()

	p.mu.Lock()
	handle, process := p.handle, p.process
	clientPID, packageSID := p.clientPID, p.clientPackageSID
	p.mu.Unlock()
	if handle == 0 || handle == windows.InvalidHandle || process == 0 || process == windows.InvalidHandle {
		return ErrPipeClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := requireLiveProcess(process); err != nil {
		return err
	}
	if err := windows.DisconnectNamedPipe(handle); err != nil && err != windows.ERROR_PIPE_NOT_CONNECTED {
		return fmt.Errorf("disconnect previous verified package-pipe client: %w", err)
	}

	p.deadlineMu.Lock()
	p.lastReadTimedOut = false
	p.deadlineMu.Unlock()

	for rejectedClients := 0; ; {
		if err := connectNamedPipe(ctx, handle, process); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			_ = windows.DisconnectNamedPipe(handle)
			return err
		}
		if err := verifyConnectedClient(handle, packageSID, process, clientPID, packageSID); err != nil {
			if !errors.Is(err, ErrUnexpectedPipeClient) {
				_ = windows.DisconnectNamedPipe(handle)
				return err
			}
			if disconnectErr := windows.DisconnectNamedPipe(handle); disconnectErr != nil {
				return errors.Join(err, fmt.Errorf("disconnect rejected reconnecting package-pipe client: %w", disconnectErr))
			}
			rejectedClients++
			if rejectedClients >= maxRejectedPipeClients {
				return fmt.Errorf("%w: %d reconnecting clients", ErrPipeRejectedClientLimit, rejectedClients)
			}
			continue
		}
		return nil
	}
}

func (p *VerifiedPipe) waitForClientClose(ctx context.Context) error {
	if p.lastReadWasTimedOut() {
		return nil
	}
	var pending [1]byte
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		read, err := p.Read(pending[:])
		if read != 0 {
			return errors.New("unexpected bytes arrived after the HTTP connection closed")
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			var timeout interface{ Timeout() bool }
			if errors.As(err, &timeout) && timeout.Timeout() {
				return nil
			}
			return err
		}
	}
}

func (p *VerifiedPipe) lastReadWasTimedOut() bool {
	p.deadlineMu.RLock()
	defer p.deadlineMu.RUnlock()
	return p.lastReadTimedOut
}

// ServeHTTP accepts the broker-launched AppContainer process, verifies its
// operating-system-reported PID before reading any client bytes, and serves
// sequential HTTP connections from the same retained process. It revalidates
// the process PID on each pipe reconnect. The server should be dedicated to
// this packaged client session. This transport does not qualify package
// signing, protected storage, owner verification, or application
// authorization policy.
func (p *PackagePipe) ServeHTTP(ctx context.Context, expected *AppContainerProcess, server *http.Server) error {
	return p.serveHTTP(ctx, expected, server, nil)
}

func (p *PackagePipe) serveHTTP(ctx context.Context, expected *AppContainerProcess, server *http.Server, observeRead func([]byte)) error {
	if ctx == nil || expected == nil || server == nil {
		return errors.New("context, expected AppContainer process, and HTTP server are required")
	}
	if server.Handler == nil || server.ReadHeaderTimeout <= 0 || server.ReadTimeout <= 0 || server.WriteTimeout <= 0 || server.IdleTimeout <= 0 || server.MaxHeaderBytes <= 0 || server.MaxHeaderBytes > maxBrokerHTTPHeaderBytes {
		return errors.New("dedicated HTTP server must set a handler, positive request/connection timeouts, and a header limit no greater than 1 MiB")
	}
	verified, err := p.Accept(ctx, expected)
	if err != nil {
		return err
	}
	listener := newReconnectablePipeListener(ctx, verified, observeRead)
	sessionServer := packagePipeHTTPServer(
		server,
		verifiedtransport.WithVerifiedPackagePipeClient(server.Handler, verified.PackageClient()),
	)
	stopWatcher := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		select {
		case <-ctx.Done():
			_ = listener.Close()
		case <-stopWatcher:
		}
	}()
	err = sessionServer.Serve(listener)
	close(stopWatcher)
	<-watcherDone
	_ = listener.Close()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, net.ErrClosed) || errors.Is(err, http.ErrServerClosed) || errors.Is(err, ErrBrokerProcessExited) {
		return nil
	}
	return err
}

func packagePipeHTTPServer(source *http.Server, handler http.Handler) *http.Server {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	return &http.Server{
		Addr:                         source.Addr,
		Handler:                      handler,
		DisableGeneralOptionsHandler: source.DisableGeneralOptionsHandler,
		ReadTimeout:                  source.ReadTimeout,
		ReadHeaderTimeout:            source.ReadHeaderTimeout,
		WriteTimeout:                 source.WriteTimeout,
		IdleTimeout:                  source.IdleTimeout,
		MaxHeaderBytes:               source.MaxHeaderBytes,
		ConnState:                    source.ConnState,
		ErrorLog:                     source.ErrorLog,
		BaseContext:                  source.BaseContext,
		ConnContext:                  source.ConnContext,
		Protocols:                    protocols,
	}
}

type reconnectablePipeListener struct {
	mu          sync.Mutex
	ctx         context.Context
	pipe        *VerifiedPipe
	observeRead func([]byte)
	done        chan struct{}
	connClosed  chan struct{}
	closeOnce   sync.Once
	initial     bool
	closed      bool
}

func newReconnectablePipeListener(ctx context.Context, pipe *VerifiedPipe, observeRead func([]byte)) *reconnectablePipeListener {
	return &reconnectablePipeListener{ctx: ctx, pipe: pipe, observeRead: observeRead, done: make(chan struct{}), initial: true}
}

func (l *reconnectablePipeListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil, net.ErrClosed
	}
	initial := l.initial
	if initial {
		l.initial = false
	} else {
		connClosed := l.connClosed
		l.mu.Unlock()
		select {
		case <-l.ctx.Done():
			return nil, l.ctx.Err()
		case <-l.done:
			return nil, net.ErrClosed
		case <-connClosed:
		}
		if err := l.pipe.waitForClientClose(l.ctx); err != nil {
			return nil, err
		}
		if err := l.pipe.Reconnect(l.ctx); err != nil {
			return nil, err
		}
		l.mu.Lock()
		if l.closed {
			l.mu.Unlock()
			return nil, net.ErrClosed
		}
	}
	closed := make(chan struct{})
	l.connClosed = closed
	l.mu.Unlock()
	return &listenerPipeConn{Conn: l.pipe, connClosed: closed, observeRead: l.observeRead}, nil
}

func (l *reconnectablePipeListener) Close() error {
	l.mu.Lock()
	l.closed = true
	l.mu.Unlock()
	l.closeOnce.Do(func() { close(l.done) })
	return l.pipe.Close()
}

func (l *reconnectablePipeListener) Addr() net.Addr { return packagePipeAddr{} }

type listenerPipeConn struct {
	net.Conn
	connClosed  chan struct{}
	observeRead func([]byte)
	closeOnce   sync.Once
}

func (c *listenerPipeConn) Read(buffer []byte) (int, error) {
	read, err := c.Conn.Read(buffer)
	if read > 0 && c.observeRead != nil {
		c.observeRead(buffer[:read])
	}
	return read, err
}

func (c *listenerPipeConn) Close() error {
	c.closeOnce.Do(func() { close(c.connClosed) })
	return nil
}

type packagePipeAddr struct{}

func (packagePipeAddr) Network() string { return "windows-named-pipe" }
func (packagePipeAddr) String() string  { return "BHG verified AppContainer pipe" }

func (p *VerifiedPipe) Read(buffer []byte) (int, error) {
	if len(buffer) == 0 {
		return 0, nil
	}
	p.readMu.Lock()
	defer p.readMu.Unlock()
	handle, err := p.currentHandle()
	if err != nil {
		return 0, err
	}
	read, err := p.io(buffer, false, handle)
	p.deadlineMu.Lock()
	p.lastReadTimedOut = false
	if err != nil {
		var timeout interface{ Timeout() bool }
		p.lastReadTimedOut = errors.As(err, &timeout) && timeout.Timeout()
	}
	p.deadlineMu.Unlock()
	return read, err
}

func (p *VerifiedPipe) Write(buffer []byte) (int, error) {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	handle, err := p.currentHandle()
	if err != nil {
		return 0, err
	}
	total := 0
	for len(buffer) > 0 {
		chunk := buffer
		if len(chunk) > pipeBufferBytes {
			chunk = chunk[:pipeBufferBytes]
		}
		written, err := p.io(chunk, true, handle)
		total += written
		buffer = buffer[written:]
		if err != nil {
			return total, err
		}
		if written == 0 {
			return total, io.ErrNoProgress
		}
	}
	return total, nil
}

func (p *VerifiedPipe) LocalAddr() net.Addr  { return packagePipeAddr{} }
func (p *VerifiedPipe) RemoteAddr() net.Addr { return packagePipeAddr{} }

func (p *VerifiedPipe) SetDeadline(deadline time.Time) error {
	p.deadlineMu.Lock()
	p.readDeadline, p.writeDeadline = deadline, deadline
	p.deadlineMu.Unlock()
	return nil
}

func (p *VerifiedPipe) SetReadDeadline(deadline time.Time) error {
	p.deadlineMu.Lock()
	p.readDeadline = deadline
	p.deadlineMu.Unlock()
	return nil
}

func (p *VerifiedPipe) SetWriteDeadline(deadline time.Time) error {
	p.deadlineMu.Lock()
	p.writeDeadline = deadline
	p.deadlineMu.Unlock()
	return nil
}

func (p *VerifiedPipe) currentHandle() (windows.Handle, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.handle == 0 || p.handle == windows.InvalidHandle {
		return 0, net.ErrClosed
	}
	return p.handle, nil
}

func (p *VerifiedPipe) io(buffer []byte, write bool, handle windows.Handle) (int, error) {
	deadline := p.currentDeadline(write)
	if !deadline.IsZero() && !time.Now().Before(deadline) {
		return 0, osPipeTimeout{}
	}
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, fmt.Errorf("create package pipe I/O event: %w", err)
	}
	defer windows.CloseHandle(event)
	overlapped := windows.Overlapped{HEvent: event}
	var transferred uint32
	// x/sys/windows' race-enabled ReadFile and WriteFile wrappers inspect the
	// byte-count pointer even for overlapped I/O, so keep it non-nil here.
	if write {
		err = windows.WriteFile(handle, buffer, &transferred, &overlapped)
	} else {
		err = windows.ReadFile(handle, buffer, &transferred, &overlapped)
	}
	if err == nil {
		if err := windows.GetOverlappedResult(handle, &overlapped, &transferred, false); err != nil {
			if !write && (err == windows.ERROR_BROKEN_PIPE || err == windows.ERROR_PIPE_NOT_CONNECTED) {
				return 0, io.EOF
			}
			return int(transferred), fmt.Errorf("get completed package pipe I/O byte count: %w", err)
		}
		return int(transferred), nil
	}
	if err == windows.ERROR_MORE_DATA && !write {
		resultErr := windows.GetOverlappedResult(handle, &overlapped, &transferred, false)
		if resultErr != nil && resultErr != windows.ERROR_MORE_DATA {
			return int(transferred), fmt.Errorf("get partial package pipe read byte count: %w", resultErr)
		}
		return int(transferred), nil
	}
	if err != windows.ERROR_IO_PENDING {
		if !write && (err == windows.ERROR_BROKEN_PIPE || err == windows.ERROR_PIPE_NOT_CONNECTED) {
			return 0, io.EOF
		}
		return int(transferred), err
	}
	for {
		deadline = p.currentDeadline(write)
		waitMS := uint32(100)
		if !deadline.IsZero() {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				if cancelErr := cancelNamedPipeAccept(handle, event, &overlapped); cancelErr != nil {
					return 0, errors.Join(osPipeTimeout{}, cancelErr)
				}
				return 0, osPipeTimeout{}
			}
			if remaining < 100*time.Millisecond {
				waitMS = uint32(max(1, remaining.Milliseconds()))
			}
		}
		state, waitErr := windows.WaitForSingleObject(event, waitMS)
		if waitErr != nil {
			if cancelErr := cancelNamedPipeAccept(handle, event, &overlapped); cancelErr != nil {
				waitErr = errors.Join(waitErr, cancelErr)
			}
			return 0, fmt.Errorf("wait for package pipe I/O: %w", waitErr)
		}
		if state == uint32(windows.WAIT_TIMEOUT) {
			continue
		}
		if state != windows.WAIT_OBJECT_0 {
			waitErr = fmt.Errorf("unexpected package pipe I/O wait result %#x", state)
			if cancelErr := cancelNamedPipeAccept(handle, event, &overlapped); cancelErr != nil {
				waitErr = errors.Join(waitErr, cancelErr)
			}
			return 0, waitErr
		}
		if err := windows.GetOverlappedResult(handle, &overlapped, &transferred, false); err != nil {
			if err == windows.ERROR_MORE_DATA && !write {
				return int(transferred), nil
			}
			if !write && (err == windows.ERROR_BROKEN_PIPE || err == windows.ERROR_PIPE_NOT_CONNECTED) {
				return 0, io.EOF
			}
			return int(transferred), err
		}
		return int(transferred), nil
	}
}

func (p *VerifiedPipe) currentDeadline(write bool) time.Time {
	p.deadlineMu.RLock()
	defer p.deadlineMu.RUnlock()
	if write {
		return p.writeDeadline
	}
	return p.readDeadline
}

type osPipeTimeout struct{}

func (osPipeTimeout) Error() string   { return "Windows named pipe I/O timed out" }
func (osPipeTimeout) Timeout() bool   { return true }
func (osPipeTimeout) Temporary() bool { return true }

func (p *AppContainerProcess) duplicateForAccept() (windows.Handle, uint32, string, error) {
	if p == nil {
		return 0, 0, "", ErrUnexpectedPipeClient
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.process == 0 || p.process == windows.InvalidHandle || p.pid == 0 {
		return 0, 0, "", ErrBrokerProcessExited
	}
	var retained windows.Handle
	if err := windows.DuplicateHandle(windows.CurrentProcess(), p.process, windows.CurrentProcess(), &retained, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		return 0, 0, "", fmt.Errorf("retain process during pipe accept: %w", err)
	}
	actualPID, err := windows.GetProcessId(retained)
	if err != nil || actualPID != p.pid {
		if closeErr := windows.CloseHandle(retained); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close mismatched process handle: %w", closeErr))
		}
		if err == nil {
			err = errors.New("retained process handle no longer identifies the expected PID")
		}
		return 0, 0, "", fmt.Errorf("%w: %w", ErrBrokerProcessExited, err)
	}
	if err := requireLiveProcess(retained); err != nil {
		closeErr := windows.CloseHandle(retained)
		if closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close exited process handle: %w", closeErr))
		}
		return 0, 0, "", err
	}
	return retained, p.pid, p.packageSID, nil
}

func connectNamedPipe(ctx context.Context, pipe, process windows.Handle) (retErr error) {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return fmt.Errorf("create named-pipe accept event: %w", err)
	}
	defer func() {
		if err := windows.CloseHandle(event); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close named-pipe accept event: %w", err))
		}
	}()
	overlapped := windows.Overlapped{HEvent: event}
	err = windows.ConnectNamedPipe(pipe, &overlapped)
	switch {
	case err == nil, err == windows.ERROR_PIPE_CONNECTED:
		return nil
	case err != windows.ERROR_IO_PENDING:
		return fmt.Errorf("begin named-pipe accept: %w", err)
	}

	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			if cancelErr := cancelNamedPipeAccept(pipe, event, &overlapped); cancelErr != nil {
				return errors.Join(ctxErr, fmt.Errorf("cancel named-pipe accept: %w", cancelErr))
			}
			return ctxErr
		}
		if processErr := requireLiveProcess(process); processErr != nil {
			if cancelErr := cancelNamedPipeAccept(pipe, event, &overlapped); cancelErr != nil {
				return errors.Join(processErr, fmt.Errorf("cancel named-pipe accept: %w", cancelErr))
			}
			return processErr
		}
		state, err := windows.WaitForSingleObject(event, 100)
		if err != nil {
			waitErr := fmt.Errorf("wait for named-pipe client: %w", err)
			if cancelErr := cancelNamedPipeAccept(pipe, event, &overlapped); cancelErr != nil {
				return errors.Join(waitErr, fmt.Errorf("cancel named-pipe accept: %w", cancelErr))
			}
			return waitErr
		}
		if state == uint32(windows.WAIT_TIMEOUT) {
			continue
		}
		if state != windows.WAIT_OBJECT_0 {
			waitErr := fmt.Errorf("unexpected named-pipe accept wait result %#x", state)
			if cancelErr := cancelNamedPipeAccept(pipe, event, &overlapped); cancelErr != nil {
				return errors.Join(waitErr, fmt.Errorf("cancel named-pipe accept: %w", cancelErr))
			}
			return waitErr
		}
		var transferred uint32
		if err := windows.GetOverlappedResult(pipe, &overlapped, &transferred, false); err != nil {
			return fmt.Errorf("complete named-pipe accept: %w", err)
		}
		return nil
	}
}

func cancelNamedPipeAccept(pipe, event windows.Handle, overlapped *windows.Overlapped) error {
	cancelErr := windows.CancelIoEx(pipe, overlapped)
	if cancelErr == windows.ERROR_NOT_FOUND {
		cancelErr = nil
	} else if cancelErr != nil {
		cancelErr = fmt.Errorf("cancel pending named-pipe operation: %w", cancelErr)
	}
	state, err := windows.WaitForSingleObject(event, windows.INFINITE)
	if err != nil {
		return errors.Join(cancelErr, fmt.Errorf("wait for canceled pipe operation: %w", err))
	}
	if state != windows.WAIT_OBJECT_0 {
		return errors.Join(cancelErr, fmt.Errorf("unexpected cancellation wait result %#x", state))
	}
	var transferred uint32
	if err := windows.GetOverlappedResult(pipe, overlapped, &transferred, false); err != nil && err != windows.ERROR_OPERATION_ABORTED {
		return errors.Join(cancelErr, fmt.Errorf("collect canceled pipe operation: %w", err))
	}
	return cancelErr
}

func verifyConnectedClient(pipe windows.Handle, packageSID string, process windows.Handle, expectedPID uint32, expectedSID string) error {
	if !strings.EqualFold(packageSID, expectedSID) {
		return fmt.Errorf("%w: pipe and retained process have different AppContainer SIDs", ErrUnexpectedPipeClient)
	}
	if err := requireLiveProcess(process); err != nil {
		return err
	}
	var clientPID uint32
	if err := windows.GetNamedPipeClientProcessId(pipe, &clientPID); err != nil {
		return fmt.Errorf("read OS named-pipe client PID: %w", err)
	}
	if clientPID != expectedPID {
		return fmt.Errorf("%w: got PID %d, expected %d", ErrUnexpectedPipeClient, clientPID, expectedPID)
	}
	actualPID, err := windows.GetProcessId(process)
	if err != nil || actualPID != expectedPID {
		if err == nil {
			err = errors.New("retained process handle no longer identifies the expected PID")
		}
		return fmt.Errorf("%w: %w", ErrBrokerProcessExited, err)
	}
	return nil
}

func parseAppContainerSID(value string) (*windows.SID, error) {
	sid, err := windows.StringToSid(value)
	if err != nil || !sid.IsValid() {
		if err == nil {
			err = errors.New("invalid SID")
		}
		return nil, fmt.Errorf("parse AppContainer SID: %w", err)
	}
	if !strings.HasPrefix(strings.ToUpper(sid.String()), "S-1-15-2-") {
		return nil, fmt.Errorf("%w: %s", ErrInvalidAppContainerSID, sid.String())
	}
	return sid, nil
}

func requireLiveProcess(process windows.Handle) error {
	state, err := windows.WaitForSingleObject(process, 0)
	if err != nil {
		return fmt.Errorf("check retained process handle: %w", err)
	}
	if state != uint32(windows.WAIT_TIMEOUT) {
		return ErrBrokerProcessExited
	}
	return nil
}

func openProcessToken(process windows.Handle) (windows.Token, error) {
	var token windows.Token
	if err := windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token); err != nil {
		return 0, err
	}
	return token, nil
}

func tokenAppContainerSID(token windows.Token) (string, error) {
	isContainer, err := tokenInformation(token, tokenIsAppContainer)
	if err != nil {
		return "", fmt.Errorf("query AppContainer token flag: %w", err)
	}
	if len(isContainer) < 4 || binary.LittleEndian.Uint32(isContainer[:4]) != 1 {
		return "", ErrNotAppContainer
	}

	data, err := tokenInformation(token, tokenAppContainerSIDInfoClass)
	if err != nil {
		return "", fmt.Errorf("query AppContainer token SID: %w", err)
	}
	if len(data) < int(unsafe.Sizeof(tokenAppContainerInformation{})) {
		return "", errors.New("AppContainer SID token result is truncated")
	}
	info := (*tokenAppContainerInformation)(unsafe.Pointer(&data[0]))
	if info.SID == nil {
		return "", ErrNotAppContainer
	}
	bufferStart := uintptr(unsafe.Pointer(&data[0]))
	bufferEnd := bufferStart + uintptr(len(data))
	sidStart := uintptr(unsafe.Pointer(info.SID))
	if sidStart < bufferStart+unsafe.Sizeof(tokenAppContainerInformation{}) || sidStart > bufferEnd || bufferEnd-sidStart < 8 {
		return "", errors.New("AppContainer SID pointer is outside the token result")
	}
	sidLength := uintptr(windows.GetLengthSid(info.SID))
	if sidLength < 8 || sidLength > bufferEnd-sidStart || !info.SID.IsValid() {
		return "", errors.New("AppContainer SID data is invalid or truncated")
	}
	sid, err := info.SID.Copy()
	runtime.KeepAlive(data)
	if err != nil {
		return "", fmt.Errorf("copy AppContainer token SID: %w", err)
	}
	return sid.String(), nil
}

type tokenAppContainerInformation struct {
	SID *windows.SID
}

func tokenInformation(token windows.Token, informationClass uint32) ([]byte, error) {
	var required uint32
	err := windows.GetTokenInformation(token, informationClass, nil, 0, &required)
	if err != windows.ERROR_INSUFFICIENT_BUFFER {
		if err == nil {
			return nil, errors.New("token information query returned no buffer length")
		}
		return nil, err
	}
	if required == 0 || required > maxTokenInfoBytes {
		return nil, fmt.Errorf("unexpected token information size %d", required)
	}
	data := make([]byte, required)
	var returned uint32
	if err := windows.GetTokenInformation(token, informationClass, &data[0], uint32(len(data)), &returned); err != nil {
		return nil, err
	}
	if returned == 0 || returned > uint32(len(data)) {
		return nil, fmt.Errorf("invalid token information length %d", returned)
	}
	return data[:returned], nil
}
