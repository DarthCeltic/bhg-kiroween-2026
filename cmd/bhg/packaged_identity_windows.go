//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unsafe"

	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsisolation"
	"golang.org/x/sys/windows"
)

const (
	appModelErrorNoPackage       = 15700
	win32ErrorInsufficientBuffer = 122
	maxPackageFamilyNameChars    = 256
)

var errNoPackageIdentity = errors.New("calling process has no Windows package identity")

// currentPackageFamilyName returns the OS-reported package family for this
// process. It never guesses an identity from the executable path or arguments.
func currentPackageFamilyName() (string, error) {
	kernel32 := windows.NewLazySystemDLL("kernel32.dll")
	getFamilyName := kernel32.NewProc("GetCurrentPackageFamilyName")
	if err := kernel32.Load(); err != nil {
		return "", fmt.Errorf("load package identity API: %w", err)
	}
	query := func(length *uint32, family []uint16) uint32 {
		var familyPointer uintptr
		if len(family) > 0 {
			familyPointer = uintptr(unsafe.Pointer(&family[0]))
		}
		result, _, _ := getFamilyName.Call(uintptr(unsafe.Pointer(length)), familyPointer)
		return uint32(result)
	}
	return packageFamilyNameFromQuery(query)
}

func packageFamilyNameFromQuery(query func(*uint32, []uint16) uint32) (string, error) {
	if query == nil {
		return "", errors.New("package identity query is unavailable")
	}
	length := uint32(0)
	result := query(&length, nil)
	switch result {
	case appModelErrorNoPackage:
		return "", errNoPackageIdentity
	case win32ErrorInsufficientBuffer:
	default:
		return "", fmt.Errorf("query package family name returned Windows error %d", result)
	}
	if length < 2 || length > maxPackageFamilyNameChars {
		return "", errors.New("Windows returned an invalid package family name length")
	}
	buffer := make([]uint16, length)
	result = query(&length, buffer)
	if result != 0 {
		return "", fmt.Errorf("read package family name returned Windows error %d", result)
	}
	familyName := windows.UTF16ToString(buffer)
	if familyName == "" || len(familyName) > maxPackageFamilyNameChars {
		return "", errors.New("Windows returned an empty or oversized package family name")
	}
	return familyName, nil
}

// runInstalledPackageUIBrokerIfPackaged selects the installed BHG app entry
// without accepting a package family supplied by the command line.
func runInstalledPackageUIBrokerIfPackaged() (bool, error) {
	familyName, err := currentPackageFamilyName()
	if errors.Is(err, errNoPackageIdentity) {
		if len(os.Args) > 1 && os.Args[1] == "--acceptance-report" {
			_, acceptanceRequested, parseErr := packagedUIAcceptanceReportFromArgs(os.Args[1:], "")
			if parseErr != nil {
				return true, parseErr
			}
			if acceptanceRequested {
				return true, errors.New("product acceptance launch requires the installed BHG package identity")
			}
		}
		return false, nil
	}
	if err != nil {
		return true, err
	}
	if !strings.HasPrefix(strings.ToLower(familyName), strings.ToLower(bhgPackageFamilyPrefix)) {
		return true, errors.New("packaged BHG cannot start the unpackaged development listener from a different package identity")
	}
	identityCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	packageSID, err := windowsisolation.ProductServiceAppContainerSID(identityCtx, familyName)
	cancel()
	if err != nil {
		windowsisolation.RecordProductServicePipeDialDiagnostic(err)
		return true, fmt.Errorf("read the installed BHG AppContainer SID from the owner-configured protected service: %w", err)
	}
	acceptanceReportPath, acceptanceRequested, err := packagedUIAcceptanceReportFromArgsWithSID(os.Args[1:], familyName, packageSID)
	if err != nil {
		if len(os.Args) > 2 && os.Args[1] == "--acceptance-report" {
			candidatePath, accepted, validationErr := packagedUIAcceptanceReportFromArgsWithSID(os.Args[1:3], familyName, packageSID)
			if validationErr == nil && accepted {
				if reportErr := writePackagedUIAcceptanceFailure(candidatePath, err); reportErr != nil {
					err = errors.Join(err, fmt.Errorf("write packaged UI acceptance argument failure report: %w", reportErr))
				}
			}
		}
		return true, err
	}
	if acceptanceRequested {
		err = runPackagedUIBrokerWithPackageSID(familyName, bhgPackagedHostAppID, acceptanceReportPath, packageSID)
		if err != nil {
			if reportErr := writePackagedUIAcceptanceFailure(acceptanceReportPath, err); reportErr != nil {
				return true, errors.Join(err, fmt.Errorf("write packaged UI acceptance failure report: %w", reportErr))
			}
		}
		return true, err
	}
	return true, runPackagedUIBrokerWithPackageSID(familyName, bhgPackagedHostAppID, "", packageSID)
}
