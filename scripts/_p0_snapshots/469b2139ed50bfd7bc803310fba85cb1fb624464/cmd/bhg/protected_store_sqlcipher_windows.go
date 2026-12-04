//go:build windows && cgo && bhg_sqlcipher

package main

import "github.com/DarthCeltic/brain-housing-group/internal/platform/windowsprotectedstore"

func newWindowsProductServiceProtectedWorkflowOpener(ownerSID string) productServiceProtectedWorkflowOpener {
	return windowsprotectedstore.New(ownerSID)
}
