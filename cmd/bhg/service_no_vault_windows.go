//go:build windows

package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsprotectedstore"
	protectedarchive "github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/archive"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

const (
	productNoVaultStatusPath     = "/api/v1/storage/first-run/status"
	productNoVaultPreflightPath  = "/api/v1/storage/first-run/portable-preflight"
	productNoVaultInitializePath = "/api/v1/storage/first-run/initialize-empty"
	productNoVaultKeyHeader      = "X-BHG-Recovery-Key"
	productNoVaultArchiveMIME    = "application/vnd.bhg.portable-recovery"
	productNoVaultMaxArchiveSize = protectedarchive.MaxArchiveBytes
	productNoVaultInitializeText = "INITIALIZE NEW EMPTY VAULT"
)

type productServiceProtectedStoreLifecycle interface {
	OpenExistingProtectedStore(context.Context, string) (privatepersonal.Store, error)
	PreflightPortableArchiveWithoutVault(context.Context, string, []byte, []byte) (privatepersonal.PortableArchivePreflight, error)
}

type productServiceNoVaultStatus struct {
	State                string `json:"state"`
	OwnerSessionRequired bool   `json:"owner_session_required"`
	ActivationAllowed    bool   `json:"activation_allowed"`
}

type productServiceNoVaultGate struct {
	mu            sync.Mutex
	state         string
	service       productService
	runtime       *workbenchRuntime
	dataRoot      string
	packageFamily string
	lifecycle     productServiceProtectedStoreLifecycle
}

func newProductServiceNoVaultGate(
	service productService,
	runtime *workbenchRuntime,
	dataRoot string,
	configureErr error,
) *productServiceNoVaultGate {
	lifecycle, ok := service.protectedWorkflowOpener.(productServiceProtectedStoreLifecycle)
	if !ok || lifecycle == nil {
		return nil
	}
	state := "unavailable"
	switch {
	case errors.Is(configureErr, privatepersonal.ErrStoreUninitialized):
		state = "no_vault"
	case configureErr == nil:
		state = "initialized"
	}
	return &productServiceNoVaultGate{
		state: state, service: service, runtime: runtime, dataRoot: dataRoot,
		packageFamily: service.packageFamily, lifecycle: lifecycle,
	}
}

func (gate *productServiceNoVaultGate) register(mux *http.ServeMux) {
	if gate == nil || mux == nil {
		return
	}
	mux.HandleFunc("GET "+productNoVaultStatusPath, gate.status)
	mux.HandleFunc("POST "+productNoVaultPreflightPath, gate.preflight)
	mux.HandleFunc("POST "+productNoVaultInitializePath, gate.initializeEmptyVault)
}

func (gate *productServiceNoVaultGate) status(w http.ResponseWriter, r *http.Request) {
	setProductNoVaultNoStore(w)
	if !gate.verifiedPackageRequest(w, r, false) {
		return
	}
	gate.mu.Lock()
	state := gate.state
	gate.mu.Unlock()
	writeProductNoVaultJSON(w, http.StatusOK, productServiceNoVaultStatus{
		State: state, OwnerSessionRequired: true, ActivationAllowed: false,
	})
}

func (gate *productServiceNoVaultGate) preflight(w http.ResponseWriter, r *http.Request) {
	setProductNoVaultNoStore(w)
	if !gate.verifiedPackageRequest(w, r, true) {
		return
	}
	session, ok := gate.currentOwnerSession(w, r)
	if !ok {
		return
	}
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if gate.state != "no_vault" {
		http.Error(w, "BHG is not in a verified no-vault first-run state", http.StatusConflict)
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != productNoVaultArchiveMIME {
		http.Error(w, "select a BHG portable-recovery archive", http.StatusUnsupportedMediaType)
		return
	}
	keyValues := r.Header.Values(productNoVaultKeyHeader)
	if len(keyValues) != 1 || len(keyValues[0]) != 64 {
		http.Error(w, "enter the 64-character recovery key for this archive", http.StatusBadRequest)
		return
	}
	recoveryKey, err := hex.DecodeString(keyValues[0])
	if err != nil || len(recoveryKey) != 32 {
		wipeProductNoVaultBytes(recoveryKey)
		http.Error(w, "enter the 64-character recovery key for this archive", http.StatusBadRequest)
		return
	}
	defer wipeProductNoVaultBytes(recoveryKey)
	archive, ok := readProductNoVaultArchive(w, r)
	if !ok {
		return
	}
	defer wipeProductNoVaultBytes(archive)
	preflight, err := gate.lifecycle.PreflightPortableArchiveWithoutVault(r.Context(), gate.dataRoot, archive, recoveryKey)
	if err != nil {
		if errors.Is(err, privatepersonal.ErrPortablePreflightVaultPresent) || errors.Is(err, windowsprotectedstore.ErrPartialState) {
			gate.state = "unavailable"
			http.Error(w, "BHG could not verify the no-vault state; no archive metadata was returned", http.StatusConflict)
			return
		}
		http.Error(w, "BHG could not authenticate this archive and key for ephemeral read-only inspection", http.StatusUnprocessableEntity)
		return
	}
	if err := gate.runtime.ownerAuth.WithValidOwnerSession(r.Context(), session.OwnerID(), session.SessionID(), func() error {
		writeProductNoVaultJSON(w, http.StatusOK, preflight)
		return nil
	}); err != nil {
		http.Error(w, "the current BHG owner session expired or was revoked before inspection completed", http.StatusUnauthorized)
	}
}

func (gate *productServiceNoVaultGate) initializeEmptyVault(w http.ResponseWriter, r *http.Request) {
	setProductNoVaultNoStore(w)
	if !gate.verifiedPackageRequest(w, r, true) {
		return
	}
	session, ok := gate.currentOwnerSession(w, r)
	if !ok {
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		http.Error(w, "confirm the exact empty-vault initialization choice", http.StatusUnsupportedMediaType)
		return
	}
	limited := http.MaxBytesReader(w, r.Body, 2048)
	var request struct {
		Confirmation string `json:"confirmation"`
	}
	decoder := json.NewDecoder(limited)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "confirm the exact empty-vault initialization choice", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) || request.Confirmation != productNoVaultInitializeText {
		http.Error(w, "confirm the exact empty-vault initialization choice", http.StatusBadRequest)
		return
	}
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if gate.state != "no_vault" {
		http.Error(w, "BHG is not in a verified no-vault first-run state", http.StatusConflict)
		return
	}
	var store privatepersonal.Store
	initializeErr := gate.runtime.ownerAuth.WithValidOwnerSession(r.Context(), session.OwnerID(), session.SessionID(), func() error {
		existingStore, existingErr := gate.lifecycle.OpenExistingProtectedStore(r.Context(), gate.dataRoot)
		if existingErr == nil {
			if existingStore != nil {
				_ = existingStore.Close()
			}
			gate.state = "unavailable"
			return privatepersonal.ErrPortablePreflightVaultPresent
		}
		if !errors.Is(existingErr, privatepersonal.ErrStoreUninitialized) {
			gate.state = "unavailable"
			return errors.Join(errors.New("could not verify an empty protected store root"), existingErr)
		}
		var err error
		store, err = gate.service.protectedWorkflowOpener.OpenProtectedStore(r.Context(), gate.dataRoot)
		if err != nil {
			if store != nil {
				_ = store.Close()
				store = nil
			}
			gate.state = "unavailable"
			return err
		}
		return nil
	})
	if errors.Is(initializeErr, ownerauth.ErrOwnerSessionRejected) {
		http.Error(w, "the current BHG owner session expired or was revoked before vault initialization", http.StatusUnauthorized)
		return
	}
	if errors.Is(initializeErr, privatepersonal.ErrPortablePreflightVaultPresent) {
		http.Error(w, "an existing protected store is present; BHG did not initialize or replace it", http.StatusConflict)
		return
	}
	if initializeErr != nil {
		http.Error(w, "BHG could not verify or initialize the new empty protected vault; storage remains unavailable", http.StatusServiceUnavailable)
		return
	}
	serviceWithOpenedStore := gate.service
	serviceWithOpenedStore.protectedWorkflowOpener = productServiceOpenerWithOpenedStore(
		gate.service.protectedWorkflowOpener,
		store,
	)
	if err := serviceWithOpenedStore.configureProtectedWorkflows(r.Context(), gate.runtime, gate.dataRoot); err != nil {
		gate.state = "unavailable"
		http.Error(w, "BHG created the requested empty vault but could not qualify its protected workflows; no imported archive was applied", http.StatusServiceUnavailable)
		return
	}
	gate.state = "initialized"
	writeProductNoVaultJSON(w, http.StatusCreated, productServiceNoVaultStatus{
		State: gate.state, OwnerSessionRequired: true, ActivationAllowed: false,
	})
}

func productServiceOpenerWithOpenedStore(
	original productServiceProtectedWorkflowOpener,
	store privatepersonal.Store,
) productServiceProtectedWorkflowOpener {
	provider, ok := original.(productServicePortableRecoveryOwnerProvider)
	if ok && !nilProtectedDependency(provider) {
		return &productServiceOpenedStoreWithPortableRecovery{store: store, provider: provider}
	}
	return productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
		return store, nil
	})
}

type productServiceOpenedStoreWithPortableRecovery struct {
	store    privatepersonal.Store
	provider productServicePortableRecoveryOwnerProvider
}

func (opener *productServiceOpenedStoreWithPortableRecovery) OpenProtectedStore(context.Context, string) (privatepersonal.Store, error) {
	if opener == nil || nilProtectedDependency(opener.store) || nilProtectedDependency(opener.provider) {
		return nil, privatepersonal.ErrUnavailable
	}
	return opener.store, nil
}

func (opener *productServiceOpenedStoreWithPortableRecovery) NewPortableRecoveryOwner(
	ctx context.Context,
	dataRoot string,
	store privatepersonal.Store,
) (privatepersonal.PortableRecoveryOwner, error) {
	if opener == nil || nilProtectedDependency(opener.provider) {
		return nil, privatepersonal.ErrUnavailable
	}
	return opener.provider.NewPortableRecoveryOwner(ctx, dataRoot, store)
}

func (gate *productServiceNoVaultGate) currentOwnerSession(w http.ResponseWriter, r *http.Request) (ownerauth.OwnerSession, bool) {
	cookie, err := r.Cookie(serviceOwnerSessionCookieName)
	if err != nil || cookie.Value == "" || gate.runtime == nil || gate.runtime.ownerAuth == nil {
		http.Error(w, "a current BHG owner session is required", http.StatusUnauthorized)
		return ownerauth.OwnerSession{}, false
	}
	session, err := gate.runtime.ownerAuth.ResolveOwnerSession(r.Context(), cookie.Value)
	if err != nil || session.SessionID() != cookie.Value || session.OwnerID() == "" || !time.Now().Before(session.ExpiresAt()) {
		http.Error(w, "a current BHG owner session is required", http.StatusUnauthorized)
		return ownerauth.OwnerSession{}, false
	}
	return session, true
}

func (gate *productServiceNoVaultGate) verifiedPackageRequest(w http.ResponseWriter, r *http.Request, requireOwnerStarted bool) bool {
	if gate == nil || r == nil {
		http.Error(w, "the BHG first-run storage workflow is unavailable", http.StatusServiceUnavailable)
		return false
	}
	peer, ok := verifiedtransport.PackagedBrokerPipeClientFromContext(r.Context())
	if !ok || !strings.EqualFold(peer.PackageFamily, gate.packageFamily) {
		http.Error(w, "the BHG first-run storage workflow requires the verified packaged broker", http.StatusForbidden)
		return false
	}
	origin := r.Header.Get("Origin")
	if origin != "" && origin != api.PackagedUIOrigin || requireOwnerStarted && origin != api.PackagedUIOrigin {
		http.Error(w, "the BHG first-run storage workflow requires the packaged owner interface", http.StatusForbidden)
		return false
	}
	if requireOwnerStarted && r.Header.Get("X-BHG-Owner-Started") != "true" {
		http.Error(w, "an explicit owner-started storage action is required", http.StatusForbidden)
		return false
	}
	return true
}

func readProductNoVaultArchive(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	limited := http.MaxBytesReader(w, r.Body, productNoVaultMaxArchiveSize)
	archive, err := io.ReadAll(limited)
	if err != nil {
		wipeProductNoVaultBytes(archive)
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "the portable archive exceeds BHG's size limit", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "BHG could not read the selected archive", http.StatusBadRequest)
		}
		return nil, false
	}
	if len(archive) == 0 {
		http.Error(w, "select a non-empty portable archive", http.StatusBadRequest)
		return nil, false
	}
	return archive, true
}

func setProductNoVaultNoStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func writeProductNoVaultJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func wipeProductNoVaultBytes(value []byte) {
	for index := range value {
		value[index] = 0
	}
}
