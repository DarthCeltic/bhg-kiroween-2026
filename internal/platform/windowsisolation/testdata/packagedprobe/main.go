//go:build windows

// packagedprobe is a synthetic MSIX AppContainer client used only by the
// Windows isolation integration harness.
package main

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

const message = "BHG-PACKAGED-IPC-PROBE"
const acknowledgement = "BHG-PACKAGED-IPC-ACK"
const pipeClientAccess = 0x12019b // read/write, read security, and synchronize; excludes pipe-instance creation

func main() {
	if len(os.Args) != 4 {
		os.Exit(2)
	}
	pipeName, resultPath, mode := os.Args[1], os.Args[2], os.Args[3]
	if !strings.HasPrefix(pipeName, `\\.\pipe\BHG-`) || !filepath.IsAbs(resultPath) {
		os.Exit(2)
	}
	writeResult := func(result string) {
		if err := os.WriteFile(resultPath, []byte(result), 0o600); err != nil {
			os.Exit(5)
		}
	}
	if mode == "profile-state-probe" {
		localAppData := os.Getenv("LOCALAPPDATA")
		if !filepath.IsAbs(localAppData) {
			writeResult("missing-local-app-data")
			os.Exit(8)
		}
		profilePath := filepath.Join(localAppData, "bhg-appcontainer-profile-probe.txt")
		const marker = "BHG-SYNTHETIC-APPCONTAINER-PROFILE-STATE"
		if err := os.WriteFile(profilePath, []byte(marker), 0o600); err != nil {
			writeResult(fmt.Sprintf("profile-state-write-failed: %v", err))
			os.Exit(9)
		}
		writeResult("profile-state-ready")
		releasePath := resultPath + ".release"
		deadline := time.Now().Add(30 * time.Second)
		for {
			if _, err := os.Stat(releasePath); err == nil {
				break
			}
			if time.Now().After(deadline) {
				writeResult("profile-state-probe timed out")
				_ = os.Remove(profilePath)
				os.Exit(10)
			}
			time.Sleep(25 * time.Millisecond)
		}
		data, err := os.ReadFile(profilePath)
		if err != nil || string(data) != marker {
			writeResult("profile-state-changed-or-unreadable")
			_ = os.Remove(profilePath)
			os.Exit(11)
		}
		if err := os.Remove(profilePath); err != nil {
			writeResult(fmt.Sprintf("profile-state-cleanup-failed: %v", err))
			os.Exit(12)
		}
		writeResult("profile-state-cleaned")
		return
	}
	if mode == "http" {
		if err := runHTTPProbe(pipeName); err != nil {
			writeResult("http-failed: " + err.Error())
			os.Exit(13)
		}
		writeResult("http-ok")
		return
	}
	if mode == "product-api-wait" {
		writeResult("waiting")
		releasePath := resultPath + ".release"
		deadline := time.Now().Add(30 * time.Second)
		for {
			if _, err := os.Stat(releasePath); err == nil {
				break
			}
			if time.Now().After(deadline) {
				writeResult("product-api wait timed out")
				os.Exit(14)
			}
			time.Sleep(25 * time.Millisecond)
		}
		mode = "product-api"
	}
	if mode == "product-api" {
		if err := runProductAPIProbe(pipeName); err != nil {
			writeResult("product-api-failed: " + err.Error())
			os.Exit(15)
		}
		writeResult("product-api-ok")
		return
	}
	awaitNoResponse := mode == "connect-wait-no-response"
	awaitAcknowledgement := mode == "connect-wait-ack"
	if mode == "wait" || mode == "connect-wait" || awaitNoResponse || awaitAcknowledgement {
		writeResult("waiting")
		releasePath := resultPath + ".release"
		deadline := time.Now().Add(30 * time.Second)
		for {
			if _, err := os.Stat(releasePath); err == nil {
				break
			}
			if time.Now().After(deadline) {
				writeResult("wait timed out")
				os.Exit(6)
			}
			time.Sleep(25 * time.Millisecond)
		}
		if mode == "wait" {
			writeResult("waited")
			return
		}
		mode = "connect"
	}
	if mode != "connect" {
		os.Exit(2)
	}
	client, err := windows.CreateFile(windows.StringToUTF16Ptr(pipeName), pipeClientAccess, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		writeResult(fmt.Sprintf("open failed: %v", err))
		os.Exit(3)
	}
	defer windows.CloseHandle(client)
	var written uint32
	if err := windows.WriteFile(client, []byte(message), &written, nil); err != nil {
		writeResult(fmt.Sprintf("write failed: %v", err))
		os.Exit(4)
	}
	if written != uint32(len(message)) {
		writeResult(fmt.Sprintf("short write: %d", written))
		os.Exit(4)
	}
	if awaitNoResponse {
		var response [32]byte
		var read uint32
		if err := windows.ReadFile(client, response[:], &read, nil); read != 0 {
			writeResult(fmt.Sprintf("unexpected response bytes: %d (%v)", read, err))
			os.Exit(7)
		}
		writeResult("connected-no-response")
		return
	}
	if awaitAcknowledgement {
		var response [32]byte
		var read uint32
		if err := windows.ReadFile(client, response[:], &read, nil); err != nil {
			writeResult(fmt.Sprintf("acknowledgement read failed: %v", err))
			os.Exit(7)
		}
		if got := string(response[:read]); got != acknowledgement {
			writeResult(fmt.Sprintf("unexpected acknowledgement: %q", got))
			os.Exit(7)
		}
	}
	writeResult("connected")
}

func runHTTPProbe(pipeName string) error {
	client, err := windows.CreateFile(windows.StringToUTF16Ptr(pipeName), pipeClientAccess, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return fmt.Errorf("open broker pipe: %w", err)
	}
	defer windows.CloseHandle(client)
	readMode := uint32(windows.PIPE_READMODE_BYTE)
	if err := windows.SetNamedPipeHandleState(client, &readMode, nil, nil); err != nil {
		return fmt.Errorf("set pipe byte read mode: %w", err)
	}
	body := strings.Repeat("x", 70*1024)
	header := []byte(fmt.Sprintf("POST /api/probe HTTP/1.1\r\nHost: bhg.local\r\nContent-Length: %d\r\nConnection: close\r\n\r\n", len(body)))
	for _, chunk := range [][]byte{header, []byte(body[:32*1024]), []byte(body[32*1024:])} {
		var written uint32
		if err := windows.WriteFile(client, chunk, &written, nil); err != nil {
			return fmt.Errorf("write HTTP probe chunk (%d/%d bytes): %w", written, len(chunk), err)
		}
		if written != uint32(len(chunk)) {
			return fmt.Errorf("write HTTP probe chunk short (%d/%d bytes)", written, len(chunk))
		}
	}

	var response strings.Builder
	buffer := make([]byte, 4096)
	for response.Len() < 8192 {
		var read uint32
		readErr := windows.ReadFile(client, buffer, &read, nil)
		if read > 0 {
			response.Write(buffer[:read])
			responseText := response.String()
			if strings.Contains(responseText, "200 OK") && strings.Contains(responseText, "verified") {
				return nil
			}
		}
		if readErr != nil {
			return fmt.Errorf("read HTTP probe response %q: %w", response.String(), readErr)
		}
	}
	return fmt.Errorf("HTTP probe response exceeded 8192 bytes: %q", response.String())
}

func runProductAPIProbe(pipeName string) error {
	client, err := windows.CreateFile(windows.StringToUTF16Ptr(pipeName), pipeClientAccess, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return fmt.Errorf("open broker pipe: %w", err)
	}
	defer windows.CloseHandle(client)
	readMode := uint32(windows.PIPE_READMODE_BYTE)
	if err := windows.SetNamedPipeHandleState(client, &readMode, nil, nil); err != nil {
		return fmt.Errorf("set pipe byte read mode: %w", err)
	}

	request := []byte("GET /api/v1/security-boundary HTTP/1.1\r\nHost: 127.0.0.1:8787\r\nOrigin: http://localhost:8787\r\nConnection: close\r\n\r\n")
	var written uint32
	if err := windows.WriteFile(client, request, &written, nil); err != nil {
		return fmt.Errorf("write product API request (%d/%d bytes): %w", written, len(request), err)
	}
	if written != uint32(len(request)) {
		return fmt.Errorf("short product API request (%d/%d bytes)", written, len(request))
	}

	response, err := http.ReadResponse(bufio.NewReader(packagedPipeReader{handle: client}), &http.Request{Method: http.MethodGet})
	if err != nil {
		return fmt.Errorf("read product API response headers: %w", err)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return fmt.Errorf("read product API response body: %w", err)
	}
	bodyText := string(body)
	if response.StatusCode != http.StatusOK ||
		!strings.Contains(bodyText, "\"runtime_mode\":\"unpackaged-development\"") ||
		!strings.Contains(bodyText, "\"same_user_process_isolation\":\"not_qualified\"") {
		return fmt.Errorf("product API response did not preserve the locked development security state: status=%d body=%q", response.StatusCode, bodyText)
	}
	return nil
}

type packagedPipeReader struct {
	handle windows.Handle
}

func (reader packagedPipeReader) Read(buffer []byte) (int, error) {
	var read uint32
	err := windows.ReadFile(reader.handle, buffer, &read, nil)
	if err == windows.ERROR_BROKEN_PIPE || err == windows.ERROR_PIPE_NOT_CONNECTED {
		return int(read), io.EOF
	}
	return int(read), err
}
