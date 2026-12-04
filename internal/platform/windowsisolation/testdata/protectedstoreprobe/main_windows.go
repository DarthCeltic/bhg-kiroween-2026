//go:build windows && cgo && bhg_sqlcipher

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsisolation"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsprotectedstore"
	protectedarchive "github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/archive"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

const syntheticOwnerSID = "S-1-5-21-111-222-333-1001"

const (
	passportAcceptanceTitle       = "BHG synthetic Passport restart acceptance"
	passportAcceptanceBody        = "Owner-reviewed synthetic wording retained across the packaged service restart."
	passportAcceptanceSourceText  = "Synthetic agreement excerpt: The service term is 30 days, with a written notice requirement."
	passportAcceptanceMessageText = "Synthetic review message: The service term is 30 days, with a written notice requirement."
	passportAcceptanceQuote       = "The service term is 30 days,"
	probeArchiveDatabaseEntry     = "payload/store.db"
	probeBackupNameLayout         = "20060102T150405.000000000Z"
)

func main() {
	flags := flag.NewFlagSet("protected-store-probe", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	var serviceName string
	var serviceRoot string
	var dataRoot string
	var proofFile string
	var openExistingStore bool
	flags.StringVar(&serviceName, "service-name", "", "temporary Windows service name")
	flags.StringVar(&serviceRoot, "service-root", "", "synthetic service-owned root")
	flags.StringVar(&dataRoot, "data-root", "", "synthetic service-owned store root")
	flags.StringVar(&proofFile, "proof-file", "", "non-sensitive acceptance proof file")
	flags.BoolVar(&openExistingStore, "open-existing-store", false, "refuse to initialize when the protected vault is missing")
	if err := flags.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}
	if serviceName == "" || serviceRoot == "" || dataRoot == "" || proofFile == "" {
		fmt.Fprintln(os.Stderr, "service name, service root, data root, and proof file are required")
		os.Exit(2)
	}
	if err := svc.Run(serviceName, protectedStoreProbe{
		serviceName: serviceName, serviceRoot: serviceRoot, dataRoot: dataRoot,
		proofFile: proofFile, openExistingStore: openExistingStore,
	}); err != nil {
		fmt.Fprintln(os.Stderr, "run protected-store service probe:", err)
		os.Exit(1)
	}
}

type protectedStoreProbe struct {
	serviceName       string
	serviceRoot       string
	dataRoot          string
	proofFile         string
	openExistingStore bool
}

func (probe protectedStoreProbe) Execute(args []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending, WaitHint: 30_000}
	if len(args) == 0 || args[0] != probe.serviceName {
		probe.writeFailure("service_identity", errors.New("SCM supplied an unexpected service name"))
		return true, 1
	}
	proof, err := probe.openAndExercise()
	if err != nil {
		probe.writeFailure("protected_store", err)
		return true, 1
	}
	if err := writeProofAtomically(probe.proofFile, proof); err != nil {
		probe.writeFailure("proof_write", err)
		return true, 1
	}
	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop, CheckPoint: 0}
	for request := range requests {
		switch request.Cmd {
		case svc.Stop, svc.Shutdown:
			changes <- svc.Status{State: svc.StopPending, WaitHint: 5_000}
			return false, 0
		case svc.Interrogate:
			changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop}
		}
	}
	return false, 0
}

func (probe protectedStoreProbe) openAndExercise() (string, error) {
	processToken := windows.GetCurrentProcessToken()
	processUser, err := processToken.GetTokenUser()
	if err != nil || processUser.User.Sid == nil || processUser.User.Sid.String() != "S-1-5-19" {
		return "", errors.New("process token is not LocalService")
	}
	threadUser, err := windows.GetCurrentThreadEffectiveToken().GetTokenUser()
	if err != nil || threadUser.User.Sid == nil || threadUser.User.Sid.String() != "S-1-5-19" {
		return "", errors.New("effective thread token is not LocalService")
	}
	serviceSID, _, _, err := windows.LookupSID("", `NT SERVICE\`+probe.serviceName)
	if err != nil {
		return "", fmt.Errorf("resolve restricted service SID: %w", err)
	}
	member, err := processToken.IsMember(serviceSID)
	if err != nil || !member {
		return "", errors.New("service token does not contain its restricted service SID")
	}
	restricted, err := processToken.IsRestricted()
	if err != nil || !restricted {
		return "", errors.New("service token is not restricted")
	}
	if err := windowsisolation.ProtectProductServiceDataRoot(probe.serviceName, probe.serviceRoot); err != nil {
		return "", fmt.Errorf("protect synthetic service root with the product ACL: %w", err)
	}
	if err := windowsisolation.ProtectProductServiceDataRoot(probe.serviceName, probe.dataRoot); err != nil {
		return "", fmt.Errorf("protect synthetic store root with the product ACL: %w", err)
	}
	markerRoot := filepath.Join(probe.serviceRoot, "runtime")
	if err := windowsisolation.ProtectProductServiceDataRoot(probe.serviceName, markerRoot); err != nil {
		return "", fmt.Errorf("protect synthetic execution marker root with the product ACL: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	executionLedger, err := windowsprotectedstore.OpenExecutionLedger(ctx, windowsprotectedstore.ExecutionLedgerConfig{
		OwnerSID: syntheticOwnerSID, DataRoot: probe.dataRoot, MarkerRoot: markerRoot,
	})
	if err != nil {
		return "", fmt.Errorf("open LocalService SQLCipher execution ledger: %w", err)
	}
	executionQuarantined, quarantineErr := executionLedger.RestoreQuarantined(ctx)
	if quarantineErr != nil || executionQuarantined {
		return "", errors.Join(errors.New("new or recovered SQLCipher execution ledger is unavailable or quarantined"), quarantineErr, executionLedger.Close())
	}
	if _, err := executionLedger.VerifyExecutionReceiptChain(ctx); err != nil {
		return "", errors.Join(fmt.Errorf("verify SQLCipher execution ledger receipt chain: %w", err), executionLedger.Close())
	}
	if err := executionLedger.Close(); err != nil {
		return "", fmt.Errorf("close LocalService SQLCipher execution ledger: %w", err)
	}
	opener := windowsprotectedstore.New(syntheticOwnerSID)
	storeOpenMode := "create-if-missing"
	var store privatepersonal.Store
	if probe.openExistingStore {
		storeOpenMode = "existing-only"
		store, err = opener.OpenExistingProtectedStore(ctx, probe.dataRoot)
	} else {
		store, err = opener.OpenProtectedStore(ctx, probe.dataRoot)
	}
	if err != nil {
		return "", fmt.Errorf("open protected store (%s): %w", storeOpenMode, err)
	}
	defer store.Close()
	status, err := store.Status(ctx)
	if err != nil {
		return "", fmt.Errorf("store status: %w", err)
	}
	if status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed || !strings.HasPrefix(status.EngineVersion, privatepersonal.RequiredSQLCipherVersion) {
		return "", errors.New("store status did not retain the SQLCipher synthetic-only gate")
	}
	snapshot, err := store.Snapshot(ctx)
	if err != nil {
		return "", fmt.Errorf("read Continuity snapshot: %w", err)
	}
	state := "recovered"
	sourceDigest := sha256.Sum256([]byte(passportAcceptanceSourceText))
	message := []byte(passportAcceptanceMessageText)
	messageDigest := sha256.Sum256(message)
	startByte := strings.Index(string(message), passportAcceptanceQuote)
	if startByte < 0 || strings.LastIndex(string(message), passportAcceptanceQuote) != startByte {
		return "", errors.New("synthetic Passport quote is not a unique message passage")
	}
	endByte := startByte + len(passportAcceptanceQuote)
	quoteDigest := sha256.Sum256(message[startByte:endByte])
	if startByte != 26 || endByte != 54 || string(message[startByte:endByte]) != passportAcceptanceQuote {
		return "", errors.New("synthetic Passport message citation does not bind the complete reviewed passage")
	}
	provenance := agentcontext.ContinuityProvenance{
		SourceID: "synth-passport-source-001", SourceKind: "synthetic",
		SourceRef: "synth-passport-agreement-001", MessageRef: "synth-passport-message-001",
		SourceSHA256: fmt.Sprintf("%x", sourceDigest), MessageSHA256: fmt.Sprintf("%x", messageDigest),
		StartByte: startByte, EndByte: endByte, QuoteSHA256: fmt.Sprintf("%x", quoteDigest),
		CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
	}
	if len(snapshot.Items) == 0 {
		state = "created"
		if _, _, err := store.CreateBound(ctx, snapshot.StoreID, snapshot.Revision, agentcontext.ContinuityInput{
			Kind: "note",
			ContinuityVersionInput: agentcontext.ContinuityVersionInput{
				Title:      passportAcceptanceTitle,
				Body:       passportAcceptanceBody,
				Provenance: &provenance,
			},
		}); err != nil {
			return "", fmt.Errorf("persist synthetic Passport fixture: %w", err)
		}
		snapshot, err = store.Snapshot(ctx)
		if err != nil {
			return "", fmt.Errorf("read synthetic Continuity readback: %w", err)
		}
	}
	if len(snapshot.Items) != 1 || len(snapshot.Items[0].Versions) != 1 ||
		snapshot.Items[0].Kind != "note" || snapshot.Items[0].Versions[0].Title != passportAcceptanceTitle ||
		snapshot.Items[0].Versions[0].Body != passportAcceptanceBody || snapshot.Items[0].Versions[0].Provenance == nil ||
		*snapshot.Items[0].Versions[0].Provenance != provenance || snapshot.Revision != 1 {
		return "", errors.New("service-owned Passport readback did not match the exact synthetic item and citation")
	}
	item := snapshot.Items[0]
	bodyDigest := sha256.Sum256([]byte(item.Versions[0].Body))
	provenanceJSON, err := json.Marshal(*item.Versions[0].Provenance)
	if err != nil {
		return "", fmt.Errorf("encode synthetic Passport citation proof: %w", err)
	}
	provenanceDigest := sha256.Sum256(provenanceJSON)
	archivePreview, payloadDigest, archiveDigest, err := probe.previewCurrentVaultArchive(ctx, opener)
	if err != nil {
		return "", fmt.Errorf("preview service-owned SQLCipher archive candidate: %w", err)
	}
	if archivePreview.DatabaseSHA256 != payloadDigest || archivePreview.DatabaseBytes <= 0 ||
		archivePreview.State != "quarantined" || archivePreview.DatabaseIntegrity != "verified-read-only" ||
		archivePreview.ActivationAllowed {
		return "", errors.New("archive preview did not bind the exact payload as quarantined and read-only")
	}
	return fmt.Sprintf(
		"process_sid=S-1-5-19\nservice_sid=%s\nservice_sid_member=true\nrestricted_token=true\nexecution_ledger_open=ready\nexecution_ledger_restore_quarantined=false\nstore_state=%s\nstore_open_mode=%s\nreal_data_import_allowed=false\nengine_version=%s\nrecovery_state=%s\nstore_revision=%d\nitem_id=%s\nitem_body_sha256=%x\npassport_provenance_sha256=%x\narchive_payload_sha256=%s\narchive_payload_bytes=%d\narchive_sha256=%s\narchive_preview_database_sha256=%s\narchive_preview_database_bytes=%d\narchive_preview_state=%s\narchive_preview_database_integrity=%s\narchive_preview_activation_allowed=%t\narchive_preview_origin_authenticated=%t\narchive_preview_content_classification=%s\narchive_preview_deletion_checkpoint_status=%s\narchive_preview_owner_review_status=%s\narchive_preview_store_revision=%d\narchive_preview_item_count=%d\n",
		serviceSID.String(), status.State, storeOpenMode, status.EngineVersion, state, snapshot.Revision, item.ID, bodyDigest, provenanceDigest,
		payloadDigest, archivePreview.DatabaseBytes, archiveDigest, archivePreview.DatabaseSHA256, archivePreview.DatabaseBytes, archivePreview.State,
		archivePreview.DatabaseIntegrity, archivePreview.ActivationAllowed, archivePreview.ArchiveOriginAuthenticated,
		archivePreview.ContentClassification, archivePreview.DeletionCheckpointStatus, archivePreview.OwnerReviewStatus,
		archivePreview.StoreRevision, archivePreview.ItemCount,
	), nil
}

func (probe protectedStoreProbe) previewCurrentVaultArchive(
	ctx context.Context,
	opener *windowsprotectedstore.Opener,
) (windowsprotectedstore.ArchiveVaultCandidatePreview, string, string, error) {
	if ctx == nil || opener == nil || ctx.Err() != nil {
		return windowsprotectedstore.ArchiveVaultCandidatePreview{}, "", "", errors.New("archive probe dependencies are unavailable")
	}
	backup, err := opener.CreateLocalBackup(ctx, probe.dataRoot)
	if err != nil {
		return windowsprotectedstore.ArchiveVaultCandidatePreview{}, "", "", fmt.Errorf("create synthetic SQLCipher backup: %w", err)
	}
	databaseBytes, err := readProbeBackupBytes(probe.dataRoot, backup)
	if err != nil {
		return windowsprotectedstore.ArchiveVaultCandidatePreview{}, "", "", err
	}
	databaseDigest := sha256.Sum256(databaseBytes)
	payloadDigest := hex.EncodeToString(databaseDigest[:])
	archiveBytes, err := marshalProbeArchive(databaseBytes)
	if err != nil {
		return windowsprotectedstore.ArchiveVaultCandidatePreview{}, "", "", err
	}
	candidate, err := protectedarchive.Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		return windowsprotectedstore.ArchiveVaultCandidatePreview{}, "", "", fmt.Errorf("parse synthetic archive candidate: %w", err)
	}
	if candidate.State() != protectedarchive.StateQuarantined {
		return windowsprotectedstore.ArchiveVaultCandidatePreview{}, "", "", errors.New("parsed synthetic archive did not remain quarantined")
	}
	preview, err := opener.PreviewArchiveVaultCandidate(ctx, probe.dataRoot, candidate)
	if err != nil {
		return windowsprotectedstore.ArchiveVaultCandidatePreview{}, "", "", fmt.Errorf("Opener.PreviewArchiveVaultCandidate: %w", err)
	}
	if backup.SHA256 != payloadDigest || backup.SizeBytes != int64(len(databaseBytes)) {
		return windowsprotectedstore.ArchiveVaultCandidatePreview{}, "", "", errors.New("archive payload does not match the service-created backup metadata")
	}
	if preview.DatabaseSHA256 != payloadDigest || preview.DatabaseBytes != int64(len(databaseBytes)) {
		return windowsprotectedstore.ArchiveVaultCandidatePreview{}, "", "", errors.New("archive preview did not preserve the exact service-created payload digest and size")
	}
	return preview, payloadDigest, candidate.ArchiveSHA256(), nil
}

func readProbeBackupBytes(dataRoot string, backup windowsprotectedstore.LocalBackupMetadata) ([]byte, error) {
	if dataRoot == "" || filepath.Clean(dataRoot) != dataRoot || !filepath.IsAbs(dataRoot) ||
		backup.ID == "" || backup.CreatedAt.IsZero() || backup.SizeBytes <= 0 ||
		uint64(backup.SizeBytes) > protectedarchive.MaxEntryBytes {
		return nil, errors.New("service-created backup metadata is invalid for the bounded synthetic archive")
	}
	for _, character := range backup.ID {
		if !(character >= '0' && character <= '9') && !(character >= 'a' && character <= 'f') {
			return nil, errors.New("service-created backup identifier is invalid")
		}
	}
	filename := fmt.Sprintf("backup-%s-%s.db", backup.CreatedAt.UTC().Format(probeBackupNameLayout), backup.ID)
	backupPath := filepath.Join(dataRoot, "personal-vault", "backups", filename)
	if filepath.Dir(backupPath) != filepath.Join(dataRoot, "personal-vault", "backups") || filepath.Base(backupPath) != filename {
		return nil, errors.New("service-created backup path is not canonical")
	}
	info, err := os.Lstat(backupPath)
	if err != nil {
		return nil, fmt.Errorf("inspect service-created synthetic backup: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() != backup.SizeBytes {
		return nil, errors.New("service-created synthetic backup is not a regular file of the declared size")
	}
	databaseBytes, err := os.ReadFile(backupPath)
	if err != nil {
		return nil, fmt.Errorf("read service-created synthetic backup: %w", err)
	}
	if int64(len(databaseBytes)) != backup.SizeBytes {
		return nil, errors.New("service-created synthetic backup changed size during the archive read")
	}
	digest := sha256.Sum256(databaseBytes)
	if hex.EncodeToString(digest[:]) != backup.SHA256 {
		return nil, errors.New("service-created synthetic backup does not match its declared digest")
	}
	return databaseBytes, nil
}

func marshalProbeArchive(databaseBytes []byte) ([]byte, error) {
	if len(databaseBytes) == 0 || uint64(len(databaseBytes)) > protectedarchive.MaxEntryBytes {
		return nil, errors.New("synthetic SQLCipher backup exceeds the archive candidate payload limit")
	}
	digest := sha256.Sum256(databaseBytes)
	manifestBytes, err := json.Marshal(protectedarchive.Manifest{
		SchemaVersion: protectedarchive.ProposedSchemaVersion,
		Entries: []protectedarchive.EntryDescriptor{{
			Path: probeArchiveDatabaseEntry, Size: uint64(len(databaseBytes)), SHA256: hex.EncodeToString(digest[:]),
		}},
	})
	if err != nil {
		return nil, fmt.Errorf("encode synthetic archive manifest: %w", err)
	}
	var archiveBytes bytes.Buffer
	writer := zip.NewWriter(&archiveBytes)
	manifest, err := writer.Create(protectedarchive.ManifestName)
	if err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("create synthetic archive manifest: %w", err)
	}
	if _, err := manifest.Write(manifestBytes); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("write synthetic archive manifest: %w", err)
	}
	payload, err := writer.Create(probeArchiveDatabaseEntry)
	if err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("create synthetic archive SQLCipher payload: %w", err)
	}
	if _, err := payload.Write(databaseBytes); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("write synthetic archive SQLCipher payload: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("close synthetic archive: %w", err)
	}
	if int64(archiveBytes.Len()) > protectedarchive.MaxArchiveBytes {
		return nil, errors.New("synthetic archive exceeds the archive candidate size limit")
	}
	return archiveBytes.Bytes(), nil
}

func (probe protectedStoreProbe) writeFailure(stage string, err error) {
	if err == nil {
		return
	}
	message := strings.ReplaceAll(err.Error(), "\n", " ")
	_ = writeProofAtomically(probe.proofFile, fmt.Sprintf("probe_error_stage=%s\nprobe_error=%s\n", stage, message))
}

func writeProofAtomically(path, contents string) error {
	if filepath.Clean(path) != path || filepath.Base(path) == "." {
		return errors.New("proof path is not canonical")
	}
	temporary := path + ".tmp"
	file, err := os.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create temporary proof: %w", err)
	}
	if _, err := file.WriteString(contents); err != nil {
		_ = file.Close()
		_ = os.Remove(temporary)
		return fmt.Errorf("write temporary proof: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(temporary)
		return fmt.Errorf("flush temporary proof: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("close temporary proof: %w", err)
	}
	if err := os.Rename(temporary, path); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("publish temporary proof: %w", err)
	}
	return nil
}
