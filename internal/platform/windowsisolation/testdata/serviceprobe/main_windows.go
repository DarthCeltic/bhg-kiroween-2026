//go:build windows

package main

import (
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsisolation"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

const markerContents = "BHG-SERVICE-SID-SYNTHETIC-PROBE-v1\n"

func main() {
	flags := flag.NewFlagSet("service-sid-probe", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	var serviceName string
	var protectedRoot string
	var protectedDir string
	var proofFile string
	var cleanupSID string
	flags.StringVar(&serviceName, "service-name", "", "Windows service name")
	flags.StringVar(&protectedRoot, "protected-root", "", "synthetic protected root")
	flags.StringVar(&protectedDir, "protected-dir", "", "synthetic protected directory")
	flags.StringVar(&proofFile, "proof-file", "", "non-sensitive probe status file")
	flags.StringVar(&cleanupSID, "cleanup-sid", "", "runner SID to restore access during teardown")
	if err := flags.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}
	if serviceName == "" || protectedRoot == "" || protectedDir == "" || proofFile == "" || cleanupSID == "" {
		fmt.Fprintln(os.Stderr, "service name, protected root, protected directory, proof file, and cleanup SID are required")
		os.Exit(2)
	}
	if err := svc.Run(serviceName, serviceSIDProbe{
		serviceName:   serviceName,
		protectedRoot: protectedRoot,
		protectedDir:  protectedDir,
		proofFile:     proofFile,
		cleanupSID:    cleanupSID,
	}); err != nil {
		fmt.Fprintln(os.Stderr, "run service SID probe:", err)
		os.Exit(1)
	}
}

type serviceSIDProbe struct {
	serviceName   string
	protectedRoot string
	protectedDir  string
	proofFile     string
	cleanupSID    string
}

func (probe serviceSIDProbe) Execute(args []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending, WaitHint: 30_000}
	if len(args) == 0 || args[0] != probe.serviceName {
		writeFailure(probe.proofFile, errors.New("service control manager supplied an unexpected service name"))
		return true, 1
	}
	if err := probe.run(); err != nil {
		writeFailure(probe.proofFile, err)
		return true, 1
	}

	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop, CheckPoint: 0}
	for request := range requests {
		switch request.Cmd {
		case svc.Stop, svc.Shutdown:
			if err := probe.restoreRunnerAccess(); err != nil {
				writeFailure(probe.proofFile, fmt.Errorf("restore runner cleanup access: %w", err))
			}
			changes <- svc.Status{State: svc.StopPending, WaitHint: 5_000}
			return false, 0
		case svc.Interrogate:
			changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop}
		}
	}
	return false, 0
}

func (probe serviceSIDProbe) run() error {
	serviceSID, _, _, err := windows.LookupSID("", `NT SERVICE\`+probe.serviceName)
	if err != nil {
		return fmt.Errorf("resolve service SID: %w", err)
	}
	serviceUserSID, err := windows.StringToSid("S-1-5-19")
	if err != nil {
		return fmt.Errorf("resolve LocalService SID: %w", err)
	}
	systemSID, err := windows.StringToSid("S-1-5-18")
	if err != nil {
		return fmt.Errorf("resolve SYSTEM SID: %w", err)
	}
	cleanupSID, err := windows.StringToSid(probe.cleanupSID)
	if err != nil {
		return fmt.Errorf("parse runner cleanup SID: %w", err)
	}
	token := windows.GetCurrentProcessToken()
	serviceUser, err := token.GetTokenUser()
	if err != nil {
		return fmt.Errorf("read service process account SID: %w", err)
	}
	if serviceUser.User.Sid.String() != "S-1-5-19" {
		return fmt.Errorf("service process account SID is %s, want LocalService S-1-5-19", serviceUser.User.Sid.String())
	}
	member, err := token.IsMember(serviceSID)
	if err != nil {
		return fmt.Errorf("check service SID membership: %w", err)
	}
	if !member {
		return errors.New("service token does not contain its configured service SID")
	}
	restricted, err := token.IsRestricted()
	if err != nil {
		return fmt.Errorf("check restricted service token: %w", err)
	}
	if !restricted {
		return errors.New("service token is not restricted")
	}
	if err := windowsisolation.ProtectProductServiceDataRoot(probe.serviceName, probe.protectedDir); err != nil {
		_ = probe.restoreRunnerAccessWith(serviceSID, serviceUserSID, systemSID, cleanupSID)
		return fmt.Errorf("apply production protected data directory ACL: %w", err)
	}
	if err := windowsisolation.ProtectProductServiceDataRoot(probe.serviceName, probe.protectedRoot); err != nil {
		_ = probe.restoreRunnerAccessWith(serviceSID, serviceUserSID, systemSID, cleanupSID)
		return fmt.Errorf("apply production protected root ACL: %w", err)
	}

	markerPath := filepath.Join(probe.protectedDir, "service-marker.bin")
	markerBytes, err := os.ReadFile(markerPath)
	state := "recovered"
	if errors.Is(err, os.ErrNotExist) {
		state = "created"
		markerBytes = []byte(markerContents)
		marker, createErr := os.OpenFile(markerPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if createErr != nil {
			_ = probe.restoreRunnerAccessWith(serviceSID, serviceUserSID, systemSID, cleanupSID)
			return fmt.Errorf("create protected synthetic marker: %w", createErr)
		}
		if _, err := marker.Write(markerBytes); err != nil {
			_ = marker.Close()
			_ = probe.restoreRunnerAccessWith(serviceSID, serviceUserSID, systemSID, cleanupSID)
			return fmt.Errorf("write protected synthetic marker: %w", err)
		}
		if err := marker.Sync(); err != nil {
			_ = marker.Close()
			_ = probe.restoreRunnerAccessWith(serviceSID, serviceUserSID, systemSID, cleanupSID)
			return fmt.Errorf("flush protected synthetic marker: %w", err)
		}
		if err := marker.Close(); err != nil {
			_ = probe.restoreRunnerAccessWith(serviceSID, serviceUserSID, systemSID, cleanupSID)
			return fmt.Errorf("close protected synthetic marker: %w", err)
		}
	} else if err != nil {
		_ = probe.restoreRunnerAccessWith(serviceSID, serviceUserSID, systemSID, cleanupSID)
		return fmt.Errorf("read protected synthetic marker: %w", err)
	} else if string(markerBytes) != markerContents {
		_ = probe.restoreRunnerAccessWith(serviceSID, serviceUserSID, systemSID, cleanupSID)
		return errors.New("persisted synthetic marker failed its exact-byte recovery check")
	}

	markerDigest := sha256.Sum256(markerBytes)
	proof := fmt.Sprintf("service_user_sid=S-1-5-19\nservice_sid=%s\nservice_sid_member=true\nrestricted_token=true\nservice_storage=ok\npersisted_state=%s\nmarker_sha256=%x\n", serviceSID.String(), state, markerDigest)
	if err := writeProof(probe.proofFile, proof); err != nil {
		_ = probe.restoreRunnerAccessWith(serviceSID, serviceUserSID, systemSID, cleanupSID)
		return fmt.Errorf("write non-sensitive service proof: %w", err)
	}
	return nil
}

func (probe serviceSIDProbe) restoreRunnerAccess() error {
	serviceSID, _, _, err := windows.LookupSID("", `NT SERVICE\`+probe.serviceName)
	if err != nil {
		return fmt.Errorf("resolve service SID during cleanup: %w", err)
	}
	serviceUserSID, err := windows.StringToSid("S-1-5-19")
	if err != nil {
		return fmt.Errorf("resolve LocalService SID during cleanup: %w", err)
	}
	systemSID, err := windows.StringToSid("S-1-5-18")
	if err != nil {
		return fmt.Errorf("resolve SYSTEM SID during cleanup: %w", err)
	}
	cleanupSID, err := windows.StringToSid(probe.cleanupSID)
	if err != nil {
		return fmt.Errorf("parse runner cleanup SID: %w", err)
	}
	return probe.restoreRunnerAccessWith(serviceSID, serviceUserSID, systemSID, cleanupSID)
}

func (probe serviceSIDProbe) restoreRunnerAccessWith(serviceSID, serviceUserSID, systemSID, cleanupSID *windows.SID) error {
	if err := setProtectedObjectSecurity(probe.protectedDir, serviceUserSID, serviceSID, systemSID, cleanupSID, "FA", true); err != nil {
		return fmt.Errorf("restore access to protected data directory: %w", err)
	}
	if err := setProtectedObjectSecurity(probe.protectedRoot, serviceUserSID, serviceSID, systemSID, cleanupSID, "FA", true); err != nil {
		return fmt.Errorf("restore access to protected root: %w", err)
	}
	return nil
}

func setProtectedObjectSecurity(path string, ownerSID, serviceSID, systemSID, cleanupSID *windows.SID, serviceRights string, inherit bool) error {
	inheritFlags := ""
	if inherit {
		inheritFlags = "OICI"
	}
	entries := []string{
		fmt.Sprintf("(A;%s;%s;;;%s)", inheritFlags, serviceRights, serviceSID.String()),
		fmt.Sprintf("(A;%s;FA;;;%s)", inheritFlags, systemSID.String()),
	}
	if cleanupSID != nil {
		entries = append(entries, fmt.Sprintf("(A;%s;FA;;;%s)", inheritFlags, cleanupSID.String()))
	}
	sddl := "O:" + ownerSID.String() + "D:P" + strings.Join(entries, "")
	descriptor, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("parse protected object security descriptor: %w", err)
	}
	owner, _, err := descriptor.Owner()
	if err != nil {
		return fmt.Errorf("read protected object owner from descriptor: %w", err)
	}
	dacl, _, err := descriptor.DACL()
	if err != nil {
		return fmt.Errorf("read protected object DACL from descriptor: %w", err)
	}
	securityInformation := windows.SECURITY_INFORMATION(windows.OWNER_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION)
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, securityInformation, owner, nil, dacl, nil); err != nil {
		return fmt.Errorf("apply owner and protected DACL: %w", err)
	}
	return nil
}

func writeFailure(proofFile string, err error) {
	if proofFile == "" {
		return
	}
	_ = writeProof(proofFile, "probe_error="+strings.ReplaceAll(err.Error(), "\n", " ")+"\n")
}

func writeProof(path, contents string) error {
	proof, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := proof.WriteString(contents); err != nil {
		_ = proof.Close()
		return err
	}
	if err := proof.Sync(); err != nil {
		_ = proof.Close()
		return err
	}
	return proof.Close()
}
