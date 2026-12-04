//go:build windows && (!cgo || !bhg_sqlcipher)

package main

import (
	"errors"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

var errProductSQLCipherUnavailable = errors.New("the packaged Windows product requires the pinned bhg_sqlcipher build")

// The untagged Windows build keeps protected workflows unavailable. The
// private product package explicitly builds with bhg_sqlcipher and selects the
// LocalService-owned SQLCipher opener.
func newWindowsProductServiceProtectedWorkflowOpener(string) productServiceProtectedWorkflowOpener {
	return nil
}

func newWindowsProductExecutionLedgerOpener(string) executionLedgerOpener {
	return func(string, string) (*execution.Ledger, error) {
		return nil, errProductSQLCipherUnavailable
	}
}
