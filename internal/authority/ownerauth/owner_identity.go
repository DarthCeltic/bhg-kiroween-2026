package ownerauth

// OwnerID returns the stable opaque identity derived from the service-owned
// owner handle. It never exposes the underlying WebAuthn user handle.
func (m *Manager) OwnerID() (string, error) {
	if m == nil {
		return "", ErrUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil || len(m.userID) != 32 {
		return "", ErrUnavailable
	}
	return ownerIDForHandle(m.userID), nil
}
