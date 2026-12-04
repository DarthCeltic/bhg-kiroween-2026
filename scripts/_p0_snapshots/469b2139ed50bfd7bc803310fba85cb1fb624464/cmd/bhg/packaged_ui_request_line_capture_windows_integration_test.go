//go:build windows && windowsisolationintegration

package main

import (
	"strings"
	"sync"
	"testing"
)

type packagedUIRequestLineCapture struct {
	mu           sync.Mutex
	method       []byte
	path         []byte
	state        uint8
	queryStarted bool
	cookieMethod string
	cookiePath   string
	bundleMethod string
	bundlePath   string
}

func (capture *packagedUIRequestLineCapture) Observe(read []byte) {
	capture.mu.Lock()
	defer capture.mu.Unlock()

	for _, value := range read {
		switch capture.state {
		case 0:
			if value == ' ' {
				capture.state = 1
			} else if value >= 0x21 && value <= 0x7e && len(capture.method) < 16 {
				capture.method = append(capture.method, value)
			} else {
				capture.reset()
			}
		case 1:
			if value == ' ' {
				capture.state = 2
			} else if value == '?' {
				capture.queryStarted = true
			} else if !capture.queryStarted && value >= 0x21 && value <= 0x7e && len(capture.path) < 2048 {
				capture.path = append(capture.path, value)
			} else if value < 0x21 || value > 0x7e {
				capture.reset()
			}
		case 2:
			if value == '\n' {
				capture.recordCompletedLine()
				capture.reset()
			}
		}
	}
}

func (capture *packagedUIRequestLineCapture) Snapshot() (string, string, string, string) {
	capture.mu.Lock()
	defer capture.mu.Unlock()
	return capture.cookieMethod, capture.cookiePath, capture.bundleMethod, capture.bundlePath
}

func (capture *packagedUIRequestLineCapture) recordCompletedLine() {
	method := string(capture.method)
	path := string(capture.path)
	if path == "/api/v1/_acceptance/cookie-bridge" {
		capture.cookieMethod, capture.cookiePath = method, path
		return
	}
	if strings.HasPrefix(path, "/commitments/assets/index-") && strings.HasSuffix(path, ".js") {
		capture.bundleMethod, capture.bundlePath = method, path
	}
}

func (capture *packagedUIRequestLineCapture) reset() {
	capture.method = capture.method[:0]
	capture.path = capture.path[:0]
	capture.state = 0
	capture.queryStarted = false
}

func TestPackagedUIRequestLineCaptureOmitsQueryAndHandlesSplitReads(t *testing.T) {
	capture := &packagedUIRequestLineCapture{}
	for _, read := range [][]byte{
		[]byte("GE"),
		[]byte("T /api/v1/_acceptance/cookie-bridge?name=synthetic-secret&phase=first HTTP/1.1\r\nCookie: session=synthetic-secret\r\n"),
		[]byte("GET /commitments/assets/index-test.js?v=synthetic-secret HTTP/1.1\r\n"),
	} {
		capture.Observe(read)
	}

	cookieMethod, cookiePath, bundleMethod, bundlePath := capture.Snapshot()
	if cookieMethod != "GET" || cookiePath != "/api/v1/_acceptance/cookie-bridge" {
		t.Errorf("packagedUIRequestLineCapture cookie probe = %q %q, want GET /api/v1/_acceptance/cookie-bridge", cookieMethod, cookiePath)
	}
	if bundleMethod != "GET" || bundlePath != "/commitments/assets/index-test.js" {
		t.Errorf("packagedUIRequestLineCapture Workbench bundle = %q %q, want GET /commitments/assets/index-test.js", bundleMethod, bundlePath)
	}

	truncated := &packagedUIRequestLineCapture{}
	truncated.Observe([]byte("ET /api/v1/_acceptance/cookie-bridge?phase=first HTTP/1.1\r\n"))
	truncatedMethod, truncatedPath, _, _ := truncated.Snapshot()
	if truncatedMethod != "ET" || truncatedPath != "/api/v1/_acceptance/cookie-bridge" {
		t.Errorf("packagedUIRequestLineCapture failing signature = %q %q, want ET /api/v1/_acceptance/cookie-bridge", truncatedMethod, truncatedPath)
	}
}
