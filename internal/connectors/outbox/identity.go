package outbox

// WatchChangeIdentity returns the canonical outbox event ID and content digest
// for a Watch change, using the same normalization and identity path as Enqueue.
func WatchChangeIdentity(change WatchChange) (eventID, contentSHA256 string, err error) {
	normalized, err := normalizeWatchChange(change)
	if err != nil {
		return "", "", err
	}
	eventID, contentSHA256 = eventIdentity(normalized)
	return eventID, contentSHA256, nil
}
