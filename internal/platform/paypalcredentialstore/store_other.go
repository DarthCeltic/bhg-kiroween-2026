//go:build !windows

package paypalcredentialstore

import "github.com/DarthCeltic/brain-housing-group/internal/credentialvault"

// Open returns a fail-closed store on platforms without the qualified
// LocalService current-user DPAPI and protected-directory implementation.
func Open(string, credentialvault.Binding) (*Store, error) {
	return nil, ErrUnavailable
}
