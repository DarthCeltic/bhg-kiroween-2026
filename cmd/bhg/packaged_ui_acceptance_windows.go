//go:build windows && bhgproductacceptance

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsisolation"
)

func configurePackagedUIAcceptanceDiagnostics(arguments []string) (func(), error) {
	cleanup, _, err := configurePackagedUIAcceptanceDiagnosticsAt(arguments, os.TempDir(), os.Getpid())
	return cleanup, err
}

func configurePackagedUIAcceptanceDiagnosticsAt(arguments []string, tempDir string, processID int) (func(), string, error) {
	if len(arguments) == 0 || arguments[0] != "--acceptance-report" {
		return func() {}, "", nil
	}

	path := acceptanceDiagnosticLogPath(tempDir, processID)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, "", fmt.Errorf("create acceptance diagnostic log %q: %w", path, err)
	}
	previousOutput := log.Writer()
	log.SetOutput(io.MultiWriter(previousOutput, file))
	cleanup := func() {
		log.SetOutput(previousOutput)
		_ = file.Close()
	}
	return cleanup, path, nil
}

func acceptanceDiagnosticLogPath(tempDir string, processID int) string {
	return filepath.Join(tempDir, "bhg-product-acceptance-broker-"+strconv.Itoa(processID)+".log")
}

func packagedUIAcceptanceReportFromArgs(arguments []string, packageFamily string) (string, bool, error) {
	packageSID, err := windowsisolation.DeriveAppContainerSIDForPackageFamily(packageFamily)
	if err != nil {
		return "", false, fmt.Errorf("derive installed BHG AppContainer SID for acceptance report: %w", err)
	}
	return packagedUIAcceptanceReportFromArgsWithSID(arguments, packageFamily, packageSID)
}

func packagedUIAcceptanceReportFromArgsWithSID(arguments []string, packageFamily, packageSID string) (string, bool, error) {
	if len(arguments) == 0 {
		return "", false, nil
	}
	if len(arguments) != 2 || arguments[0] != "--acceptance-report" {
		return "", false, errors.New("product acceptance launch accepts only --acceptance-report <package-temp-file>")
	}
	if strings.TrimSpace(packageFamily) == "" || !filepath.IsAbs(arguments[1]) || filepath.Ext(arguments[1]) != ".json" {
		return "", false, errors.New("product acceptance report must be a JSON file inside the installed BHG AppContainer profile")
	}
	profileFolder, err := windowsisolation.AppContainerProfileFolderPath(packageSID)
	if err != nil {
		return "", false, fmt.Errorf("resolve installed BHG AppContainer profile for acceptance report: %w", err)
	}
	profileTemp := filepath.Clean(filepath.Join(profileFolder, "Temp"))
	reportPath := filepath.Clean(arguments[1])
	if !strings.EqualFold(filepath.Dir(reportPath), profileTemp) {
		return "", false, errors.New("product acceptance report must be a direct child of the installed BHG AppContainer Temp directory")
	}
	return reportPath, true, nil
}

func writePackagedUIAcceptanceFailure(reportPath string, failure error) error {
	if strings.TrimSpace(reportPath) == "" || failure == nil {
		return errors.New("a validated report path and startup error are required")
	}
	file, err := os.OpenFile(reportPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	encodeErr := json.NewEncoder(file).Encode(map[string]string{
		"error": failure.Error(),
	})
	closeErr := file.Close()
	return errors.Join(encodeErr, closeErr)
}

func packagedUIHostArguments(pipeName, packageFamily, reportPath string) ([]string, error) {
	packageSID, err := windowsisolation.DeriveAppContainerSIDForPackageFamily(packageFamily)
	if err != nil {
		return nil, fmt.Errorf("derive installed BHG AppContainer SID for host arguments: %w", err)
	}
	return packagedUIHostArgumentsWithSID(pipeName, packageFamily, reportPath, packageSID)
}

func packagedUIHostArgumentsWithSID(pipeName, packageFamily, reportPath, packageSID string) ([]string, error) {
	arguments := []string{pipeName}
	if reportPath == "" {
		return arguments, nil
	}
	validatedPath, accepted, err := packagedUIAcceptanceReportFromArgsWithSID([]string{"--acceptance-report", reportPath}, packageFamily, packageSID)
	if err != nil {
		return nil, err
	}
	if !accepted {
		return nil, errors.New("product acceptance report path was not accepted")
	}
	return append(arguments, "--acceptance-smoke", validatedPath), nil
}
