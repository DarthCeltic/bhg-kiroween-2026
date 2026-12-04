//go:build windows && (!cgo || !bhg_sqlcipher)

package main

// The ordinary Windows build keeps protected workflows unavailable. The
// SQLCipher candidate is only wired in the explicit qualification build.
func newWindowsProductServiceProtectedWorkflowOpener(string) productServiceProtectedWorkflowOpener {
	return nil
}
