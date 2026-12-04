//go:build windows

package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
	"golang.org/x/sys/windows"
)

const (
	ownerWebAuthnStartPath  = "/api/v1/_broker/owner-webauthn/start"
	ownerWebAuthnResultPath = "/api/v1/_broker/owner-webauthn/result/"
	ownerWebAuthnPagePath   = "/.well-known/bhg-owner-webauthn/"
	ownerWebAuthnLifetime   = 5 * time.Minute
	ownerWebAuthnMaxOptions = 32 << 10
	ownerWebAuthnMaxReply   = 256 << 10
)

type ownerWebAuthnOperation string

const (
	ownerWebAuthnCreate ownerWebAuthnOperation = "create"
	ownerWebAuthnGet    ownerWebAuthnOperation = "get"
)

type ownerWebAuthnRequest struct {
	Operation ownerWebAuthnOperation `json:"operation"`
	Options   json.RawMessage        `json:"options"`
}

type ownerWebAuthnResult struct {
	Status     string          `json:"status"`
	Credential json.RawMessage `json:"credential,omitempty"`
	ErrorName  string          `json:"error_name,omitempty"`
	Error      string          `json:"error,omitempty"`
}

type packagedOwnerWebAuthnFlow struct {
	ticket      string
	ownerPID    uint32
	operation   ownerWebAuthnOperation
	origin      string
	options     json.RawMessage
	expiresAt   time.Time
	listener    net.Listener
	server      *http.Server
	credential  json.RawMessage
	failureName string
	failure     string
	consumed    bool
}

type packagedOwnerWebAuthnSystemBrowser struct {
	mu             sync.Mutex
	active         *packagedOwnerWebAuthnFlow
	listenCallback func() (net.Listener, error)
	launchURL      func(string) error
}

func newPackagedOwnerWebAuthnSystemBrowser(
	listenCallback func() (net.Listener, error),
	launchURL func(string) error,
) *packagedOwnerWebAuthnSystemBrowser {
	return &packagedOwnerWebAuthnSystemBrowser{listenCallback: listenCallback, launchURL: launchURL}
}

func (browser *packagedOwnerWebAuthnSystemBrowser) start(request ownerWebAuthnRequest, ownerPID uint32) (string, error) {
	if browser == nil || ownerPID == 0 {
		return "", errors.New("the verified BHG UI process is unavailable")
	}
	if err := validateOwnerWebAuthnOptions(request); err != nil {
		return "", err
	}
	listener, err := browser.listen()
	if err != nil {
		return "", errors.New("the BHG system-browser WebAuthn callback listener is unavailable")
	}
	tcpAddress, ok := listener.Addr().(*net.TCPAddr)
	if !ok || tcpAddress.Port < 1 || tcpAddress.Port > 65535 || !tcpAddress.IP.IsLoopback() {
		_ = listener.Close()
		return "", errors.New("the BHG WebAuthn callback listener must be bound to loopback")
	}
	origin := fmt.Sprintf("http://localhost:%d", tcpAddress.Port)
	if browser.listenCallback == nil && origin != api.PackagedUIOrigin {
		_ = listener.Close()
		return "", errors.New("the production BHG WebAuthn listener must use the installed localhost origin")
	}
	var ticketBytes [32]byte
	if _, err := rand.Read(ticketBytes[:]); err != nil {
		_ = listener.Close()
		return "", errors.New("could not create a one-use BHG WebAuthn handoff")
	}
	ticket := base64.RawURLEncoding.EncodeToString(ticketBytes[:])
	flow := &packagedOwnerWebAuthnFlow{
		ticket: ticket, ownerPID: ownerPID, operation: request.Operation, origin: origin,
		options:   append(json.RawMessage(nil), request.Options...),
		expiresAt: time.Now().UTC().Add(ownerWebAuthnLifetime), listener: listener,
	}
	flow.server = &http.Server{
		Handler:           http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { browser.serveBrowserFlow(flow, w, r) }),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       2 * time.Second,
		MaxHeaderBytes:    8 << 10,
		ErrorLog:          log.New(io.Discard, "", 0),
	}

	browser.mu.Lock()
	if browser.active != nil && time.Now().UTC().Before(browser.active.expiresAt) && !browser.active.consumed {
		browser.mu.Unlock()
		_ = listener.Close()
		return "", errors.New("another BHG owner-verification ceremony is already open")
	}
	previous := browser.active
	if previous != nil {
		browser.closeFlowLocked(previous)
	}
	browser.active = flow
	browser.mu.Unlock()
	go func() { _ = flow.server.Serve(listener) }()
	time.AfterFunc(ownerWebAuthnLifetime, func() { browser.finish(flow) })

	pageURL := fmt.Sprintf("http://localhost:%d%s%s", tcpAddress.Port, ownerWebAuthnPagePath, ticket)
	if err := browser.launch(pageURL); err != nil {
		browser.finish(flow)
		return "", errors.New("BHG could not open the Windows security step in the system browser")
	}
	return ticket, nil
}

func (browser *packagedOwnerWebAuthnSystemBrowser) listen() (net.Listener, error) {
	if browser.listenCallback != nil {
		return browser.listenCallback()
	}
	return net.Listen("tcp4", "127.0.0.1:8787")
}

func (browser *packagedOwnerWebAuthnSystemBrowser) launch(target string) error {
	if browser.launchURL != nil {
		return browser.launchURL(target)
	}
	systemDirectory, err := windows.GetSystemDirectory()
	if err != nil || !filepath.IsAbs(systemDirectory) {
		return errors.New("the interactive BHG broker could not resolve the Windows browser launcher")
	}
	launcher := filepath.Join(systemDirectory, "rundll32.exe")
	command := exec.Command(launcher, "url.dll,FileProtocolHandler", target)
	if err := command.Start(); err != nil {
		return errors.New("the interactive BHG broker could not launch the system browser")
	}
	return command.Process.Release()
}

func (browser *packagedOwnerWebAuthnSystemBrowser) readResult(ticket string, ownerPID uint32) (ownerWebAuthnResult, int) {
	browser.mu.Lock()
	defer browser.mu.Unlock()
	flow := browser.active
	if flow == nil || flow.ticket != ticket {
		return ownerWebAuthnResult{Status: "expired", Error: "The one-use BHG security step is no longer available. Start a fresh step."}, http.StatusGone
	}
	if flow.ownerPID != ownerPID {
		return ownerWebAuthnResult{Status: "denied", Error: "The one-use security response belongs to a different BHG window."}, http.StatusForbidden
	}
	if flow.consumed {
		return ownerWebAuthnResult{Status: "consumed", Error: "The one-use BHG security response was already returned."}, http.StatusGone
	}
	if !time.Now().UTC().Before(flow.expiresAt) {
		return ownerWebAuthnResult{Status: "expired", Error: "The BHG security step expired. Start a fresh step."}, http.StatusGone
	}
	if flow.failure != "" {
		flow.consumed = true
		browser.closeFlowLocked(flow)
		return ownerWebAuthnResult{Status: "failed", ErrorName: flow.failureName, Error: flow.failure}, http.StatusConflict
	}
	if len(flow.credential) == 0 {
		return ownerWebAuthnResult{Status: "pending"}, http.StatusAccepted
	}
	credential := append(json.RawMessage(nil), flow.credential...)
	flow.consumed = true
	browser.closeFlowLocked(flow)
	return ownerWebAuthnResult{Status: "complete", Credential: credential}, http.StatusOK
}

func (browser *packagedOwnerWebAuthnSystemBrowser) serveBrowserFlow(flow *packagedOwnerWebAuthnFlow, w http.ResponseWriter, r *http.Request) {
	if !isOwnerWebAuthnLoopbackRequest(r) || r.Host != ownerWebAuthnHostFor(flow.listener) {
		http.Error(w, "BHG did not accept this local security request", http.StatusForbidden)
		return
	}
	pagePath := ownerWebAuthnPagePath + flow.ticket
	completePath := pagePath + "/complete"
	switch {
	case r.Method == http.MethodGet && r.URL.Path == pagePath && r.URL.RawQuery == "":
		browser.writePage(flow, w)
	case r.Method == http.MethodPost && r.URL.Path == completePath && r.URL.RawQuery == "":
		browser.completeBrowserFlow(flow, w, r)
	default:
		http.NotFound(w, r)
	}
}

func (browser *packagedOwnerWebAuthnSystemBrowser) writePage(flow *packagedOwnerWebAuthnFlow, w http.ResponseWriter) {
	nonceBytes := make([]byte, 18)
	if _, err := rand.Read(nonceBytes); err != nil {
		http.Error(w, "BHG could not prepare the security page", http.StatusInternalServerError)
		return
	}
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes)
	options := base64.RawURLEncoding.EncodeToString(flow.options)
	operation := string(flow.operation)
	path := ownerWebAuthnPagePath + flow.ticket + "/complete"
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	_, _ = fmt.Fprintf(w, ownerWebAuthnPageHTML, nonce, operation, options, flow.ticket, path, operation, ownerWebAuthnScript)
}

func (browser *packagedOwnerWebAuthnSystemBrowser) completeBrowserFlow(flow *packagedOwnerWebAuthnFlow, w http.ResponseWriter, r *http.Request) {
	mediaType, _, mediaTypeErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if r.Header.Get("Origin") != flow.origin || r.Header.Get("X-BHG-Handoff") != flow.ticket ||
		mediaTypeErr != nil || mediaType != "application/json" {
		http.Error(w, "BHG did not accept this one-use security response", http.StatusForbidden)
		return
	}
	if r.ContentLength > ownerWebAuthnMaxReply {
		http.Error(w, "the security response is too large", http.StatusRequestEntityTooLarge)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, ownerWebAuthnMaxReply+1))
	if err != nil || len(body) > ownerWebAuthnMaxReply {
		http.Error(w, "the security response is invalid or too large", http.StatusBadRequest)
		return
	}
	var callback struct {
		Credential json.RawMessage `json:"credential"`
		Error      *struct {
			Name    string `json:"name"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := strictjson.Decode(body, &callback); err != nil {
		http.Error(w, "the security response is invalid", http.StatusBadRequest)
		return
	}
	if callback.Error != nil && len(callback.Credential) != 0 || callback.Error == nil && len(callback.Credential) == 0 {
		http.Error(w, "the security response must contain exactly one result", http.StatusBadRequest)
		return
	}

	browser.mu.Lock()
	defer browser.mu.Unlock()
	if browser.active != flow || flow.consumed || !time.Now().UTC().Before(flow.expiresAt) {
		http.Error(w, "this BHG security step is no longer current", http.StatusGone)
		return
	}
	if callback.Error != nil {
		name := normalizeOwnerWebAuthnErrorName(callback.Error.Name)
		message := sanitizeOwnerWebAuthnError(callback.Error.Message)
		flow.failureName = name
		flow.failure = name
		if message != "" {
			flow.failure += ": " + message
		}
	} else if !validOwnerWebAuthnCredential(callback.Credential, flow.operation) {
		http.Error(w, "BHG did not accept the returned credential shape", http.StatusBadRequest)
		return
	} else {
		flow.credential = append(json.RawMessage(nil), callback.Credential...)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	if flow.failure != "" {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "<!doctype html><meta charset=utf-8><title>BHG security step</title><p>Windows did not complete the BHG security step. Return to BHG and start a new step.</p>")
		return
	}
	_, _ = io.WriteString(w, "<!doctype html><meta charset=utf-8><title>BHG security step complete</title><p>Windows completed the BHG security step. Return to the BHG window.</p>")
}

func (browser *packagedOwnerWebAuthnSystemBrowser) finish(flow *packagedOwnerWebAuthnFlow) {
	browser.mu.Lock()
	defer browser.mu.Unlock()
	if browser.active == flow {
		browser.closeFlowLocked(flow)
		browser.active = nil
	}
}

func (browser *packagedOwnerWebAuthnSystemBrowser) close() {
	browser.mu.Lock()
	defer browser.mu.Unlock()
	if browser.active != nil {
		browser.closeFlowLocked(browser.active)
		browser.active = nil
	}
}

func (browser *packagedOwnerWebAuthnSystemBrowser) closeFlowLocked(flow *packagedOwnerWebAuthnFlow) {
	if flow.server != nil {
		_ = flow.server.Close()
	}
	if flow.listener != nil {
		_ = flow.listener.Close()
	}
	flow.options = nil
	flow.credential = nil
}

func ownerWebAuthnHostFor(listener net.Listener) string {
	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return ""
	}
	return fmt.Sprintf("localhost:%d", address.Port)
}

func ownerWebAuthnOriginFor(listener net.Listener) string {
	return "http://" + ownerWebAuthnHostFor(listener)
}

func isOwnerWebAuthnLoopbackRequest(r *http.Request) bool {
	if r == nil || r.URL == nil || r.URL.IsAbs() || r.URL.Host != "" {
		return false
	}
	remoteHost, _, err := net.SplitHostPort(r.RemoteAddr)
	remoteIP := net.ParseIP(remoteHost)
	return err == nil && remoteIP != nil && remoteIP.IsLoopback()
}

func validateOwnerWebAuthnOptions(request ownerWebAuthnRequest) error {
	if request.Operation != ownerWebAuthnCreate && request.Operation != ownerWebAuthnGet {
		return errors.New("the BHG security operation is unsupported")
	}
	if len(request.Options) == 0 || len(request.Options) > ownerWebAuthnMaxOptions || strictjson.Validate(request.Options) != nil {
		return errors.New("the BHG security options are invalid or too large")
	}
	var fields struct {
		Challenge string `json:"challenge"`
		RP        *struct {
			ID string `json:"id"`
		} `json:"rp"`
		RPID                   string `json:"rpId"`
		UserVerification       string `json:"userVerification"`
		Attestation            string `json:"attestation"`
		AuthenticatorSelection *struct {
			UserVerification string `json:"userVerification"`
		} `json:"authenticatorSelection"`
	}
	if err := json.Unmarshal(request.Options, &fields); err != nil {
		return errors.New("the BHG security options are malformed")
	}
	challenge, err := base64.RawURLEncoding.DecodeString(fields.Challenge)
	if err != nil || len(challenge) < 16 || len(challenge) > 128 {
		return errors.New("the BHG security options do not contain a valid service challenge")
	}
	if request.Operation == ownerWebAuthnCreate {
		if fields.RP == nil || fields.RP.ID != "localhost" || fields.AuthenticatorSelection == nil ||
			fields.AuthenticatorSelection.UserVerification != "required" || (fields.Attestation != "" && fields.Attestation != "none") {
			return errors.New("owner enrollment must use the BHG localhost relying party and required user verification")
		}
		return nil
	}
	verification := fields.UserVerification
	if verification == "" {
		verification = "preferred"
	}
	if fields.RPID != "localhost" || verification != "required" {
		return errors.New("owner verification must use the BHG localhost relying party and required user verification")
	}
	return nil
}

func validOwnerWebAuthnCredential(raw json.RawMessage, operation ownerWebAuthnOperation) bool {
	if len(raw) == 0 || len(raw) > ownerWebAuthnMaxReply || strictjson.Validate(raw) != nil {
		return false
	}
	var credential struct {
		ID       string `json:"id"`
		RawID    string `json:"rawId"`
		Type     string `json:"type"`
		Response struct {
			ClientDataJSON    string  `json:"clientDataJSON"`
			AttestationObject string  `json:"attestationObject"`
			AuthenticatorData string  `json:"authenticatorData"`
			Signature         string  `json:"signature"`
			UserHandle        *string `json:"userHandle"`
		} `json:"response"`
	}
	if err := json.Unmarshal(raw, &credential); err != nil || credential.Type != "public-key" || credential.ID == "" || credential.RawID == "" {
		return false
	}
	credentialID, err := decodeOwnerWebAuthnField(credential.RawID)
	if err != nil || base64.RawURLEncoding.EncodeToString(credentialID) != credential.ID {
		return false
	}
	if _, err := decodeOwnerWebAuthnField(credential.Response.ClientDataJSON); err != nil {
		return false
	}
	if operation == ownerWebAuthnCreate {
		_, err := decodeOwnerWebAuthnField(credential.Response.AttestationObject)
		return err == nil && credential.Response.AuthenticatorData == "" && credential.Response.Signature == ""
	}
	if credential.Response.AttestationObject != "" || credential.Response.AuthenticatorData == "" || credential.Response.Signature == "" {
		return false
	}
	_, err = decodeOwnerWebAuthnField(credential.Response.AuthenticatorData)
	if err != nil {
		return false
	}
	_, err = decodeOwnerWebAuthnField(credential.Response.Signature)
	if err != nil {
		return false
	}
	if credential.Response.UserHandle != nil && *credential.Response.UserHandle != "" {
		_, err = decodeOwnerWebAuthnField(*credential.Response.UserHandle)
	}
	return err == nil
}

func decodeOwnerWebAuthnField(value string) ([]byte, error) {
	if value == "" || strings.ContainsAny(value, "=+/\r\n\t ") {
		return nil, errors.New("invalid base64url data")
	}
	return base64.RawURLEncoding.DecodeString(value)
}

func sanitizeOwnerWebAuthnError(value string) string {
	value = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, strings.TrimSpace(value))
	if len(value) > 240 {
		value = value[:240]
	}
	return value
}

func normalizeOwnerWebAuthnErrorName(value string) string {
	// Browser-provided exception names are untrusted. Preserve only the bounded
	// DOMException names the packaged UI classifies; unknown names stay distinct
	// from cancellation without being reflected into the owner UI.
	name := sanitizeOwnerWebAuthnError(value)
	switch name {
	case "NotAllowedError", "AbortError", "SecurityError", "NotSupportedError", "InvalidStateError", "OperationError", "UnknownError", "TimeoutError", "TypeError":
		return name
	default:
		return "SecurityPromptError"
	}
}

const ownerWebAuthnPageHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>BHG owner verification</title>
<style>body{font:16px "Segoe UI",sans-serif;background:#0d1c19;color:#f5f3ed;margin:0;padding:3rem}main{max-width:36rem;margin:auto;background:#142722;border:1px solid #345347;border-radius:1rem;padding:2rem}h1{font-size:1.4rem}p{line-height:1.5;color:#d5dfd9}button{background:#c9905e;color:#17100b;border:0;border-radius:.6rem;padding:.9rem 1.2rem;font-weight:700;cursor:pointer}#status{min-height:3rem;margin-top:1rem}</style></head>
<body><main><h1>BHG owner verification</h1><p>This one-use step asks Windows to verify you for BHG. Review the Windows Security prompt and approve it only for BHG.</p><button id="continue">Continue with Windows Hello or a security key</button><p id="status" role="status" aria-live="polite">The prompt opens only after you click Continue.</p></main>
<script nonce="%s">const operation=%q;const optionsToken=%q;const ticket=%q;const completePath=%q;const purpose=%q;%s</script></body></html>`

const ownerWebAuthnScript = `
	const decode=value=>{const base64=value.replaceAll("-","+").replaceAll("_","/");const binary=atob(base64+"=".repeat((4-(base64.length%4))%4));return Uint8Array.from(binary,c=>c.charCodeAt(0));};
const encode=value=>{const bytes=new Uint8Array(value);let binary="";for(let i=0;i<bytes.length;i+=0x8000)binary+=String.fromCharCode(...bytes.subarray(i,Math.min(i+0x8000,bytes.length)));return btoa(binary).replaceAll("+","-").replaceAll("/","_").replace(/=+$/u,"");};
const options=JSON.parse(new TextDecoder().decode(decode(optionsToken)));
const publicKey={...options,challenge:decode(options.challenge)};
if(operation==="create"){publicKey.user={...options.user,id:decode(options.user.id)};publicKey.excludeCredentials=options.excludeCredentials?.map(item=>({...item,id:decode(item.id)}));}
if(operation==="get"){publicKey.allowCredentials=options.allowCredentials?.map(item=>({...item,id:decode(item.id)}));}
const status=document.getElementById("status");const button=document.getElementById("continue");
button.addEventListener("click",()=>{button.disabled=true;status.textContent="Waiting for Windows Security…";let result;try{result=operation==="create"?navigator.credentials.create({publicKey}):navigator.credentials.get({publicKey});}catch(error){void sendError(error);return;}Promise.resolve(result).then(async credential=>{if(!(credential instanceof PublicKeyCredential))throw new Error("Windows returned no public-key credential.");const response=credential.response;const body={credential:{id:credential.id,rawId:encode(credential.rawId),type:credential.type,authenticatorAttachment:credential.authenticatorAttachment,clientExtensionResults:credential.getClientExtensionResults(),response:{clientDataJSON:encode(response.clientDataJSON)}}};if(response instanceof AuthenticatorAttestationResponse){body.credential.response.attestationObject=encode(response.attestationObject);body.credential.response.transports=response.getTransports?.()??[];}else if(response instanceof AuthenticatorAssertionResponse){body.credential.response.authenticatorData=encode(response.authenticatorData);body.credential.response.signature=encode(response.signature);body.credential.response.userHandle=response.userHandle?encode(response.userHandle):null;}else throw new Error("Windows returned an unsupported credential response.");const reply=await fetch(completePath,{method:"POST",headers:{"Content-Type":"application/json","X-BHG-Handoff":ticket},body:JSON.stringify(body),cache:"no-store",credentials:"omit"});if(!reply.ok)throw new Error("BHG rejected the local one-use response (HTTP "+reply.status+").");status.textContent="Windows completed the BHG security step. Return to the BHG window.";}).catch(sendError);});
async function sendError(error){button.disabled=false;const name=error instanceof Error?error.name:"SecurityPromptError";const message=error instanceof Error?error.message:"Windows did not complete the request.";status.textContent="Windows did not complete the BHG security step. Return to BHG and start a fresh step.";try{await fetch(completePath,{method:"POST",headers:{"Content-Type":"application/json","X-BHG-Handoff":ticket},body:JSON.stringify({error:{name,message}}),cache:"no-store",credentials:"omit"});}catch{}}
`
