//go:build windows && cgo && bhg_sqlcipher

package main

import (
	"context"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsprotectedstore"
)

func newWindowsProductServiceProtectedWorkflowOpener(ownerSID string) productServiceProtectedWorkflowOpener {
	return windowsprotectedstore.New(ownerSID)
}

func newWindowsProductExecutionLedgerOpener(ownerSID string) executionLedgerOpener {
	return func(dataRoot, markerRoot string) (*execution.Ledger, error) {
		return windowsprotectedstore.OpenExecutionLedger(context.Background(), windowsprotectedstore.ExecutionLedgerConfig{
			OwnerSID: ownerSID, DataRoot: dataRoot, MarkerRoot: markerRoot,
		})
	}
}
