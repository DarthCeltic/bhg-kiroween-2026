//go:build !windows

package main

import "errors"

func runPackagedUIBrokerCommand([]string) error {
	return errors.New("the packaged UI broker is available only on Windows")
}

func runInstalledPackageUIBrokerIfPackaged() (bool, error) {
	return false, nil
}

func configurePackagedUIAcceptanceDiagnostics([]string) (func(), error) {
	return func() {}, nil
}
