//go:build windows && !bhgproductacceptance

package main

import "errors"

func configurePackagedUIAcceptanceDiagnostics([]string) (func(), error) {
	return func() {}, nil
}

func packagedUIAcceptanceReportFromArgs([]string, string) (string, bool, error) {
	return "", false, nil
}

func packagedUIAcceptanceReportFromArgsWithSID(arguments []string, packageFamily, _ string) (string, bool, error) {
	return packagedUIAcceptanceReportFromArgs(arguments, packageFamily)
}

func packagedUIHostArguments(pipeName, _ string, reportPath string) ([]string, error) {
	if reportPath != "" {
		return nil, errors.New("packaged UI acceptance reporting is not enabled in this build")
	}
	return []string{pipeName}, nil
}

func packagedUIHostArgumentsWithSID(pipeName, packageFamily, reportPath, _ string) ([]string, error) {
	return packagedUIHostArguments(pipeName, packageFamily, reportPath)
}

func writePackagedUIAcceptanceFailure(string, error) error {
	return errors.New("packaged UI acceptance reporting is not enabled in this build")
}
