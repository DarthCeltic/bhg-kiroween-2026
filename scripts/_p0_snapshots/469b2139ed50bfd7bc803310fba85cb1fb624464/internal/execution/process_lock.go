package execution

import "github.com/DarthCeltic/brain-housing-group/internal/platform/processlock"

var (
	ErrProcessLockHeld        = processlock.ErrProcessLockHeld
	ErrProcessLockUnsupported = processlock.ErrProcessLockUnsupported
)
