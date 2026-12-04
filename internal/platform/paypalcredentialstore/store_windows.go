//go:build windows

package paypalcredentialstore

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsisolation"
	"golang.org/x/sys/windows"
)

const (
	credentialFileName  = "paypal-sandbox-credential.dpapi"
	credentialFileMagic = "BHG-PP-SLOT-1\x00"
	maxCredentialRecord = 16 << 10
	maxProtectedRecord  = 64 << 10
	dpapiUIForbidden    = uint32(windows.CRYPTPROTECT_UI_FORBIDDEN)
)

var localServiceSID = "S-1-5-19"

type localServiceBackend struct {
	mu            sync.Mutex
	root          string
	binding       credentialvault.Binding
	commitmentKey [32]byte
	closed        bool
}

var _ backend = (*localServiceBackend)(nil)

// Open creates the one fixed PayPal Sandbox slot under the pre-provisioned
// LocalService data root. The caller must pass the service-derived owner SID
// and fixed credentialvault binding; this function accepts no arbitrary path
// within the root and uses current-user DPAPI only.
func Open(root string, binding credentialvault.Binding) (*Store, error) {
	canonicalRoot := filepath.Clean(strings.TrimSpace(root))
	if canonicalRoot == "." || !filepath.IsAbs(canonicalRoot) || canonicalRoot != root || !validFixedBinding(binding) {
		return nil, ErrUnavailable
	}
	provisionedRoot, err := windowsisolation.PrepareProductServiceDataRoot(windowsisolation.ProductServiceName)
	if err != nil || filepath.Clean(provisionedRoot) != canonicalRoot {
		return nil, ErrUnavailable
	}
	store := &localServiceBackend{root: canonicalRoot, binding: binding}
	if _, err := rand.Read(store.commitmentKey[:]); err != nil {
		clear(store.commitmentKey[:])
		return nil, ErrUnavailable
	}
	if err := store.requireServiceRoot(context.Background()); err != nil {
		clear(store.commitmentKey[:])
		return nil, ErrUnavailable
	}
	return newStore(store), nil
}

func (store *localServiceBackend) PayloadCommitment(ctx context.Context, binding credentialvault.Binding, value []byte) (string, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := store.validate(ctx, binding); err != nil || len(value) == 0 || len(value) > maxCredentialRecord {
		return "", ErrUnavailable
	}
	return store.payloadCommitmentLocked(value), nil
}

func (store *localServiceBackend) Load(ctx context.Context, binding credentialvault.Binding) ([]byte, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := store.validate(ctx, binding); err != nil {
		return nil, err
	}
	_, plaintext, _, err := store.readProtected()
	if err != nil {
		return nil, err
	}
	return plaintext, nil
}

func (store *localServiceBackend) SaveWithOwnerAction(
	ctx context.Context,
	binding credentialvault.Binding,
	value []byte,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := store.validate(ctx, binding); err != nil {
		return err
	}
	if len(value) == 0 || len(value) > maxCredentialRecord || !validSlotProof(action, proof, SaveOperation) ||
		action.PayloadSHA256 != store.payloadCommitmentLocked(value) {
		return ErrOwnerActionInvalid
	}
	expectedAction, actionErr := SaveAction(binding, action.PayloadSHA256, action.EvidenceSHA256)
	if actionErr != nil || expectedAction != action {
		return ErrOwnerActionInvalid
	}
	_, current, stateSHA, err := store.readProtected()
	if errors.Is(err, credentialvault.ErrNotFound) {
		stateSHA = emptyStateDigest()
		err = nil
	}
	if err != nil {
		return err
	}
	clear(current)
	if action.EvidenceSHA256 != stateSHA {
		return ErrOwnerActionInvalid
	}
	protected, err := protectForLocalService(value, store.entropy())
	if err != nil {
		return ErrUnavailable
	}
	defer clear(protected)
	fileBytes := append([]byte(credentialFileMagic), protected...)
	defer clear(fileBytes)
	if err := store.atomicReplace(ctx, fileBytes); err != nil {
		return err
	}
	_, readback, _, err := store.readProtected()
	if err != nil {
		return err
	}
	defer clear(readback)
	if !equalBytes(readback, value) {
		return ErrUnavailable
	}
	return nil
}

func (store *localServiceBackend) DeleteWithOwnerAction(
	ctx context.Context,
	binding credentialvault.Binding,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := store.validate(ctx, binding); err != nil {
		return err
	}
	if !validSlotProof(action, proof, DeleteOperation) || action.PayloadSHA256 != DeletePayloadDigest(binding) {
		return ErrOwnerActionInvalid
	}
	expectedAction, actionErr := DeleteAction(binding, action.EvidenceSHA256)
	if actionErr != nil || expectedAction != action {
		return ErrOwnerActionInvalid
	}
	_, plaintext, stateSHA, err := store.readProtected()
	if err != nil {
		return err
	}
	clear(plaintext)
	if action.EvidenceSHA256 != stateSHA {
		return ErrOwnerActionInvalid
	}
	if err := store.requireServiceRoot(ctx); err != nil {
		return ErrUnavailable
	}
	if err := os.Remove(store.path()); err != nil {
		return ErrUnavailable
	}
	if _, err := windows.GetFileAttributes(windows.StringToUTF16Ptr(store.path())); !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) && !errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return ErrUnavailable
	}
	return nil
}

func (store *localServiceBackend) Status(ctx context.Context, binding credentialvault.Binding) (SlotStatus, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := store.validate(ctx, binding); err != nil {
		return SlotStatus{}, err
	}
	_, plaintext, stateSHA, err := store.readProtected()
	if errors.Is(err, credentialvault.ErrNotFound) {
		return SlotStatus{Configured: false, StateSHA256: stateSHA}, nil
	}
	if err != nil {
		return SlotStatus{}, err
	}
	clear(plaintext)
	return SlotStatus{Configured: true, StateSHA256: stateSHA}, nil
}

func (store *localServiceBackend) validate(ctx context.Context, binding credentialvault.Binding) error {
	if store.closed || ctx == nil || ctx.Err() != nil || binding != store.binding || !validFixedBinding(binding) {
		return ErrUnavailable
	}
	return store.requireServiceRoot(ctx)
}

func (store *localServiceBackend) requireServiceRoot(ctx context.Context) error {
	if ctx == nil || ctx.Err() != nil || requireLocalServiceIdentity() != nil {
		return ErrUnavailable
	}
	if err := windowsisolation.ProtectProductServiceDataRoot(windowsisolation.ProductServiceName, store.root); err != nil {
		return ErrUnavailable
	}
	attributes, err := windows.GetFileAttributes(windows.StringToUTF16Ptr(store.root))
	if err != nil || attributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return ErrUnavailable
	}
	return nil
}

func (store *localServiceBackend) readProtected() ([]byte, []byte, string, error) {
	path := store.path()
	attributes, err := windows.GetFileAttributes(windows.StringToUTF16Ptr(path))
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return nil, nil, emptyStateDigest(), credentialvault.ErrNotFound
		}
		return nil, nil, "", ErrUnavailable
	}
	if attributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 || attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return nil, nil, "", ErrUnavailable
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() <= int64(len(credentialFileMagic)) || info.Size() > maxProtectedRecord {
		return nil, nil, "", ErrUnavailable
	}
	fileBytes, err := os.ReadFile(path)
	if err != nil || len(fileBytes) <= len(credentialFileMagic) || len(fileBytes) > maxProtectedRecord || string(fileBytes[:len(credentialFileMagic)]) != credentialFileMagic {
		clear(fileBytes)
		return nil, nil, "", ErrUnavailable
	}
	state := stateDigest(fileBytes)
	protected := append([]byte(nil), fileBytes[len(credentialFileMagic):]...)
	clear(fileBytes)
	plaintext, err := unprotectForLocalService(protected, store.entropy())
	clear(protected)
	if err != nil || len(plaintext) == 0 || len(plaintext) > maxCredentialRecord {
		clear(plaintext)
		return nil, nil, "", ErrUnavailable
	}
	return nil, plaintext, state, nil
}

func (store *localServiceBackend) atomicReplace(ctx context.Context, fileBytes []byte) error {
	if err := store.requireServiceRoot(ctx); err != nil {
		return ErrUnavailable
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return ErrUnavailable
	}
	temporary := filepath.Join(store.root, ".bhg-paypal-slot-"+hex.EncodeToString(random[:])+".tmp")
	file, err := os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return ErrUnavailable
	}
	defer os.Remove(temporary)
	if _, err := file.Write(fileBytes); err != nil {
		_ = file.Close()
		return ErrUnavailable
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return ErrUnavailable
	}
	if err := file.Close(); err != nil {
		return ErrUnavailable
	}
	if ctx.Err() != nil {
		return ErrUnavailable
	}
	if err := os.Rename(temporary, store.path()); err != nil {
		return ErrUnavailable
	}
	return nil
}

func (store *localServiceBackend) path() string { return filepath.Join(store.root, credentialFileName) }

func (store *localServiceBackend) payloadCommitmentLocked(value []byte) string {
	mac := hmac.New(sha256.New, store.commitmentKey[:])
	_, _ = mac.Write([]byte("bhg/paypal-sandbox-credential-slot/payload/v1\n"))
	_, _ = mac.Write([]byte(store.binding.OwnerID + "\n" + store.binding.ProviderID + "\n" + store.binding.AccountFingerprint + "\n" + store.binding.Purpose + "\n"))
	_, _ = mac.Write(value)
	return hex.EncodeToString(mac.Sum(nil))
}

func (store *localServiceBackend) Close() {
	store.mu.Lock()
	defer store.mu.Unlock()
	clear(store.commitmentKey[:])
	store.closed = true
}

func (store *localServiceBackend) entropy() []byte {
	material := "bhg/paypal-sandbox-credential-slot/dpapi/v1\n" + store.binding.OwnerID + "\n" + store.binding.ProviderID + "\n" + store.binding.AccountFingerprint + "\n" + store.binding.Purpose
	digest := sha256.Sum256([]byte(material))
	return digest[:]
}

func validSlotProof(action authority.OwnerAction, proof authority.VerifiedOwnerAction, operation string) bool {
	now := time.Now().UTC()
	return action.Operation == operation && action.AccountIdentity == AccountIdentity &&
		action.PolicyID == OwnerActionPolicy && action.PolicyVersion == 1 &&
		validDigest(action.PayloadSHA256) && validDigest(action.EvidenceSHA256) &&
		proof.Matches(action) && !proof.VerifiedAt().IsZero() && now.Before(proof.ExpiresAt())
}

func stateDigest(protected []byte) string {
	material := append([]byte("bhg/paypal-sandbox-slot-state/v1\n"), protected...)
	digest := sha256.Sum256(material)
	clear(material)
	return hex.EncodeToString(digest[:])
}

func emptyStateDigest() string {
	digest := sha256.Sum256([]byte("bhg/paypal-sandbox-slot-state/v1\nabsent"))
	return hex.EncodeToString(digest[:])
}

func protectForLocalService(plaintext, entropy []byte) ([]byte, error) {
	if len(plaintext) == 0 || len(plaintext) > maxCredentialRecord || len(entropy) != sha256.Size || requireLocalServiceIdentity() != nil {
		return nil, ErrUnavailable
	}
	input := windows.DataBlob{Size: uint32(len(plaintext)), Data: &plaintext[0]}
	optionalEntropy := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var output windows.DataBlob
	if err := windows.CryptProtectData(&input, nil, &optionalEntropy, 0, nil, dpapiUIForbidden, &output); err != nil {
		return nil, ErrUnavailable
	}
	runtime.KeepAlive(plaintext)
	runtime.KeepAlive(entropy)
	if output.Data == nil || output.Size == 0 || output.Size > maxProtectedRecord {
		if output.Data != nil {
			windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
		}
		return nil, ErrUnavailable
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
	return append([]byte(nil), unsafe.Slice(output.Data, output.Size)...), nil
}

func unprotectForLocalService(protected, entropy []byte) ([]byte, error) {
	if len(protected) == 0 || len(protected) > maxProtectedRecord || len(entropy) != sha256.Size || requireLocalServiceIdentity() != nil {
		return nil, ErrUnavailable
	}
	input := windows.DataBlob{Size: uint32(len(protected)), Data: &protected[0]}
	optionalEntropy := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var output windows.DataBlob
	var description *uint16
	if err := windows.CryptUnprotectData(&input, &description, &optionalEntropy, 0, nil, dpapiUIForbidden, &output); err != nil {
		return nil, ErrUnavailable
	}
	runtime.KeepAlive(protected)
	runtime.KeepAlive(entropy)
	if output.Data != nil {
		defer windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
		if output.Size > 0 {
			defer wipeDPAPIPlaintext(output.Data, output.Size)
		}
	}
	if description != nil {
		defer windows.LocalFree(windows.Handle(unsafe.Pointer(description)))
	}
	if output.Data == nil || output.Size == 0 || output.Size > maxCredentialRecord {
		return nil, ErrUnavailable
	}
	return append([]byte(nil), unsafe.Slice(output.Data, output.Size)...), nil
}

func requireLocalServiceIdentity() error {
	processUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || processUser.User.Sid.String() != localServiceSID {
		return ErrUnavailable
	}
	effectiveUser, err := windows.GetCurrentThreadEffectiveToken().GetTokenUser()
	if err != nil || effectiveUser.User.Sid.String() != localServiceSID {
		return ErrUnavailable
	}
	return nil
}

func wipeDPAPIPlaintext(data *byte, size uint32) {
	const chunkSize = 4096
	for offset := uint32(0); offset < size; {
		length := uint32(chunkSize)
		if remaining := size - offset; remaining < length {
			length = remaining
		}
		chunk := unsafe.Slice((*byte)(unsafe.Add(unsafe.Pointer(data), uintptr(offset))), int(length))
		clear(chunk)
		offset += length
	}
}

func equalBytes(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	var difference byte
	for index := range left {
		difference |= left[index] ^ right[index]
	}
	return difference == 0
}
